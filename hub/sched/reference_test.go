package sched

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
)

// A network with a MacBook, a desktop PC the hub may wake and a rented
// server limited to its own projects. The tests below pin down where its jobs go, so that work on
// other kinds of networks does not change this one.
type reference struct {
	st    *store.Store
	now   time.Time
	beats map[string]api.Heartbeat
}

func newReference(t *testing.T) *reference {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "hub.db"), bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r := &reference{st: st, now: time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC), beats: map[string]api.Heartbeat{
		"mac": {OS: "darwin", Arch: "arm64", Isolated: true, Score: 2870, Limits: api.Limits{MaxJobs: 1, CPUs: 5, Memory: 4 * api.GiB},
			Load: api.Load{MemFree: 6 * api.GiB, MemTotal: 16 * api.GiB}},
		"pc": {OS: "linux", Arch: "amd64", Isolated: true, Score: 2165, Limits: api.Limits{MaxJobs: 11, AutoJobs: true, CPUs: 11, Memory: 25 * api.GiB, GPU: true},
			Load: api.Load{MemFree: 26 * api.GiB, MemTotal: 27 * api.GiB}},
		"vps": {OS: "linux", Arch: "amd64", Isolated: true, Score: 1363, Limits: api.Limits{MaxJobs: 1, CPUs: 4, Memory: 4 * api.GiB},
			Load: api.Load{MemFree: 15 * api.GiB, MemTotal: 31 * api.GiB, CPUPercent: 20}},
	}}
	st.Now = func() time.Time { return r.now }
	for name, g := range map[string]store.Grant{
		"mac": {Roles: []api.Role{api.RoleAgent, api.RoleOperator}},
		"pc":  {Roles: []api.Role{api.RoleAgent, api.RoleObserver, api.RoleOperator}},
		"vps": {Roles: []api.Role{api.RoleAgent}, Projects: []string{"web", "notes"}, Tags: []string{api.TagVPS}},
		"cli": {Roles: []api.Role{api.RoleSubmit}, Projects: []string{"web", "notes"}},
	} {
		if err := st.Enroll(name, g); err != nil {
			t.Fatal(err)
		}
	}
	r.beat("mac", "pc", "vps")
	addr, auto := "aa:bb:cc:dd:ee:ff", true
	if err := st.SetWake("pc", api.WakeSettings{MAC: &addr, Auto: &auto}); err != nil {
		t.Fatal(err)
	}
	r.ran(t, "tests", "pc", 4*time.Minute)
	r.ran(t, "tests", "vps", 12*time.Minute)
	r.ran(t, "build", "mac", 60*time.Second)
	r.ran(t, "build", "pc", 80*time.Second)
	r.ran(t, "build", "vps", 200*time.Second)
	r.beat("mac", "pc", "vps")
	return r
}

func (r *reference) beat(names ...string) {
	for _, n := range names {
		r.st.ApplyHeartbeat(n, r.beats[n])
	}
}

