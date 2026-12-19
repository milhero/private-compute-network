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
	measured := map[string]int{}
	for _, r := range runs {
		if r.Measured == nil || r.Measured.Job[api.JobCPUs].N == 0 || failed[r.ID] {
			continue
		}
		kind := kindOf(r.Project, r.Name, r.Shards, r.Allowed)
		measured[kind]++
		c.used[kind] = max(c.used[kind], r.Measured.Job[api.JobCPUs].Mean*cpuMargin)
	}
	for kind, n := range measured {
		if n < peakRuns {
			delete(c.used, kind)
		}
	}
	byDevice := map[string][]store.DeviceRun{}
	for _, r := range runs {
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

func (c crowd) learnDevice(name string, cores float64, rs []store.DeviceRun, failed map[string]bool) {
	load := make([]float64, len(rs))    // share of the device's cores others kept busy beside each run
	foreign := make([]float64, len(rs)) // effect of programs that are not pcn's
	groups := map[string][]int{}
	for i, r := range rs {
		load[i], foreign[i] = besideLoad(rs, i)/cores, 1
		if r.Measured != nil && len(r.Measured.Start) > 0 {
			foreign[i] = forecast.ForeignFactor(r.Measured.Start[api.SensorForeignCPU])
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

// solo fills in how long each run would have taken alone and under usual conditions.
func (c crowd) solo(history []store.Run) []store.Run {
	out := make([]store.Run, len(history))
	for i, r := range history {
		if f := c.stretched[r.ID]; f > 0 {
			r.Solo = time.Duration(float64(r.Timings.Run) / f)
		}
		out[i] = r
	}
	return out
}

func activeJob(j store.JobRow, now time.Time) forecast.Active {
	return forecast.Active{Forecast: j.Forecast.D(), Elapsed: now.Sub(j.Assigned), CPUs: wantedCPUs(j)}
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
