package forecast

import (
	"math"
	"slices"
	"time"
)

// Jobs beside each other on a device share its cores, caches and memory bus, so each takes longer
// than alone. How much differs by device: a run takes 1 + k * (cores the others ask for / cores of
// the device) times as long. k is learned from past runs, device by device.
const (
	// PriorSlowdown is k before a device has runs to learn from.
	PriorSlowdown = 0.8
	// priorWeight is how strongly that holds against measured runs: two or three runs beside others
	// outweigh it.
	priorWeight  = 0.4
	maxSlowdown  = 3.0
	slowdownStep = 0.05
)

// Sample is one finished run: how long it took and the share of the device's cores that jobs beside
// it asked for, averaged over the run.
type Sample struct {
	Run  time.Duration
	Load float64
}

// Factor is how much longer a job takes beside others that ask for load of the device's cores.
func Factor(k, load float64) float64 { return 1 + k*math.Max(0, load) }

// LearnSlowdown finds the k that best explains why runs of the same job took different times. Each
// group holds the runs of one job on one device. Groups whose runs all had the same company say
// nothing and do not move the result.
func LearnSlowdown(groups [][]Sample, prior float64) float64 {
	best, bestCost := prior, math.Inf(1)
	for i := 0; i <= int(math.Round(maxSlowdown/slowdownStep)); i++ {
		k := float64(i) * slowdownStep
		cost := priorWeight * math.Abs(k-prior)
		for _, g := range groups {
			solo := make([]float64, 0, len(g))
			for _, s := range g {
				if s.Run >= MinRun {
					solo = append(solo, math.Log(float64(s.Run)/Factor(k, s.Load)))
				}
			}
			if len(solo) < 2 {
				continue
			}
			slices.Sort(solo)
			mid := solo[len(solo)/2]
			for _, v := range solo {
				cost += math.Abs(v - mid)
			}
		}
		if cost < bestCost-1e-9 {
			best, bestCost = k, cost
		}
	}
	return best
}

// remaining is how long a running job still needs. A job that overran its forecast is assumed to
// need a quarter of its elapsed time more, so an overrun never looks like an imminent free slot.
func remaining(a Active) time.Duration {
	return max(a.Forecast-a.Elapsed, a.Elapsed/4, 30*time.Second)
}

// beside works out a run that starts while others run: how long it takes, and how much longer the
// others take because of it.
func beside(run time.Duration, cpus float64, others []Active, d DeviceState) (stretched, slows time.Duration) {
	cores := d.Limits.CPUs
	if cores <= 0 || len(others) == 0 {
		return run, 0
	}
	var load float64
	var longest time.Duration
	for _, a := range others {
		load += a.CPUs / cores
		longest = max(longest, remaining(a))
	}
	f := Factor(d.Slowdown, load)
	stretched = scale(run, f)
	if stretched > longest {
		// Once the others are done it runs at full speed.
		stretched = longest + run - scale(longest, 1/f)
	}
	for _, a := range others {
		mine := load - a.CPUs/cores
		grows := Factor(d.Slowdown, mine+cpus/cores)/Factor(d.Slowdown, mine) - 1
		slows += scale(min(remaining(a), stretched), grows)
	}
	return stretched, slows
}

// withoutFirst leaves out the running job that ends first: the one whose place a waiting job takes.
func withoutFirst(active []Active) []Active {
	if len(active) == 0 {
		return nil
	}
	first := 0
	for i, a := range active {
		if remaining(a) < remaining(active[first]) {
			first = i
		}
	}
	return slices.Delete(slices.Clone(active), first, first+1)
}
