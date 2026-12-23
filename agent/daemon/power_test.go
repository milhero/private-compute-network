package daemon

import (
	"context"
	"io"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/agent/presence"
	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/testhub"
)

// gameEnv simulates a GPU whose load the test sets.
type gameEnv struct {
	gpu      atomic.Int64
	signedIn atomic.Bool
	battery  atomic.Bool
}

func (g *gameEnv) monitor() *presence.Monitor {
	return &presence.Monitor{
		Cfg: presenceCfg(),
		Env: presence.Env{
			OnBattery: func(context.Context) bool { return g.battery.Load() },
			GPU:       func(context.Context) (int, bool) { return int(g.gpu.Load()), true },
			SignedIn:  func(context.Context) (bool, bool) { return g.signedIn.Load(), true },
		},
	}
}

func presenceCfg() config.Presence {
	return config.Presence{GPUPercent: 40, ThrottleCPUs: 2, Calm: api.Duration(500 * time.Millisecond), Shutdown: []string{"poweroff"}}
}

func TestGameThrottlesRunningJobAndBlocksNewOnes(t *testing.T) {
	h := testhub.New(t)
	cli, _ := client.New(h.Enroll(t, t.TempDir(), "laptop", h.URL, api.RoleClient))
	release := make(chan struct{})
	fake := runtime.NewFake()
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if probeOK(s) {
			return 0, nil
		}
		select {
		case <-release:
		case <-ctx.Done():
		}
		return 0, nil
	}
	game := &gameEnv{}
	startAgent(t, h.Enroll(t, t.TempDir(), "pc", h.URL, api.RoleAgent), fake, func(a *Agent) {
		a.Presence = game.monitor()
		a.Cfg.Presence.ThrottleCPUs = 2
	})
	snap := snapshotBlob(t, cli)
	first := submit(t, cli, snap)
	waitJob(t, cli, first.ID, 10*time.Second, func(j api.Job) bool { return j.State == api.JobRunning })

	game.gpu.Store(95) // a game starts
	deadline := time.Now().Add(5 * time.Second)
	for fake.ThrottledCPUs(first.ID) != 2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if fake.ThrottledCPUs(first.ID) != 2 {
		t.Fatal("running job not throttled while gaming")
	}
	var d api.Device
	for _, dev := range mustDevices(t, cli) {
		if dev.Name == "pc" {
			d = dev
		}
	}
	if d.Blocked == "" {
		t.Fatalf("hub does not see the block: %+v", d)
	}
	close(release)
	waitJob(t, cli, first.ID, 10*time.Second, func(j api.Job) bool { return j.State.Terminal() })
	second := submit(t, cli, snap)
	time.Sleep(time.Second)
	if j, _ := cli.Job(context.Background(), second.ID); j.State != api.JobQueued {
		t.Fatalf("new job started while gaming: %s", j.State)
	}
	game.gpu.Store(3) // the game ends; after the calm period the job runs
	waitJob(t, cli, second.ID, 10*time.Second, func(j api.Job) bool { return j.State == api.JobSucceeded })
}

