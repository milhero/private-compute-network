package server

import (
	"net/http"
	"slices"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/sched"
	"github.com/milhero/private-compute-network/hub/store"
)

// clockSlack is how far the clock of whoever asks may be ahead of the hub's: "for 24 hours" is meant as such.
const clockSlack = 5 * time.Minute

// extendDevice lets a device compute until a time whatever pauses it meanwhile. The hub keeps that, so
// every session, app and automation goes by it.
func (s *Server) extendDevice(w http.ResponseWriter, r *http.Request) {
	var req api.ExtensionRequest
	if !readJSON(w, r, &req) {
		return
	}
	now := s.Store.Now()
	if !req.Until.After(now) || req.Until.After(now.Add(api.MaxExtension+clockSlack)) {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "until must be a time within the next 24 hours")
		return
	}
	s.setExtension(w, r, req.Until)
}

// endExtension takes that back: a pause that waited takes effect at once.
func (s *Server) endExtension(w http.ResponseWriter, r *http.Request) {
	s.setExtension(w, r, time.Time{})
}

func (s *Server) setExtension(w http.ResponseWriter, r *http.Request, until time.Time) {
	name, by := r.PathValue("name"), identity(r).Name
	d, err := s.Store.Device(name)
	if err != nil {
		s.storeError(w, err)
		return
	}
	if !slices.Contains(d.Roles, api.RoleAgent) {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, name+" runs no jobs")
		return
	}
	if err := s.Store.SetExtension(name, until, by); err != nil {
		s.storeError(w, err)
		return
	}
	detail := "ended"
	if !until.IsZero() {
		detail = "until " + until.UTC().Format(time.RFC3339)
	}
	_ = s.Store.Audit(by, "extension", name, detail)
	s.deviceChanged(name)
	s.Sched.Kick()
	if d, err = s.Store.Device(name); err != nil {
		s.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// placeJob takes a person's decision about where and when a queued job runs.
func (s *Server) placeJob(w http.ResponseWriter, r *http.Request) {
	var req api.Placement
	if !readJSON(w, r, &req) {
		return
	}
	row, err := s.Store.JobRow(r.PathValue("id"))
	if err != nil {
		s.storeError(w, err)
		return
	}
	if req.Force && req.Device == "" {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "force needs a device")
		return
	}
	if row.State != api.JobQueued {
		writeError(w, http.StatusConflict, api.ErrCodeConflict, "only a job that waits can be put on a device; this one is "+string(row.State))
		return
	}
	if req.Device != "" {
		if _, err := s.Store.Device(req.Device); err != nil {
			s.storeError(w, err)
			return
		}
		why, err := s.Sched.CanPlace(row, req.Device, req.Force)
		if err != nil {
			s.storeError(w, err)
			return
		}
		if why != nil {
			writeJSON(w, http.StatusConflict, api.APIError{Code: api.ErrCodeNotPossible, Reason: why,
				Message: row.Spec.Label() + " cannot run on " + req.Device + ": " + why.Text()})
			return
		}
	}
	if req.By = identity(r).Name; !req.Set() {
		req.By = ""
	}
	j, err := s.Store.Place(row.ID, req)
	if err != nil {
		s.storeError(w, err)
		return
	}
	_ = s.Store.Audit(identity(r).Name, "place", j.ID, describePlacement(req))
	s.JobChanged(j)
	s.Sched.Kick()
	writeJSON(w, http.StatusOK, withOutlook(identity(r).view(j), s.Store, s.Sched.Outlook()))
}

func describePlacement(p api.Placement) string {
	out := "left to the hub"
	if p.Device != "" {
		out = "on " + p.Device
	}
	if p.Force {
		out += ", start anyway"
	}
	if p.First {
		out += ", first"
	}
	return out
}

// dropForced takes back that a person started jobs on a device in spite of everything: pausing the device
// at once is the later decision, and without this they would start there again. What the job was submitted
// for stays, and so does its place in the queue.
func (s *Server) dropForced(device string) {
	jobs, err := s.Store.ActiveJobs()
	if err != nil {
		return
	}
	for _, j := range jobs {
		if j.State != api.JobQueued || !j.ForcedOn(device) {
			continue
		}
		p := api.Placement{Device: j.Asked, First: j.Placement.First}
		if p.First {
			p.By = j.Placement.By
		}
		if placed, err := s.Store.Place(j.ID, p); err == nil {
			s.JobChanged(placed)
		}
	}
}

// forcedWaits reports whether a job that a person started on a device waits to be fetched by it.
func (s *Server) forcedWaits(device string) bool {
	j, err := s.Store.NextLease(device)
	return err == nil && j.ForcedOn(device)
}

// again says why a job that failed on its device should run on another one, or "": the device had no way to get
// its toolbox, or gave it less memory than it asks for, which the hub does where earlier runs made do with
// less. In the second case needs is what it asks for. Where a person put the job there it stays failed.
func (s *Server) again(j store.JobRow, rep api.FinishReport) (why string, needs api.Bytes) {
	if rep.State != api.JobFailed || j.Attempt >= store.MaxAttempts || j.CancelRequested {
		return "", 0
	}
	if rep.NoToolbox {
		s.Store.LacksToolbox(j.Device, j.Spec.Toolbox)
		if j.Pinned() == "" && s.Sched.RunsSomewhere(j, false) {
			return j.Device + " has no " + j.Spec.Toolbox + " toolbox; it runs on another device", 0
		}
		return "", 0
	}
	if j.Pinned() == "" && s.ranOut(j, rep) && s.Sched.RunsSomewhere(j, true) {
		return "ran out of memory on " + j.Device + ", which gives it less than it asks for; it runs again where it gets all",
			j.Spec.Resources.Memory + j.Spec.ServiceMemory()
	}
	return "", 0
}

// ranOut reports whether a failed job likely needed more memory than its device gave it, which was less than
// it asks for.
func (s *Server) ranOut(j store.JobRow, rep api.FinishReport) bool {
	d, err := s.Store.Device(j.Device)
	if err != nil {
		return false
	}
	got := sched.Leased(j, d).Resources.Memory
	if got >= j.Spec.Resources.Memory {
		return false
	}
	if rep.ExitCode != nil && *rep.ExitCode == killed {
		return true
	}
	peak, err := s.Store.PeakMemory(j.ID)
	return err == nil && float64(peak) >= crampedShare*float64(got)
}

const (
	// killed is the exit code of a program that was stopped by force, as the system does when memory runs out.
	killed = 137
	// crampedShare is how much of its memory a failed job must have used for that to count as the cause. What
	// it used is measured every few seconds, so the last peak may be missing.
	crampedShare = 0.85
)
