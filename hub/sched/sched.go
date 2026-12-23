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
	// Expected is the memory the jobs will likely use, and Growth the part of it they do not use yet.
	Expected, Growth api.Bytes
	// ExpectedCPUs is the cores they will likely keep busy.
	ExpectedCPUs float64
}

// Pick chooses a device for a job. It returns the device name, or ok=false with the reason the job
// cannot be placed right now.
func Pick(job store.JobRow, devices []api.Device, usage map[string]Usage) (name string, reason *api.Reason, ok bool) {
	var candidates []api.Device
	reasons := map[string]int{}
	byText := map[string]*api.Reason{}
	for _, d := range devices {
		if !slices.Contains(d.Roles, api.RoleAgent) {
			continue // a client or observer is no candidate and no reason
		}
		if r := ineligible(job, d, usage[d.Name]); r != nil {
			reasons[r.Text()]++
			byText[r.Text()] = r
			continue
		}
		candidates = append(candidates, d)
	}
	if len(candidates) == 0 {
		if len(reasons) == 0 {
			return "", api.NewReason(api.ReasonCodeNoDevice), false
		}
		return "", byText[summarize(reasons)], false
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
	return candidates[0].Name, nil, true
}

func ineligible(job store.JobRow, d api.Device, u Usage) *api.Reason {
	spec := job.Spec
	because := api.NewReason
	switch {
	case job.Pinned != "" && job.Pinned != d.Name:
		return because(api.ReasonCodePinnedElsewhere)
	case len(d.Projects) > 0 && !slices.Contains(d.Projects, spec.Project):
		return because(api.ReasonCodeWrongProject)
	case slices.ContainsFunc(d.Tags, func(t string) bool { return slices.Contains(spec.AvoidTags, t) }):
		return because(api.ReasonCodeAvoided)
	case !d.Online:
		return because(api.ReasonCodeOffline)
	case d.Paused != api.PauseOff:
		return because(api.ReasonCodePaused)
	case d.BlockedReason != nil && !runsAnyway(job, d):
		return d.BlockedReason
	case d.BlockedReason == nil && d.Blocked != "":
		return api.ReasonOther(d.Blocked)
	case d.Wake != nil && !d.Wake.ShutdownAt.IsZero():
		return because(api.ReasonCodeShuttingDown)
	case slices.ContainsFunc(spec.Features(), func(f string) bool { return !slices.Contains(d.Features, f) }):
		return because(api.ReasonCodeAgentOutdated)
	case len(spec.Arch) > 0 && !slices.Contains(spec.Arch, d.Arch):
		return because(api.ReasonCodeArch)
	case spec.Locality == api.LocalityVPSOnly && !slices.Contains(d.Tags, api.TagVPS):
		return because(api.ReasonCodeVPSOnly)
	case spec.Locality == api.LocalityHome && (slices.Contains(d.Tags, api.TagAway) || slices.Contains(d.Tags, api.TagVPS)):
		return because(api.ReasonCodeAwayFromHome)
	case spec.Network == api.NetworkInternet && !d.Isolated:
		return because(api.ReasonCodeNotIsolated)
	case spec.Resources.GPU && !d.Limits.GPU:
		return because(api.ReasonCodeNoGPU)
	case d.Limits.MaxJobs <= 0 || u.Jobs >= d.Limits.MaxJobs:
		return because(api.ReasonCodeBusy)
	case d.Limits.CPUs > 0 && spec.Resources.CPUs > d.Limits.CPUs:
		return because(api.ReasonCodeTooFewCPUs)
	case d.Limits.Memory > 0 && declaredMemory(spec) > d.Limits.Memory:
		return because(api.ReasonCodeTooLittleMemory)
	case d.Limits.AutoJobs:
		if noRoom(job, d, u) {
			return because(api.ReasonCodeBusy)
		}
	case d.Limits.Memory > 0 && u.Memory+declaredMemory(spec) > d.Limits.Memory:
		return because(api.ReasonCodeBusy)
	case d.Limits.CPUs > 0 && u.CPUs+spec.Resources.CPUs > d.Limits.CPUs*1.5:
		// CPU is shared rather than reserved, but a device should not be oversubscribed by far.
		return because(api.ReasonCodeBusy)
	}
	return nil
}

// BusyHold is the longest a job waits for a device that other programs keep busy.
const BusyHold = 10 * time.Minute

// runsAnyway reports whether a job goes to a device although it takes no others: on battery when the job
// names it, and while other programs keep it busy also when the job can run nowhere else or has waited
// long enough. Every other block holds for all jobs.
func runsAnyway(job store.JobRow, d api.Device) bool {
	named := job.Pinned == d.Name
	switch d.BlockedReason.Code {
	case api.ReasonCodeOnBattery:
		return named
	case api.ReasonCodeCPUBusy:
		return named || job.Spec.Locality == api.LocalityVPSOnly || job.Waited >= BusyHold
	}
	return false
}

// summarize returns the text of the most common reason, the first in order on a tie.
func summarize(reasons map[string]int) string {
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
	// WakeDevice sends the wake signal to a sleeping device; nil disables waking.
	WakeDevice func(name, reason string)
	// BaselineTag marks the devices other devices save time against (stats.baseline_tag).
	BaselineTag string

	// started is when this hub process began. Heartbeats and pickups that fell into the time the
	// hub was down count from here, so a restart does not take running jobs away from devices that
	// kept working on them.
	started time.Time

	bwMu    sync.Mutex
	bwCache map[string]bwEntry

	crowdMu   sync.Mutex
	crowdKept crowd
}

// New creates a scheduler.
func New(s *store.Store, n Notifier, log *slog.Logger) *Scheduler {
	return &Scheduler{Store: s, Notify: n, Log: log, Wake: make(chan struct{}, 1), BaselineTag: DefaultBaselineTag, started: s.Now()}
}

// since is the time from t to now, counting from the hub's start at most.
func (s *Scheduler) since(now, t time.Time) time.Duration {
	if t.Before(s.started) {
		t = s.started
	}
	return now.Sub(t)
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
	expect := s.expecter(devices)
	usage := map[string]Usage{}
	active := map[string][]forecast.Active{}
	var queued []store.JobRow
	for _, j := range jobs {
		switch j.State {
		case api.JobQueued:
			queued = append(queued, j)
			continue
		case api.JobAssigned:
			if s.since(now, j.Assigned) > PickupTimeout {
				s.apply(s.Store.Unassign(j.ID))
				continue
			}
		}
		if d, ok := byName[j.Device]; !ok || s.since(now, d.LastSeen) > LeaseTimeout {
			s.apply(s.Store.Requeue(j.ID, "device "+j.Device+" stopped responding"))
			continue
		}
		expect(&j)
		addUsage(usage, byName[j.Device], j)
		active[j.Device] = append(active[j.Device], activeJob(j, now))
	}
	wanted := map[string]bool{}
	toWake := map[string]string{}
	for _, j := range queued {
		j.Spec = j.Spec.Within(mostMemory(devices))
		var size int64
		if s.BlobSize != nil && j.SnapshotBlob != "" {
			size = s.BlobSize(j.SnapshotBlob)
		}
		history, err := s.Store.History(j.Spec.Project, j.Spec.Name, j.Spec.Shards, forecast.HistoryRuns)
		if err != nil {
			return err
		}
		j.Expected, j.ExpectedCPUs = expectedMemory(j.Spec, history), s.crowd(devices).cpus(j.Spec)
		j.Waited = now.Sub(j.Created)
		est := s.estimateWith(j, size, devices, usage, active, history)
		for _, d := range est.Devices {
			if d.Eligible {
				wanted[d.Device] = true
			}
		}
		dec := decide(est, j.Waited)
		if dec.wake != "" {
			if _, ok := toWake[dec.wake]; !ok {
				toWake[dec.wake] = j.Spec.Label() + " finishes sooner there"
			}
		}
		if dec.device == "" {
			continue
		}
		var baseline time.Duration
		if d, ok := byName[dec.device]; ok && !slices.Contains(d.Tags, s.BaselineTag) {
			baseline, _ = baselineRun(j, devices, s.crowd(devices).solo(history), s.BaselineTag)
		}
		job, err := s.Store.Assign(j.ID, dec.device, dec.run, baseline, est.Devices)
		s.apply(job, err)
		if err == nil {
			addUsage(usage, byName[dec.device], j)
			active[dec.device] = append(active[dec.device], forecast.Active{Forecast: dec.run, CPUs: wantedCPUs(j)})
		}
	}
	for name, reason := range toWake {
		if d, ok := byName[name]; ok && s.WakeDevice != nil && wakeNeedsSignal(d, now) {
			s.WakeDevice(name, reason)
		}
	}
	s.power(devices, usage, wanted, now)
	return nil
}

func addUsage(usage map[string]Usage, d api.Device, j store.JobRow) {
	expected := j.Expected
	if expected <= 0 {
		expected = declaredMemory(j.Spec)
	}
	u := usage[d.Name]
	u.Jobs++
	u.CPUs += j.Spec.Resources.CPUs
	u.Memory += declaredMemory(j.Spec)
	u.Expected += expected
	u.ExpectedCPUs += wantedCPUs(j)
	u.Growth += max(0, expected-d.Load.Jobs[j.ID].Memory)
	usage[d.Name] = u
}

// deviceOf finds a device by name; a job may name one that is gone.
func deviceOf(devices []api.Device, name string) api.Device {
	for _, d := range devices {
		if d.Name == name {
			return d
		}
	}
	return api.Device{Name: name}
}

// Holding a job for a busy device: only when it is clearly faster there, and not for long.
const (
	HoldShare = 0.75
	HoldMax   = 5 * time.Minute
)

// ShutdownGrace is how long a device asked to power off may stay online before the hub gives up
// and lets it take jobs again.
const ShutdownGrace = 3 * time.Minute

// decision is what to do with one queued job: assign it to device, wake a device for it, or both
// empty to keep it waiting.
type decision struct {
	device string
	run    time.Duration
	wake   string
}

// decide picks the device for a queued job from its estimate. The job stays queued when nothing
// fits, when the best device is busy but clearly worth waiting for, or when a sleeping device
// finishes it so much sooner that waking it pays off. Holding never lasts longer than HoldMax.
func decide(est api.Estimate, waited time.Duration) decision {
	var best, awake, free *api.DeviceEstimate
	for i := range est.Devices {
		d := &est.Devices[i]
		if !d.Eligible {
			continue
		}
		if best == nil {
			best = d
		}
		if d.Wake > 0 {
			continue
		}
		if awake == nil {
			awake = d
		}
		if !d.Busy && free == nil {
			free = d
		}
	}
	if best != nil && best.Wake > 0 {
		gain := time.Duration(1<<62 - 1)
		if awake != nil {
			gain = awake.Cost() - best.Cost()
		}
		if api.WorthWaking(gain, best.Wake.D()) && (free == nil || waited < HoldMax) {
			return decision{wake: best.Device}
		}
		best = awake
	}
	if free == nil {
		return decision{}
	}
	if best != free && waited < HoldMax && float64(best.Cost()) < HoldShare*float64(free.Cost()) {
		return decision{}
	}
	return decision{device: free.Device, run: free.Run.D()}
}

// wakeWindow is how long a wake signal counts as on its way: the device is expected to boot
// within it and is not signalled again.
func wakeWindow(w *api.Wake) time.Duration {
	return max(2*w.BootTime.D(), 3*time.Minute)
}

// wakeIn says whether a sleeping device can be counted on for queued work and how long until it
// is up: a device woken a moment ago is booting, one with automatic waking can be woken now unless
// that is paused or the job asks not to.
func wakeIn(d api.Device, spec api.JobSpec, now time.Time) (time.Duration, bool) {
	w := d.Wake
	if w == nil || d.Online {
		return 0, false
	}
	boot := w.BootTime.D()
	if since := now.Sub(w.LastWake); !w.LastWake.IsZero() && since < wakeWindow(w) {
		return max(boot-since, 15*time.Second), true
	}
	return boot, w.AutoAt(now) && !spec.NoWake
}

// wakeNeedsSignal reports whether a device is not already booting from an earlier signal.
func wakeNeedsSignal(d api.Device, now time.Time) bool {
	w := d.Wake
	return w != nil && !d.Online && (w.LastWake.IsZero() || now.Sub(w.LastWake) >= wakeWindow(w))
}

// power puts devices the hub woke back to sleep once they have been idle for their IdleOff and
// no queued job could use them. A device someone uses at the keyboard is left on: its agent
// reports that, and the hub then forgets it woke it.
func (s *Scheduler) power(devices []api.Device, usage map[string]Usage, wanted map[string]bool, now time.Time) {
	for _, d := range devices {
		w := d.Wake
		if w == nil || !w.ByHub {
			continue
		}
		asked := !w.ShutdownAt.IsZero()
		if !d.Online {
			// Once a woken device has been up and is gone again (shut down on request, by hand
			// or by a power cut), the hub forgets that it woke it: switched on by hand later, it
			// must not be shut down as idle.
			gone := d.LastSeen.After(w.LastWake) && s.since(now, d.LastSeen) > store.OnlineAfter
			neverCame := now.Sub(w.LastWake) > store.MaxBoot && d.LastSeen.Before(w.LastWake)
			if gone || neverCame {
				if err := s.Store.ClearWoken(d.Name); err != nil {
					s.Log.Error("clear woken", "device", d.Name, "err", err)
				}
			}
			continue
		}
		if asked {
			// The agent refuses when it cannot tell whether someone uses the machine; then the
			// device stays on and takes jobs again.
			if now.Sub(w.ShutdownAt) > ShutdownGrace {
				s.Log.Warn("device did not shut down; leaving it on", "device", d.Name)
				if err := s.Store.ClearWoken(d.Name); err != nil {
					s.Log.Error("clear woken", "device", d.Name, "err", err)
				}
			}
			continue
		}
		if len(d.Running) > 0 || usage[d.Name].Jobs > 0 || wanted[d.Name] {
			continue
		}
		idle := w.LastWake
		if w.BusyAt.After(idle) {
			idle = w.BusyAt
		}
		if now.Sub(idle) < w.IdleOff.D() {
			continue
		}
		if err := s.Store.AskShutdown(d.Name); err != nil {
			s.Log.Error("ask shutdown", "device", d.Name, "err", err)
			continue
		}
		s.Log.Info("asking idle device to shut down", "device", d.Name, "idle", now.Sub(idle).Round(time.Second))
		_ = s.Store.Audit("hub", "shutdown", d.Name, "idle since "+idle.UTC().Format(time.RFC3339))
	}
}

// estimate builds the forecast for one job from the current state.
func (s *Scheduler) estimate(j store.JobRow, snapshotBytes int64, devices []api.Device, usage map[string]Usage, active map[string][]forecast.Active) (api.Estimate, error) {
	history, err := s.Store.History(j.Spec.Project, j.Spec.Name, j.Spec.Shards, forecast.HistoryRuns)
	if err != nil {
		return api.Estimate{}, err
	}
	j.Expected, j.ExpectedCPUs = expectedMemory(j.Spec, history), s.crowd(devices).cpus(j.Spec)
	return s.estimateWith(j, snapshotBytes, devices, usage, active, history), nil
}

// estimateWith builds the forecast for one job from the current state and its run history.
func (s *Scheduler) estimateWith(j store.JobRow, snapshotBytes int64, devices []api.Device, usage map[string]Usage, active map[string][]forecast.Active, history []store.Run) api.Estimate {
	learned := s.crowd(devices)
	in := forecast.Input{Spec: j.Spec, CPUs: wantedCPUs(j), History: learned.solo(history), SnapshotBytes: snapshotBytes}
	now := s.Store.Now()
	for _, d := range devices {
		st := forecast.DeviceState{Device: d, Active: active[d.Name], Bandwidth: s.bandwidth(d.Name), Slowdown: learned.slowdown[d.Name], Influences: learned.influences[d.Name]}
		r := ineligible(j, d, usage[d.Name])
		if wake, ok := wakeIn(d, j.Spec, now); r != nil && r.Code == api.ReasonCodeOffline && ok {
			// Judge a sleeping device by what it can do once up; its last load and block are stale.
			up := d
			up.Online, up.Blocked, up.BlockedReason, up.Load.CPUPercent = true, "", nil, 0
			if ineligible(j, up, Usage{}) == nil {
				st.Device, st.Wake, r = up, wake, nil
			}
		}
		switch {
		case r == nil:
		case r.Code == api.ReasonCodeBusy || r.Code == api.ReasonCodeCPUBusy:
			// Busy with other programs is busy too: the device stays in the comparison, so a sleeping
			// one is only woken when that pays off.
			st.Busy = true
		default:
			st.Reason = r
		}
		if !slices.Contains(d.Roles, api.RoleAgent) {
			continue
		}
		in.Devices = append(in.Devices, st)
	}
	return forecast.Estimate(in)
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
	expect := s.expecter(devices)
	usage := map[string]Usage{}
	active := map[string][]forecast.Active{}
	for _, j := range jobs {
		if j.State == api.JobQueued {
			continue
		}
		expect(&j)
		addUsage(usage, deviceOf(devices, j.Device), j)
		active[j.Device] = append(active[j.Device], activeJob(j, now))
	}
	return s.estimate(store.JobRow{Job: api.Job{Spec: req.Spec.Within(mostMemory(devices))}}, int64(req.SnapshotBytes), devices, usage, active)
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

// Outlook reads the devices and the jobs they run once and returns a function that tells, for a
// job that has not finished, why it waits (for a queued job; "" when a device could take it at the
// next pass) and when it would be done on each device that runs jobs, best first, as if it started
// there now. A running job is not counted against its own device.
func (s *Scheduler) Outlook() func(store.JobRow) (waiting *api.Reason, estimates []api.DeviceEstimate) {
	devices, err := s.Store.Devices()
	if err != nil {
		return func(store.JobRow) (*api.Reason, []api.DeviceEstimate) { return nil, nil }
	}
	jobs, _ := s.Store.ActiveJobs()
	now := s.Store.Now()
	expect := s.expecter(devices)
	return func(j store.JobRow) (*api.Reason, []api.DeviceEstimate) {
		j.Spec = j.Spec.Within(mostMemory(devices))
		usage := map[string]Usage{}
		active := map[string][]forecast.Active{}
		for _, o := range jobs {
			if o.State == api.JobQueued || o.ID == j.ID {
				continue
			}
			expect(&o)
			addUsage(usage, deviceOf(devices, o.Device), o)
			active[o.Device] = append(active[o.Device], activeJob(o, now))
		}
		var waiting *api.Reason
		if j.State == api.JobQueued {
			expect(&j)
			j.Waited = now.Sub(j.Created)
			_, waiting, _ = Pick(j, devices, usage)
		}
		var size int64
		if s.BlobSize != nil && j.SnapshotBlob != "" {
			size = s.BlobSize(j.SnapshotBlob)
		}
		est, err := s.estimate(j, size, devices, usage, active)
		if err != nil {
			return waiting, nil
		}
		return waiting, est.Devices
	}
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
