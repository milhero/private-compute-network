package forecast

import (
	"math"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
)

func samples(solo time.Duration, k float64, loads ...float64) (out []Sample) {
	for i, l := range loads {
		noise := 1 + 0.03*float64(i%3-1)
		out = append(out, Sample{Run: time.Duration(float64(solo) * Factor(k, l) * noise), Load: l})
	}
	return out
}

func TestLearnsHowMuchJobsSlowEachOther(t *testing.T) {
	if k := LearnSlowdown(nil, PriorSlowdown); math.Abs(k-PriorSlowdown) > 0.01 {
		t.Fatalf("without runs %.2f", k)
	}
	// Always in the same company: nothing to learn from.
	if k := LearnSlowdown([][]Sample{samples(time.Minute, 2, 0.5, 0.5, 0.5, 0.5)}, PriorSlowdown); math.Abs(k-PriorSlowdown) > 0.01 {
		t.Fatalf("same company every time %.2f", k)
	}
	for _, want := range []float64{0.1, 1.6} {
		k := LearnSlowdown([][]Sample{
			samples(10*time.Minute, want, 0, 0, 0, 0.4, 0.4, 0.4),
			samples(3*time.Minute, want, 0, 0.8, 0, 0.8, 0.8),
		}, PriorSlowdown)
		if math.Abs(k-want) > 0.2 {
			t.Errorf("learned %.2f, want about %.1f", k, want)
		}
	}
}

func crowded(name string, k float64, active ...Active) DeviceState {
	d := dev(name, 0)
	d.Limits = api.Limits{CPUs: 10}
	d.Slowdown, d.Active = k, active
	return d
}

func fourCores() api.JobSpec {
	s := spec()
	s.Resources.CPUs = 4
	return s
}

func TestSecondJobGoesWhereEverythingIsDoneSoonest(t *testing.T) {
	busy := Active{Forecast: 10 * time.Minute, CPUs: 4}
	h := []store.Run{run("pc", 10*time.Minute), run("mac", 12*time.Minute)}
	best := func(k float64) string {
		return Estimate(Input{Spec: fourCores(), History: h, Devices: []DeviceState{crowded("pc", k, busy), crowded("mac", k)}}).Best
	}
	// Alone the PC wins, and also with another job beside it when that hardly costs anything.
	if b := best(0.1); b != "pc" {
		t.Errorf("jobs that do not disturb each other: %s", b)
	}
	if b := best(1.0); b != "mac" {
		t.Errorf("jobs that slow each other down: %s", b)
	}
}

func TestBesideCountsBothSides(t *testing.T) {
	d := crowded("pc", 1, Active{Forecast: 10 * time.Minute, CPUs: 5})
	s := fourCores()
	s.Resources.CPUs = 5
	pc := find(Estimate(Input{Spec: s, Devices: []DeviceState{d}, History: []store.Run{run("pc", 4*time.Minute)}}), "pc")
	if pc.Busy || pc.Run.D() != 6*time.Minute || pc.Slows.D() != 3*time.Minute {
		t.Fatalf("run %s slows %s busy %v", pc.Run.D(), pc.Slows.D(), pc.Busy)
	}
	// Beside a job that is almost done it soon runs alone.
	d.Active[0].Elapsed = 9 * time.Minute
	pc = find(Estimate(Input{Spec: s, Devices: []DeviceState{d}, History: []store.Run{run("pc", 4*time.Minute)}}), "pc")
	if pc.Run.D() > 5*time.Minute {
		t.Fatalf("slowed for longer than the other runs: %s", pc.Run.D())
	}
}

func TestWaitsWhenTogetherTakesLonger(t *testing.T) {
	d := crowded("pc", 2, Active{Forecast: 4 * time.Minute, CPUs: 10})
	s := fourCores()
	s.Resources.CPUs = 10
	pc := find(Estimate(Input{Spec: s, Devices: []DeviceState{d}, History: []store.Run{run("pc", 4*time.Minute)}}), "pc")
	if !pc.Busy || pc.Finish.D() != 8*time.Minute {
		t.Fatalf("busy %v finish %s", pc.Busy, pc.Finish.D())
	}
	// Unless a person wants it started at once.
	d.Now = true
	pc = find(Estimate(Input{Spec: s, Devices: []DeviceState{d}, History: []store.Run{run("pc", 4*time.Minute)}}), "pc")
	if pc.Busy || pc.Wait != 0 {
		t.Fatalf("busy %v wait %s", pc.Busy, pc.Wait.D())
	}
}

func TestOwnJobsAreNotForeignLoad(t *testing.T) {
	d := crowded("pc", 0)
	d.Load = api.Load{CPUPercent: 90, Cores: 10, Jobs: map[string]api.JobUsage{"j-1": {CPUs: 8}}}
	if p := foreignLoad(d); math.Abs(p-10) > 0.01 {
		t.Fatalf("%.1f", p)
	}
}
