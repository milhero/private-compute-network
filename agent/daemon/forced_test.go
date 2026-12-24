package daemon

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/agent/presence"
	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/testhub"
)

// The whole way: a paused device leaves its job alone until a person starts it there.
func TestForcedJobRunsOnAPausedDevice(t *testing.T) {
	h := testhub.New(t)
	c, err := client.New(h.Enroll(t, t.TempDir(), "laptop", h.URL, api.RoleClient))
	if err != nil {
		t.Fatal(err)
	}
	startAgent(t, h.Enroll(t, t.TempDir(), "box", h.URL, api.RoleAgent), runtime.NewFake())
	if _, err := c.Pause(context.Background(), "box", api.PauseAfterJob); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond) // the agent knows it is paused
	j, other := submit(t, c, snapshotBlob(t, c)), submit(t, c, snapshotBlob(t, c))
	waitJob(t, c, j.ID, 10*time.Second, func(j api.Job) bool {
		return j.WaitingReason != nil && j.WaitingReason.Code == api.ReasonCodePaused
	})
	if _, err := c.Place(context.Background(), j.ID, api.Placement{Device: "box", Force: true}); err != nil {
		t.Fatal(err)
	}
	waitJob(t, c, j.ID, 20*time.Second, func(j api.Job) bool { return j.State == api.JobSucceeded })
	if o, _ := c.Job(context.Background(), other.ID); o.State != api.JobQueued {
		t.Fatalf("the other job is %s; the device is still paused", o.State)
	}
}

// Whoever starts a job at the device they work at wants it to run at full speed.
func TestForcedJobIsNotThrottled(t *testing.T) {
	fake := runtime.NewFake()
	release := make(chan struct{})
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if probeOK(s) {
			return 0, nil
		}
		if !s.Preferred {
			t.Error("the engine is not told that the job goes first")
		}
		select {
		case <-release:
		case <-ctx.Done():
		}
		return 0, nil
	}
	cli, mon, _ := activeSetup(t, config.WhileActiveGentle, nil, fake)
	devices, err := cli.Devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	box := ""
	for _, d := range devices {
		if len(d.Roles) > 0 && d.Roles[0] == api.RoleAgent {
			box = d.Name
		}
	}
	cli.Pause(context.Background(), box, api.PauseAfterJob)
	j := submit(t, cli, snapshotBlob(t, cli))
	if _, err := cli.Place(context.Background(), j.ID, api.Placement{Device: box, Force: true}); err != nil {
		t.Fatal(err)
	}
	waitJob(t, cli, j.ID, 10*time.Second, func(j api.Job) bool { return j.State == api.JobRunning })
	mon.SetReport(presence.Report{Idle: api.Duration(10 * time.Second)})
	time.Sleep(time.Second) // five heartbeats
	if got := fake.ThrottledCPUs(j.ID); got != 0 {
		t.Fatalf("throttled to %v", got)
	}
	close(release)
}
