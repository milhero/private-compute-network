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
	Jobs int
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
	spec, limit := job.Spec, d.Limits.Memory
	because := api.NewReason
	switch {
	case job.Pinned() != "" && job.Pinned() != d.Name:
		return because(api.ReasonCodePinnedElsewhere)
	case len(d.Projects) > 0 && !slices.Contains(d.Projects, spec.Project):
		return because(api.ReasonCodeWrongProject)
	case job.ForcedOn(d.Name):
		return impossible(job, d, u)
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
	}
	if r := unfit(spec, d); r != nil {
		return r
	}
	switch {
	case d.Limits.MaxJobs <= 0 || u.Jobs >= d.Limits.MaxJobs:
		return because(api.ReasonCodeBusy)
	case limit > 0 && declaredMemory(spec) > limit && !doesWith(job, limit):
		// Fewer cores only make a job slower, which the forecast weighs. Too little memory ends it.
		return because(api.ReasonCodeTooLittleMemory)
	case noRoom(job, d, u):
		return because(api.ReasonCodeBusy)
	}
	return nil
}

// unfit is why a device cannot run a job at all, whatever else it does, or nil.
func unfit(spec api.JobSpec, d api.Device) *api.Reason {
	because := api.NewReason
	switch {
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
	case spec.Image == "" && slices.Contains(d.LacksToolboxes, spec.Toolbox):
		return because(api.ReasonCodeNoToolbox, "toolbox", spec.Toolbox)
	}
	return nil
}

// impossible is why a device cannot start a job even though a person said it should, or nil. A pause, the
// person at the device, a low battery and a full device give way. What would only make the job fail does
// not: a device that is off, unfit, without its engine or disk space, or with less memory than the job
// needed before.
func impossible(job store.JobRow, d api.Device, u Usage) *api.Reason {
	because := api.NewReason
	refuses := d.Paused != api.PauseOff || u.Jobs >= d.Limits.MaxJobs // the agent then asks for no work by itself
	switch {
	case !d.Online:
		return because(api.ReasonCodeOffline)
	case d.BlockedReason == nil && d.Blocked != "":
		return api.ReasonOther(d.Blocked)
	case d.Wake != nil && !d.Wake.ShutdownAt.IsZero():
		return because(api.ReasonCodeShuttingDown)
	}
	if r := d.BlockedReason; r != nil {
		switch r.Code {
		case api.ReasonCodeGaming, api.ReasonCodeProcess, api.ReasonCodeGPUBusy, api.ReasonCodeInUse:
			refuses = true
		case api.ReasonCodeCPUBusy, api.ReasonCodeOnBattery:
		default:
			return r
		}
	}
	if r := unfit(job.Spec, d); r != nil {
		return r
	}
	switch {
	case d.Limits.MaxJobs <= 0:
		return because(api.ReasonCodeBusy)
	case refuses && !slices.Contains(d.Features, api.FeatureForced):
		return because(api.ReasonCodeAgentOutdated)
	case d.Limits.Memory > 0 && declaredMemory(job.Spec.Within(d.Limits.Memory)) > d.Limits.Memory &&
		(job.Peak <= 0 || float64(job.Peak)*forcedMargin > float64(d.Limits.Memory)):
		return because(api.ReasonCodeTooLittleMemory)
	}
	return nil
}

// forcedMargin is added to the most memory a job was seen using, when a person puts it on a device that
// gives less than the job asks for.
const forcedMargin = 1.1

// BusyHold is the longest a job waits for a device that other programs keep busy.
const BusyHold = 10 * time.Minute

