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

func job(mod func(*api.JobSpec)) store.JobRow {
	s := api.JobSpec{Project: "p", Name: "j", Run: "true"}
	s.ApplyDefaults()
	if mod != nil {
		mod(&s)
	}
	return store.JobRow{Job: api.Job{ID: "j-1", Spec: s, State: api.JobQueued}}
}

func dev(name string, mod func(*api.Device)) api.Device {
	d := api.Device{Name: name, Roles: []api.Role{api.RoleAgent}, Online: true, Isolated: true, Arch: "amd64",
		Limits: api.Limits{MaxJobs: 2, CPUs: 8, Memory: 16 * api.GiB}}
	if mod != nil {
		mod(&d)
	}
	return d
}

func TestPickSkipsUnisolatedForInternetJobs(t *testing.T) {
	devs := []api.Device{dev("pc", func(d *api.Device) { d.Isolated = false })}
	if _, reason, ok := Pick(job(nil), devs, nil); ok || reason != "isolation not verified" {
		t.Fatalf("ok=%v reason=%q", ok, reason)
	}
	if name, _, ok := Pick(job(func(s *api.JobSpec) { s.Network = api.NetworkNone }), devs, nil); !ok || name != "pc" {
		t.Fatal("offline job should run without isolation")
	}
}

func TestPickVPSOnly(t *testing.T) {
	devs := []api.Device{dev("pc", nil), dev("vps", func(d *api.Device) { d.Tags = []string{api.TagVPS} })}
	name, _, ok := Pick(job(func(s *api.JobSpec) { s.Locality = api.LocalityVPSOnly }), devs, nil)
	if !ok || name != "vps" {
		t.Fatalf("got %q", name)
	}
}

func TestPickPrefersNonVPS(t *testing.T) {
	devs := []api.Device{dev("a-vps", func(d *api.Device) { d.Tags = []string{api.TagVPS} }), dev("pc", nil)}
	if name, _, _ := Pick(job(nil), devs, nil); name != "pc" {
		t.Fatalf("got %q", name)
	}
	usage := map[string]Usage{"pc": {Jobs: 1}}
	if name, _, _ := Pick(job(nil), devs, usage); name != "a-vps" {
		t.Fatalf("busier pc chosen: %q", name)
	}
}

func TestPickHonoursAvoidTags(t *testing.T) {
	j := job(func(s *api.JobSpec) { s.AvoidTags = []string{api.TagVPS} })
	devs := []api.Device{dev("vps", func(d *api.Device) { d.Tags = []string{api.TagVPS} })}
	if _, reason, ok := Pick(j, devs, nil); ok || reason == "" {
		t.Fatalf("placed on an avoided device (%q)", reason)
	}
	devs = append(devs, dev("pc", nil))
	if name, _, ok := Pick(j, devs, nil); !ok || name != "pc" {
		t.Fatalf("got %q", name)
	}
}

func TestPickRespectsCapacity(t *testing.T) {
	devs := []api.Device{dev("pc", nil)}
	if _, reason, ok := Pick(job(nil), devs, map[string]Usage{"pc": {Jobs: 2}}); ok || reason != "busy" {
		t.Fatalf("max jobs ignored: %q", reason)
	}
	big := job(func(s *api.JobSpec) { s.Resources.Memory = 20 * api.GiB })
	if _, reason, ok := Pick(big, devs, nil); ok || reason != "too little memory" {
		t.Fatalf("memory ignored: %q", reason)
	}
	away := []api.Device{dev("mac", func(d *api.Device) { d.Tags = []string{api.TagAway} })}
	if _, _, ok := Pick(job(func(s *api.JobSpec) { s.Locality = api.LocalityHome }), away, nil); ok {
		t.Fatal("home job placed on away device")
	}
	paused := []api.Device{dev("pc", func(d *api.Device) { d.Paused = api.PauseAfterJob })}
	if _, _, ok := Pick(job(nil), paused, nil); ok {
		t.Fatal("paused device chosen")
	}
}

func TestLoopRequeuesOnHeartbeatLoss(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "hub.db"), bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	st.Now = func() time.Time { return now }
	st.RegisterDevice("pc", []api.Role{api.RoleAgent})
	st.ApplyHeartbeat("pc", api.Heartbeat{Arch: "amd64", Isolated: true, Limits: api.Limits{MaxJobs: 1, CPUs: 8, Memory: 16 * api.GiB}})
	spec := api.JobSpec{Project: "p", Name: "j", Run: "true"}
	spec.ApplyDefaults()
	j, _ := st.CreateJob(api.SubmitRequest{Spec: spec}, "vps")

	s := New(st, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.Pass()
	got, _ := st.Job(j.ID)
	if got.State != api.JobAssigned || got.Device != "pc" {
		t.Fatalf("not assigned: %s %s", got.State, got.Device)
	}
	st.Start(j.ID, "pc", got.LeaseGen)

	now = now.Add(LeaseTimeout + time.Second)
	s.Pass()
	got, _ = st.Job(j.ID)
	if got.State != api.JobQueued || got.Device != "" {
		t.Fatalf("not requeued: %s %s", got.State, got.Device)
	}
}

func TestLoopUnassignsUnpickedJobs(t *testing.T) {
	st, _ := store.Open(filepath.Join(t.TempDir(), "hub.db"), bytes.Repeat([]byte{1}, 32))
	defer st.Close()
	now := time.Now()
	st.Now = func() time.Time { return now }
	st.RegisterDevice("pc", []api.Role{api.RoleAgent})
	spec := api.JobSpec{Project: "p", Name: "j", Run: "true"}
	spec.ApplyDefaults()
	j, _ := st.CreateJob(api.SubmitRequest{Spec: spec}, "vps")
	st.Assign(j.ID, "pc")
	now = now.Add(PickupTimeout + time.Second)
	// keep the device alive so only the pickup rule applies
	st.ApplyHeartbeat("pc", api.Heartbeat{Arch: "amd64"})
	New(st, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).Pass()
	got, _ := st.Job(j.ID)
	if got.State != api.JobQueued || got.Attempt != 0 {
		t.Fatalf("state %s attempt %d", got.State, got.Attempt)
	}
}
