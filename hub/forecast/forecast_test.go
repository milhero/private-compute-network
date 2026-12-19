package forecast

import (
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
)

func run(device string, d time.Duration) store.Run {
	return store.Run{Device: device, State: api.JobSucceeded, Timings: api.Timings{Run: api.Duration(d)}}
}

func dev(name string, score float64, tags ...string) DeviceState {
	return DeviceState{Device: api.Device{Name: name, Score: score, Tags: tags, Online: true}}
}

func spec() api.JobSpec {
	return api.JobSpec{Project: "p", Name: "test", Kind: api.KindTest, Timeout: api.Duration(30 * time.Minute)}
}

func find(e api.Estimate, name string) api.DeviceEstimate {
	for _, d := range e.Devices {
		if d.Device == name {
			return d
		}
	}
	return api.DeviceEstimate{}
}

func TestOwnHistoryWeighsNewerRuns(t *testing.T) {
	// Newest first: the job got faster recently.
	h := []store.Run{run("pc", 2*time.Minute), run("pc", 2*time.Minute), run("pc", 2*time.Minute), run("pc", 9*time.Minute), run("pc", 9*time.Minute)}
	e := Estimate(Input{Spec: spec(), Devices: []DeviceState{dev("pc", 0)}, History: h})
	pc := find(e, "pc")
	if pc.Run.D() != 2*time.Minute || pc.Confidence != api.ConfidenceHigh {
		t.Fatalf("run %s confidence %s", pc.Run.D(), pc.Confidence)
	}
	if pc.High.D() < 2*time.Minute || pc.Low.D() > pc.Run.D() {
		t.Fatalf("range %s..%s", pc.Low.D(), pc.High.D())
	}
}

func TestConvertsByBenchmark(t *testing.T) {
	h := []store.Run{run("vps", 10*time.Minute), run("vps", 10*time.Minute)}
	e := Estimate(Input{Spec: spec(), Devices: []DeviceState{dev("vps", 500, api.TagVPS), dev("pc", 1000), dev("old", 0)}, History: h})
	if pc := find(e, "pc"); pc.Run.D() != 5*time.Minute || pc.Confidence != api.ConfidenceMedium {
		t.Fatalf("pc %s %s", pc.Run.D(), pc.Confidence)
	}
	// A device without a score gets the default, not a division by zero.
	if old := find(e, "old"); old.Run.D() != 10*time.Minute || old.Confidence != api.ConfidenceLow {
		t.Fatalf("old %s %s", old.Run.D(), old.Confidence)
	}
	if e.Best != "pc" {
		t.Fatalf("best %s", e.Best)
	}
}

func TestDefaultsAndIgnoredRuns(t *testing.T) {
	h := []store.Run{run("pc", 200*time.Millisecond)}
	e := Estimate(Input{Spec: spec(), Devices: []DeviceState{dev("pc", 1)}, History: h})
	if pc := find(e, "pc"); pc.Run.D() != 10*time.Minute || pc.Confidence != api.ConfidenceLow {
		t.Fatalf("pc %s %s %s", pc.Run.D(), pc.Confidence, pc.Basis)
	}
	s := spec()
	s.Timeout = api.Duration(3 * time.Minute)
	if pc := find(Estimate(Input{Spec: s, Devices: []DeviceState{dev("pc", 1)}}), "pc"); pc.Run.D() != 3*time.Minute {
		t.Fatalf("default above timeout: %s", pc.Run.D())
	}
}

func TestPrefersNonServerWhenClose(t *testing.T) {
	h := []store.Run{run("vps", 100*time.Second), run("pc", 105*time.Second)}
	e := Estimate(Input{Spec: spec(), Devices: []DeviceState{dev("vps", 0, api.TagVPS), dev("pc", 0)}, History: h})
	if e.Best != "pc" {
		t.Fatalf("best %s: %+v", e.Best, e.Devices)
	}
	h = []store.Run{run("vps", 60*time.Second), run("pc", 105*time.Second)}
	if e := Estimate(Input{Spec: spec(), Devices: []DeviceState{dev("vps", 0, api.TagVPS), dev("pc", 0)}, History: h}); e.Best != "vps" {
		t.Fatalf("clearly faster server not chosen: %s", e.Best)
	}
}

func TestBusyDeviceWaitAndOverrun(t *testing.T) {
	d := dev("pc", 0)
	d.Busy = true
	d.Active = []Active{{Forecast: 5 * time.Minute, Elapsed: 2 * time.Minute}}
	e := Estimate(Input{Spec: spec(), Devices: []DeviceState{d}, History: []store.Run{run("pc", time.Minute)}})
	if w := find(e, "pc").Wait.D(); w != 3*time.Minute {
		t.Fatalf("wait %s", w)
	}
	// Overran by far: wait is a quarter of the elapsed time, not zero.
	d.Active = []Active{{Forecast: 5 * time.Minute, Elapsed: 40 * time.Minute}}
	e = Estimate(Input{Spec: spec(), Devices: []DeviceState{d}, History: []store.Run{run("pc", time.Minute)}})
	if w := find(e, "pc").Wait.D(); w != 10*time.Minute {
		t.Fatalf("overrun wait %s", w)
	}
}

