// Package forecast estimates when a job would be done on each device:
//
//	finish = wait + wake + transfer in + run time + transfer out
//
// Run times come from the job's history on the device, converted from other devices by benchmark
// score when the device has none, or from defaults per job kind. The package is pure: the scheduler
// gathers the inputs from the store.
package forecast

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
)

// Tuning. Changing these changes behaviour that the tests pin down.
const (
	// HistoryRuns is how many past runs are looked at.
	HistoryRuns = 20
	// Decay is the weight of each run relative to the next newer one.
	Decay = 0.85
	// MinRun ignores runs that ended almost at once (a broken setup says nothing about run time).
	MinRun = time.Second
	// AssumedBandwidth is used for devices without measured transfers (bytes per second).
	AssumedBandwidth = 10 << 20
	// Close is the share within which two finishes count as equal for the tie-break.
	Close = 0.10
)

// Defaults per kind when there is no history at all.
var defaultRun = map[api.Kind]time.Duration{
	api.KindTest:  10 * time.Minute,
	api.KindBuild: 10 * time.Minute,
	api.KindVideo: 30 * time.Minute,
}

// Active is a job a device is working on, to estimate when it has a free slot again.
type Active struct {
	Forecast time.Duration
	Elapsed  time.Duration
	// CPUs is what the job asks for.
	CPUs float64
}

// DeviceState is one device as the forecast sees it.
type DeviceState struct {
	api.Device
	// Reason is set when the device cannot take the job at all.
	Reason *api.Reason
	// Busy means the device fits the job but has no free slot now.
	Busy   bool
	Active []Active
	// Bandwidth in bytes per second; 0 when unknown.
	Bandwidth float64
	// Wake is set for a sleeping device the hub may wake: how long until it can start work.
	Wake time.Duration
	// Slowdown is the device's k, see LearnSlowdown.
	Slowdown float64
	// Influences are the values that were found to matter on this device.
	Influences []api.Influence
}

// Input is everything one estimate needs.
type Input struct {
	// CPUs is the cores the job will likely keep busy; 0 means those it asks for.
	CPUs          float64
	Spec          api.JobSpec
	SnapshotBytes int64
	Devices       []DeviceState
	// History holds the job's runs on all devices, newest first.
	History []store.Run
}

// Estimate returns the forecast for every device, eligible ones first and fastest first.
func Estimate(in Input) api.Estimate {
	est := api.Estimate{Project: in.Spec.Project, Job: in.Spec.Name, Shards: in.Spec.Shards}
	scores := map[string]float64{}
	for _, d := range in.Devices {
		scores[d.Name] = d.Score
	}
	outBytes := medianResult(in.History)
	for _, d := range in.Devices {
		de := api.DeviceEstimate{Device: d.Name}
		if d.Reason != nil {
			de.Reason, de.ReasonCode = d.Reason.Text(), d.Reason
			// What it would have taken there, for comparison, when runs say so. The load of a
			// device that is left out does not count: it may be off or asleep.
			if run, _, _, conf, basis := runTime(in.Spec, d, in.History, scores); basis.Code != api.ReasonCodeNoHistory {
				de.Run, de.Confidence, de.Basis, de.BasisCode = api.Duration(run), conf, basis.Text(), basis
			}
			est.Devices = append(est.Devices, de)
			continue
		}
		de.Eligible = true
		de.Busy = d.Busy
		run, low, high, conf, basis := runTime(in.Spec, d, in.History, scores)
		if f := loadFactor(d); f > 1 {
			run, low, high = scale(run, f), scale(low, f), scale(high, f)
			basis.Args["busy_percent"] = fmt.Sprintf("%.0f", foreignLoad(d))
		}
		// A sleeping device will be in another state once it is up.
		if f := Condition(d.Influences, d.Load.Values()); f != 1 && d.Wake == 0 {
			run, low, high = scale(run, f), scale(low, f), scale(high, f)
		}
		bw := d.Bandwidth
		if bw <= 0 {
			bw = AssumedBandwidth
		}
		tin := time.Duration(float64(in.SnapshotBytes) / bw * float64(time.Second))
		tout := time.Duration(outBytes / bw * float64(time.Second))
		alone := run
		cpus := in.CPUs
		if cpus <= 0 {
			cpus = in.Spec.Resources.CPUs
		}
		wait, slows := time.Duration(0), time.Duration(0)
		// In the place of the job that ends first, and beside the rest of them.
		laterRun, laterSlows := beside(alone, cpus, withoutFirst(d.Active), d)
		if d.Busy {
			wait, run, slows = nextFree(d.Active), laterRun, laterSlows
		} else if len(d.Active) > 0 {
			run, slows = beside(alone, cpus, d.Active, d)
			// There is room, but together they would take longer than one after the other.
			if later := nextFree(d.Active) + laterRun + laterSlows; d.Slowdown > 0 && later < run+slows {
				de.Busy = true
				wait, run, slows = nextFree(d.Active), laterRun, laterSlows
			}
		}
		if alone > 0 && run != alone {
			f := float64(run) / float64(alone)
			low, high = scale(low, f), scale(high, f)
		}
		de.Slows = api.Duration(slows)
		fixed := wait + tin + tout + d.Wake
		de.Wait, de.TransferIn, de.TransferOut, de.Wake = api.Duration(wait), api.Duration(tin), api.Duration(tout), api.Duration(d.Wake)
		de.Run, de.Confidence, de.Basis, de.BasisCode = api.Duration(run), conf, basis.Text(), basis
		de.Finish, de.Low, de.High = api.Duration(fixed+run), api.Duration(fixed+low), api.Duration(fixed+high)
		est.Devices = append(est.Devices, de)
	}
	sort.SliceStable(est.Devices, func(i, k int) bool { return better(est.Devices[i], est.Devices[k], in.Devices) })
	if len(est.Devices) > 0 && est.Devices[0].Eligible {
		est.Best = est.Devices[0].Device
	}
	est.Accuracy = accuracy(in.History)
	return est
}