// runsAnyway reports whether a job goes to a device although it takes no others: on battery when the job
// names it, and while other programs keep it busy also when the job can run nowhere else or has waited
// long enough. Every other block holds for all jobs.
func runsAnyway(job store.JobRow, d api.Device) bool {
	named := job.Pinned() == d.Name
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

	foreignMu   sync.Mutex
	foreignKept map[string]foreignEntry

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
	kept := jobs[:0]
	for _, j := range jobs {
		if j.State == api.JobAssigned && s.since(now, j.Assigned) > PickupTimeout {
			s.apply(s.Store.Unassign(j.ID))
			continue
		}
		if d, ok := byName[j.Device]; j.State != api.JobQueued && (!ok || s.since(now, d.LastSeen) > LeaseTimeout) {
			s.apply(s.Store.Requeue(j.ID, "device "+j.Device+" stopped responding"))
			continue
		}
		kept = append(kept, j)
	}
	busy, queued := s.split(kept, devices)
	b := newBoard(devices, busy)
	wanted := map[string]bool{}
	toWake := map[string]string{}
	for _, j := range queued {
		p, err := s.plan(j, s.snapshotSize(j), b)
		if err != nil {
			return err
		}
		for _, d := range p.est.Devices {
			if d.Eligible {
				wanted[d.Device] = true
			}
		}
		if p.wake != "" {
			if _, ok := toWake[p.wake]; !ok {
				toWake[p.wake] = j.Spec.Label() + " finishes sooner there"
			}
		}
		if p.device != "" {
			var baseline time.Duration
			if d, ok := byName[p.device]; ok && !slices.Contains(d.Tags, s.BaselineTag) {
				baseline, _ = baselineRun(p.job, devices, s.crowd(devices).solo(p.history, devices), s.BaselineTag)
			}
			job, err := s.Store.Assign(j.ID, p.device, p.run, baseline, p.est.Devices)
			s.apply(job, err)
			if err != nil {
				continue
			}
		}
		b.follow(p)
	}
	for name, reason := range toWake {
		if d, ok := byName[name]; ok && s.WakeDevice != nil && wakeNeedsSignal(d, now) {
			s.WakeDevice(name, reason)
		}
	}
	s.power(devices, b.usage, wanted, now)
	return nil
}

func addUsage(usage map[string]Usage, d api.Device, j store.JobRow) {
	usage[d.Name] = usage[d.Name].with(d, j)
}

// with is what a device runs once a job is added to it.
func (u Usage) with(d api.Device, j store.JobRow) Usage {
	expected := wantedMemory(j)
	u.Jobs++
	u.Expected += expected
	u.ExpectedCPUs += wantedCPUs(j)
	u.Growth += max(0, expected-d.Load.Jobs[j.ID].Memory)
	return u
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
	// held is the busy device a job is kept for although free could take it at once.
	held, free string
}

