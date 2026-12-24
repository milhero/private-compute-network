package forecast

import (
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
)

func runs(device string, minutes ...float64) (h []store.Run) {
	for _, m := range minutes {
		h = append(h, run(device, time.Duration(m*float64(time.Minute))))
	}
	return h
}

func one(d DeviceState, s api.JobSpec, h []store.Run) api.DeviceEstimate {
	return Estimate(Input{Spec: s, Devices: []DeviceState{d}, History: h}).Devices[0]
}

func TestAPeakOfOtherProgramsIsSoonOver(t *testing.T) {
	h := runs("pc", 20, 20, 20)
	at := func(now float64, usual *float64) api.DeviceEstimate {
		d := dev("pc", 0)
		d.Load.CPUPercent, d.ForeignUsual = now, usual
		return one(d, spec(), h)
	}
	quiet, crowded := 3.0, 90.0
	peak := at(100, &quiet)
	if extra := peak.Run.D() - 20*time.Minute; extra < time.Minute || extra > 2*time.Minute {
		t.Errorf("a peak on a quiet computer adds %s", extra)
	}
	if server := at(90, &crowded).Run.D(); server.Round(time.Second) != 28*time.Minute {
		t.Errorf("a server that is always like that: %s", server)
	}
	if lull := at(10, &crowded).Run.D(); lull < 25*time.Minute || lull > 28*time.Minute {
		t.Errorf("a short lull on such a server: %s", lull)
	}
	if unknown := at(100, nil).Run.D(); unknown.Round(time.Second) != 30*time.Minute {
		t.Errorf("without measurements what is now counts: %s", unknown)
	}
	if peak.Usual.D() != 20*time.Minute || len(peak.Factors) != 1 || peak.Factors[0].Code != api.FactorOtherPrograms || peak.Factors[0].Extra.D() != peak.Run.D()-peak.Usual.D() {
		t.Errorf("not explained: usual %s, %+v", peak.Usual.D(), peak.Factors)
	}
	if calm := at(20, &quiet); calm.Run != calm.Usual || len(calm.Factors) != 0 {
		t.Errorf("nothing to explain: %+v", calm.Factors)
	}
}

// A job that waits for its turn does not meet the programs that are busy now.
func TestAPeakIsOverUntilAWaitingJobStarts(t *testing.T) {
	quiet := 3.0
	d := dev("pc", 0)
	d.Limits.CPUs, d.Load.CPUPercent, d.ForeignUsual, d.Busy = 10, 100, &quiet, true
	d.Active = []Active{{Forecast: 30 * time.Minute, CPUs: 8}}
	pc := one(d, spec(), runs("pc", 10, 10, 10))
	if pc.Run.D() != 10*time.Minute || pc.Wait.D() != 30*time.Minute || len(pc.Factors) != 0 {
		t.Fatalf("run %s wait %s %+v", pc.Run.D(), pc.Wait.D(), pc.Factors)
	}
}

func TestFactorsAddUp(t *testing.T) {
	quiet := 3.0
	d := dev("pc", 0)
	d.Limits.CPUs, d.Slowdown, d.Load.CPUPercent, d.ForeignUsual, d.Now = 10, 0.7, 100, &quiet, true
	d.Load.Sensors = map[string]float64{api.SensorGPUWatts: 40}
	d.Influences = []api.Influence{{Sensor: api.SensorGPUWatts, Effect: 0.1, Mean: 20, Spread: 10}}
	d.Active = []Active{{Forecast: time.Hour, CPUs: 5}, {Forecast: time.Hour, CPUs: 2}}
	pc := one(d, spec(), runs("pc", 10, 10, 10))
	sum := pc.Usual.D()
	var codes []string
	for _, f := range pc.Factors {
		sum += f.Extra.D()
		codes = append(codes, f.Code)
	}
	if len(codes) != 3 || sum != pc.Run.D() || pc.Factors[1].Args["sensor"] != api.SensorGPUWatts || pc.Factors[2].Args["jobs"] != "2" {
		t.Fatalf("usual %s run %s factors %+v", pc.Usual.D(), pc.Run.D(), pc.Factors)
	}
}

func TestConfidenceGoesByTheSpread(t *testing.T) {
	failed := func(h []store.Run) []store.Run {
		for i := range h {
			h[i].State = api.JobFailed
		}
		return h
	}
	for _, c := range []struct {
		name string
		h    []store.Run
		want api.Confidence
	}{
		{"much the same", runs("pc", 9, 10, 12, 14), api.ConfidenceHigh},
		{"differs", runs("pc", 9, 12, 22, 26), api.ConfidenceMedium},
		{"anything goes", runs("pc", 6, 6, 60, 75), api.ConfidenceLow},
		{"two runs", runs("pc", 9, 10), api.ConfidenceMedium},
		{"none succeeded", failed(runs("pc", 9, 10, 11, 10)), api.ConfidenceLow},
	} {
		if got := one(dev("pc", 0), spec(), c.h); got.Confidence != c.want {
			t.Errorf("%s: %s, want %s", c.name, got.Confidence, c.want)
		}
	}
	if got := one(dev("pc", 0), spec(), failed(runs("pc", 9, 10))); got.Basis != "2 runs here, none passed" {
		t.Errorf("basis %q", got.Basis)
	}
}

