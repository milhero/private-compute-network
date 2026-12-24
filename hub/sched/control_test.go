package sched

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
)

// waiting submits a job without running a pass.
func (r *reference) waiting(t *testing.T, spec api.JobSpec) api.Job {
	t.Helper()
	r.now = r.now.Add(time.Second) // the queue goes by when jobs came
	j, err := r.st.CreateJob(api.SubmitRequest{Spec: spec}, "cli")
	if err != nil {
		t.Fatal(err)
	}
	return j
}

// step runs a pass and returns the devices it woke.
func (r *reference) step(t *testing.T) (woken []string) {
	t.Helper()
	s := New(r.st, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.WakeDevice = func(name, _ string) { woken = append(woken, name); r.st.MarkWoken(name) }
	if err := s.Pass(); err != nil {
		t.Fatal(err)
	}
	return woken
}

func (r *reference) device(t *testing.T, id string) string {
	t.Helper()
	j, err := r.st.Job(id)
	if err != nil {
		t.Fatal(err)
	}
	return j.Device
}

func (r *reference) current(names ...string) {
	for _, n := range names {
		hb := r.beats[n]
		hb.Features = api.AgentFeatures()
		r.beats[n] = hb
	}
	r.beat(names...)
}

func TestForcedJobStartsWhereNothingElseWould(t *testing.T) {
	forced := api.Placement{Device: "mac", Force: true}
	for _, c := range []struct {
		name string
		set  func(*reference)
		want string
	}{
		{"paused", func(r *reference) { r.st.SetPause("mac", api.PauseAfterJob) }, "mac"},
		{"paused at once", func(r *reference) { r.st.SetPause("mac", api.PauseNow) }, "mac"},
		{"in use", func(r *reference) { r.block("mac", api.ReasonInUse()) }, "mac"},
		{"a game", func(r *reference) { r.block("mac", api.ReasonGaming()) }, "mac"},
		{"disk almost full", func(r *reference) { r.block("mac", api.ReasonDiskLow(1, 2)) }, ""},
		{"no engine", func(r *reference) { r.block("mac", api.ReasonRuntimeDown("container")) }, ""},
	} {
		r := newReference(t)
		r.current("mac")
		c.set(r)
		j := r.waiting(t, refSpec("build", nil))
		if _, err := r.st.Place(j.ID, api.Placement{Device: "mac"}); err != nil {
			t.Fatal(err)
		}
		r.step(t)
		if got := r.device(t, j.ID); got != "" {
			t.Errorf("%s: only assigned, but started on %q", c.name, got)
		}
		if _, err := r.st.Place(j.ID, forced); err != nil {
			t.Fatal(err)
		}
		r.step(t)
		if got := r.device(t, j.ID); got != c.want {
			t.Errorf("%s: forced job is on %q, want %q", c.name, got, c.want)
		}
	}
}

func (r *reference) block(name string, why *api.Reason) {
	hb := r.beats[name]
	hb.Blocked, hb.BlockedReason = why.Text(), why
	r.beats[name] = hb
	r.beat(name)
}

func TestForcedJobRunsBesideOthers(t *testing.T) {
	r := newReference(t)
	r.current("mac")
	first, second := r.waiting(t, refSpec("build", nil)), r.waiting(t, refSpec("build", nil))
	for _, j := range []api.Job{first, second} {
		if _, err := r.st.Place(j.ID, api.Placement{Device: "mac"}); err != nil {
			t.Fatal(err)
		}
	}
	r.step(t)
	if a, b := r.device(t, first.ID), r.device(t, second.ID); a != "mac" || b != "" {
		t.Fatalf("mac runs one job at a time, got %q and %q", a, b)
	}
	r.st.Place(second.ID, api.Placement{Device: "mac", Force: true})
	r.step(t)
	if got := r.device(t, second.ID); got != "mac" {
		t.Fatalf("forced beside the first: %q", got)
	}
}

func TestForcedJobWakesItsDevice(t *testing.T) {
	r := newReference(t)
	r.current("pc")
	off := false
	r.st.SetWake("pc", api.WakeSettings{Auto: &off})
	r.now = r.now.Add(time.Hour)
	r.beat("mac", "vps")
	j := r.waiting(t, refSpec("build", func(s *api.JobSpec) { s.NoWake = true }))
	if woken := r.step(t); len(woken) != 0 || r.device(t, j.ID) == "" {
		t.Fatalf("woke %v for a job that runs elsewhere", woken)
	}
	j = r.waiting(t, refSpec("build", func(s *api.JobSpec) { s.NoWake = true }))
	r.st.Place(j.ID, api.Placement{Device: "pc", Force: true})
	if woken := r.step(t); len(woken) != 1 || woken[0] != "pc" {
		t.Fatalf("woke %v, want pc", woken)
	}
}

func TestJobPutFirstGoesBeforeOthers(t *testing.T) {
	r := newReference(t)
	r.current("mac", "vps", "pc")
	r.st.SetPause("pc", api.PauseAfterJob)
	r.st.SetPause("vps", api.PauseAfterJob)
	running := r.waiting(t, refSpec("build", nil))
	r.step(t)
	if got := r.device(t, running.ID); got != "mac" {
		t.Fatalf("on %q", got)
	}
	a, b, c := r.waiting(t, refSpec("build", nil)), r.waiting(t, refSpec("build", nil)), r.waiting(t, refSpec("build", nil))
	r.st.Place(b.ID, api.Placement{First: true})
	r.now = r.now.Add(time.Second)
	r.st.Place(c.ID, api.Placement{First: true})
	row, _ := r.st.JobRow(running.ID)
	r.st.Start(running.ID, "mac", row.LeaseGen)
	r.step(t)
	for _, want := range []api.Job{c, b, a} {
		row, _ := r.st.JobRow(running.ID)
		if _, err := r.st.Finish(row.ID, "mac", api.FinishReport{State: api.JobSucceeded, LeaseGen: row.LeaseGen}); err != nil {
			t.Fatal(err)
		}
		r.step(t)
		if got := r.device(t, want.ID); got != "mac" {
			t.Fatalf("next is not %s (on %q)", want.ID, got)
		}
		row, _ = r.st.JobRow(want.ID)
		r.st.Start(want.ID, "mac", row.LeaseGen)
		running = want
	}
}

// Small jobs would otherwise fill every gap on the device, and the large one put first would never fit.
func TestDeviceIsKeptFreeForTheJobPutFirst(t *testing.T) {
	large := func(s *api.JobSpec) { s.Resources = api.Resources{CPUs: 11, Memory: 20 * api.GiB} }
	r := newReference(t)
	r.current("mac", "pc", "vps")
	r.st.SetPause("mac", api.PauseAfterJob)
	r.st.SetPause("vps", api.PauseAfterJob)
	small := r.waiting(t, refSpec("small", nil))
	r.step(t)
	big, next := r.waiting(t, refSpec("big", large)), r.waiting(t, refSpec("small", nil))
	r.st.Place(big.ID, api.Placement{First: true})
	r.step(t)
	if a, b, c := r.device(t, small.ID), r.device(t, big.ID), r.device(t, next.ID); a != "pc" || b != "" || c != "" {
		t.Fatalf("small %q, big %q, next %q", a, b, c)
	}
	s := New(r.st, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	row, _ := r.st.JobRow(next.ID)
	if why := s.Outlook()(row).Waiting; why == nil || why.Code != api.ReasonCodeBusy {
		t.Fatalf("the one behind says %+v", why)
	}
}

func TestExtensionLiftsNightlyPause(t *testing.T) {
	r := newReference(t)
	until := r.now.Add(4 * time.Hour)
	if err := r.st.SetExtension("mac", until, "pc"); err != nil {
		t.Fatal(err)
	}
	r.st.SetPause("mac", api.PauseAfterJob) // bedtime
	r.st.SetPause("pc", api.PauseAfterJob)
	r.st.SetPause("vps", api.PauseAfterJob)
	d, _ := r.st.Device("mac")
	if d.Paused != api.PauseOff || d.Extension == nil || d.Extension.Then != api.PauseAfterJob || d.Extension.By != "pc" || !d.Extension.Until.Equal(until) {
		t.Fatalf("%+v %+v", d.Paused, d.Extension)
	}
	j := r.waiting(t, refSpec("build", nil))
	r.step(t)
	if got := r.device(t, j.ID); got != "mac" {
		t.Fatalf("on %q", got)
	}
	r.now = until
	r.beat("mac")
	if d, _ = r.st.Device("mac"); d.Paused != api.PauseAfterJob || d.Extension != nil {
		t.Fatalf("after the time: %q %+v", d.Paused, d.Extension)
	}
	r.st.SetPause("mac", api.PauseOff) // the morning
	if d, _ = r.st.Device("mac"); d.Paused != api.PauseOff {
		t.Fatalf("in the morning: %q", d.Paused)
	}
}

func TestExtensionAndPause(t *testing.T) {
	r := newReference(t)
	until := r.now.Add(time.Hour)
	state := func() (api.PauseMode, bool) {
		d, err := r.st.Device("mac")
		if err != nil {
			t.Fatal(err)
		}
		return d.Paused, d.Extension != nil
	}
	r.st.SetPause("mac", api.PauseNow)
	r.st.SetExtension("mac", until, "")
	if p, e := state(); p != api.PauseOff || !e {
		t.Fatalf("an exception lifts a pause: %q %v", p, e)
	}
	r.st.SetExtension("mac", time.Time{}, "")
	if p, e := state(); p != api.PauseAfterJob || e {
		t.Fatalf("ended early, running jobs may finish: %q %v", p, e)
	}
	r.st.SetExtension("mac", until, "")
	r.st.SetPause("mac", api.PauseNow)
	if p, e := state(); p != api.PauseNow || e {
		t.Fatalf("a pause at once ends it: %q %v", p, e)
	}
	r.st.SetExtension("mac", until, "")
	r.st.SetPause("mac", api.PauseOff)
	if p, e := state(); p != api.PauseOff || !e {
		t.Fatalf("resuming leaves it: %q %v", p, e)
	}
	if err := r.st.SetExtension("nobody", until, ""); err != store.ErrNotFound {
		t.Fatal(err)
	}
}

func TestExtensionAllowsWakingAtNight(t *testing.T) {
	atNight := func(s *api.JobSpec) { s.NoWake, s.WakeExtended = true, true }
	never := func(s *api.JobSpec) { s.NoWake = true }
	for _, c := range []struct {
		name  string
		job   func(*api.JobSpec)
		until time.Duration
		auto  bool
		wakes bool
	}{
		{"no exception", atNight, 0, true, false},
		{"exception", atNight, 3 * time.Hour, true, true},
		{"not wanted at all", never, 3 * time.Hour, true, false},
		{"waking is off", atNight, 3 * time.Hour, false, false},
	} {
		r := newReference(t)
		quiet := api.Duration(24 * time.Hour)
		r.st.SetWake("pc", api.WakeSettings{Auto: &c.auto, PauseFor: &quiet})
		r.now = r.now.Add(time.Hour)
		r.beat("mac", "vps")
		r.st.SetPause("mac", api.PauseAfterJob)
		if c.until > 0 {
			r.st.SetExtension("pc", r.now.Add(c.until), "")
		}
		r.waiting(t, refSpec("tests", c.job))
		if woken := r.step(t); (len(woken) > 0) != c.wakes {
			t.Errorf("%s: woke %v", c.name, woken)
		}
	}
}

func TestWhatForceCannotDo(t *testing.T) {
	able := func(mod func(*api.Device)) api.Device {
		return dev("pc", func(d *api.Device) {
			d.Features = api.AgentFeatures()
			mod(d)
		})
	}
	wake := &api.Wake{}
	for _, c := range []struct {
		name string
		job  func(*api.JobSpec)
		peak api.Bytes
		dev  func(*api.Device)
		want string
	}{
		{"free", nil, 0, func(*api.Device) {}, ""},
		{"off", nil, 0, func(d *api.Device) { d.Online = false }, api.ReasonCodeOffline},
		{"asleep", nil, 0, func(d *api.Device) { d.Online, d.Wake = false, wake }, ""},
		{"asleep and paused", nil, 0, func(d *api.Device) { d.Online, d.Wake, d.Paused = false, wake, api.PauseNow }, ""},
		{"full", nil, 0, func(d *api.Device) { d.Limits.MaxJobs = 1 }, ""},
		{"more cores than it gives", func(s *api.JobSpec) { s.Resources.CPUs = 32 }, 0, func(*api.Device) {}, ""},
		{"more memory than it gives", func(s *api.JobSpec) { s.Resources.Memory = 32 * api.GiB }, 0, func(*api.Device) {}, api.ReasonCodeTooLittleMemory},
		{"needed less so far", func(s *api.JobSpec) { s.Resources.Memory = 32 * api.GiB }, 9 * api.GiB, func(*api.Device) {}, ""},
		{"needed as much", func(s *api.JobSpec) { s.Resources.Memory = 32 * api.GiB }, 15 * api.GiB, func(*api.Device) {}, api.ReasonCodeTooLittleMemory},
		{"another processor", func(s *api.JobSpec) { s.Arch = []string{"arm64"} }, 0, func(*api.Device) {}, api.ReasonCodeArch},
		{"no graphics card", func(s *api.JobSpec) { s.Resources.GPU = true }, 0, func(*api.Device) {}, api.ReasonCodeNoGPU},
		{"not isolated", nil, 0, func(d *api.Device) { d.Isolated = false }, api.ReasonCodeNotIsolated},
		{"another project's", nil, 0, func(d *api.Device) { d.Projects = []string{"q"} }, api.ReasonCodeWrongProject},
		{"old agent, paused", nil, 0, func(d *api.Device) { d.Features, d.Paused = nil, api.PauseNow }, api.ReasonCodeAgentOutdated},
		{"old agent, free", nil, 0, func(d *api.Device) { d.Features = nil }, ""},
	} {
		j := job(c.job)
		j.Peak = c.peak
		got := ""
		if r := placeable(j, able(c.dev), true); r != nil {
			got = r.Code
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// Without force it is enough that the job could run there some day.
	if r := placeable(job(nil), able(func(d *api.Device) { d.Online, d.Paused = false, api.PauseNow }), false); r != nil {
		t.Errorf("waits for its device: %+v", r)
	}
}
