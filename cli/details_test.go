package main

import (
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
)

func detailedJob() (api.Job, []api.Device) {
	min := func(n float64) api.Duration { return api.Duration(n * float64(time.Minute)) }
	j := api.Job{ID: "j-1", State: api.JobRunning, Device: "pc", Forecast: min(10), Started: time.Now().Add(-time.Minute),
		Spec: api.JobSpec{Project: "web-shop", Name: "api-tests"},
		Comparison: []api.DeviceEstimate{
			{Device: "laptop", Eligible: true, Busy: true, Run: min(12)},
			{Device: "pc", Eligible: true, Run: min(10)},
			{Device: "box", Eligible: true, Wake: min(1), Run: min(10), BasisCode: &api.Reason{Code: api.ReasonCodeNoHistory}},
			{Device: "mac", Reason: "too little memory", Run: min(15)},
			{Device: "vps", Reason: "avoided"},
		}}
	d := api.Device{Name: "pc", Online: true, Roles: []api.Role{api.RoleAgent}, Running: []string{"j-1"}}
	d.Load.Jobs = map[string]api.JobUsage{"j-1": {CPUs: 2.84, Memory: 3 * api.GiB, CPULimit: 6, MemoryLimit: 8 * api.GiB}}
	return j, []api.Device{d}
}

func TestComparisonAndUsage(t *testing.T) {
	j, devices := detailedJob()
	if got := usageText(j, devices); got != "2.8 of 6 cores, 3.0 GiB of 8.0 GiB" {
		t.Fatalf("usage %q", got)
	}
	want := []comparisonLine{
		{"pc", "expected 10m00s", ""}, {"laptop", "about 12m00s", "was busy"}, {"box", "no history", "was asleep"},
		{"mac", "about 15m00s", "too little memory"}, {"vps", "no history", "avoided"},
	}
	for i, l := range comparison(j) {
		if l != want[i] {
			t.Errorf("line %d: %+v, want %+v", i, l, want[i])
		}
	}
	j.State, j.Timings = api.JobSucceeded, &api.Timings{Run: api.Duration(9 * time.Minute)}
	if l := comparison(j)[0]; l.Time != "took 9m00s" || usageText(j, devices) != "" {
		t.Fatalf("finished: %+v, usage %q", l, usageText(j, devices))
	}
	// Older hubs and agents send neither.
	if len(comparison(api.Job{ID: "j-2"})) != 0 || usageText(api.Job{ID: "j-2", Device: "pc"}, devices) != "" {
		t.Fatal("details of a job nobody described")
	}
}

func TestTopShowsDetailsOnlyWhenAsked(t *testing.T) {
	j, devices := detailedJob()
	m := newTopModel(&fakeTop{})
	next, _ := m.Update(dataMsg(topData{At: time.Now(), Devices: devices, Jobs: []api.Job{j}}))
	m = next.(topModel)
	if s := m.render(); strings.Contains(s, "uses now") {
		t.Fatalf("details are open from the start:\n%s", s)
	}
	m = press(t, m, "d")
	for _, w := range []string{"DETAILS j-1", "2.8 of 6 cores", "about 12m00s", "was busy", "too little memory"} {
		if s := m.render(); !strings.Contains(s, w) {
			t.Errorf("no %q in:\n%s", w, s)
		}
	}
	if s := press(t, m, "d").render(); strings.Contains(s, "DETAILS") {
		t.Fatalf("still open:\n%s", s)
	}
}
