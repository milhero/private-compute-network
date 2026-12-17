// Package sched assigns queued jobs to devices and recovers jobs from devices that disappeared.
// The device is the one the forecast expects to finish first; Pick is the plain eligibility rule
// used to explain why a job waits.
package sched

import (
	"context"
	"log/slog"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/forecast"
	"github.com/milhero/private-compute-network/hub/store"
)

// Timing of the recovery rules.
const (
	PickupTimeout = 30 * time.Second
	LeaseTimeout  = 45 * time.Second
)

// Usage is what a device already runs, used for the capacity check.
type Usage struct {
	Jobs   int
	CPUs   float64
	Memory api.Bytes
}

// Pick chooses a device for a job. It returns the device name, or ok=false with the reason the job
// cannot be placed right now.
func Pick(job store.JobRow, devices []api.Device, usage map[string]Usage) (name string, reason string, ok bool) {
	var candidates []api.Device
	reasons := map[string]int{}
	for _, d := range devices {
		if r := ineligible(job, d, usage[d.Name]); r != "" {
			reasons[r]++
			continue
		}
		candidates = append(candidates, d)
	}
	if len(candidates) == 0 {
		return "", summarize(reasons), false
	}
	sort.SliceStable(candidates, func(i, k int) bool {
		a, b := candidates[i], candidates[k]
		ua, ub := usage[a.Name].Jobs, usage[b.Name].Jobs
		if ua != ub {
			return ua < ub
		}
		va, vb := slices.Contains(a.Tags, api.TagVPS), slices.Contains(b.Tags, api.TagVPS)
		if va != vb {
			return !va
		}
		return a.Name < b.Name
	})
	return candidates[0].Name, "", true
}

func ineligible(job store.JobRow, d api.Device, u Usage) string {
	spec := job.Spec
	switch {
	case !slices.Contains(d.Roles, api.RoleAgent):
		return "no agent"
	case job.Pinned != "" && job.Pinned != d.Name:
		return "pinned elsewhere"
	case len(d.Projects) > 0 && !slices.Contains(d.Projects, spec.Project):
		return "not for this project"
	case slices.ContainsFunc(d.Tags, func(t string) bool { return slices.Contains(spec.AvoidTags, t) }):
		return "avoided"
	case !d.Online:
		return "offline"
	case d.Paused != api.PauseOff:
		return "paused"
	case d.Blocked != "":
		return d.Blocked
	case len(spec.Arch) > 0 && !slices.Contains(spec.Arch, d.Arch):
		return "architecture"
	case spec.Locality == api.LocalityVPSOnly && !slices.Contains(d.Tags, api.TagVPS):
		return "vps-only"
	case spec.Locality == api.LocalityHome && slices.Contains(d.Tags, api.TagAway):
		return "away from home"
	case spec.Network == api.NetworkInternet && !d.Isolated:
		return "isolation not verified"
	case spec.Resources.GPU && !d.Limits.GPU:
		return "no GPU"
	case d.Limits.MaxJobs <= 0 || u.Jobs >= d.Limits.MaxJobs:
		return "busy"
	case d.Limits.CPUs > 0 && spec.Resources.CPUs > d.Limits.CPUs:
		return "too few CPUs"
	case d.Limits.Memory > 0 && spec.Resources.Memory+serviceMemory(spec) > d.Limits.Memory:
		return "too little memory"
	case d.Limits.Memory > 0 && u.Memory+spec.Resources.Memory+serviceMemory(spec) > d.Limits.Memory:
		return "busy"
	case d.Limits.CPUs > 0 && u.CPUs+spec.Resources.CPUs > d.Limits.CPUs*1.5:
		// CPU is shared rather than reserved, but a device should not be oversubscribed by far.
		return "busy"
	}
	return ""
}

// serviceMemory is what helper services may use on top of the job (default 1 GB each).
func serviceMemory(spec api.JobSpec) api.Bytes {
	var total api.Bytes
	for _, s := range spec.Services {
		if s.Memory > 0 {
			total += s.Memory
		} else {
			total += api.GiB
		}
	}
	return total
}

