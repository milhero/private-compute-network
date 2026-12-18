package daemon

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/agent/presence"
	"github.com/milhero/private-compute-network/agent/runner"
	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/testhub"
)

// noThrottle hides the fake runtime's Throttle, like the Apple runtime.
type noThrottle struct{ runtime.Runtime }

// activeSetup starts an agent with a while_active mode and a presence monitor fed by reports.
func activeSetup(t *testing.T, mode string, rt runtime.Runtime, fake *runtime.Fake) (*client.Client, *presence.Monitor, *Agent) {
	t.Helper()
	h := testhub.New(t)
	cli, err := client.New(h.Enroll(t, t.TempDir(), "laptop", h.URL, api.RoleClient))
	if err != nil {
		t.Fatal(err)
	}
	mon := &presence.Monitor{Cfg: config.Presence{ActiveIdle: api.Duration(2 * time.Minute)}, Env: presence.Env{}}
	var agent *Agent
	startAgent(t, h.Enroll(t, t.TempDir(), "pc", h.URL, api.RoleAgent), fake, func(a *Agent) {
		a.Presence = mon
		a.Cfg.Presence.WhileActive = mode
		a.Cfg.Presence.ThrottleCPUs = 0
		a.Cfg.Limits.CPUs = 8
		if rt != nil {
			a.Runner.RT = rt
		}
		agent = a
	})
	return cli, mon, agent
}

func blockedCode(t *testing.T, c *client.Client) string {
	for _, d := range mustDevices(t, c) {
		if d.Name == "pc" && d.BlockedReason != nil {
			return d.BlockedReason.Code
		}
	}
	return ""
}

func awayCase(t *testing.T, mode string, rt func(*runtime.Fake) runtime.Runtime) {
	fake := runtime.NewFake()
	var r runtime.Runtime
	if rt != nil {
		r = rt(fake)
	}
	cli, mon, _ := activeSetup(t, mode, r, fake)
	mon.SetReport(presence.Report{Idle: api.Duration(10 * time.Second)})
	waitFor(t, 5*time.Second, func() bool { return blockedCode(t, cli) == api.ReasonCodeInUse })
	j := submit(t, cli, snapshotBlob(t, cli))
	time.Sleep(time.Second)
	if got, _ := cli.Job(context.Background(), j.ID); got.State != api.JobQueued {
		t.Fatalf("job started while someone works: %s", got.State)
	}
	mon.SetReport(presence.Report{Idle: api.Duration(5 * time.Minute)})
	waitJob(t, cli, j.ID, 10*time.Second, func(j api.Job) bool { return j.State == api.JobSucceeded })
}

func TestAwayBlocksNewJobsWhileActive(t *testing.T) { awayCase(t, config.WhileActiveAway, nil) }

func TestGentleWithoutThrottlerActsAsAway(t *testing.T) {
	awayCase(t, config.WhileActiveGentle, func(f *runtime.Fake) runtime.Runtime { return noThrottle{f} })
}

func TestGentleThrottlesWhileActive(t *testing.T) {
	fake := runtime.NewFake()
	release := make(chan struct{})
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
	cli, mon, a := activeSetup(t, config.WhileActiveGentle, nil, fake)
	j := submit(t, cli, snapshotBlob(t, cli))
	waitJob(t, cli, j.ID, 10*time.Second, func(j api.Job) bool { return j.State == api.JobRunning })
	mon.SetReport(presence.Report{Idle: api.Duration(10 * time.Second)})
	waitFor(t, 5*time.Second, func() bool { return fake.ThrottledCPUs(j.ID) == 2 })
	if code := blockedCode(t, cli); code != "" {
		t.Fatalf("gentle blocks the device: %s", code)
	}
	mon.SetReport(presence.Report{Idle: api.Duration(5 * time.Minute)})
	waitFor(t, 5*time.Second, func() bool { return fake.ThrottledCPUs(j.ID) == 0 })
	close(release)
	if got := a.Modes(); len(got) != 3 || got[1] != config.WhileActiveGentle {
		t.Fatalf("modes %v", got)
	}
	apple := &Agent{Runner: &runner.Runner{RT: noThrottle{fake}}}
	if got := apple.Modes(); len(got) != 2 {
		t.Fatalf("modes without throttling %v", got)
	}
}
