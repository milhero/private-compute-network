package sched

import (
	"cmp"
	"slices"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/forecast"
	"github.com/milhero/private-compute-network/hub/store"
)

// board is what the devices work on, and who waits for them in the order the queue is served. Without the
// jobs that wait every one of them would seem to be the next.
type board struct {
	devices []api.Device
	usage   map[string]Usage
	active  map[string][]forecast.Active
	lines   map[string]line
}

// line is who uses a device before the next job gets its turn there: the jobs that run, then those that wait
// for it.
type line struct {
	jobs []turn
	// from is when the last of those that wait gets its turn. The ones behind it count from there.
	from   time.Duration
	claims []claim
}

type turn struct {
	job  store.JobRow
	ends time.Duration
}

// claim keeps a device for a job that waits for it, against the jobs behind it: they would take what becomes
// free there again and again, and a large one would never fit.
type claim struct {
	turn
	at time.Duration
	// before is the line as that job found it.
	before line
	// alone is set for a job a person put first: its device takes nothing else at all.
	alone bool
}

// working is a job that has a device.
type working struct {
	job    store.JobRow
	active forecast.Active
}

// split tells the jobs that have a device from those that wait for one.
func (s *Scheduler) split(jobs []store.JobRow, devices []api.Device) (busy []working, queued []store.JobRow) {
	expect, now := s.expecter(devices), s.Store.Now()
	for _, j := range jobs {
		if j.State == api.JobQueued {
			queued = append(queued, j)
			continue
		}
		expect(&j)
		busy = append(busy, working{j, s.activeJob(j, devices, now)})
	}
	return busy, queued
}

func newBoard(devices []api.Device, busy []working) *board {
	b := &board{devices: devices, usage: map[string]Usage{}, active: map[string][]forecast.Active{}, lines: map[string]line{}}
	for _, w := range busy {
		b.start(w.job.Device, w.job, w.active)
	}
	return b
}

// start adds a job that runs on a device or is on its way there.
func (b *board) start(device string, j store.JobRow, a forecast.Active) {
	addUsage(b.usage, deviceOf(b.devices, device), j)
	b.active[device] = append(b.active[device], a)
	l, t := b.lines[device], turn{j, a.Remaining()}
	l.jobs = append(l.jobs, t)
	for i := range l.claims {
		l.claims[i].before.jobs = append(l.claims[i].before.jobs, t)
	}
	b.lines[device] = l
}

// wait adds a job that stays queued to the line of the device it waits for.
func (b *board) wait(p plan) {
	name := cmp.Or(p.wake, p.held)
	for _, e := range p.est.Devices { // best first
		if !e.Eligible || name != "" && e.Device != name {
			continue
		}
		l := b.lines[e.Device]
		t := turn{onDevice(p.job, deviceOf(b.devices, e.Device)), e.Finish.D() - e.Wake.D()}
		first := p.job.Placement != nil && p.job.Placement.First
		if e.Wake == 0 && (first || p.job.Waited >= BusyHold) {
			before := line{jobs: slices.Clone(l.jobs), from: l.from}
			l.claims = append(l.claims, claim{turn: t, at: e.Wait.D(), before: before, alone: first})
		}
		l.jobs, l.from = append(l.jobs, t), e.Wait.D()
		b.lines[e.Device] = l
		return
	}
}

// follow adds what became of a job in the queue, for those behind it.
func (b *board) follow(p plan) {
	if p.device == "" {
		b.wait(p)
		return
	}
	j := onDevice(p.job, deviceOf(b.devices, p.device))
	b.start(p.device, j, forecast.Active{Forecast: p.run, CPUs: wantedCPUs(j)})
}

// next is when a device has room for a job behind those that wait already, and what else it does then. A
// job that does not start now gets its turn when one of the others ends; soon is set for a device that is
// off, where all of them start once it is up.
func (l line) next(j store.JobRow, d api.Device, soon bool) *forecast.Turn {
	times := []time.Duration{l.from}
	for _, t := range l.jobs {
		if t.ends > l.from {
			times = append(times, t.ends)
		}
	}
	slices.Sort(times)
	var at forecast.Turn
	for _, x := range times {
		if x == 0 && !soon {
			continue
		}
		at = forecast.Turn{Wait: x}
		var u Usage
		then := reachable(d)
		for _, t := range l.jobs {
			if t.ends <= x {
				then = without(then, t.job)
				continue
			}
			u = u.with(d, t.job)
			at.Beside = append(at.Beside, forecast.Active{Left: t.ends - x, CPUs: wantedCPUs(t.job)})
		}
		if ineligible(j, then, u) == nil {
			break
		}
	}
	return &at
}

// putsOff reports whether a job that starts on a device now takes the place of one that has waited for it
// for long. One that is done by then, or that still leaves room, does not.
func (l line) putsOff(j store.JobRow, d api.Device, ends time.Duration) bool {
	return slices.ContainsFunc(l.claims, func(c claim) bool {
		if c.alone {
			return true
		}
		with := line{jobs: append(slices.Clone(c.before.jobs), turn{onDevice(j, d), ends}), from: c.before.from}
		return with.next(c.job, d, false).Wait > c.at
	})
}

// claimed marks the devices busy that have room for a job but are kept for another one, and reports whether
// there are any.
func (b *board) claimed(j store.JobRow, in *forecast.Input, est api.Estimate) (any bool) {
	for i := range in.Devices {
		d := &in.Devices[i]
		for _, e := range est.Devices {
			if e.Device == d.Name && e.Eligible && !e.Busy && !d.Now && b.lines[d.Name].putsOff(j, d.Device, e.Finish.D()) {
				d.Busy, any = true, true
			}
		}
	}
	return any
}

// without is a device once a job on it has ended: what that used is free again.
func without(d api.Device, j store.JobRow) api.Device {
	u, ok := d.Load.Jobs[j.ID]
	if !ok {
		u.CPUs = wantedCPUs(j)
	}
	cores := d.Limits.CPUs
	if d.Load.Cores > 0 {
		cores = float64(d.Load.Cores)
	}
	if cores > 0 {
		d.Load.CPUPercent = max(0, d.Load.CPUPercent-100*u.CPUs/cores)
	}
	d.Load.MemFree += u.Memory
	d.Load.HostMemFree += u.Memory
	return d
}

// plan is what becomes of a queued job.
type plan struct {
	decision
	job     store.JobRow
	history []store.Run
	est     api.Estimate
}

// plan decides about the next job in the queue.
func (s *Scheduler) plan(j store.JobRow, snapshotBytes int64, b *board) (plan, error) {
	j.Spec = j.Spec.Within(mostMemory(b.devices))
	history, err := s.Store.History(j.Spec.Project, j.Spec.Name, j.Spec.Shards, forecast.HistoryRuns)
	if err != nil {
		return plan{}, err
	}
	s.learnedOf(&j, b.devices, history)
	j.Waited = s.Store.Now().Sub(j.Created)
	est := s.estimate(j, snapshotBytes, b, history)
	return plan{decide(est, j.Waited), j, history, est}, nil
}

// serve goes through the queue as a pass would.
func (s *Scheduler) serve(queued []store.JobRow, b *board) {
	for _, j := range queued {
		if p, err := s.plan(j, s.snapshotSize(j), b); err == nil {
			b.follow(p)
		}
	}
}

func (s *Scheduler) snapshotSize(j store.JobRow) int64 {
	if s.BlobSize == nil || j.SnapshotBlob == "" {
		return 0
	}
	return s.BlobSize(j.SnapshotBlob)
}