func summarize(reasons map[string]int) string {
	if len(reasons) == 0 {
		return "no devices"
	}
	best, n := "", 0
	for r, c := range reasons {
		if c > n || (c == n && r < best) {
			best, n = r, c
		}
	}
	return best
}

// Notifier is told about changes so they reach the live event stream.
type Notifier interface {
	JobChanged(api.Job)
}

// Scheduler runs the assignment and recovery loop.
type Scheduler struct {
	Store  *store.Store
	Notify Notifier
	Log    *slog.Logger
	// Wake is signalled to run a pass at once (after a submit or heartbeat).
	Wake chan struct{}
	// BlobSize returns the size of a stored blob, for transfer times; nil counts as 0.
	BlobSize func(sha string) int64

	bwMu    sync.Mutex
	bwCache map[string]bwEntry
}

// New creates a scheduler.
func New(s *store.Store, n Notifier, log *slog.Logger) *Scheduler {
	return &Scheduler{Store: s, Notify: n, Log: log, Wake: make(chan struct{}, 1)}
}

// Kick asks for an immediate pass without blocking.
func (s *Scheduler) Kick() {
	select {
	case s.Wake <- struct{}{}:
	default:
	}
}

// Run loops until ctx ends.
func (s *Scheduler) Run(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		if err := s.Pass(); err != nil {
			s.Log.Error("scheduler pass", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.Wake:
		}
	}
}

// Pass runs recovery and assignment once.
func (s *Scheduler) Pass() error {
	now := s.Store.Now()
	devices, err := s.Store.Devices()
	if err != nil {
		return err
	}
	byName := map[string]api.Device{}
	for _, d := range devices {
		byName[d.Name] = d
	}
	jobs, err := s.Store.ActiveJobs()
	if err != nil {
		return err
	}
	usage := map[string]Usage{}
	active := map[string][]forecast.Active{}
	var queued []store.JobRow
	for _, j := range jobs {
		switch j.State {
		case api.JobQueued:
			queued = append(queued, j)
			continue
		case api.JobAssigned:
			if now.Sub(j.Assigned) > PickupTimeout {
				s.apply(s.Store.Unassign(j.ID))
				continue
			}
		}
		if d, ok := byName[j.Device]; !ok || now.Sub(d.LastSeen) > LeaseTimeout {
			s.apply(s.Store.Requeue(j.ID, "device "+j.Device+" stopped responding"))
			continue
		}
		addUsage(usage, j.Device, j.Spec)
		active[j.Device] = append(active[j.Device], forecast.Active{Forecast: j.Forecast.D(), Elapsed: now.Sub(j.Assigned)})
	}
	for _, j := range queued {
		var size int64
		if s.BlobSize != nil && j.SnapshotBlob != "" {
			size = s.BlobSize(j.SnapshotBlob)
		}
		est, err := s.estimate(j, size, devices, usage, active)
		if err != nil {
			return err
		}
		name, run, ok := decide(est, now.Sub(j.Created))
		if !ok {
			continue
		}
		job, err := s.Store.Assign(j.ID, name, run)
		s.apply(job, err)
		if err == nil {
			addUsage(usage, name, j.Spec)
			active[name] = append(active[name], forecast.Active{Forecast: run})
		}
	}
	return nil
}

func addUsage(usage map[string]Usage, device string, spec api.JobSpec) {
	u := usage[device]
	u.Jobs++
	u.CPUs += spec.Resources.CPUs
	u.Memory += spec.Resources.Memory + serviceMemory(spec)
	usage[device] = u
}

// Holding a job for a busy device: only when it is clearly faster there, and not for long.
const (
	HoldShare = 0.75
	HoldMax   = 5 * time.Minute
)

