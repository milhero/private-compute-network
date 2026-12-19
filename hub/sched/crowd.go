package sched

import (
	"fmt"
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

// crowd is what past runs say about jobs beside each other.
type crowd struct {
	at time.Time
	// cores maps each finished run to the cores others asked for beside it, on average.
	cores map[string]float64
	// slowdown is each device's factor k, see forecast.LearnSlowdown.
	slowdown map[string]float64
	limits   map[string]float64
}

// learnCrowd works out who ran beside whom and how much that cost on each device.
func learnCrowd(runs []store.DeviceRun, failed map[string]bool, devices []api.Device) crowd {
	c := crowd{cores: map[string]float64{}, slowdown: map[string]float64{}, limits: map[string]float64{}}
	for _, d := range devices {
		c.limits[d.Name], c.slowdown[d.Name] = d.Limits.CPUs, forecast.PriorSlowdown
	}
	byDevice := map[string][]store.DeviceRun{}
	for _, r := range runs {
		byDevice[r.Device] = append(byDevice[r.Device], r)
	}
	for name, rs := range byDevice {
		groups := map[string][]forecast.Sample{}
		for i, r := range rs {
			length := r.End.Sub(r.Start)
			if length <= 0 {
				continue
			}
			var shared float64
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
					shared += o.CPUs * float64(to.Sub(from)) / float64(length)
				}
			}
			c.cores[r.ID] = shared
			if failed[r.ID] || c.limits[name] <= 0 {
				continue
			}
			key := fmt.Sprintf("%s\x00%s\x00%d\x00%g", r.Project, r.Name, r.Shards, r.CPUs)
			groups[key] = append(groups[key], forecast.Sample{Run: r.Run, Load: shared / c.limits[name]})
		}
		var list [][]forecast.Sample
		for _, g := range groups {
			list = append(list, g)
		}
		c.slowdown[name] = forecast.LearnSlowdown(list, forecast.PriorSlowdown)
	}
	return c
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

// solo fills in how long each run would have taken alone.
func (c crowd) solo(history []store.Run) []store.Run {
	out := make([]store.Run, len(history))
	for i, r := range history {
		if cores := c.limits[r.Device]; cores > 0 {
			f := forecast.Factor(c.slowdown[r.Device], c.cores[r.ID]/cores)
			r.Solo = time.Duration(float64(r.Timings.Run) / f)
		}
		out[i] = r
	}
	return out
}

func activeJob(j store.JobRow, now time.Time) forecast.Active {
	return forecast.Active{Forecast: j.Forecast.D(), Elapsed: now.Sub(j.Assigned), CPUs: j.Spec.Resources.CPUs}
}
