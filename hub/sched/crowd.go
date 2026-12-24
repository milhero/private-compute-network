package sched

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/forecast"
	"github.com/milhero/private-compute-network/hub/store"
)

const (
	// crowdRuns is how many finished runs the scheduler learns from, crowdFor how long it keeps what
	// it learned before it looks again.
	crowdRuns = 400
	crowdFor  = time.Minute
)

// crowd is what past runs say about a device: what jobs really use, how much they slow each other
// down, and which of its other values matter.
type crowd struct {
	at time.Time
	// used maps each kind of job to the cores it keeps busy, once enough runs were measured.
	used map[string]float64
	// stretched maps each finished run to how much longer it took than it would have alone and under
	// usual conditions.
	stretched map[string]float64
	// slowdown is each device's factor k, see forecast.LearnSlowdown.
	slowdown   map[string]float64
	influences map[string][]api.Influence
	// runs counts the measured runs per device.
	runs map[string]int
}

// kindOf names a kind of job. With other cores allowed it uses others and takes another time, so it
// counts as another kind.
func kindOf(project, name string, shards int, cpus float64) string {
	if shards <= 1 {
		shards = 0
	}
	return fmt.Sprintf("%s\x00%s\x00%d\x00%g", project, name, shards, cpus)
}

// cpus is the cores a job will likely keep busy, never more than it asks for; 0 when nobody knows.
func (c crowd) cpus(spec api.JobSpec) float64 {
	u := c.used[kindOf(spec.Project, spec.Name, spec.Shards, spec.Resources.CPUs)]
	if u > 0 && spec.Resources.CPUs > 0 && len(spec.Services) == 0 {
		u = min(u, spec.Resources.CPUs)
	}
	return u
}

// learnCrowd works out who ran beside whom, what that cost, and what else mattered on each device.
func learnCrowd(runs []store.DeviceRun, failed map[string]bool, devices []api.Device) crowd {
	c := crowd{used: map[string]float64{}, stretched: map[string]float64{}, slowdown: map[string]float64{},
		influences: map[string][]api.Influence{}, runs: map[string]int{}}
	limits := map[string]float64{}
	for _, d := range devices {
		limits[d.Name], c.slowdown[d.Name] = d.Limits.CPUs, forecast.PriorSlowdown
	}
	succeeded, tried := usedCores(runs, failed, true), usedCores(runs, failed, false)
	for kind, u := range tried {
		if u.n >= peakRuns {
			c.used[kind] = u.most * margin(u.n, cpuMargin)
		}
	}
	for kind, u := range succeeded {
		c.used[kind] = u.most * margin(u.n, cpuMargin)
	}
	byDevice := map[string][]store.DeviceRun{}
	for _, r := range runs {
		r.CPUs = given(r.CPUs, limits[r.Device])
		// Older runs of the same kind count with what later ones were seen using.
		if u := c.used[kindOf(r.Project, r.Name, r.Shards, r.Allowed)]; u > 0 {
			r.CPUs = u
		}
		byDevice[r.Device] = append(byDevice[r.Device], r)
	}
	for name, rs := range byDevice {
		if limits[name] <= 0 {
			continue
		}
		c.learnDevice(name, limits[name], rs, failed)
	}
	return c
}

type coresUsed struct {
	n    int
	most float64
}

// usedCores is how many cores the busiest run of each kind of job kept busy on average, going by the runs
// that succeeded or by the others.
func usedCores(runs []store.DeviceRun, failed map[string]bool, succeeded bool) map[string]coresUsed {
	out := map[string]coresUsed{}
	for _, r := range runs {
		if r.Measured == nil || r.Measured.Job[api.JobCPUs].N == 0 || r.Run < forecast.MinRun || failed[r.ID] == succeeded {
			continue
		}
		// Where it had to wait for the processor it would have used more.
		wait := min(r.Measured.Device[api.SensorCPUWait].Mean/100, 0.75)
		kind := kindOf(r.Project, r.Name, r.Shards, r.Allowed)
		u := out[kind]
		out[kind] = coresUsed{u.n + 1, max(u.most, r.Measured.Job[api.JobCPUs].Mean/(1-wait))}
	}
	return out
}

func given(asks, limit float64) float64 {
	if limit > 0 {
		return min(asks, limit)
	}
	return asks
}

func (c crowd) learnDevice(name string, cores float64, rs []store.DeviceRun, failed map[string]bool) {
	load := make([]float64, len(rs))    // share of the device's cores others kept busy beside each run
	foreign := make([]float64, len(rs)) // effect of programs that are not pcn's
	groups := map[string][]int{}
	for i, r := range rs {
		load[i], foreign[i] = besideLoad(rs, i)/cores, 1
		if r.Measured != nil {
			// What other programs used while it ran, not only when it began: a peak is soon over.
			during := r.Measured.Start[api.SensorForeignCPU]
			if m := r.Measured.Device[api.SensorForeignCPU]; m.N > 0 {
				during = m.Mean
			}
			foreign[i] = forecast.ForeignFactor(during)
		}
		if !failed[r.ID] && r.Run >= forecast.MinRun {
			kind := kindOf(r.Project, r.Name, r.Shards, r.Allowed)
			groups[kind] = append(groups[kind], i)
		}
	}
	var samples [][]forecast.Sample
	for _, g := range groups {
		var list []forecast.Sample
		for _, i := range g {
			list = append(list, forecast.Sample{Run: time.Duration(float64(rs[i].Run) / foreign[i]), Load: load[i]})
		}
		samples = append(samples, list)
	}
	k := forecast.LearnSlowdown(samples, forecast.PriorSlowdown)
	c.slowdown[name] = k

	var obs []forecast.Observation
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		logs := make([]float64, len(g))
		for n, i := range g {
			logs[n] = math.Log(float64(rs[i].Run) / foreign[i] / forecast.Factor(k, load[i]))
		}
		sorted := slices.Sorted(slices.Values(logs))
		usual := (sorted[(len(sorted)-1)/2] + sorted[len(sorted)/2]) / 2
		for n, i := range g {
			if m := rs[i].Measured; m != nil && len(m.Start) > 0 {
				obs = append(obs, forecast.Observation{Start: m.Start, Log: logs[n] - usual})
			}
		}
	}
	c.runs[name] = len(obs)
	c.influences[name] = forecast.LearnInfluences(obs)
	for i, r := range rs {
		f := forecast.Factor(k, load[i]) * foreign[i]
		if r.Measured != nil && len(r.Measured.Start) > 0 {
			f *= forecast.Condition(c.influences[name], r.Measured.Start)
		}
		c.stretched[r.ID] = f
	}
}

