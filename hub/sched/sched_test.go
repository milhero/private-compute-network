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
	if _, reason, ok := Pick(job(nil), devs, nil); ok || reason.Text() != "isolation not verified" {
		t.Fatalf("ok=%v reason=%+v", ok, reason)
	}
	if name, _, ok := Pick(job(func(s *api.JobSpec) { s.Network = api.NetworkNone }), devs, nil); !ok || name != "pc" {
		t.Fatal("offline job should run without isolation")
	}
}

func TestPickSkipsAgentsThatDoNotKnowImages(t *testing.T) {
	old := dev("old", nil)
	current := dev("pc", func(d *api.Device) { d.Features = api.AgentFeatures() })
	inImage := job(func(s *api.JobSpec) { s.Toolbox, s.Image = "", "node:22" })
	if _, reason, ok := Pick(inImage, []api.Device{old}, nil); ok || reason.Code != api.ReasonCodeAgentOutdated {
		t.Fatalf("ok=%v reason=%+v", ok, reason)
	}
	if name, _, ok := Pick(inImage, []api.Device{old, current}, nil); !ok || name != "pc" {
		t.Fatalf("got %q", name)
	}
	if name, _, ok := Pick(job(nil), []api.Device{old}, nil); !ok || name != "old" {
		t.Fatal("a job in a toolbox runs on an older agent")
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
	if _, reason, ok := Pick(j, devs, nil); ok || reason == nil {
		t.Fatalf("placed on an avoided device (%+v)", reason)
	}
	devs = append(devs, dev("pc", nil))
	if name, _, ok := Pick(j, devs, nil); !ok || name != "pc" {
		t.Fatalf("got %q", name)
	}
}

// A project that says nothing about memory runs on small devices as well, if there are no others.
func TestDefaultMemoryGivesWayToSmallDevices(t *testing.T) {
	limit := func(b api.Bytes) func(*api.Device) { return func(d *api.Device) { d.Limits.Memory = b } }
	small, large := dev("small", limit(api.GiB)), dev("large", limit(8*api.GiB))
	sender := api.Device{Name: "sender", Online: true}
	database := func(s *api.JobSpec) { s.Services = map[string]api.Service{"db": {Image: "mariadb"}} }
	for _, c := range []struct {
		name    string
		devices []api.Device
		job     store.JobRow
		want    api.Bytes
		fits    bool
	}{
		{"small only", []api.Device{small, sender}, job(nil), api.GiB, true},
		{"beside a large one", []api.Device{small, large}, job(nil), 4 * api.GiB, false},
		{"as asked for", []api.Device{small}, job(func(s *api.JobSpec) { s.Resources = api.Resources{CPUs: 2, Memory: 4 * api.GiB} }), 4 * api.GiB, false},
		{"with a service", []api.Device{dev("small", limit(3*api.GiB))}, job(database), 2 * api.GiB, true},
		{"no room beside the service", []api.Device{small}, job(database), api.GiB / 2, false},
	} {
		c.job.Spec = c.job.Spec.Within(mostMemory(c.devices))
		if got := c.job.Spec.Resources.Memory; got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got.Human(), c.want.Human())
		}
		if name, _, _ := Pick(c.job, c.devices, nil); (name == "small") != c.fits {
			t.Errorf("%s: runs on %q", c.name, name)
		}
	}
}

