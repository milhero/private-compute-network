package sched

import (
	"math"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/forecast"
	"github.com/milhero/private-compute-network/hub/store"
)

func TestLearnCrowdFromOverlaps(t *testing.T) {
	at := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	r := func(id, name string, from, minutes float64) store.DeviceRun {
		start := at.Add(time.Duration(from * float64(time.Minute)))
		length := time.Duration(minutes * float64(time.Minute))
		return store.DeviceRun{ID: id, Device: "pc", Project: "p", Name: name, CPUs: 5, Run: length, Start: start, End: start.Add(length)}
	}
	runs := []store.DeviceRun{
		r("a1", "a", 0, 10), r("a2", "a", 20, 10), r("a3", "a", 40, 10),
		// Side by side from start to end: each takes 1.2 times as long.
		r("a4", "a", 60, 12), r("b4", "b", 60, 12),
		r("a5", "a", 80, 12), r("b5", "b", 80, 12),
		r("a6", "a", 100, 12), r("b6", "b", 100, 12),
		r("b1", "b", 120, 10), r("b2", "b", 140, 10), r("b3", "b", 160, 10),
	}
	c := learnCrowd(runs, nil, []api.Device{{Name: "pc", Limits: api.Limits{CPUs: 10}}})
	if c.stretched["a1"] != 1 || math.Abs(c.stretched["a4"]-1.2) > 0.04 {
		t.Fatalf("stretched: %+v", c.stretched)
	}
	if k := c.slowdown["pc"]; math.Abs(k-0.4) > 0.06 {
		t.Fatalf("learned %.2f, want 0.4", k)
	}
	solo := c.solo([]store.Run{{ID: "a4", Device: "pc", Timings: api.Timings{Run: api.Duration(12 * time.Minute)}}}, nil)
	if d := solo[0].Solo; d < 590*time.Second || d > 610*time.Second {
		t.Fatalf("alone %s, want about 10m", d)
	}
	if k := learnCrowd(nil, nil, []api.Device{{Name: "new"}}).slowdown["new"]; k != forecast.PriorSlowdown {
		t.Fatalf("new device %.2f", k)
	}
}

func TestPlansWithTheCoresAJobReallyUses(t *testing.T) {
	var runs []store.DeviceRun
	for i := range 3 {
		m := api.Measures{}
		m.Add(map[string]float64{api.JobCPUs: 2 + float64(i)/2})
		at := time.Date(2026, 12, 19, i, 0, 0, 0, time.UTC)
		runs = append(runs, store.DeviceRun{ID: string(rune('a' + i)), Device: "pc", Project: "p", Name: "n", CPUs: 8, Allowed: 8,
			Run: time.Minute, Start: at, End: at.Add(time.Minute), Measured: &api.JobMeasured{Job: m}})
	}
	devices := []api.Device{{Name: "pc", Limits: api.Limits{CPUs: 10}}}
	asks := api.JobSpec{Project: "p", Name: "n", Resources: api.Resources{CPUs: 8}}
	if u := learnCrowd(runs, nil, devices).cpus(asks); math.Abs(u-3.6) > 0.01 {
		t.Errorf("uses 3 at most plus a margin: %.2f", u)
	}
	if u := learnCrowd(runs[:1], nil, devices).cpus(asks); math.Abs(u-4) > 0.01 {
		t.Errorf("one run counts with twice as much: %.2f", u)
	}
	failed := map[string]bool{"a": true, "b": true, "c": true}
	if u := learnCrowd(runs[:2], failed, devices).cpus(asks); u != 0 {
		t.Errorf("two failed runs are too few: %.2f", u)
	}
	if u := learnCrowd(runs, failed, devices).cpus(asks); math.Abs(u-3.6) > 0.01 {
		t.Errorf("a job that never succeeded is still known after three runs: %.2f", u)
	}
	if u := learnCrowd(runs, map[string]bool{"c": true}, devices).cpus(asks); math.Abs(u-3.75) > 0.01 {
		t.Errorf("a failed run counts beside others that succeeded: %.2f", u)
	}
	starved := runs[0]
	starved.Measured = &api.JobMeasured{Job: runs[0].Measured.Job, Device: api.Measures{api.SensorCPUWait: {N: 1, Mean: 50, Max: 50}}}
	if u := learnCrowd([]store.DeviceRun{starved}, nil, devices).cpus(asks); math.Abs(u-8) > 0.01 {
		t.Errorf("it waited half of the time and wants twice as much: %.2f", u)
	}
	asks.Resources.CPUs = 10
	if u := learnCrowd(runs, nil, devices).cpus(asks); u != 0 {
		t.Errorf("may use more now than it was seen using: %.2f", u)
	}
}