// why is what the decision to wait tells the people who wait for the job; nil when it starts.
func (d decision) why() *api.Reason {
	switch {
	case d.wake != "":
		return api.NewReason(api.ReasonCodeWaking, "device", d.wake)
	case d.held != "":
		return api.NewReason(api.ReasonCodeHeld, "device", d.held, "instead", d.free)
	}
	return nil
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
		return decision{held: best.Device, free: free.Device}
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
// that is paused or the job asks not to. Where a person started the job, or allowed the device to compute
// for longer, neither keeps it asleep.
func wakeIn(d api.Device, job store.JobRow, now time.Time) (time.Duration, bool) {
	w := d.Wake
	if w == nil || d.Online {
		return 0, false
	}
	boot := w.BootTime.D()
	if since := now.Sub(w.LastWake); !w.LastWake.IsZero() && since < wakeWindow(w) {
		return max(boot-since, 15*time.Second), true
	}
	return boot, d.MayWake(job.Spec, now) || job.ForcedOn(d.Name)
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

// estimate builds the forecast for one job from the current state, the jobs before it and its run history.
func (s *Scheduler) estimate(j store.JobRow, snapshotBytes int64, b *board, history []store.Run) api.Estimate {
	devices := b.devices
	learned := s.crowd(devices)
	in := forecast.Input{Spec: j.Spec, CPUs: wantedCPUs(j), History: learned.solo(history, devices), SnapshotBytes: snapshotBytes}
	now := s.Store.Now()
	for _, d := range devices {
		st := forecast.DeviceState{Device: d, Active: b.active[d.Name], Turn: b.lines[d.Name].next(j, d, false), Bandwidth: s.bandwidth(d.Name), Slowdown: learned.slowdown[d.Name], Influences: learned.influences[d.Name], Now: j.ForcedOn(d.Name),
			ForeignUsual: s.usualForeign(d.Name), Uses: j.ExpectedCPUs}
		r := ineligible(j, d, b.usage[d.Name])
		if wake, ok := wakeIn(d, j, now); r != nil && r.Code == api.ReasonCodeOffline && ok {
			if up := awake(d); ineligible(j, up, Usage{}) == nil {
				st.Device, st.Wake, r = up, wake, nil
				// It will do the jobs it is woken for, in their order.
				st.Turn = b.lines[d.Name].next(j, up, true)
				st.Active, st.Busy = st.Turn.Beside, st.Turn.Wait > 0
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
		// That a device is off or paused explains nothing where the job could not run anyway.
		if never := lasting(j, d); never != nil {
			st.Never = true
			if st.Reason != nil || st.Busy {
				st.Reason, st.Busy = never, false
			}
		}
		in.Devices = append(in.Devices, st)
	}
	est := forecast.Estimate(in)
	if b.claimed(j, &in, est) {
		est = forecast.Estimate(in)
	}
	est.Uses = uses(j)
	for i := range est.Devices {
		if e := &est.Devices[i]; e.Eligible {
			gets := Leased(j, deviceOf(devices, e.Device)).Resources
			if gets.CPUs < j.Spec.Resources.CPUs {
				e.CPUs = gets.CPUs
			}
			if gets.Memory < j.Spec.Resources.Memory {
				e.Memory = gets.Memory
			}
		}
	}
	return est
}

// awake is a sleeping device as it will be once up; its last load and block are stale.
func awake(d api.Device) api.Device {
	d.Online, d.Blocked, d.BlockedReason, d.Load.CPUPercent = true, "", nil, 0
	return d
}

// CanPlace says why a queued job cannot be put on a device, or nil. With force it asks whether the device
// could start it now, or once woken; otherwise only whether the job could ever run there.
func (s *Scheduler) CanPlace(j store.JobRow, device string, force bool) (*api.Reason, error) {
	devices, err := s.Store.Devices()
	if err != nil {
		return nil, err
	}
	d := deviceOf(devices, device)
	if !slices.Contains(d.Roles, api.RoleAgent) {
		return api.NewReason(api.ReasonCodeNoDevice), nil
	}
	history, err := s.Store.History(j.Spec.Project, j.Spec.Name, j.Spec.Shards, forecast.HistoryRuns)
	if err != nil {
		return nil, err
	}
	s.learnedOf(&j, devices, history)
	return placeable(j, d, force), nil
}

func placeable(j store.JobRow, d api.Device, force bool) *api.Reason {
	j.Placement = &api.Placement{Device: d.Name, Force: force}
	if !force {
		d.Online, d.Paused, d.Blocked, d.BlockedReason, d.Wake = true, api.PauseOff, "", nil, nil
		d.Limits.MaxJobs = max(d.Limits.MaxJobs, 1)
		j.Spec = j.Spec.Within(d.Limits.Memory)
		return ineligible(j, d, Usage{})
	}
	if !d.Online && d.Wake != nil {
		d = awake(d)
	}
	return ineligible(j, d, Usage{})
}

// Estimate answers where a job that is not submitted yet would finish first.
func (s *Scheduler) Estimate(req api.EstimateRequest) (api.Estimate, error) {
	devices, err := s.Store.Devices()
	if err != nil {
		return api.Estimate{}, err
	}
	jobs, err := s.Store.ActiveJobs()
	if err != nil {
		return api.Estimate{}, err
	}
	busy, queued := s.split(jobs, devices)
	b := newBoard(devices, busy)
	s.serve(queued, b)
	p, err := s.plan(store.JobRow{Job: api.Job{Spec: req.Spec, Created: s.Store.Now()}}, int64(req.SnapshotBytes), b)
	return p.est, err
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

// Outlook is what the hub expects of a job that has not finished.
type Outlook struct {
	// Waiting is why a queued job waits; nil when a device could take it at the next pass. Device is the one
	// it is about, "" for all.
	Waiting *api.Reason
	Device  string
	// Estimates say when it would be done on each device that runs jobs, best first, with the jobs before it
	// in the queue. A running job is not counted against its own device.
	Estimates []api.DeviceEstimate
	Uses      *api.Uses
	// Ends and EndsLate are when a job that has a device will be done, see api.Job.
	Ends, EndsLate time.Time
}

// Outlook reads the devices and the jobs once and returns a function that tells what to expect of a job.
func (s *Scheduler) Outlook() func(store.JobRow) Outlook {
	devices, err := s.Store.Devices()
	if err != nil {
		return func(store.JobRow) Outlook { return Outlook{} }
	}
	jobs, _ := s.Store.ActiveJobs()
	now := s.Store.Now()
	busy, queued := s.split(jobs, devices)
	b := newBoard(devices, busy)
	known := map[string]Outlook{}
	return func(j store.JobRow) (out Outlook) {
		if i := slices.IndexFunc(busy, func(w working) bool { return w.job.ID == j.ID }); i >= 0 {
			likely, late := s.left(busy[i].job, devices, now)
			out.Ends, out.EndsLate = now.Add(likely), now.Add(late)
			// Where else it could run is asked with all it wants, not with what its device gives it.
			if p, err := s.plan(j, s.snapshotSize(j), newBoard(devices, slices.Delete(slices.Clone(busy), i, i+1))); err == nil {
				out.Estimates, out.Uses = p.est.Devices, p.est.Uses
			}
			return out
		}
		// What a queued job can expect depends on those before it: each is looked at once, as far as needed.
		for _, ok := known[j.ID]; !ok && len(queued) > 0; _, ok = known[j.ID] {
			if p, err := s.plan(queued[0], s.snapshotSize(queued[0]), b); err == nil {
				known[p.job.ID] = waiting(p, b)
				b.follow(p)
			}
			queued = queued[1:]
		}
		out, ok := known[j.ID]
		if !ok { // it came after the others were read
			if p, err := s.plan(j, s.snapshotSize(j), b); err == nil {
				out = waiting(p, b)
			}
		}
		if j.State != api.JobQueued {
			out.Waiting, out.Device = nil, ""
		}
		return out
	}
}

// waiting is what a queued job can expect.
func waiting(p plan, b *board) Outlook {
	out := Outlook{Estimates: p.est.Devices, Uses: p.est.Uses}
	out.Waiting, out.Device = whyWaits(p, b)
	for i := range p.est.Devices {
		if e := &p.est.Devices[i]; !e.Eligible || e.Busy {
			e.CanForce = placeable(p.job, deviceOf(b.devices, e.Device), true) == nil
		}
	}
	return out
}

// whyWaits is why a queued job has no device, nil when one takes it at the next pass, and the device that is
// about. Of several reasons the one counts that will pass and then lets the job finish soonest: that the
// server may not run a job explains nothing while it waits for a busy desktop.
func whyWaits(p plan, b *board) (*api.Reason, string) {
	j, est, devices := p.job, p.est, b.devices
	if p.device != "" {
		return nil, ""
	}
	if why := p.why(); why != nil {
		return why, why.Args["device"]
	}
	for _, e := range est.Devices { // best first
		if e.Eligible {
			if r := ineligible(j, deviceOf(devices, e.Device), b.usage[e.Device]); r != nil {
				return r, e.Device
			}
			return api.NewReason(api.ReasonCodeBusy), e.Device
		}
	}
	if p := j.Pinned(); p != "" {
		for _, e := range est.Devices {
			if e.Device == p {
				return e.ReasonCode, p
			}
		}
	}
	var passing *api.DeviceEstimate
	for i := range est.Devices {
		e := &est.Devices[i]
		if couldRun(j, deviceOf(devices, e.Device)) && e.ReasonCode.Code != api.ReasonCodeTooSlow && (passing == nil || e.Run < passing.Run) {
			passing = e
		}
	}
	if passing != nil {
		return passing.ReasonCode, passing.Device
	}
	reasons := map[string]int{}
	byText := map[string]*api.Reason{}
	for _, e := range est.Devices {
		reasons[e.Reason]++
		byText[e.Reason] = e.ReasonCode
	}
	if len(reasons) == 0 {
		return api.NewReason(api.ReasonCodeNoDevice), ""
	}
	return byText[summarize(reasons)], ""
}

// BusyUntil is for each device that has no room for another job right now when it will likely take one, after
// those that wait for it already.
func (s *Scheduler) BusyUntil(devices []api.Device) map[string]time.Time {
	out := map[string]time.Time{}
	jobs, err := s.Store.ActiveJobs()
	if err != nil {
		return out
	}
	busy, queued := s.split(jobs, devices)
	b := newBoard(devices, busy)
	small := func(d api.Device) store.JobRow {
		spec := api.JobSpec{Resources: api.Resources{CPUs: 1, Memory: minExpect}}
		if len(d.Projects) > 0 {
			spec.Project = d.Projects[0]
		}
		return store.JobRow{Job: api.Job{Spec: spec}}
	}
	var full []api.Device
	for _, d := range devices {
		if u := b.usage[d.Name]; u.Jobs > 0 && (u.Jobs >= d.Limits.MaxJobs || d.Limits.AutoJobs && noRoom(small(d), d, u)) {
			full = append(full, d)
		}
	}
	if len(full) > 0 {
		s.serve(queued, b)
	}
	for _, d := range full {
		out[d.Name] = s.Store.Now().Add(b.lines[d.Name].next(small(d), d, false).Wait)
	}
	return out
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
