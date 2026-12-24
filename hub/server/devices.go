package server

import (
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/sched"
	"github.com/milhero/private-compute-network/hub/store"
)

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	devs, err := s.Store.Devices()
	if err != nil {
		s.storeError(w, err)
		return
	}
	if devs == nil {
		devs = []api.Device{}
	}
	until := s.Sched.BusyUntil(devs)
	for i := range devs {
		devs[i].BusyUntil = until[devs[i].Name]
	}
	writeJSON(w, http.StatusOK, devs)
}

func (s *Server) pauseDevice(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req api.PauseRequest
	if !readJSON(w, r, &req) {
		return
	}
	switch req.Mode {
	case api.PauseOff, api.PauseNow, api.PauseAfterJob:
	default:
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "mode must be now, after-job or empty")
		return
	}
	if err := s.Store.SetPause(name, req.Mode); err != nil {
		s.storeError(w, err)
		return
	}
	if req.Mode == api.PauseNow {
		// Pausing at once hands the running jobs to other devices; the agent stops them on its next heartbeat.
		s.dropForced(name)
		jobs, _ := s.Store.Jobs(store.JobFilter{Device: name, States: []api.JobState{api.JobAssigned, api.JobRunning}})
		for _, j := range jobs {
			if jj, err := s.Store.Requeue(j.ID, "device "+name+" paused"); err == nil {
				s.JobChanged(jj)
				s.dropForced(name)
			}
		}
	}
	_ = s.Store.Audit(identity(r).Name, "pause", name, string(req.Mode))
	s.deviceChanged(name)
	s.Sched.Kick()
	d, err := s.Store.Device(name)
	if err != nil {
		s.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) heartbeat(w http.ResponseWriter, r *http.Request) {
	id := identity(r)
	var hb api.Heartbeat
	if !readJSON(w, r, &hb) {
		return
	}
	if err := s.Store.ApplyHeartbeat(id.Name, hb); err != nil {
		s.storeError(w, err)
		return
	}
	s.Load.Add(id.Name, s.Store.Now(), hb.Load.CPUPercent, hb.Load.Busiest())
	resp := api.HeartbeatResponse{}
	active, err := s.Store.Jobs(store.JobFilter{Device: id.Name, States: []api.JobState{api.JobRunning}})
	if err != nil {
		s.storeError(w, err)
		return
	}
	for _, j := range active {
		if _, ok := hb.Running[j.ID]; !ok && time.Since(j.Started) > 5*time.Second {
			// The agent no longer runs a job it started: it restarted or lost it. Hand it on at once.
			if jj, err := s.Store.Requeue(j.ID, "agent on "+id.Name+" lost the job"); err == nil {
				s.JobChanged(jj)
			}
		}
	}
	for jobID, gen := range hb.Running {
		j, err := s.Store.Job(jobID)
		if err != nil || j.Device != id.Name || j.LeaseGen != gen || j.State.Terminal() || j.State == api.JobQueued {
			resp.Cancel = append(resp.Cancel, jobID)
		}
	}
	cancel, err := s.Store.CancelRequested(id.Name)
	if err == nil {
		resp.Cancel = append(resp.Cancel, cancel...)
	}
	if stored, err := s.Store.DeviceRoles(id.Name); err == nil {
		resp.Renew = slices.ContainsFunc(stored, func(r api.Role) bool { return !id.Has(r) })
	}
	resp.Shutdown = s.Store.ShutdownAsked(id.Name)
	resp.Probe = s.Surface.Probe(id.Name)
	if d, err := s.Store.Device(id.Name); err == nil {
		resp.Paused, resp.Forced = d.Paused, s.forcedWaits(id.Name)
	}
	s.deviceChanged(id.Name)
	s.Sched.Kick()
	writeJSON(w, http.StatusOK, resp)
}

// lease waits up to LeasePoll for a job assigned to the calling agent.
func (s *Server) lease(w http.ResponseWriter, r *http.Request) {
	id := identity(r)
	s.Sched.Kick()
	deadline := time.NewTimer(s.LeasePoll)
	defer deadline.Stop()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		j, err := s.Store.NextLease(id.Name)
		if err == nil {
			lease, ok := s.buildLease(j)
			if ok {
				if err := s.Store.MarkLeased(j.ID, j.LeaseGen); err != nil {
					s.storeError(w, err)
					return
				}
				writeJSON(w, http.StatusOK, lease)
				return
			}
			continue
		}
		if !errors.Is(err, store.ErrNotFound) {
			s.storeError(w, err)
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-deadline.C:
			w.WriteHeader(http.StatusNoContent)
			return
		case <-s.stopping:
			w.WriteHeader(http.StatusNoContent)
			return
		case <-tick.C:
		}
	}
}