// ran records three finished runs of a job on a device.
func (r *reference) ran(t *testing.T, job, device string, took time.Duration) {
	t.Helper()
	for range 3 {
		j, err := r.st.CreateJob(api.SubmitRequest{Spec: refSpec(job, nil)}, "cli")
		if err != nil {
			t.Fatal(err)
		}
		a, err := r.st.Assign(j.ID, device, 0, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		r.st.Start(j.ID, device, a.LeaseGen)
		r.now = r.now.Add(took)
		if _, err := r.st.Finish(j.ID, device, api.FinishReport{State: api.JobSucceeded, LeaseGen: a.LeaseGen, Timings: api.Timings{Run: api.Duration(took)}}); err != nil {
			t.Fatal(err)
		}
		r.now = r.now.Add(time.Minute)
	}
}

func refSpec(name string, mod func(*api.JobSpec)) api.JobSpec {
	s := api.JobSpec{Project: "web", Name: name, Run: "true"}
	s.ApplyDefaults()
	if mod != nil {
		mod(&s)
	}
	return s
}

// pass submits a job, runs one scheduler pass and says what became of it.
func (r *reference) pass(t *testing.T, spec api.JobSpec, device string) string {
	t.Helper()
	s := New(r.st, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var woken []string
	s.WakeDevice = func(name, _ string) { woken = append(woken, name); r.st.MarkWoken(name) }
	est, err := s.Estimate(api.EstimateRequest{Spec: spec})
	if err != nil {
		t.Fatal(err)
	}
	j, err := r.st.CreateJob(api.SubmitRequest{Spec: spec, Device: device}, "cli")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Pass(); err != nil {
		t.Fatal(err)
	}
	row, err := r.st.JobRow(j.ID)
	if err != nil {
		t.Fatal(err)
	}
	out := "waits"
	if row.State == api.JobAssigned {
		out = row.Device
		if row.Baseline > 0 {
			out += fmt.Sprintf(" (server %s)", row.Baseline.Round(time.Second))
		}
	}
	if len(woken) > 0 {
		out += ", wakes " + strings.Join(woken, " ")
	}
	var devices []string
	for _, d := range est.Devices {
		if !d.Eligible {
			devices = append(devices, d.Device+" "+d.Reason)
			continue
		}
		devices = append(devices, d.Device+" "+d.Finish.D().Round(time.Second).String())
	}
	return out + " | " + strings.Join(devices, ", ")
}

func TestReferenceNetworkKeepsItsDecisions(t *testing.T) {
	asleep := func(r *reference, _ *testing.T) {
		r.now = r.now.Add(time.Hour)
		r.beat("mac", "vps")
	}
	for _, c := range []struct {
		name   string
		job    string
		mod    func(*api.JobSpec)
		device string
		setup  func(*reference, *testing.T)
		want   string
	}{
		{name: "tests", want: "pc (server 12m0s) | pc 4m0s, mac 5m42s, vps 12m0s", job: "tests"},
		{name: "build", want: "mac (server 3m20s) | mac 1m0s, pc 1m20s, vps 3m20s", job: "build"},
		{name: "first run of a job", want: "mac | mac 10m0s, pc 10m0s, vps 10m0s", job: "new"},
		{name: "tests with a database", want: "pc | pc 4m0s, mac too little memory, vps too little memory", job: "tests", mod: func(s *api.JobSpec) { s.Services = map[string]api.Service{"db": {Image: "mariadb:10.11"}} }},
		{name: "large job", want: "pc | pc 10m0s, mac too little memory, vps too little memory", job: "large", mod: func(s *api.JobSpec) { s.Resources = api.Resources{CPUs: 8, Memory: 12 * api.GiB} }},
		{name: "GPU render", want: "pc | pc 30m0s, mac no GPU, vps no GPU", job: "render", mod: func(s *api.JobSpec) { s.Kind = api.KindVideo; s.Resources.GPU = true }},
		{name: "too large for all", want: "waits | mac too little memory, pc too little memory, vps too little memory", job: "huge", mod: func(s *api.JobSpec) { s.Resources.Memory = 64 * api.GiB }},
		{name: "amd64 only", want: "pc (server 3m20s) | pc 1m20s, vps 3m20s, mac architecture", job: "build", mod: func(s *api.JobSpec) { s.Arch = []string{"amd64"} }},
		{name: "deploy step", want: "vps | vps 10m0s, mac vps-only, pc vps-only", job: "deploy", mod: func(s *api.JobSpec) { s.Locality = api.LocalityVPSOnly }},
		{name: "stays at home", want: "pc | pc 4m0s, mac 5m42s, vps away from home", job: "tests", mod: func(s *api.JobSpec) { s.Locality = api.LocalityHome }},
		{name: "offloaded from the server", want: "pc (server 12m0s) | pc 4m0s, mac 5m42s, vps avoided", job: "tests", mod: func(s *api.JobSpec) { s.AvoidTags = []string{api.TagVPS} }},
		{name: "pinned to the server", want: "vps | pc 4m0s, mac 5m42s, vps 12m0s", job: "tests", device: "vps"},
		{name: "project the server may not run", want: "mac | mac 10m0s, pc 10m0s, vps not for this project", job: "tests", mod: func(s *api.JobSpec) { s.Project = "private" }},
		{name: "PC asleep, long job", want: "mac (server 12m0s) | pc 5m30s, mac 5m42s, vps 12m0s", job: "tests", setup: asleep},
		{name: "PC asleep, short job", want: "mac (server 3m20s) | mac 1m0s, pc 2m50s, vps 3m20s", job: "build", setup: asleep},
		{name: "PC asleep, job must not wake it", want: "mac (server 12m0s) | mac 5m42s, vps 12m0s, pc offline", job: "tests", mod: func(s *api.JobSpec) { s.NoWake = true }, setup: asleep},
		{name: "PC asleep, offloaded database job", want: "waits, wakes pc | pc 5m30s, mac too little memory, vps avoided", job: "tests", setup: asleep, mod: func(s *api.JobSpec) {
			s.AvoidTags = []string{api.TagVPS}
			s.Services = map[string]api.Service{"db": {Image: "mariadb:10.11"}}
		}},
		{name: "PC paused", want: "mac (server 12m0s) | mac 5m42s, vps 12m0s, pc paused", job: "tests", setup: func(r *reference, t *testing.T) {
			if err := r.st.SetPause("pc", api.PauseAfterJob); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "Mac busy", want: "pc (server 3m20s) | pc 1m20s, mac 2m0s, vps 3m20s", job: "build", setup: func(r *reference, t *testing.T) { r.pass(t, refSpec("build", nil), "mac") }},
		{name: "PC already has tests", want: "pc (server 12m0s) | pc 4m30s, mac 5m42s, vps 12m0s", job: "tests", setup: func(r *reference, t *testing.T) { r.pass(t, refSpec("tests", nil), "pc") }},
		{name: "only the server is up", want: "vps | vps 12m0s, mac offline, pc offline", job: "tests", mod: func(s *api.JobSpec) { s.NoWake = true }, setup: func(r *reference, _ *testing.T) {
			r.now = r.now.Add(time.Hour)
			r.beat("vps")
		}},
		{name: "Mac lost its isolation", want: "pc (server 3m20s) | pc 1m20s, vps 3m20s, mac isolation not verified", job: "build", setup: func(r *reference, _ *testing.T) {
			b := r.beats["mac"]
			b.Isolated = false
			r.beats["mac"] = b
			r.beat("mac")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newReference(t)
			if c.setup != nil {
				c.setup(r, t)
			}
			if got := r.pass(t, refSpec(c.job, c.mod), c.device); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}
