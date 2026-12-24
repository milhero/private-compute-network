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
	// narrowSpread and wideSpread are how many times as long as a short run a long one may take for the
	// forecast to count as sure, and from where on it is little more than a guess.
	narrowSpread, wideSpread = 2.0, 4.0
	// timeoutShare is how much of its timeout a job may be expected to take on a device where it never
	// succeeded.
	timeoutShare = 0.9
	// clockShare is how much of its timeout a job gets at most where the clock runs slow, see mayTake.
	clockShare = 1.15
	// maxStretch bounds how far today's conditions move what earlier runs say about a running job.
	maxStretch = 3.0
	// leastLeft is what a job that is about to end still gets.
	leastLeft = 30 * time.Second
	// minFactor is the least time a factor must add or save to be named.
	minFactor = 15 * time.Second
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
	// Left is how much longer it likely needs, see Left; 0 works it out from the forecast.
	Left time.Duration
	// CPUs is what the job asks for.
	CPUs float64
}

// Turn is when a job starts that has to wait, and what else the device does then.
type Turn struct {
	Wait   time.Duration
	Beside []Active
}

// DeviceState is one device as the forecast sees it.
type DeviceState struct {
	api.Device
	// Reason is set when the device cannot take the job at all.
	Reason *api.Reason
	// Busy means the device fits the job but has no free slot now.
	Busy   bool
	Active []Active
	// Turn is when the job gets its place if it does not start now; nil stands for the place of the running
	// job that ends first.
	Turn *Turn
	// Bandwidth in bytes per second; 0 when unknown.
	Bandwidth float64
	// Wake is set for a sleeping device the hub may wake: how long until it can start work.
	Wake time.Duration
	// Slowdown is the device's k, see LearnSlowdown.
	Slowdown float64
	// Now is set when a person wants the job started there at once, also where waiting for the running jobs
	// would finish it sooner.
	Now bool
	// Influences are the values that were found to matter on this device.
	Influences []api.Influence
	// ForeignUsual is the processor load of programs that are not pcn's over the last hour in percent; nil
	// when nobody measured.
	ForeignUsual *float64
	// Uses is how many cores the job keeps busy when it gets all it asks for; 0 when unknown.
	Uses float64
	// Never is set when the device could not run the job whatever else it does.
	Never bool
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
		usual := run
		factor := func(code string, longer time.Duration, args ...string) {
			extra := longer - run
			run = longer
			if extra.Abs() >= max(minFactor, usual/20) {
				de.Factors = append(de.Factors, api.RunFactor{Code: code, Args: api.NewReason(code, args...).Args, Extra: api.Duration(extra)})
			}
		}
		turn := d.turn()
		// What the device does right now says nothing about a run that begins much later.
		later := d.Wake > 0 || d.Busy && turn.Wait > foreignLasts
		if longer, load := withForeign(run, d, later); longer != run {
			percent := fmt.Sprintf("%.0f", load)
			basis.Args["busy_percent"] = percent
			factor(api.FactorOtherPrograms, longer, "percent", percent)
		}
		if f := Condition(d.Influences, d.Load.Values()); f != 1 && !later {
			factor(api.FactorCondition, scale(run, f), "sensor", strongest(d.Influences, d.Load.Values()))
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
		cpus = given(cpus, d.Limits.CPUs)
		wait, slows, others := time.Duration(0), time.Duration(0), len(d.Active)
		laterRun, laterSlows := beside(alone, cpus, turn.Beside, d)
		longer := alone
		if d.Busy {
			wait, longer, slows, others = turn.Wait, laterRun, laterSlows, len(turn.Beside)
		} else if len(d.Active) > 0 {
			longer, slows = beside(alone, cpus, d.Active, d)
			// There is room, but together they would take longer than one after the other.
			if after := turn.Wait + laterRun + laterSlows; !d.Now && d.Slowdown > 0 && after < longer+slows {
				de.Busy = true
				wait, longer, slows, others = turn.Wait, laterRun, laterSlows, len(turn.Beside)
			}
		}
		factor(api.FactorJobsBeside, longer, "jobs", strconv.Itoa(others))
		if usual > 0 && run != usual {
			f := float64(run) / float64(usual)
			low, high = scale(low, f), scale(high, f)
		}
		de.Slows = api.Duration(slows)
		fixed := wait + tin + tout + d.Wake
		de.Wait, de.TransferIn, de.TransferOut, de.Wake = api.Duration(wait), api.Duration(tin), api.Duration(tout), api.Duration(d.Wake)
		de.Run, de.Usual, de.Confidence, de.Basis, de.BasisCode = api.Duration(run), api.Duration(usual), conf, basis.Text(), basis
		de.Finish, de.Low, de.High = api.Duration(fixed+run), api.Duration(fixed+low), api.Duration(fixed+high)
		est.Devices = append(est.Devices, de)
	}
	leaveOutTooSlow(&est, in, scores)
	sort.SliceStable(est.Devices, func(i, k int) bool { return better(est.Devices[i], est.Devices[k], in.Devices) })
	if len(est.Devices) > 0 && est.Devices[0].Eligible {
		est.Best = est.Devices[0].Device
	}
	est.Accuracy = accuracy(in.History)
	return est
}

