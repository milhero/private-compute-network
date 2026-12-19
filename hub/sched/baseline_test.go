package sched

import (
	"bytes"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
)

// baselineEnv is a hub with a server tagged vps that ran the job three times in 100 s, and a PC.
func baselineEnv(t *testing.T, server func(*api.Heartbeat)) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "hub.db"), bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	now := time.Now()
	st.Now = func() time.Time { return now }
	st.Enroll("vps", store.Grant{Roles: []api.Role{api.RoleAgent}, Tags: []string{api.TagVPS}})
	hb := api.Heartbeat{Arch: "amd64", Isolated: true, Limits: api.Limits{MaxJobs: 1, CPUs: 4, Memory: 8 * api.GiB}}
	st.ApplyHeartbeat("vps", hb)
	for range 3 {
		j, _ := st.CreateJob(api.SubmitRequest{Spec: spec(nil)}, "vps")
		a, err := st.Assign(j.ID, "vps", 0, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		st.Start(j.ID, "vps", a.LeaseGen)
		if _, err := st.Finish(j.ID, "vps", api.FinishReport{State: api.JobSucceeded, LeaseGen: a.LeaseGen,
			Timings: api.Timings{Run: api.Duration(100 * time.Second)}}); err != nil {
			t.Fatal(err)
		}
	}
	if server != nil {
		server(&hb)
		st.ApplyHeartbeat("vps", hb)
	}
	st.RegisterDevice("pc", []api.Role{api.RoleAgent})
	st.ApplyHeartbeat("pc", api.Heartbeat{Arch: "amd64", Isolated: true, Limits: api.Limits{MaxJobs: 1, CPUs: 16, Memory: 32 * api.GiB, GPU: true}})
	return st
}

func spec(mod func(*api.JobSpec)) api.JobSpec {
	s := api.JobSpec{Project: "p", Name: "tests", Run: "true"}
	s.ApplyDefaults()
	if mod != nil {
		mod(&s)
	}
	return s
}

// assignOne submits a job, runs one scheduler pass and returns the job as stored.
func assignOne(t *testing.T, st *store.Store, s api.JobSpec, pinned string) store.JobRow {
	t.Helper()
	j, err := st.CreateJob(api.SubmitRequest{Spec: s, Device: pinned}, "vps")
	if err != nil {
		t.Fatal(err)
	}
	New(st, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).Pass()
	row, err := st.JobRow(j.ID)
	if err != nil {
		t.Fatal(err)
	}
	if row.State != api.JobAssigned {
		t.Fatalf("job not assigned: %s %s", row.State, row.Waiting)
	}
	return row
}

func TestBaselineIgnoresAvailability(t *testing.T) {
	st := baselineEnv(t, nil)
	if err := st.SetPause("vps", api.PauseNow); err != nil {
		t.Fatal(err)
	}
	st.Now = func() time.Time { return time.Now().Add(time.Hour) } // the server's heartbeat is old: offline
	st.ApplyHeartbeat("pc", api.Heartbeat{Arch: "amd64", Isolated: true, Limits: api.Limits{MaxJobs: 1, CPUs: 16, Memory: 32 * api.GiB}})
	row := assignOne(t, st, spec(nil), "")
	if row.Device != "pc" || row.Baseline != 100*time.Second {
		t.Fatalf("device %s baseline %s", row.Device, row.Baseline)
	}
}

func TestBaselineIgnoresAvoidTags(t *testing.T) {
	st := baselineEnv(t, nil)
	row := assignOne(t, st, spec(func(s *api.JobSpec) { s.AvoidTags = []string{api.TagVPS} }), "")
	if row.Device != "pc" || row.Baseline != 100*time.Second {
		t.Fatalf("device %s baseline %s", row.Device, row.Baseline)
	}
}

func TestNoBaselineWhenServerCannotRun(t *testing.T) {
	st := baselineEnv(t, nil)
	row := assignOne(t, st, spec(func(s *api.JobSpec) { s.Resources.GPU = true }), "")
	if row.Device != "pc" || row.Baseline != 0 {
		t.Fatalf("device %s baseline %s", row.Device, row.Baseline)
	}
}

func TestNoBaselineOnServer(t *testing.T) {
	st := baselineEnv(t, nil)
	row := assignOne(t, st, spec(nil), "vps")
	if row.Device != "vps" || row.Baseline != 0 {
		t.Fatalf("device %s baseline %s", row.Device, row.Baseline)
	}
}

func TestBaselinePicksFastestServer(t *testing.T) {
	devices := []api.Device{
		dev("vps-a", func(d *api.Device) { d.Tags = []string{api.TagVPS}; d.Score = 100 }),
		dev("vps-b", func(d *api.Device) { d.Tags = []string{api.TagVPS}; d.Score = 200 }),
		dev("pc", func(d *api.Device) { d.Score = 400 }),
	}
	history := []store.Run{{Device: "pc", State: api.JobSucceeded, Timings: api.Timings{Run: api.Duration(50 * time.Second)}}}
	got, ok := baselineRun(job(nil), devices, history, api.TagVPS)
	if !ok || got != 100*time.Second {
		t.Fatalf("baseline %s %v", got, ok)
	}
}

// Without runs to go by, the run time is a guess for the kind of job; a guess stored as the
// baseline would count as time saved or lost.
func TestNoBaselineWithoutHistory(t *testing.T) {
	devices := []api.Device{
		dev("vps", func(d *api.Device) { d.Tags = []string{api.TagVPS}; d.Score = 100 }),
		dev("pc", func(d *api.Device) { d.Score = 400 }),
	}
	if got, ok := baselineRun(job(nil), devices, nil, api.TagVPS); ok {
		t.Fatalf("baseline %s from no history", got)
	}
	// Runs elsewhere that cannot be converted, because the server has no benchmark, are no basis.
	devices[0].Score = 0
	history := []store.Run{{Device: "pc", State: api.JobSucceeded, Timings: api.Timings{Run: api.Duration(50 * time.Second)}}}
	if got, ok := baselineRun(job(nil), devices, history, api.TagVPS); ok {
		t.Fatalf("baseline %s without a server benchmark", got)
	}
}