// better orders eligible before ineligible, then by finish; finishes within Close of each other
// prefer a device that is not the server.
func better(a, b api.DeviceEstimate, devices []DeviceState) bool {
	if a.Eligible != b.Eligible {
		return a.Eligible
	}
	if !a.Eligible {
		return a.Device < b.Device
	}
	fa, fb := float64(a.Cost()), float64(b.Cost())
	if math.Abs(fa-fb) <= Close*math.Max(fa, fb) {
		va, vb := isVPS(a.Device, devices), isVPS(b.Device, devices)
		if va != vb {
			return !va
		}
	}
	if fa != fb {
		return fa < fb
	}
	return a.Device < b.Device
}

func isVPS(name string, devices []DeviceState) bool {
	for _, d := range devices {
		if d.Name == name {
			return slices.Contains(d.Tags, api.TagVPS)
		}
	}
	return false
}

// RunTime is the median run time of a job on a device from its history, without stretching for
// the device's current load.
// fromHistory is false when no earlier run could be used and run is the default for the job's kind.
func RunTime(spec api.JobSpec, d DeviceState, history []store.Run, scores map[string]float64) (run time.Duration, fromHistory bool) {
	run, _, _, _, basis := runTime(spec, d, history, scores)
	return run, basis.Code != api.ReasonCodeNoHistory
}