// leaveOutTooSlow keeps a job off devices where it would run into its timeout while another one, even if
// that is busy or off right now, does it in time. Without such a device it may try anywhere.
func leaveOutTooSlow(est *api.Estimate, in Input, scores map[string]float64) {
	if in.Spec.Timeout <= 0 {
		return
	}
	var inTime []string
	for _, d := range in.Devices {
		run, _, _, _, basis := runTime(in.Spec, d, in.History, scores)
		if !d.Never && basis.Code != api.ReasonCodeNoHistory && basis.Args["passed"] != "0" && run <= mayTake(in, d.Name) {
			inTime = append(inTime, d.Name)
		}
	}
	for i := range est.Devices {
		e := &est.Devices[i]
		if !e.Eligible || in.Devices[i].Now || e.BasisCode.Code == api.ReasonCodeNoHistory || e.Run.D() <= mayTake(in, e.Device) ||
			!slices.ContainsFunc(inTime, func(name string) bool { return name != e.Device }) {
			continue
		}
		r := api.NewReason(api.ReasonCodeTooSlow)
		*e = api.DeviceEstimate{Device: e.Device, Reason: r.Text(), ReasonCode: r, Run: e.Run, Confidence: e.Confidence, Basis: e.Basis, BasisCode: e.BasisCode}
	}
}