// What a running job still needs follows from the runs that took at least as long.
func TestTimeLeftLearnsFromTheTimeThatPassed(t *testing.T) {
	h := runs("pc", 60, 6, 6, 6, 62, 6)
	s := spec()
	s.Timeout = api.Duration(2 * time.Hour)
	left := func(expected, elapsed time.Duration) (likely, late time.Duration) {
		return Left(s, dev("pc", 0), h, nil, expected, elapsed)
	}
	if likely, late := left(6*time.Minute, time.Minute); likely != 5*time.Minute || late < 50*time.Minute {
		t.Errorf("just started: %s, at most %s", likely, late)
	}
	if likely, _ := left(6*time.Minute, 10*time.Minute); likely < 49*time.Minute || likely > 52*time.Minute {
		t.Errorf("no longer one of the short ones: %s", likely)
	}
	// It started with twice the usual time expected, so the past counts twice as well.
	if likely, _ := left(12*time.Minute, 2*time.Minute); likely != 10*time.Minute {
		t.Errorf("on a busy device: %s", likely)
	}
	if likely, late := left(6*time.Minute, 80*time.Minute); likely != 20*time.Minute || late != 40*time.Minute {
		t.Errorf("longer than ever: %s, at most %s", likely, late)
	}
	s.Timeout = api.Duration(30 * time.Minute)
	if likely, late := left(6*time.Minute, 20*time.Minute); likely != 10*time.Minute || late != 10*time.Minute {
		t.Errorf("the timeout ends it: %s, at most %s", likely, late)
	}
}

func TestJobsKeepOffDevicesThatWouldTimeOut(t *testing.T) {
	h := runs("pc", 20, 20, 20)
	devices := func(mod func(pc *DeviceState)) []DeviceState {
		pc, vps := dev("pc", 1000), dev("vps", 500, api.TagVPS)
		if mod != nil {
			mod(&pc)
		}
		return []DeviceState{pc, vps}
	}
	offline := func(pc *DeviceState) { pc.Reason = api.NewReason(api.ReasonCodeOffline) }
	if vps := find(Estimate(Input{Spec: spec(), Devices: devices(offline), History: h}), "vps"); vps.Eligible || vps.ReasonCode.Code != api.ReasonCodeTooSlow {
		t.Errorf("40 minutes with a timeout of 30, and the PC does it in 20: %+v", vps)
	}
	never := func(pc *DeviceState) { offline(pc); pc.Never = true }
	if vps := find(Estimate(Input{Spec: spec(), Devices: devices(never), History: h}), "vps"); !vps.Eligible {
		t.Errorf("no other device can run it at all: %+v", vps.ReasonCode)
	}
	// The VPS is slow, but it always made it: a guess about another device is no reason to wait.
	always := runs("vps", 28, 28, 28)
	if vps := find(Estimate(Input{Spec: spec(), Devices: devices(offline), History: always}), "vps"); !vps.Eligible {
		t.Errorf("28 minutes with a timeout of 30, as always: %+v", vps.ReasonCode)
	}
	// Its clock runs slow, so it gives the job 32 minutes. Runs from before the timeout was cut say nothing.
	for minutes, eligible := range map[float64]bool{32: true, 50: false} {
		h := runs("vps", minutes, minutes, minutes)
		if vps := find(Estimate(Input{Spec: spec(), Devices: devices(offline), History: h}), "vps"); vps.Eligible != eligible {
			t.Errorf("always done in %g minutes: %+v", minutes, vps.ReasonCode)
		}
	}
	// Today it would take too long, but nobody else could do it better.
	alone := dev("pc", 1000)
	alone.Load.CPUPercent = 100
	if pc := one(alone, spec(), runs("pc", 25, 25, 25)); !pc.Eligible {
		t.Errorf("left out for the sake of itself: %+v", pc.ReasonCode)
	}
	forced := devices(offline)
	forced[1].Now = true
	if vps := find(Estimate(Input{Spec: spec(), Devices: forced, History: h}), "vps"); !vps.Eligible {
		t.Error("a person wants it there")
	}
}

func TestMissingCoresCostWhatTheJobUses(t *testing.T) {
	s := spec()
	s.Resources.CPUs = 8
	h := runs("pc", 10, 10, 10)
	for i := range h {
		h[i].CPUs = 8
	}
	small := dev("mac", 1000)
	small.Limits.CPUs = 4
	at := func(uses float64) time.Duration {
		small.Uses = uses
		return find(Estimate(Input{Spec: s, Devices: []DeviceState{dev("pc", 1000), small}, History: h}), "mac").Run.D().Round(time.Second)
	}
	if got := at(1.5); got != 10*time.Minute {
		t.Errorf("uses fewer than it gets: %s", got)
	}
	if got := at(8); got != 20*time.Minute {
		t.Errorf("uses all it asks for: %s", got)
	}
	if got := at(0); got != 14*time.Minute+9*time.Second {
		t.Errorf("unknown: %s", got)
	}
}