// runTime picks the best basis for the run time on d.
func runTime(spec api.JobSpec, d DeviceState, history []store.Run, scores map[string]float64) (run, low, high time.Duration, c api.Confidence, basis *api.Reason) {
	var own, converted []weighted
	// A run that failed early says nothing about how long the job takes.
	shortest := time.Duration(0)
	for i, r := range history {
		if i < HistoryRuns && r.State == api.JobSucceeded && (shortest == 0 || r.Timings.Run.D() < shortest) {
			shortest = r.Timings.Run.D()
		}
	}
	for i, r := range history {
		if i >= HistoryRuns {
			break
		}
		if r.State != api.JobSucceeded && r.Timings.Run.D() < shortest {
			continue
		}
		t := r.Timings.Run.D()
		if t < MinRun {
			continue
		}
		if r.Solo > 0 {
			t = r.Solo
		}
		w := math.Pow(Decay, float64(i))
		if asks := spec.Resources.CPUs; r.CPUs > 0 && asks > 0 && r.CPUs != asks {
			// The job may use other cores now than it did then. Few jobs gain the whole difference, so
			// half of it counts, and one run with today's cores outweighs several of these.
			t = scale(t, math.Sqrt(r.CPUs/asks))
			w *= otherCores
		}
		if r.Device == d.Name {
			own = append(own, weighted{float64(t), w})
			continue
		}
		if so, sd := scores[r.Device], d.Score; so > 0 && sd > 0 {
			converted = append(converted, weighted{float64(t) * so / sd, w})
		}
	}
	switch {
	case len(own) > 0:
		c = api.ConfidenceMedium
		if len(own) >= 3 {
			c = api.ConfidenceHigh
		}
		run, high = quantile(own, 0.5), quantile(own, 0.9)
		low = quantile(own, 0.1)
		return run, low, max(high, run), c, api.NewReason(api.ReasonCodeRunsHere, "runs", strconv.Itoa(len(own)))
	case len(converted) > 0:
		run, high = quantile(converted, 0.5), quantile(converted, 0.9)
		low = quantile(converted, 0.1)
		c = api.ConfidenceMedium
		if len(converted) < 2 {
			c = api.ConfidenceLow
		}
		return run, low, max(high, run), c, api.NewReason(api.ReasonCodeRunsElsewhere, "runs", strconv.Itoa(len(converted)))
	}
	run = defaultRun[spec.Kind]
	if run == 0 {
		run = 10 * time.Minute
	}
	if t := spec.Timeout.D(); t > 0 && run > t {
		run = t
	}
	return run, run * 3 / 10, run * 3, api.ConfidenceLow, api.NewReason(api.ReasonCodeNoHistory, "kind", string(spec.Kind))
}

// otherCores is the weight of a run that was allowed another number of cores than the job is now.
const otherCores = 0.1

type weighted struct{ v, w float64 }

// quantile returns the weighted q-quantile.
func quantile(xs []weighted, q float64) time.Duration {
	s := slices.Clone(xs)
	sort.Slice(s, func(i, k int) bool { return s[i].v < s[k].v })
	total := 0.0
	for _, x := range s {
		total += x.w
	}
	acc := 0.0
	for _, x := range s {
		acc += x.w
		if acc >= q*total {
			return time.Duration(x.v)
		}
	}
	return time.Duration(s[len(s)-1].v)
}

// loadFactor slows run times on a device that is already busy with other work.
func loadFactor(d DeviceState) float64 { return ForeignFactor(foreignLoad(d)) }

// ForeignFactor is how much longer a job takes while other programs use p percent of the processor.
func ForeignFactor(p float64) float64 {
	if p <= 50 {
		return 1
	}
	return math.Min(1.5, 1+(p-50)/100)
}

// foreignLoad is the processor load that does not come from pcn's own jobs, whose effect is worked
// out from what they ask for.
func foreignLoad(d DeviceState) float64 {
	return d.Load.ForeignCPU(d.Limits.CPUs)
}

func scale(d time.Duration, f float64) time.Duration { return time.Duration(float64(d) * f) }

// nextFree estimates when the first running job ends.
func nextFree(active []Active) time.Duration {
	if len(active) == 0 {
		return 0
	}
	best := time.Duration(math.MaxInt64)
	for _, a := range active {
		best = min(best, remaining(a))
	}
	return best
}

func medianResult(history []store.Run) float64 {
	var xs []weighted
	for i, r := range history {
		if i >= HistoryRuns {
			break
		}
		xs = append(xs, weighted{float64(r.Timings.Result), 1})
	}
	if len(xs) == 0 {
		return 0
	}
	return float64(quantile(xs, 0.5))
}

// accuracy compares past forecasts with the actual run times.
func accuracy(history []store.Run) *api.Accuracy {
	var errs []float64
	for i, r := range history {
		if i >= HistoryRuns {
			break
		}
		actual := r.Timings.Run.D()
		if r.Forecast <= 0 || actual < MinRun {
			continue
		}
		errs = append(errs, math.Abs(float64(actual-r.Forecast))/float64(actual))
	}
	if len(errs) == 0 {
		return nil
	}
	sort.Float64s(errs)
	m := errs[len(errs)/2]
	if len(errs)%2 == 0 {
		m = (errs[len(errs)/2-1] + errs[len(errs)/2]) / 2
	}
	return &api.Accuracy{Runs: len(errs), MedianError: m}
}