// mayTake is how long a job may be expected to run on a device. Where it was done in time before it can be
// again; elsewhere part of its timeout is left for what the forecast does not know. A device whose clock runs
// slow gives a job more than its timeout, which a run that took longer and still succeeded shows.
func mayTake(in Input, device string) time.Duration {
	timeout := in.Spec.Timeout.D()
	most := scale(timeout, timeoutShare)
	for _, r := range in.History {
		if r.Device == device && r.State == api.JobSucceeded {
			most = max(most, timeout, min(r.Timings.Run.D(), scale(timeout, clockShare)))
		}
	}
	return most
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

// past is what a job's earlier runs say about how long it takes on d.
type past struct {
	// own are the runs on d itself, converted those on others, worked out for d by benchmark.
	own, converted []weighted
	// passed is false while none of them succeeded.
	passed bool
}

// times are the runs to go by: those on the device, and the others only while it has none.
func (p past) times() []weighted {
	if len(p.own) > 0 {
		return p.own
	}
	return p.converted
}

func pastRuns(spec api.JobSpec, d DeviceState, history []store.Run, scores map[string]float64) (p past) {
	history = history[:min(len(history), HistoryRuns)]
	// A run that failed early says nothing about how long the job takes.
	shortest := time.Duration(0)
	for _, r := range history {
		if r.State == api.JobSucceeded && (shortest == 0 || r.Timings.Run.D() < shortest) {
			shortest = r.Timings.Run.D()
		}
	}
	p.passed = shortest > 0
	cores := given(spec.Resources.CPUs, d.Limits.CPUs)
	for i, r := range history {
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
		if r.CPUs > 0 && cores > 0 && r.CPUs != cores {
			// It had other cores then than it would have there now.
			t = scale(t, coresFactor(r.CPUs, cores, d.Uses))
			w *= otherCores
		}
		if r.Device == d.Name {
			p.own = append(p.own, weighted{float64(t), w})
			continue
		}
		if so, sd := scores[r.Device], d.Score; so > 0 && sd > 0 {
			p.converted = append(p.converted, weighted{float64(t) * so / sd, w})
		}
	}
	return p
}

// given is the cores a job gets that asks for some on a device that allows its jobs no more than limit.
func given(asks, limit float64) float64 {
	if limit > 0 {
		return min(asks, limit)
	}
	return asks
}

// coresFactor is how much longer a job takes with other cores than it had. Once it is known how many it
// keeps busy, only those it lacks count. Before that half of the difference does: few jobs gain the whole.
func coresFactor(had, has, uses float64) float64 {
	if uses > 0 {
		return max(1, uses/has) / max(1, uses/had)
	}
	return math.Sqrt(had / has)
}

// runTime picks the best basis for the run time on d.
func runTime(spec api.JobSpec, d DeviceState, history []store.Run, scores map[string]float64) (run, low, high time.Duration, c api.Confidence, basis *api.Reason) {
	p := pastRuns(spec, d, history, scores)
	if xs := p.times(); len(xs) > 0 {
		run, low, high = quantile(xs, 0.5), quantile(xs, 0.1), quantile(xs, 0.9)
		code := api.ReasonCodeRunsHere
		if len(p.own) == 0 {
			code = api.ReasonCodeRunsElsewhere
		}
		basis = api.NewReason(code, "runs", strconv.Itoa(len(xs)))
		if !p.passed {
			basis.Args["passed"] = "0"
		}
		return run, low, max(high, run), p.confidence(low, high), basis
	}
	run = defaultRun[spec.Kind]
	if run == 0 {
		run = 10 * time.Minute
	}
	if t := spec.Timeout.D(); t > 0 && run > t {
		run = t
	}
	if asks, has := spec.Resources.CPUs, given(spec.Resources.CPUs, d.Limits.CPUs); has > 0 && has < asks {
		run = scale(run, coresFactor(asks, has, d.Uses)) // the first run rather goes where it gets all cores
	}
	return run, run * 3 / 10, run * 3, api.ConfidenceLow, api.NewReason(api.ReasonCodeNoHistory, "kind", string(spec.Kind))
}

// confidence is how far the run time can be trusted: many runs help little when each took another time,
// and runs that never succeeded do not say how long one does that will.
func (p past) confidence(low, high time.Duration) api.Confidence {
	spread := float64(high) / float64(max(low, 1))
	switch {
	case !p.passed || spread > wideSpread:
		return api.ConfidenceLow
	case len(p.own) >= 3 && spread <= narrowSpread:
		return api.ConfidenceHigh
	case len(p.own) > 0 || len(p.converted) >= 2:
		return api.ConfidenceMedium
	}
	return api.ConfidenceLow
}

// Left is how much longer a running job likely needs, and how long in nine of ten cases. Of its earlier
// runs only those count that took at least as long as this one already does: a job that takes six minutes
// or an hour takes an hour once the sixth is over. expected is the run time it started with, which already
// counts what the device was like.
func Left(spec api.JobSpec, d DeviceState, history []store.Run, scores map[string]float64, expected, elapsed time.Duration) (likely, late time.Duration) {
	xs := pastRuns(spec, d, history, scores).times()
	f := 1.0
	if usual := time.Duration(0); len(xs) > 0 && expected > 0 {
		if usual = quantile(xs, 0.5); usual > 0 {
			f = min(max(float64(expected)/float64(usual), 1/maxStretch), maxStretch)
		}
	}
	var longer []weighted
	for _, x := range xs {
		if x.v *= f; time.Duration(x.v) > elapsed {
			longer = append(longer, x)
		}
	}
	if len(longer) == 0 {
		likely = Active{Forecast: expected, Elapsed: elapsed}.Remaining()
		late = max(2*likely, elapsed/2)
	} else {
		likely = max(quantile(longer, 0.5)-elapsed, leastLeft)
		late = max(quantile(longer, 0.9)-elapsed, likely)
	}
	if t := spec.Timeout.D(); t > 0 {
		end := max(t-elapsed, leastLeft)
		likely, late = min(likely, end), min(late, end)
	}
	return likely, late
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

// foreignLasts is how long what other programs use right now counts. On a computer someone works at a peak
// is over after a few minutes, on a server it may be how things are: after that the last hour decides.
const foreignLasts = 5 * time.Minute

// withForeign is how long a run takes beside the programs that are not pcn's; later is set for one that
// does not begin soon. load is the one that slows it down, in percent.
func withForeign(run time.Duration, d DeviceState, later bool) (longer time.Duration, load float64) {
	now := foreignLoad(d)
	usual := now
	if d.ForeignUsual != nil {
		usual = *d.ForeignUsual
	}
	if later {
		now = usual
	}
	f, load := ForeignFactor(now), now
	if f == 1 {
		load = usual
	}
	if whole := scale(run, f); whole <= foreignLasts {
		return whole, load
	}
	return foreignLasts + scale(run-scale(foreignLasts, 1/f), ForeignFactor(usual)), load
}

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

// turn is when a job gets its place that does not start now.
func (d DeviceState) turn() Turn {
	if d.Turn != nil {
		return *d.Turn
	}
	if len(d.Active) == 0 {
		return Turn{}
	}
	first := 0
	for i, a := range d.Active {
		if a.Remaining() < d.Active[first].Remaining() {
			first = i
		}
	}
	return Turn{d.Active[first].Remaining(), slices.Delete(slices.Clone(d.Active), first, first+1)}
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
