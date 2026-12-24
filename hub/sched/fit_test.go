package sched

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
)

// asksMuch is a job like many: somebody wrote down generous numbers once, and it uses far less.
func asksMuch(name string) api.JobSpec {
	return refSpec(name, func(s *api.JobSpec) {
		s.Resources = api.Resources{CPUs: 4, Memory: 6 * api.GiB}
		s.Services = map[string]api.Service{"db": {Image: "mariadb:10.11", Memory: 2 * api.GiB}}
		s.AvoidTags = []string{api.TagVPS}
	})
}

// measuredRun finishes one run of a job on a device that was seen using some cores and memory.
func (r *reference) measuredRun(t *testing.T, spec api.JobSpec, device string, took time.Duration, state api.JobState, uses api.JobUsage) {
	t.Helper()
	j := r.waiting(t, spec)
	a, err := r.st.Assign(j.ID, device, 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.st.Start(j.ID, device, a.LeaseGen)
	hb := r.beats[device]
	hb.Running, hb.Load.Jobs = map[string]int64{j.ID: a.LeaseGen}, map[string]api.JobUsage{j.ID: uses}
	r.st.ApplyHeartbeat(device, hb)
	r.now = r.now.Add(took)
	if _, err := r.st.Finish(j.ID, device, api.FinishReport{State: state, LeaseGen: a.LeaseGen, Timings: api.Timings{Run: api.Duration(took)}}); err != nil {
		t.Fatal(err)
	}
	r.beat("mac", "pc", "vps")
}

// fill keeps the PC busy with a long job that asks for almost all of its cores.
func (r *reference) fill(t *testing.T) string {
	t.Helper()
	long := refSpec("long", func(s *api.JobSpec) { s.Resources = api.Resources{CPUs: 10, Memory: 14 * api.GiB} })
	j := r.waiting(t, long)
	r.step(t)
	if d := r.device(t, j.ID); d != "pc" {
		t.Fatalf("the long job runs on %q", d)
	}
	return j.ID
}

func (r *reference) outlook(t *testing.T, id string) Outlook {
	t.Helper()
	row, err := r.st.JobRow(id)
	if err != nil {
		t.Fatal(err)
	}
	return New(r.st, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).Outlook()(row)
}

// Jobs used to wait for a busy PC for as long as its job took, while a Mac that could have run them did
// nothing: what they asked for counted, not what they use.
func TestSmallJobsDoNotWaitForABusyDevice(t *testing.T) {
	uses := api.JobUsage{CPUs: 1.4, Memory: 1900 * api.MiB}
	r := newReference(t)
	r.fill(t)
	unknown := r.waiting(t, asksMuch("api"))
	r.step(t)
	if d := r.device(t, unknown.ID); d != "" {
		t.Fatalf("nobody knows yet that it needs less, but it runs on %s", d)
	}
	if o := r.outlook(t, unknown.ID); o.Waiting == nil || o.Waiting.Code != api.ReasonCodeBusy || o.Device != "pc" {
		t.Fatalf("it waits for the PC, not because the server is left out: %+v on %q", o.Waiting, o.Device)
	}

	// One run is enough to know better.
	r = newReference(t)
	r.measuredRun(t, asksMuch("api"), "pc", 13*time.Minute, api.JobSucceeded, uses)
	r.fill(t)
	j := r.waiting(t, asksMuch("api"))
	r.step(t)
	if d := r.device(t, j.ID); d != "mac" {
		t.Fatalf("runs on %q: %+v", d, r.outlook(t, j.ID))
	}
	if u := r.outlook(t, j.ID).Uses; u == nil || u.CPUs != 2.8 || u.Memory != 3800*api.MiB {
		t.Fatalf("plans with %+v, not with twice what one run used", u)
	}
	row, _ := r.st.JobRow(j.ID)
	mac, _ := r.st.Device("mac")
	if got := Leased(row, mac).Resources; got.CPUs != 4 || got.Memory != 4*api.GiB {
		t.Fatalf("gets %+v", got)
	}
	for _, e := range row.Comparison {
		if e.Device == "mac" && (e.Memory != 4*api.GiB || e.CPUs != 0) {
			t.Fatalf("does not say that it gets less: %+v", e)
		}
	}
}

func TestARunThatFailedDoesNotShowWhatAJobNeeds(t *testing.T) {
	r := newReference(t)
	r.measuredRun(t, asksMuch("api"), "pc", time.Minute, api.JobFailed, api.JobUsage{CPUs: 1, Memory: 300 * api.MiB})
	r.fill(t)
	j := r.waiting(t, asksMuch("api"))
	r.step(t)
	if d := r.device(t, j.ID); d != "" {
		t.Fatalf("runs on %s", d)
	}
}

// Fewer cores than a job asks for make it slower, which counts, but do not rule a device out.
func TestADeviceWithFewerCoresStillCounts(t *testing.T) {
	wide := refSpec("wide", func(s *api.JobSpec) { s.Resources.CPUs = 10 })
	r := newReference(t)
	first := r.waiting(t, wide)
	r.step(t)
	if d := r.device(t, first.ID); d != "pc" {
		t.Fatalf("the first run belongs where it gets all cores, not on %q", d)
	}
	second := r.waiting(t, wide)
	r.step(t)
	if d := r.device(t, second.ID); d != "mac" {
		t.Fatalf("the second waits although the Mac is free: %q", d)
	}
	row, _ := r.st.JobRow(second.ID)
	mac, _ := r.st.Device("mac")
	if got := Leased(row, mac).Resources.CPUs; got != 5 {
		t.Fatalf("gets %g cores of 5", got)
	}
}

// Where less memory was not enough after all, the job and those after it get all they ask for.
func TestAJobThatRanOutOfMemoryGetsAllOfIt(t *testing.T) {
	uses := api.JobUsage{CPUs: 1.4, Memory: 1900 * api.MiB}
	r := newReference(t)
	for range 3 {
		r.measuredRun(t, asksMuch("api"), "pc", 13*time.Minute, api.JobSucceeded, uses)
	}
	full := func() {
		hb := r.beats["pc"]
		hb.Load.CPUPercent = 100
		r.st.ApplyHeartbeat("pc", hb)
	}
	r.fill(t)
	full()
	j := r.waiting(t, asksMuch("api"))
	r.step(t)
	row, _ := r.st.JobRow(j.ID)
	if row.Device != "mac" {
		t.Fatalf("runs on %q", row.Device)
	}
	r.st.Start(j.ID, "mac", row.LeaseGen)
	if _, err := r.st.HandBack(j.ID, "mac", row.LeaseGen, 8*api.GiB, "ran out of memory"); err != nil {
		t.Fatal(err)
	}
	r.beat("mac", "vps")
	r.step(t)
	if d := r.device(t, j.ID); d != "" {
		t.Fatalf("runs on %s again", d)
	}
	if o := r.outlook(t, j.ID); o.Device != "pc" {
		t.Fatalf("waits for %q: %+v", o.Device, o.Waiting)
	}
	r.beat("pc")
	r.step(t)
	row, _ = r.st.JobRow(j.ID)
	if row.Device != "pc" {
		t.Fatalf("runs on %q, not where it gets everything", row.Device)
	}
	r.st.Start(j.ID, "pc", row.LeaseGen)
	r.st.Finish(j.ID, "pc", api.FinishReport{State: api.JobSucceeded, LeaseGen: row.LeaseGen, Timings: api.Timings{Run: api.Duration(13 * time.Minute)}})
	full()
	next := r.waiting(t, asksMuch("api"))
	r.step(t)
	if d := r.device(t, next.ID); d != "" {
		t.Fatalf("the next one is sent to %s and fails there again", d)
	}
}

func TestLearnsMemoryFromTheFirstRun(t *testing.T) {
	spec := job(func(s *api.JobSpec) { s.Resources.Memory = 8 * api.GiB }).Spec
	ok := func(m api.Bytes) store.Run { return store.Run{State: api.JobSucceeded, PeakMemory: m} }
	bad := store.Run{State: api.JobFailed, PeakMemory: 4 * api.GiB}
	short := store.Run{State: api.JobFailed, PeakMemory: 2 * api.GiB, NeedsMemory: 6 * api.GiB}
	for name, c := range map[string]struct {
		runs []store.Run
		want float64 // GiB
	}{
		"none":             {nil, 8},
		"one":              {[]store.Run{ok(api.GiB)}, 2},
		"two":              {[]store.Run{ok(api.GiB), ok(api.GiB)}, 1.6},
		"three":            {[]store.Run{ok(api.GiB), ok(api.GiB), ok(api.GiB)}, 1.3},
		"failed ones":      {[]store.Run{ok(api.GiB), bad, bad, bad}, 2},
		"only failed ones": {[]store.Run{bad, bad, bad}, 5.2},
		"too few of them":  {[]store.Run{bad, bad}, 8},
		"less was too little, and then its tests failed": {[]store.Run{short, ok(api.GiB), ok(api.GiB), ok(api.GiB)}, 6},
	} {
		if got := float64(expectedMemory(spec, c.runs)) / float64(api.GiB); got < c.want-0.01 || got > c.want+0.01 {
			t.Errorf("%s: %.2f GiB, want %.2f", name, got, c.want)
		}
	}
}

func TestSaysWhenADeviceIsFreeAgain(t *testing.T) {
	r := newReference(t)
	s := New(r.st, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	devices, _ := r.st.Devices()
	if until := s.BusyUntil(devices); len(until) != 0 {
		t.Fatalf("nothing runs: %v", until)
	}
	r.fill(t)
	if until := s.BusyUntil(devices); len(until) != 0 {
		t.Fatalf("there is room for a small one: %v", until)
	}
	hb := r.beats["pc"]
	hb.Load.CPUPercent = 97
	r.st.ApplyHeartbeat("pc", hb)
	devices, _ = r.st.Devices()
	if until := s.BusyUntil(devices); len(until) != 1 || until["pc"].Sub(r.now) != 10*time.Minute {
		t.Fatalf("the PC is full for ten minutes: %v", until)
	}
}

// How many jobs run side by side may be fixed. What they need is still what earlier runs used, not a guess.
func TestAFixedNumberOfJobsCountsWhatTheyUse(t *testing.T) {
	r := newReference(t)
	spec := refSpec("guessed", func(s *api.JobSpec) { s.Resources = api.Resources{CPUs: 11, Memory: 20 * api.GiB} })
	r.only(t, 2)
	r.started(t, spec)
	guess := r.waiting(t, spec)
	r.step(t)
	if d := r.device(t, guess.ID); d != "" {
		t.Fatalf("started on %s, and nobody knows yet that they fit beside each other", d)
	}

	r = newReference(t)
	for range 3 {
		r.measuredRun(t, spec, "pc", 5*time.Minute, api.JobSucceeded, api.JobUsage{CPUs: 2, Memory: 2 * api.GiB})
	}
	r.only(t, 2)
	r.started(t, spec)
	r.started(t, spec)
	third := r.waiting(t, spec)
	r.step(t)
	if d := r.device(t, third.ID); d != "" {
		t.Errorf("a third job started on %s, which takes two", d)
	}
}