func TestPickRespectsCapacity(t *testing.T) {
	devs := []api.Device{dev("pc", nil)}
	if _, reason, ok := Pick(job(nil), devs, map[string]Usage{"pc": {Jobs: 2}}); ok || reason.Text() != "busy" {
		t.Fatalf("max jobs ignored: %+v", reason)
	}
	big := job(func(s *api.JobSpec) { s.Resources.Memory = 20 * api.GiB })
	if _, reason, ok := Pick(big, devs, nil); ok || reason.Text() != "too little memory" {
		t.Fatalf("memory ignored: %+v", reason)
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

func TestHubRestartKeepsRunningJobs(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "hub.db"), bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	st.Now = func() time.Time { return now }
	st.RegisterDevice("pc", []api.Role{api.RoleAgent})
	st.ApplyHeartbeat("pc", api.Heartbeat{Arch: "amd64", Isolated: true, Limits: api.Limits{MaxJobs: 1, CPUs: 8, Memory: 16 * api.GiB}})
	spec := api.JobSpec{Project: "p", Name: "render", Run: "true"}
	spec.ApplyDefaults()
	j, _ := st.CreateJob(api.SubmitRequest{Spec: spec}, "vps")
	New(st, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).Pass()
	got, _ := st.Job(j.ID)
	st.Start(j.ID, "pc", got.LeaseGen)

	// The hub is down for ten minutes while the PC keeps rendering, then starts again.
	now = now.Add(10 * time.Minute)
	s := New(st, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.Pass()
	if got, _ = st.Job(j.ID); got.State != api.JobRunning || got.Device != "pc" {
		t.Fatalf("job taken away after a hub restart: %s %s", got.State, got.Device)
	}
	// The PC reports in again and keeps the job.
	now = now.Add(10 * time.Second)
	st.ApplyHeartbeat("pc", api.Heartbeat{Arch: "amd64", Running: map[string]int64{j.ID: got.LeaseGen}})
	now = now.Add(LeaseTimeout - time.Second)
	s.Pass()
	if got, _ = st.Job(j.ID); got.State != api.JobRunning {
		t.Fatalf("job lost with heartbeats: %s", got.State)
	}
	// A device that does not come back loses its job as usual.
	now = now.Add(LeaseTimeout + 10*time.Second)
	s.Pass()
	if got, _ = st.Job(j.ID); got.State != api.JobQueued {
		t.Fatalf("job not requeued: %s", got.State)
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
	st.Assign(j.ID, "pc", 0, 0, nil)
	s := New(st, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	now = now.Add(PickupTimeout + time.Second)
	// keep the device alive so only the pickup rule applies
	st.ApplyHeartbeat("pc", api.Heartbeat{Arch: "amd64"})
	s.Pass()
	got, _ := st.Job(j.ID)
	if got.State != api.JobQueued || got.Attempt != 0 {
		t.Fatalf("state %s attempt %d", got.State, got.Attempt)
	}
}

func TestDecideHoldsOnlyForClearlyFasterBusyDevice(t *testing.T) {
	est := func(busyFinish, freeFinish time.Duration) api.Estimate {
		return api.Estimate{Devices: []api.DeviceEstimate{
			{Device: "pc", Eligible: true, Busy: true, Finish: api.Duration(busyFinish), Run: api.Duration(busyFinish)},
			{Device: "vps", Eligible: true, Finish: api.Duration(freeFinish), Run: api.Duration(freeFinish)},
		}}
	}
	if d := decide(est(2*time.Minute, 10*time.Minute), time.Minute); d.device != "" {
		t.Fatal("did not wait for a much faster busy device")
	}
	if d := decide(est(9*time.Minute, 10*time.Minute), time.Minute); d.device != "vps" || d.run != 10*time.Minute {
		t.Fatalf("waited for a barely faster device: %+v", d)
	}
	if d := decide(est(2*time.Minute, 10*time.Minute), HoldMax+time.Second); d.device != "vps" {
		t.Fatal("held a job longer than HoldMax")
	}
	// Whoever waits learns which device it is for, and that another one is free.
	if why := decide(est(2*time.Minute, 10*time.Minute), 0).why(); why == nil || why.Text() != "waiting for pc, which finishes it sooner than vps" {
		t.Fatalf("held: %+v", why)
	}
	if d := decide(api.Estimate{Devices: []api.DeviceEstimate{{Device: "pc", Eligible: true, Busy: true}}}, time.Hour); d.device != "" {
		t.Fatal("assigned to a busy device")
	}
}

func TestDecideWakesOnlyWhenItPaysOff(t *testing.T) {
	est := func(sleeping, awake time.Duration) api.Estimate {
		return api.Estimate{Devices: []api.DeviceEstimate{
			{Device: "pc", Eligible: true, Wake: api.Duration(90 * time.Second), Finish: api.Duration(sleeping)},
			{Device: "vps", Eligible: true, Finish: api.Duration(awake), Run: api.Duration(awake)},
		}}
	}
	if d := decide(est(5*time.Minute, 20*time.Minute), time.Minute); d.wake != "pc" || d.device != "" {
		t.Fatalf("did not wake for a large gain: %+v", d)
	}
	if d := decide(est(5*time.Minute, 6*time.Minute), time.Minute); d.wake != "" || d.device != "vps" {
		t.Fatalf("woke for a small gain: %+v", d)
	}
	if d := decide(est(5*time.Minute, 20*time.Minute), HoldMax+time.Second); d.wake != "" || d.device != "vps" {
		t.Fatalf("kept waiting for a device that did not come up: %+v", d)
	}
	only := api.Estimate{Devices: []api.DeviceEstimate{{Device: "pc", Eligible: true, Wake: api.Duration(time.Minute), Finish: api.Duration(3 * time.Minute)}}}
	if d := decide(only, time.Hour); d.wake != "pc" {
		t.Fatalf("did not wake the only device that fits: %+v", d)
	}
}

func TestPausedWakingAndNoWakeJobsLeaveADeviceAsleep(t *testing.T) {
	st, _ := store.Open(filepath.Join(t.TempDir(), "hub.db"), bytes.Repeat([]byte{1}, 32))
	defer st.Close()
	now := time.Now()
	st.Now = func() time.Time { return now }
	st.RegisterDevice("pc", []api.Role{api.RoleAgent})
	st.ApplyHeartbeat("pc", api.Heartbeat{Arch: "amd64", Isolated: true, Limits: api.Limits{MaxJobs: 1, CPUs: 8, Memory: 16 * api.GiB}})
	mac, auto, pause := "aa:bb:cc:dd:ee:ff", true, api.Duration(3*time.Hour)
	st.SetWake("pc", api.WakeSettings{MAC: &mac, Auto: &auto, PauseFor: &pause})
	now = now.Add(time.Hour)
	s := New(st, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	woke := 0
	s.WakeDevice = func(name, _ string) { woke++; st.MarkWoken(name) }
	quiet := api.JobSpec{Project: "p", Name: "quiet", Run: "true", NoWake: true}
	quiet.ApplyDefaults()
	st.CreateJob(api.SubmitRequest{Spec: quiet}, "vps")
	normal := api.JobSpec{Project: "p", Name: "normal", Run: "true"}
	normal.ApplyDefaults()
	j, _ := st.CreateJob(api.SubmitRequest{Spec: normal}, "vps")
	s.Pass()
	if woke != 0 {
		t.Fatal("woke the device during the pause")
	}
	st.Cancel(j.ID)
	now = now.Add(3 * time.Hour) // the pause is over, only the job that must not wake is left
	s.Pass()
	if d, _ := st.Device("pc"); woke != 0 || !d.Wake.PausedUntil.IsZero() {
		t.Fatalf("woke %d, %+v", woke, d.Wake)
	}
	st.SetPause("pc", api.PauseAfterJob) // a paused device is not woken either
	st.CreateJob(api.SubmitRequest{Spec: normal}, "vps")
	s.Pass()
	if woke != 0 {
		t.Fatal("woke a paused device")
	}
	st.SetPause("pc", api.PauseOff)
	s.Pass()
	if woke != 1 {
		t.Fatal("did not wake after the pause")
	}
}

func TestPassWakesSleepingDeviceAndShutsItDownWhenIdle(t *testing.T) {
	st, _ := store.Open(filepath.Join(t.TempDir(), "hub.db"), bytes.Repeat([]byte{1}, 32))
	defer st.Close()
	now := time.Now()
	st.Now = func() time.Time { return now }
	st.RegisterDevice("pc", []api.Role{api.RoleAgent})
	hb := api.Heartbeat{Arch: "amd64", Isolated: true, Limits: api.Limits{MaxJobs: 1, CPUs: 8, Memory: 16 * api.GiB}}
	st.ApplyHeartbeat("pc", hb)
	mac, auto := "aa:bb:cc:dd:ee:ff", true
	if err := st.SetWake("pc", api.WakeSettings{MAC: &mac, Auto: &auto}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour) // the PC went to sleep long ago
	s := New(st, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var woke []string
	s.WakeDevice = func(name, _ string) {
		woke = append(woke, name)
		st.MarkWoken(name)
	}
	spec := api.JobSpec{Project: "p", Name: "j", Run: "true"}
	spec.ApplyDefaults()
	j, _ := st.CreateJob(api.SubmitRequest{Spec: spec}, "vps")
	s.Pass()
	s.Pass()
	if len(woke) != 1 {
		t.Fatalf("woke %v, want once", woke)
	}
	// The PC comes up 70 s later and takes the job; the boot time is measured.
	now = now.Add(70 * time.Second)
	st.ApplyHeartbeat("pc", hb)
	s.Pass()
	got, _ := st.Job(j.ID)
	d, _ := st.Device("pc")
	if got.Device != "pc" || d.Wake.BootTime.D() != 70*time.Second || !d.Wake.ByHub {
		t.Fatalf("job on %q, wake %+v", got.Device, d.Wake)
	}
	st.Start(got.ID, "pc", got.LeaseGen)
	now = now.Add(10 * time.Minute)
	hb.Running = map[string]int64{got.ID: got.LeaseGen}
	st.ApplyHeartbeat("pc", hb)
	if _, err := st.Finish(got.ID, "pc", api.FinishReport{LeaseGen: got.LeaseGen, State: api.JobSucceeded}); err != nil {
		t.Fatal(err)
	}
	hb.Running = nil
	st.ApplyHeartbeat("pc", hb)
	s.Pass()
	if st.ShutdownAsked("pc") {
		t.Fatal("asked to shut down right after the job")
	}
	now = now.Add(api.DefaultIdleOff + time.Minute)
	st.ApplyHeartbeat("pc", hb)
	s.Pass()
	if !st.ShutdownAsked("pc") {
		t.Fatal("idle woken PC not asked to shut down")
	}
	// While it shuts down it takes no new job.
	j2, _ := st.CreateJob(api.SubmitRequest{Spec: spec}, "vps")
	s.Pass()
	if got, _ := st.Job(j2.ID); got.State != api.JobQueued {
		t.Fatalf("job assigned to a PC that shuts down: %s", got.State)
	}
	st.Cancel(j2.ID)
	// Once it is gone the hub forgets it woke it.
	now = now.Add(time.Minute)
	s.Pass()
	if d, _ := st.Device("pc"); d.Wake.ByHub || st.ShutdownAsked("pc") {
		t.Fatalf("still marked woken: %+v", d.Wake)
	}
}

func TestPassLeavesMachinesInUseOn(t *testing.T) {
	st, _ := store.Open(filepath.Join(t.TempDir(), "hub.db"), bytes.Repeat([]byte{1}, 32))
	defer st.Close()
	now := time.Now()
	st.Now = func() time.Time { return now }
	st.RegisterDevice("pc", []api.Role{api.RoleAgent})
	mac := "aa:bb:cc:dd:ee:ff"
	st.SetWake("pc", api.WakeSettings{MAC: &mac})
	st.MarkWoken("pc")
	now = now.Add(time.Minute)
	st.ApplyHeartbeat("pc", api.Heartbeat{Arch: "amd64", InUse: true})
	now = now.Add(time.Hour)
	st.ApplyHeartbeat("pc", api.Heartbeat{Arch: "amd64"})
	New(st, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).Pass()
	if st.ShutdownAsked("pc") {
		t.Fatal("shut down a machine someone used")
	}
}

func TestPassUsesHistory(t *testing.T) {
	st, _ := store.Open(filepath.Join(t.TempDir(), "hub.db"), bytes.Repeat([]byte{1}, 32))
	defer st.Close()
	for _, n := range []string{"a-slow", "b-fast"} {
		st.RegisterDevice(n, []api.Role{api.RoleAgent})
		st.ApplyHeartbeat(n, api.Heartbeat{Arch: "amd64", Isolated: true, Limits: api.Limits{MaxJobs: 1, CPUs: 8, Memory: 16 * api.GiB}})
	}
	spec := api.JobSpec{Project: "p", Name: "j", Run: "true"}
	spec.ApplyDefaults()
	// One finished run on each device: b-fast took a minute, a-slow ten.
	for dev, d := range map[string]time.Duration{"a-slow": 10 * time.Minute, "b-fast": time.Minute} {
		j, _ := st.CreateJob(api.SubmitRequest{Spec: spec}, "vps")
		a, _ := st.Assign(j.ID, dev, 0, 0, nil)
		st.Start(j.ID, dev, a.LeaseGen)
		st.Finish(j.ID, dev, api.FinishReport{LeaseGen: a.LeaseGen, State: api.JobSucceeded, Timings: api.Timings{Run: api.Duration(d)}})
	}
	j, _ := st.CreateJob(api.SubmitRequest{Spec: spec}, "vps")
	s := New(st, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := s.Pass(); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Job(j.ID)
	if got.Device != "b-fast" || got.Forecast.D() != time.Minute {
		t.Fatalf("device %s forecast %s", got.Device, got.Forecast.D())
	}
	// b-fast's only slot is taken now, but waiting a minute for it still beats ten minutes on a-slow.
	est, err := s.Estimate(api.EstimateRequest{Spec: spec})
	if err != nil || est.Best != "b-fast" || !est.Devices[0].Busy || est.Devices[0].Wait.D() < 55*time.Second || est.Devices[0].Wait.D() > time.Minute {
		t.Fatalf("estimate %+v %v", est, err)
	}
}

func TestLimitedDeviceRunsOnlyItsProjects(t *testing.T) {
	vps := dev("vps", func(d *api.Device) { d.Projects = []string{"wp"} })
	if r := ineligible(job(nil), vps, Usage{}); r.Text() != "not for this project" {
		t.Fatalf("reason %+v", r)
	}
	if r := ineligible(job(func(s *api.JobSpec) { s.Project = "wp" }), vps, Usage{}); r != nil {
		t.Fatalf("own project refused: %+v", r)
	}
}

func TestHistoryCountsOnlyRunsSplitTheSameWay(t *testing.T) {
	st, _ := store.Open(filepath.Join(t.TempDir(), "hub.db"), bytes.Repeat([]byte{1}, 32))
	defer st.Close()
	st.RegisterDevice("pc", []api.Role{api.RoleAgent})
	whole := api.JobSpec{Project: "p", Name: "j", Run: "true"}
	whole.ApplyDefaults()
	part := whole
	part.Shards, part.Shard = 4, 2
	for _, sp := range []api.JobSpec{whole, part, part} {
		j, _ := st.CreateJob(api.SubmitRequest{Spec: sp}, "vps")
		a, _ := st.Assign(j.ID, "pc", 0, 0, nil)
		st.Start(j.ID, "pc", a.LeaseGen)
		st.Finish(j.ID, "pc", api.FinishReport{LeaseGen: a.LeaseGen, State: api.JobSucceeded})
	}
	if h, _ := st.History("p", "j", 0, 20); len(h) != 1 {
		t.Fatalf("whole runs: %d", len(h))
	}
	if h, _ := st.History("p", "j", 4, 20); len(h) != 2 {
		t.Fatalf("runs in four parts: %d", len(h))
	}
}

func TestPassGivesUpWhenDeviceStaysOn(t *testing.T) {
	st, _ := store.Open(filepath.Join(t.TempDir(), "hub.db"), bytes.Repeat([]byte{1}, 32))
	defer st.Close()
	now := time.Now()
	st.Now = func() time.Time { return now }
	st.RegisterDevice("pc", []api.Role{api.RoleAgent})
	mac := "aa:bb:cc:dd:ee:ff"
	st.SetWake("pc", api.WakeSettings{MAC: &mac})
	st.MarkWoken("pc")
	st.ApplyHeartbeat("pc", api.Heartbeat{Arch: "amd64"})
	st.AskShutdown("pc")
	now = now.Add(ShutdownGrace + time.Second)
	st.ApplyHeartbeat("pc", api.Heartbeat{Arch: "amd64"})
	New(st, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).Pass()
	if d, _ := st.Device("pc"); d.Wake.ByHub || st.ShutdownAsked("pc") {
		t.Fatalf("still waiting for a shutdown that did not come: %+v", d.Wake)
	}
}

func TestPassForgetsWakeAfterSwitchOffByHand(t *testing.T) {
	st, _ := store.Open(filepath.Join(t.TempDir(), "hub.db"), bytes.Repeat([]byte{1}, 32))
	defer st.Close()
	now := time.Now()
	st.Now = func() time.Time { return now }
	st.RegisterDevice("pc", []api.Role{api.RoleAgent})
	mac := "aa:bb:cc:dd:ee:ff"
	st.SetWake("pc", api.WakeSettings{MAC: &mac})
	s := New(st, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	st.MarkWoken("pc")
	// Still booting: the hub keeps waiting for it.
	now = now.Add(time.Minute)
	s.Pass()
	if d, _ := st.Device("pc"); !d.Wake.ByHub {
		t.Fatal("forgot the wake while the device boots")
	}
	st.ApplyHeartbeat("pc", api.Heartbeat{Arch: "amd64"})
	// Someone switches it off by hand.
	now = now.Add(store.OnlineAfter + time.Second)
	s.Pass()
	if d, _ := st.Device("pc"); d.Wake.ByHub {
		t.Fatal("a device switched off by hand still counts as woken by the hub")
	}
}

func TestNewJobClearsShutdownRequest(t *testing.T) {
	st, _ := store.Open(filepath.Join(t.TempDir(), "hub.db"), bytes.Repeat([]byte{1}, 32))
	defer st.Close()
	st.RegisterDevice("pc", []api.Role{api.RoleAgent})
	mac := "aa:bb:cc:dd:ee:ff"
	st.SetWake("pc", api.WakeSettings{MAC: &mac})
	st.MarkWoken("pc")
	st.AskShutdown("pc")
	st.ApplyHeartbeat("pc", api.Heartbeat{Arch: "amd64", Running: map[string]int64{"j-1": 1}})
	if st.ShutdownAsked("pc") {
		t.Fatal("a busy device keeps its shutdown request")
	}
}

func TestPickSaysWhyWithCode(t *testing.T) {
	off := []api.Device{dev("pc", func(d *api.Device) { d.Online = false })}
	if _, r, ok := Pick(job(nil), off, nil); ok || r.Code != api.ReasonCodeOffline || r.Text() != "offline" {
		t.Fatalf("offline: %+v", r)
	}
	gaming := []api.Device{dev("pc", func(d *api.Device) { d.Blocked, d.BlockedReason = "gaming", api.ReasonGaming() })}
	if _, r, ok := Pick(job(nil), gaming, nil); ok || r.Code != api.ReasonCodeGaming {
		t.Fatalf("blocked: %+v", r)
	}
	battery := []api.Device{dev("pc", func(d *api.Device) {
		d.Blocked, d.BlockedReason = "on battery", api.NewReason(api.ReasonCodeOnBattery)
	})}
	if _, r, ok := Pick(job(nil), battery, nil); ok || r.Code != api.ReasonCodeOnBattery {
		t.Fatalf("on battery: %+v", r)
	}
	named := job(nil)
	named.Placement = &api.Placement{Device: "pc"}
	if name, r, ok := Pick(named, battery, nil); !ok || name != "pc" {
		t.Fatalf("sent there by name: %+v", r)
	}
	old := []api.Device{dev("pc", func(d *api.Device) { d.Blocked = "cooling down" })}
	if _, r, ok := Pick(job(nil), old, nil); ok || r.Text() != "cooling down" {
		t.Fatalf("text only: %+v", r)
	}
	if _, r, ok := Pick(job(nil), nil, nil); ok || r.Code != api.ReasonCodeNoDevice {
		t.Fatalf("no device: %+v", r)
	}
}
