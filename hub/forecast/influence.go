package forecast

import (
	"math"
	"slices"

	"github.com/milhero/private-compute-network/api"
)

// A device reports dozens of values and most of them say nothing about how long a job takes. The
// hub stores them all but lets one count only when past runs prove it: the state a job found when it
// was assigned has to go together with how much longer or shorter than usual it then took, so
// clearly that chance would do the same less than once in a hundred tries over all values together.
const (
	// influenceRuns is how many measured runs a device needs before anything can count.
	influenceRuns = 12
	// influenceChance is how likely a value without any meaning may be taken for one that counts.
	influenceChance = 0.01
	// maxInfluences bounds how many values count at once; each needs runs of its own to be told apart.
	maxInfluences = 3
	// Conditions stretch or shrink a forecast by no more than this.
	minCondition = 0.75
	maxCondition = 1.6
	// farOut is how many standard deviations from its mean a value counts at most.
	farOut = 2.5
)

// ignored are values that are bookkeeping, or whose effect the forecast works out in another way.
var ignored = []string{api.SensorDiskFree, api.SensorJobs, api.SensorJobCPUs}

// Observation is one finished run: the state it found, and the logarithm of how much longer than
// usual it took, with the effect of jobs beside it already taken out.
type Observation struct {
	Start map[string]float64
	Log   float64
}

// LearnInfluences finds the values that change how long jobs take on one device, strongest first.
func LearnInfluences(obs []Observation) []api.Influence {
	if len(obs) < influenceRuns {
		return nil
	}
	type column struct {
		name         string
		mean, spread float64
		x            []float64 // standardized
	}
	var cols []column
	names := map[string]int{}
	for _, o := range obs {
		for name := range o.Start {
			names[name]++
		}
	}
	for name, n := range names {
		if slices.Contains(ignored, name) || n < len(obs)*3/4 {
			continue
		}
		c := column{name: name, x: make([]float64, len(obs))}
		for _, o := range obs {
			if v, ok := o.Start[name]; ok {
				c.mean += v / float64(n)
			}
		}
		for _, o := range obs {
			if v, ok := o.Start[name]; ok {
				c.spread += (v - c.mean) * (v - c.mean) / float64(n)
			}
		}
		c.spread = math.Sqrt(c.spread)
		if c.spread <= 1e-9*math.Max(1, math.Abs(c.mean)) {
			continue // always the same
		}
		for i, o := range obs {
			if v, ok := o.Start[name]; ok {
				c.x[i] = standard(v, c.mean, c.spread)
			}
		}
		cols = append(cols, c)
	}
	if len(cols) == 0 {
		return nil
	}
	slices.SortFunc(cols, func(a, b column) int {
		if a.name < b.name {
			return -1
		}
		return 1
	})
	rest := make([]float64, len(obs))
	for i, o := range obs {
		rest[i] = o.Log
	}
	center(rest)
	need := math.Sqrt2 * math.Erfinv(1-influenceChance/float64(len(cols)))
	var out []api.Influence
	for len(out) < maxInfluences {
		best, bestR := -1, 0.0
		for i, c := range cols {
			if r := correlation(c.x, rest); math.Abs(r) > math.Abs(bestR) {
				best, bestR = i, r
			}
		}
		dof := len(obs) - 3 - len(out)
		if best < 0 || dof < 1 || math.Atanh(math.Min(math.Abs(bestR), 0.999999))*math.Sqrt(float64(dof)) < need {
			break
		}
		c := cols[best]
		var xy, xx float64
		for i, x := range c.x {
			xy, xx = xy+x*rest[i], xx+x*x
		}
		// Pulled a little towards no effect: few runs tend to overstate it.
		slope := xy / (xx + 2)
		for i, x := range c.x {
			rest[i] -= slope * x
		}
		center(rest)
		out = append(out, api.Influence{Sensor: c.name, Effect: math.Exp(slope) - 1, Mean: c.mean, Spread: c.spread, Runs: len(obs)})
		cols = slices.Delete(cols, best, best+1)
	}
	return out
}

// Condition is how much longer a job takes than usual on a device in this state.
func Condition(influences []api.Influence, state map[string]float64) float64 {
	var sum float64
	for _, f := range influences {
		if v, ok := state[f.Sensor]; ok && f.Spread > 0 {
			sum += math.Log1p(f.Effect) * standard(v, f.Mean, f.Spread)
		}
	}
	return math.Min(maxCondition, math.Max(minCondition, math.Exp(sum)))
}

// strongest is the measured value that changes the run time most in this state.
func strongest(influences []api.Influence, state map[string]float64) (sensor string) {
	var most float64
	for _, f := range influences {
		if v, ok := state[f.Sensor]; ok && f.Spread > 0 {
			if e := math.Abs(math.Log1p(f.Effect) * standard(v, f.Mean, f.Spread)); e > most {
				sensor, most = f.Sensor, e
			}
		}
	}
	return sensor
}

func standard(v, mean, spread float64) float64 {
	return math.Max(-farOut, math.Min(farOut, (v-mean)/spread))
}

func center(xs []float64) {
	var mean float64
	for _, x := range xs {
		mean += x / float64(len(xs))
	}
	for i := range xs {
		xs[i] -= mean
	}
}

func correlation(a, b []float64) float64 {
	var ma, mb float64
	for i := range a {
		ma, mb = ma+a[i]/float64(len(a)), mb+b[i]/float64(len(b))
	}
	var ab, aa, bb float64
	for i := range a {
		x, y := a[i]-ma, b[i]-mb
		ab, aa, bb = ab+x*y, aa+x*x, bb+y*y
	}
	if aa <= 0 || bb <= 1e-18 {
		return 0
	}
	return ab / math.Sqrt(aa*bb)
}
