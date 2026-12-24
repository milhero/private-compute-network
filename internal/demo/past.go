package demo

import (
	"math/rand/v2"
	"slices"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// days is how far back the made-up history goes.
const days = 30

// remember fills in what the network did before now. The hub's clock is set back for it.
func (n *Network) remember(now time.Time) error {
	clock := now
	n.store.Now = func() time.Time { return clock }
	defer func() { n.store.Now = time.Now }()

	p := &past{n: n, set: func(t time.Time) { clock = t }, now: now, r: rand.New(rand.NewPCG(7, 11)), free: map[string][]time.Time{}}
	for _, m := range awake() {
		p.free[m.name] = make([]time.Time, m.slots)
	}
	for _, m := range machines {
		clock = now.Add(-m.off)
		if err := n.store.ApplyHeartbeat(m.name, m.heartbeat(m.load(nil, 0.5))); err != nil {
			return err
		}
	}
	for day := days; day >= 0; day-- {
		if err := p.day(now.AddDate(0, 0, -day)); err != nil {
			return err
		}
	}
	if err := p.begin(); err != nil {
		return err
	}
	return p.measure()
}

// measured is how far back the devices were measured.
const measured = 7 * 24 * time.Hour

// measure fills in what the devices reported, the closer to now the more often.
func (p *past) measure() error {
	step := 20 * time.Minute
	for ago := measured; ago > 0; ago -= step {
		switch ago {
		case 24 * time.Hour:
			step = 5 * time.Minute
		case time.Hour:
			step = time.Minute
		}
		at := p.now.Add(-ago)
		p.set(at)
		for _, m := range machines {
			if ago < m.off {
				continue
			}
			busy := map[string]work{}
			for _, d := range p.done {
				if d.device == m.name && d.from.Before(at) && d.to.After(at) {
					busy[d.id] = d.work
				}
			}
			load := m.load(busy, p.r.Float64())
			if err := p.n.store.Measure(m.name, load); err != nil {
				return err
			}
			if ago < time.Hour {
				p.n.server.Load.Add(m.name, at, load.CPUPercent, load.Busiest())
			}
		}
	}
	return nil
}

// begin leaves some jobs under way, for the devices to go on with.
func (p *past) begin() error {
	for _, u := range underway {
		w, _ := find(u.project, u.name)
		m := machines[slices.IndexFunc(machines, func(m machine) bool { return m.name == u.device })]
		start := p.now.Add(-u.since)
		p.set(start.Add(-2 * time.Second))
		id, err := p.create(w)
		if err != nil {
			return err
		}
		if err := p.assign(id, m.name, start, time.Duration(float64(w.takes)*m.slow), nil); err != nil {
			return err
		}
		p.n.begun = append(p.n.begun, begun{id, m.name, w, start})
		p.done = append(p.done, did{id, m.name, w, start, p.now})
	}
	return nil
}

var underway = []struct {
	project, name, device string
	since                 time.Duration
}{
	{"trailer", "render", "desktop", 6 * time.Minute},
	{"shop", "browser", "laptop", 4 * time.Minute},
	{"api", "test", "mini", 3 * time.Minute},
}

func (p *past) create(w work) (id string, err error) {
	j, err := p.n.store.CreateJob(api.SubmitRequest{Spec: w.spec(), SnapshotBlob: p.n.snapshot}, p.n.Device)
	return j.ID, err
}

func (p *past) assign(id, device string, start time.Time, forecast time.Duration, compared []api.DeviceEstimate) error {
	p.set(start)
	if _, err := p.n.store.Assign(id, device, forecast, 0, compared); err != nil {
		return err
	}
	_, err := p.n.store.Start(id, device, 1)
	return err
}

type past struct {
	n    *Network
	set  func(time.Time)
	now  time.Time
	r    *rand.Rand
	free map[string][]time.Time // when each slot of a device is free again
	done []did
}

type did struct {
	id, device string
	work       work
	from, to   time.Time
}

// day has somebody work from morning to evening, less on weekends.
func (p *past) day(at time.Time) error {
	hour, changes := 8, 7+p.r.IntN(5)
	if at.Weekday() == time.Saturday || at.Weekday() == time.Sunday {
		hour, changes = 11, 1+p.r.IntN(3)
	}
	if p.now.Hour() < 11 && at.Equal(p.now) {
		hour, changes = 0, 5 // so that today shows something in the morning, too
	}
	t := time.Date(at.Year(), at.Month(), at.Day(), hour, p.r.IntN(40), 0, 0, time.Local)
	for range changes {
		project, all := works[p.r.IntN(len(works))].project, p.r.IntN(4) == 0
		for _, w := range works {
			if all || w.project == project && p.r.IntN(10) < 8 {
				if err := p.job(w, t.Add(time.Duration(p.r.IntN(4000))*time.Millisecond)); err != nil {
					return err
				}
			}
		}
		t = t.Add(time.Duration(20+p.r.IntN(95)) * time.Minute)
	}
	return nil
}

func (p *past) job(w work, created time.Time) error {
	// The device that is done first gets the job, as the real hub decides.
	var best machine
	var slot int
	var start, end time.Time
	var compared []api.DeviceEstimate
	for _, m := range awake() {
		i := 0
		for j, free := range p.free[m.name] {
			if free.Before(p.free[m.name][i]) {
				i = j
			}
		}
		from := created.Add(time.Second)
		busy := p.free[m.name][i].After(from)
		if busy {
			from = p.free[m.name][i]
		}
		run := time.Duration(float64(w.takes) * m.slow)
		compared = append(compared, api.DeviceEstimate{Device: m.name, Eligible: true, Busy: busy, Run: api.Duration(run)})
		if to := from.Add(run); end.IsZero() || to.Before(end) {
			best, slot, start, end = m, i, from, to
		}
	}
	forecast := end.Sub(start)
	end = start.Add(time.Duration(float64(forecast) * (0.85 + 0.3*p.r.Float64())))
	state, exit, output := api.JobSucceeded, 0, w.output(1)
	switch n := p.r.IntN(100); {
	case n < 6:
		state, exit, output = api.JobFailed, 1, w.output(0.7)+w.fails
		end = start.Add(end.Sub(start) * 7 / 10)
	case n < 8:
		state, exit, output = api.JobCancelled, 0, w.output(0.4)
		end = start.Add(end.Sub(start) * 4 / 10)
	}
	if !end.Before(p.now.Add(-5 * time.Second)) {
		return nil
	}
	p.free[best.name][slot] = end

	p.set(created)
	id, err := p.create(w)
	if err != nil {
		return err
	}
	if err := p.assign(id, best.name, start, forecast, compared); err != nil {
		return err
	}
	if err := p.n.store.AppendLog(id, best.name, 1, 1, []byte(output)); err != nil {
		return err
	}
	p.set(end)
	_, err = p.n.store.Finish(id, best.name, api.FinishReport{LeaseGen: 1, State: state, ExitCode: &exit, Timings: api.Timings{Run: api.Duration(end.Sub(start))}})
	if p.now.Sub(end) < measured {
		p.done = append(p.done, did{id, best.name, w, start, end})
	}
	return err
}

// open counts the jobs that run or wait.
func open(jobs []api.Job) int {
	return len(slices.DeleteFunc(slices.Clone(jobs), func(j api.Job) bool { return j.State.Terminal() }))
}