func TestOnBatteryOnlyJobsForThisDevice(t *testing.T) {
	h := testhub.New(t)
	cli, _ := client.New(h.Enroll(t, t.TempDir(), "laptop", h.URL, api.RoleClient))
	env := &gameEnv{}
	env.battery.Store(true)
	var pc *Agent
	startAgent(t, h.Enroll(t, t.TempDir(), "pc", h.URL, api.RoleAgent), runtime.NewFake(), func(a *Agent) {
		a.Presence, pc = env.monitor(), a
	})
	within(t, "the hub knows", func() bool {
		return slices.ContainsFunc(mustDevices(t, cli), func(d api.Device) bool { return d.Blocked == "on battery" })
	})
	snap := snapshotBlob(t, cli)
	anywhere := submit(t, cli, snap)
	named, err := cli.Submit(context.Background(), api.SubmitRequest{Spec: anywhere.Spec, SnapshotBlob: snap, Device: "pc"})
	if err != nil {
		t.Fatal(err)
	}
	waitJob(t, cli, named.ID, 10*time.Second, func(j api.Job) bool { return j.State == api.JobSucceeded })
	if j, _ := cli.Job(context.Background(), anywhere.ID); j.State != api.JobQueued {
		t.Fatalf("a job for any device started on battery: %s", j.State)
	}
	env.battery.Store(false) // plugged in
	waitJob(t, cli, anywhere.ID, 10*time.Second, func(j api.Job) bool { return j.State == api.JobSucceeded })

	env.battery.Store(true)
	pc.mu.Lock()
	pc.Cfg.Presence.Battery = true
	pc.mu.Unlock()
	last := submit(t, cli, snap)
	waitJob(t, cli, last.ID, 10*time.Second, func(j api.Job) bool { return j.State == api.JobSucceeded })
}

func mustDevices(t *testing.T, c *client.Client) []api.Device {
	ds, err := c.Devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

func TestShutdownOnlyWhenNobodyIsSignedIn(t *testing.T) {
	h := testhub.New(t)
	game := &gameEnv{}
	game.signedIn.Store(true)
	var mu sync.Mutex
	var calls [][]string
	startAgent(t, h.Enroll(t, t.TempDir(), "pc", h.URL, api.RoleAgent), runtime.NewFake(), func(a *Agent) {
		a.Presence = game.monitor()
		a.Cfg.Presence.Shutdown = []string{"poweroff", "now"}
		a.PowerOff = func(_ context.Context, argv []string) error {
			mu.Lock()
			calls = append(calls, argv)
			mu.Unlock()
			return nil
		}
	})
	st := h.Server.Store
	mac := "aa:bb:cc:dd:ee:ff"
	st.SetWake("pc", api.WakeSettings{MAC: &mac})
	st.MarkWoken("pc")
	st.AskShutdown("pc")
	// The user signed in, so the hub no longer counts the PC as woken by it. Waiting for that
	// rather than a fixed time keeps the test steady on a busy machine.
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if d, _ := st.Device("pc"); !d.Wake.ByHub {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if d, _ := st.Device("pc"); d.Wake.ByHub {
		t.Fatal("hub still thinks it owns the PC")
	}
	// A heartbeat that carried the request has come and gone without a shutdown.
	time.Sleep(500 * time.Millisecond)
	mu.Lock()
	n := len(calls)
	mu.Unlock()
	if n != 0 {
		t.Fatal("shut down while someone is signed in")
	}
	game.signedIn.Store(false)
	st.MarkWoken("pc")
	st.AskShutdown("pc")
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n = len(calls)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if n != 1 || calls[0][0] != "poweroff" {
		t.Fatalf("shutdown calls: %v", calls)
	}
}

func TestHeartbeatUsesHostCPU(t *testing.T) {
	h := testhub.New(t)
	cliID := h.Enroll(t, t.TempDir(), "laptop", h.URL, api.RoleClient)
	cli, err := client.New(cliID)
	if err != nil {
		t.Fatal(err)
	}
	game := &gameEnv{}
	mon := game.monitor()
	startAgent(t, h.Enroll(t, t.TempDir(), "pc", h.URL, api.RoleAgent), runtime.NewFake(), func(a *Agent) {
		a.Presence = mon
		a.Load = func() api.Load { return api.Load{CPUPercent: 7} }
	})
	cpu := func() float64 {
		devs, err := cli.Devices(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range devs {
			if d.Name == "pc" {
				return d.Load.CPUPercent
			}
		}
		return -1
	}
	waitFor(t, 5*time.Second, func() bool { return cpu() == 7 })
	host := 42.0
	mon.SetReport(presence.Report{HostCPU: &host})
	waitFor(t, 5*time.Second, func() bool { return cpu() == 42 })
}

func waitFor(t *testing.T, timeout time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
