package forecast

import (
	"fmt"
	"math"
	"math/rand"
	"testing"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
)

// observations makes n runs on a device with 25 values, of which only temperature matters: effect
// is how much longer a run takes one standard deviation above the mean.
func observations(r *rand.Rand, n int, effect, noise float64) []Observation {
	var out []Observation
	for range n {
		o := Observation{Start: map[string]float64{}}
		for i := range 24 {
			o.Start[fmt.Sprintf("noise_%d", i)] = r.NormFloat64()
		}
		x := r.NormFloat64()
		o.Start[api.SensorGPUTemp] = 60 + 8*x
		o.Log = math.Log1p(effect)*x + noise*r.NormFloat64()
		out = append(out, o)
	}
	return out
}

func TestMeaninglessValuesDoNotCount(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	wrong := 0
	const tries = 1000
	for range tries {
		if len(LearnInfluences(observations(r, 20, 0, 0.1))) > 0 {
			wrong++
		}
	}
	if wrong > tries*3/100 {
		t.Fatalf("took noise for an influence in %d of %d tries", wrong, tries)
	}
}

func TestFindsWhatMatters(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	found := 0
	for range 100 {
		in := LearnInfluences(observations(r, 30, 0.15, 0.06))
		if len(in) > 0 && in[0].Sensor == api.SensorGPUTemp && in[0].Effect > 0.08 && in[0].Effect < 0.2 {
			found++
		}
	}
	if found < 95 {
		t.Fatalf("found it in %d of 100 tries", found)
	}
	if in := LearnInfluences(observations(r, influenceRuns-1, 0.5, 0)); in != nil {
		t.Fatalf("too few runs: %+v", in)
	}
}

func TestConditionStaysReasonable(t *testing.T) {
	in := []api.Influence{{Sensor: "a", Effect: 0.1, Mean: 50, Spread: 10}, {Sensor: "b", Effect: 0.9, Mean: 0, Spread: 1}}
	for _, c := range []struct {
		state map[string]float64
		want  float64
	}{
		{nil, 1}, {map[string]float64{"a": 50}, 1}, {map[string]float64{"a": 60}, 1.1},
		{map[string]float64{"b": 1e9}, maxCondition}, {map[string]float64{"b": -1e9}, minCondition},
	} {
		if f := Condition(in, c.state); math.Abs(f-c.want) > 1e-9 {
			t.Errorf("%v: %f, want %f", c.state, f, c.want)
		}
	}
}

func TestEarlyFailureIsNoRunTime(t *testing.T) {
	failed := run("pc", 90e9)
	failed.State = api.JobFailed
	if pc := find(Estimate(Input{Spec: spec(), Devices: []DeviceState{dev("pc", 0)}, History: []store.Run{failed, run("pc", 600e9)}}), "pc"); pc.Run.D() != 600e9 {
		t.Fatalf("%s", pc.Run.D())
	}
	if pc := find(Estimate(Input{Spec: spec(), Devices: []DeviceState{dev("pc", 0)}, History: []store.Run{failed}}), "pc"); pc.Run.D() != 90e9 {
		t.Fatalf("nothing else to go by: %s", pc.Run.D())
	}
}

func TestOtherCoresAreAnotherJob(t *testing.T) {
	old := run("pc", 1000e9)
	old.CPUs = 4
	now := run("pc", 400e9)
	now.CPUs = 9
	s := fourCores()
	s.Resources.CPUs = 9
	at := func(h ...store.Run) float64 {
		return find(Estimate(Input{Spec: s, Devices: []DeviceState{dev("pc", 0)}, History: h}), "pc").Run.D().Seconds()
	}
	if got := at(old); math.Abs(got-667) > 1 {
		t.Errorf("only runs with four cores: %.0f s", got)
	}
	if got := at(now, old, old, old); got != 400 {
		t.Errorf("one run with nine: %.0f s", got)
	}
}