func TestExcludedDevicesKeepTheirReason(t *testing.T) {
	off := dev("mac", 0)
	off.Reason = api.NewReason(api.ReasonCodeOffline)
	e := Estimate(Input{Spec: spec(), Devices: []DeviceState{off, dev("pc", 0)}})
	if e.Devices[0].Device != "pc" || e.Devices[1].Reason != "offline" || e.Devices[1].Eligible {
		t.Fatalf("%+v", e.Devices)
	}
	if e := Estimate(Input{Spec: spec(), Devices: []DeviceState{off}}); e.Best != "" {
		t.Fatal("best device although none is eligible")
	}
}

func TestTransferAndLoad(t *testing.T) {
	d := dev("pc", 0)
	d.Bandwidth = 1 << 20
	d.Load.CPUPercent = 100
	e := Estimate(Input{Spec: spec(), SnapshotBytes: 30 << 20, Devices: []DeviceState{d}, History: []store.Run{run("pc", 10*time.Minute)}})
	pc := find(e, "pc")
	if pc.TransferIn.D() != 30*time.Second || pc.Run.D() != 15*time.Minute {
		t.Fatalf("in %s run %s", pc.TransferIn.D(), pc.Run.D())
	}
	if pc.Finish.D() != pc.TransferIn.D()+pc.Run.D()+pc.TransferOut.D() {
		t.Fatalf("finish %s", pc.Finish.D())
	}
}

func TestAccuracy(t *testing.T) {
	h := []store.Run{
		{Device: "pc", Timings: api.Timings{Run: api.Duration(100 * time.Second)}, Forecast: 110 * time.Second},
		{Device: "pc", Timings: api.Timings{Run: api.Duration(100 * time.Second)}, Forecast: 80 * time.Second},
		{Device: "pc", Timings: api.Timings{Run: api.Duration(100 * time.Second)}},
	}
	a := Estimate(Input{Spec: spec(), Devices: []DeviceState{dev("pc", 0)}, History: h}).Accuracy
	if a == nil || a.Runs != 2 || a.MedianError < 0.149 || a.MedianError > 0.151 {
		t.Fatalf("%+v", a)
	}
}

func TestBasisCodes(t *testing.T) {
	pc := find(Estimate(Input{Spec: spec(), Devices: []DeviceState{dev("pc", 1)}}), "pc")
	if pc.BasisCode == nil || pc.BasisCode.Code != api.ReasonCodeNoHistory || pc.BasisCode.Args["kind"] != "test" || pc.Basis != "no history, default for test" {
		t.Fatalf("no history: %q %+v", pc.Basis, pc.BasisCode)
	}
	h := []store.Run{run("pc", time.Minute), run("pc", time.Minute), run("pc", time.Minute)}
	pc = find(Estimate(Input{Spec: spec(), Devices: []DeviceState{dev("pc", 1)}, History: h}), "pc")
	if pc.BasisCode.Code != api.ReasonCodeRunsHere || pc.BasisCode.Args["runs"] != "3" || pc.Basis != "3 runs here" {
		t.Fatalf("own runs: %q %+v", pc.Basis, pc.BasisCode)
	}
	busy := dev("pc", 1)
	busy.Load.CPUPercent = 80
	pc = find(Estimate(Input{Spec: spec(), Devices: []DeviceState{busy}, History: h}), "pc")
	if pc.BasisCode.Args["busy_percent"] != "80" || pc.Basis != "3 runs here, 80 % busy" {
		t.Fatalf("busy: %q %+v", pc.Basis, pc.BasisCode)
	}
	off := dev("off", 1)
	off.Reason = api.NewReason(api.ReasonCodeOffline)
	if e := find(Estimate(Input{Spec: spec(), Devices: []DeviceState{off}}), "off"); e.Reason != "offline" || e.ReasonCode.Code != api.ReasonCodeOffline {
		t.Fatalf("reason: %q %+v", e.Reason, e.ReasonCode)
	}
}

// A device that cannot take the job still says how long it would have taken there, for the
// comparison in the apps; without runs to go by it says nothing rather than a default.
func TestLeftOutDevicesKeepTheirRunTime(t *testing.T) {
	left := func(name string, score float64) DeviceState {
		d := dev(name, score)
		d.Reason = api.NewReason(api.ReasonCodeOffline)
		// Its last load is stale and must not stretch the figure.
		d.Load.CPUPercent = 100
		return d
	}
	h := []store.Run{run("pc", 4*time.Minute), run("mac", 6*time.Minute)}
	e := Estimate(Input{Spec: spec(), Devices: []DeviceState{dev("pc", 200), left("mac", 0), left("vps", 100)}, History: h})
	if mac := find(e, "mac"); mac.Eligible || mac.Run.D() != 6*time.Minute || mac.Finish != 0 || mac.Reason != "offline" {
		t.Fatalf("mac %+v", mac)
	}
	if vps := find(e, "vps"); vps.Run.D() != 8*time.Minute || vps.BasisCode.Code != api.ReasonCodeRunsElsewhere {
		t.Fatalf("vps %+v", vps)
	}
	if e.Best != "pc" {
		t.Fatalf("best %q", e.Best)
	}
	e = Estimate(Input{Spec: spec(), Devices: []DeviceState{left("mac", 0)}})
	if mac := find(e, "mac"); mac.Run != 0 || mac.Basis != "" {
		t.Fatalf("without history: %+v", mac)
	}
}