// decide picks the device for a queued job from its estimate. It returns ok=false to keep the job
// queued: nothing fits, or the best device is busy but clearly worth waiting for.
func decide(est api.Estimate, waited time.Duration) (string, time.Duration, bool) {
	var best, free *api.DeviceEstimate
	for i := range est.Devices {
		d := &est.Devices[i]
		if !d.Eligible {
			continue
		}
		if best == nil {
			best = d
		}
		if !d.Busy && free == nil {
			free = d
		}
	}
	if free == nil {
		return "", 0, false
	}
	if best != free && waited < HoldMax && float64(best.Finish) < HoldShare*float64(free.Finish) {
		return "", 0, false
	}
	return free.Device, free.Run.D(), true
}

// estimate builds the forecast for one job from the current state.
func (s *Scheduler) estimate(j store.JobRow, snapshotBytes int64, devices []api.Device, usage map[string]Usage, active map[string][]forecast.Active) (api.Estimate, error) {
	history, err := s.Store.History(j.Spec.Project, j.Spec.Name, j.Spec.Shards, forecast.HistoryRuns)
	if err != nil {
		return api.Estimate{}, err
	}
	in := forecast.Input{Spec: j.Spec, History: history, SnapshotBytes: snapshotBytes}
	for _, d := range devices {
		st := forecast.DeviceState{Device: d, Active: active[d.Name], Bandwidth: s.bandwidth(d.Name)}
		switch r := ineligible(j, d, usage[d.Name]); r {
		case "":
		case "busy":
			st.Busy = true
		default:
			st.Reason = r
		}
		if !slices.Contains(d.Roles, api.RoleAgent) {
			continue
		}
		in.Devices = append(in.Devices, st)
	}
	return forecast.Estimate(in), nil
}

// Estimate answers where a job that is not submitted yet would finish first.
func (s *Scheduler) Estimate(req api.EstimateRequest) (api.Estimate, error) {
	now := s.Store.Now()
	devices, err := s.Store.Devices()
	if err != nil {
		return api.Estimate{}, err
	}
	jobs, err := s.Store.ActiveJobs()
	if err != nil {
		return api.Estimate{}, err
	}
	usage := map[string]Usage{}
	active := map[string][]forecast.Active{}
	for _, j := range jobs {
		if j.State == api.JobQueued {
			continue
		}
		addUsage(usage, j.Device, j.Spec)
		active[j.Device] = append(active[j.Device], forecast.Active{Forecast: j.Forecast.D(), Elapsed: now.Sub(j.Assigned)})
	}
	return s.estimate(store.JobRow{Job: api.Job{Spec: req.Spec}}, int64(req.SnapshotBytes), devices, usage, active)
}

// bandwidth is the median snapshot download speed of a device, cached for a minute.
func (s *Scheduler) bandwidth(device string) float64 {
	s.bwMu.Lock()
	defer s.bwMu.Unlock()
	if c, ok := s.bwCache[device]; ok && time.Since(c.at) < time.Minute {
		return c.v
	}
	var v float64
	if ts, err := s.Store.Transfers(device, 10); err == nil && len(ts) > 0 {
		speeds := make([]float64, 0, len(ts))
		for _, t := range ts {
			speeds = append(speeds, float64(t.Snapshot)/t.Fetch.D().Seconds())
		}
		sort.Float64s(speeds)
		v = speeds[len(speeds)/2]
	}
	if s.bwCache == nil {
		s.bwCache = map[string]bwEntry{}
	}
	s.bwCache[device] = bwEntry{v, time.Now()}
	return v
}

type bwEntry struct {
	v  float64
	at time.Time
}

// QueueReason explains why a queued job waits, for the CLI and apps.
func (s *Scheduler) QueueReason(j store.JobRow) string {
	devices, err := s.Store.Devices()
	if err != nil {
		return ""
	}
	_, reason, _ := Pick(j, devices, nil)
	return reason
}

func (s *Scheduler) apply(j api.Job, err error) {
	if err != nil {
		s.Log.Warn("scheduler transition", "job", j.ID, "err", err)
		return
	}
	if s.Notify != nil {
		s.Notify.JobChanged(j)
	}
}