// besideLoad is the cores other runs kept busy beside run i, averaged over it.
func besideLoad(rs []store.DeviceRun, i int) float64 {
	r := rs[i]
	length := r.End.Sub(r.Start)
	if length <= 0 {
		return 0
	}
	var cores float64
	for k, o := range rs {
		if i == k {
			continue
		}
		from, to := r.Start, r.End
		if o.Start.After(from) {
			from = o.Start
		}
		if o.End.Before(to) {
			to = o.End
		}
		if to.After(from) {
			cores += o.CPUs * float64(to.Sub(from)) / float64(length)
		}
	}
	return cores
}

// crowd returns what was learned, at most crowdFor old.
func (s *Scheduler) crowd(devices []api.Device) crowd {
	s.crowdMu.Lock()
	defer s.crowdMu.Unlock()
	if !s.crowdKept.at.IsZero() && time.Since(s.crowdKept.at) < crowdFor {
		return s.crowdKept
	}
	runs, failed, err := s.Store.RecentRuns(crowdRuns)
	if err != nil {
		s.Log.Warn("cannot read past runs", "err", err)
	}
	s.crowdKept = learnCrowd(runs, failed, devices)
	s.crowdKept.at = time.Now()
	return s.crowdKept
}

// solo fills in how long each run would have taken alone and under usual conditions, and with how many cores
// it ran.
func (c crowd) solo(history []store.Run, devices []api.Device) []store.Run {
	out := make([]store.Run, len(history))
	for i, r := range history {
		r.CPUs = given(r.CPUs, deviceOf(devices, r.Device).Limits.CPUs)
		if f := c.stretched[r.ID]; f > 0 {
			r.Solo = time.Duration(float64(r.Timings.Run) / f)
		}
		out[i] = r
	}
	return out
}

func (s *Scheduler) activeJob(j store.JobRow, devices []api.Device, now time.Time) forecast.Active {
	left, _ := s.left(j, devices, now)
	return forecast.Active{Forecast: j.Forecast.D(), Elapsed: now.Sub(j.Assigned), Left: left, CPUs: wantedCPUs(j)}
}

// left is how much longer a job that has a device likely needs there, and how long in nine of ten cases.
func (s *Scheduler) left(j store.JobRow, devices []api.Device, now time.Time) (likely, late time.Duration) {
	history, err := s.Store.History(j.Spec.Project, j.Spec.Name, j.Spec.Shards, forecast.HistoryRuns)
	if err != nil {
		return 0, 0
	}
	since := j.Assigned
	if j.State == api.JobRunning && !j.Started.IsZero() {
		since = j.Started
	}
	scores := map[string]float64{}
	for _, d := range devices {
		scores[d.Name] = d.Score
	}
	d := forecast.DeviceState{Device: deviceOf(devices, j.Device), Uses: j.ExpectedCPUs}
	return forecast.Left(j.Spec, d, s.crowd(devices).solo(history, devices), scores, j.Forecast.D(), now.Sub(since))
}

// foreignSpan is how far back the hub looks for what programs that are not pcn's usually use on a device.
const foreignSpan = time.Hour

// usualForeign is the processor load of programs that are not pcn's over the last hour in percent, or nil
// when the device measured nothing; it is at most a minute old.
func (s *Scheduler) usualForeign(device string) *float64 {
	s.foreignMu.Lock()
	defer s.foreignMu.Unlock()
	if k, ok := s.foreignKept[device]; ok && time.Since(k.at) < time.Minute {
		return k.load
	}
	var sum api.Measure
	points, err := s.Store.Measurements(device, time.Minute, s.Store.Now().Add(-foreignSpan))
	if err != nil {
		s.Log.Warn("cannot read measurements", "device", device, "err", err)
	}
	for _, p := range points {
		if m := p.Values[api.SensorForeignCPU]; m.N > 0 {
			sum = sum.Add(m.Mean)
		}
	}
	k := foreignEntry{at: time.Now()}
	if sum.N > 0 {
		k.load = &sum.Mean
	}
	if s.foreignKept == nil {
		s.foreignKept = map[string]foreignEntry{}
	}
	s.foreignKept[device] = k
	return k.load
}

type foreignEntry struct {
	load *float64
	at   time.Time
}

// Learned is what the scheduler found out about one device.
func (s *Scheduler) Learned(device string) (slowdown float64, influences []api.Influence, runs int, err error) {
	devices, err := s.Store.Devices()
	if err != nil {
		return 0, nil, 0, err
	}
	c := s.crowd(devices)
	return c.slowdown[device], c.influences[device], c.runs[device], nil
}
