package sched

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// only leaves the PC to run jobs, with a fixed number of them side by side; 0 for as many as fit.
func (r *reference) only(t *testing.T, slots int) {
	t.Helper()
	r.st.SetPause("mac", api.PauseAfterJob)
	r.st.SetPause("vps", api.PauseAfterJob)
	if slots > 0 {
		hb := r.beats["pc"]
		hb.Limits.MaxJobs, hb.Limits.AutoJobs = slots, false
		r.beats["pc"] = hb
	}
	r.beat("mac", "pc", "vps")
}

// known makes a job that takes minutes and uses cores and memory known on the PC.
func (r *reference) known(t *testing.T, name string, minutes int, uses api.JobUsage) api.JobSpec {
	t.Helper()
	spec := refSpec(name, func(s *api.JobSpec) {
		s.Resources = api.Resources{CPUs: max(1, uses.CPUs), Memory: 2 * uses.Memory}
		s.Timeout = api.Duration(2 * time.Hour)
	})
	for range 3 {
		r.measuredRun(t, spec, "pc", time.Duration(minutes)*time.Minute, api.JobSucceeded, uses)
	}
	return spec
}

func (r *reference) turn(t *testing.T, id string) (wait, finish time.Duration) {
	t.Helper()
	o := r.outlook(t, id)
	if o.Waiting == nil || o.Waiting.Code != api.ReasonCodeBusy || o.Device != "pc" {
		t.Fatalf("waits for %q: %+v", o.Device, o.Waiting)
	}
	e := o.Estimates[0]
	return e.Wait.D().Round(time.Minute), e.Finish.D().Round(time.Minute)
}

// started submits a job that the PC takes at once.
func (r *reference) started(t *testing.T, spec api.JobSpec) {
	t.Helper()
	j := r.waiting(t, spec)
	r.step(t)
	row, err := r.st.JobRow(j.ID)
	if err != nil || row.Device != "pc" {
		t.Fatalf("%s runs on %q: %v", spec.Name, row.Device, err)
	}
	r.st.Start(j.ID, "pc", row.LeaseGen)
}

func said(t *testing.T, what string, wait, finish, wantWait, wantFinish time.Duration) {
	t.Helper()
	if wait != wantWait*time.Minute || finish != wantFinish*time.Minute {
		t.Errorf("%s: starts in %s, done in %s, want %dm and %dm", what, wait, finish, wantWait, wantFinish)
	}
}

// Every waiting job used to be told the slot that is free next, as if there were no others before it.
func TestAWaitingJobCountsThoseBeforeIt(t *testing.T) {
	light := api.JobUsage{CPUs: 0.1, Memory: api.GiB} // slows nothing down
	r := newReference(t)
	short, long, spec := r.known(t, "short", 3, light), r.known(t, "long", 30, light), r.known(t, "tests", 6, light)
	r.only(t, 2)
	r.started(t, short)
	r.started(t, long)
	first, second, third := r.waiting(t, spec), r.waiting(t, spec), r.waiting(t, spec)
	r.step(t)
	for _, c := range []struct {
		name         string
		id           string
		wait, finish time.Duration
	}{{"first", first.ID, 3, 9}, {"second", second.ID, 9, 15}, {"third", third.ID, 15, 21}} {
		wait, finish := r.turn(t, c.id)
		said(t, c.name, wait, finish, c.wait, c.finish)
	}
	s := New(r.st, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	est, err := s.Estimate(api.EstimateRequest{Spec: spec})
	if err != nil {
		t.Fatal(err)
	}
	said(t, "one more", est.Devices[0].Wait.D().Round(time.Minute), est.Devices[0].Finish.D().Round(time.Minute), 21, 27)
	devices, _ := r.st.Devices()
	if at := s.BusyUntil(devices)["pc"].Sub(r.now).Round(time.Minute); at != 21*time.Minute {
		t.Errorf("the PC has room for another one in %s", at)
	}
}

// A large job does not fit once the first of several small ones has ended.
func TestAWaitingJobCountsUntilItFits(t *testing.T) {
	r := newReference(t)
	small := api.JobUsage{CPUs: 2, Memory: api.GiB}
	three, eight := r.known(t, "three", 3, small), r.known(t, "eight", 8, small)
	large := r.known(t, "large", 10, api.JobUsage{CPUs: 9.1, Memory: 10 * api.GiB})
	r.only(t, 0)
	r.started(t, three)
	r.started(t, eight)
	r.started(t, eight)
	j := r.waiting(t, large)
	r.step(t)
	if wait, _ := r.turn(t, j.ID); wait < 8*time.Minute || wait > 10*time.Minute {
		t.Errorf("fits once both long ones are done, not in %s", wait)
	}
}

// Small jobs that keep coming would otherwise take each place that becomes free, and a large one starves.
func TestALargeJobGetsItsTurn(t *testing.T) {
	r := newReference(t)
	small := api.JobUsage{CPUs: 2, Memory: api.GiB}
	forty, one := r.known(t, "forty", 40, small), r.known(t, "one", 1, small)
	large := r.known(t, "large", 10, api.JobUsage{CPUs: 10.5, Memory: 10 * api.GiB})
	r.only(t, 0)
	r.started(t, forty)
	big := r.waiting(t, large)
	r.now = r.now.Add(BusyHold - 2*time.Second)
	r.beat("pc")
	young := r.waiting(t, forty)
	r.step(t)
	if d := r.device(t, young.ID); d != "pc" {
		t.Fatalf("there is room, and the large one has not waited for long: %q", d)
	}
	r.now = r.now.Add(time.Second)
	late, brief := r.waiting(t, forty), r.waiting(t, one)
	r.step(t)
	if d := r.device(t, late.ID); d != "" {
		t.Errorf("a job that puts the large one off started on %s", d)
	}
	if d := r.device(t, brief.ID); d != "pc" {
		t.Errorf("a job that is done before does not start: %+v", r.outlook(t, brief.ID).Waiting)
	}
	wait, _ := r.turn(t, big.ID)
	if behind, _ := r.turn(t, late.ID); behind <= wait {
		t.Errorf("the one behind is told %s, the large one %s", behind, wait)
	}
}