// buildLease resolves toolbox and secrets. A job whose secrets are missing fails at once.
func (s *Server) buildLease(j store.JobRow) (api.Lease, bool) {
	dev, _ := s.Store.Device(j.Device)
	var tb api.ToolboxRef // none for a job with a public image, which the device pulls itself
	var err error
	if j.Spec.Image == "" {
		if tb, err = s.Store.CurrentToolbox(j.Spec.Toolbox, dev.Arch); err != nil {
			// Not published on the hub: the agent may have a local image for it, or fails the job itself.
			tb = api.ToolboxRef{Name: j.Spec.Toolbox, Arch: dev.Arch}
		}
	}
	if !projectAllowed(dev, j.Spec.Project) {
		// The scheduler never assigns such a job; refuse anyway, so a bug there cannot leak secrets.
		s.Log.Error("job assigned to a device limited to other projects", "job", j.ID, "device", j.Device)
		if jj, err := s.Store.Unassign(j.ID); err == nil {
			s.JobChanged(jj)
		}
		return api.Lease{}, false
	}
	secrets := map[string]string{}
	if len(j.Spec.Secrets) > 0 {
		secrets, err = s.Store.Secrets(j.Spec.Project, j.Spec.Secrets)
		if err != nil {
			if jj, ferr := s.Store.Finish(j.ID, j.Device, api.FinishReport{LeaseGen: j.LeaseGen, State: api.JobFailed, Error: err.Error()}); ferr == nil {
				s.JobChanged(jj)
			}
			return api.Lease{}, false
		}
	}
	if err := s.Store.SetLeaseToolbox(j.ID, j.LeaseGen, tb.Version, tb.Blob); err != nil {
		s.Log.Error("record lease toolbox", "job", j.ID, "err", err)
	}
	// If no device of the network offers the default, this one is the largest and gives what it has.
	j.Spec = sched.Leased(j, dev)
	return api.Lease{Job: j.Job, LeaseGen: j.LeaseGen, Toolbox: tb, Secrets: secrets}, true
}

// load serves the CPU load of the last minutes, one mean per minute and device.
func (s *Server) load(w http.ResponseWriter, r *http.Request) {
	minutes := 60
	if v := r.URL.Query().Get("minutes"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 60 {
			writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "minutes must be from 1 to 60")
			return
		}
		minutes = n
	}
	writeJSON(w, http.StatusOK, api.LoadHistory{Minutes: minutes, Devices: s.Load.Points(minutes, s.Store.Now())})
}

// measurements returns what a device measured over the last hours, and what the hub learned from it.
// Up to two days come by the minute, more by the hour; values names the ones wanted in the points.
func (s *Server) measurements(w http.ResponseWriter, r *http.Request) {
	name, hours := r.PathValue("name"), 24
	if v := r.URL.Query().Get("hours"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 24*365*2 {
			writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "hours must be from 1 to 17520")
			return
		}
		hours = n
	}
	d, err := s.Store.Device(name)
	if err != nil {
		s.storeError(w, err)
		return
	}
	span := time.Minute
	if hours > 48 {
		span = time.Hour
	}
	out := api.DeviceMeasurements{Device: name}
	if d.Online {
		out.Now = d.Load.Values()
	}
	if out.Points, err = s.Store.Measurements(name, span, s.Store.Now().Add(-time.Duration(hours)*time.Hour)); err != nil {
		s.storeError(w, err)
		return
	}
	if v := r.URL.Query().Get("values"); v != "" {
		wanted := strings.Split(v, ",")
		for _, p := range out.Points {
			maps.DeleteFunc(p.Values, func(name string, _ api.Measure) bool { return !slices.Contains(wanted, name) })
		}
	}
	if out.Slowdown, out.Influences, out.Runs, err = s.Sched.Learned(name); err != nil {
		s.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// setAppearance changes the color the apps show for a device.
func (s *Server) setAppearance(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req api.Appearance
	if !readJSON(w, r, &req) {
		return
	}
	if !api.ValidColor(req.Color) {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "color must be one of "+strings.Join(api.DeviceColors, ", "))
		return
	}
	if err := s.Store.SetColor(name, req.Color); err != nil {
		s.storeError(w, err)
		return
	}
	_ = s.Store.Audit(identity(r).Name, "appearance", name, req.Color)
	s.deviceChanged(name)
	d, err := s.Store.Device(name)
	if err != nil {
		s.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}
