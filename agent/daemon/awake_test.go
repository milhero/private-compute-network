package daemon

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/testhub"
)

func awakeWith(t *testing.T, mains *atomic.Bool, argv ...string) *Awake {
	t.Helper()
	if goruntime.GOOS == "windows" {
		t.Skip("no agent runs outside WSL2 there")
	}
	if _, err := exec.LookPath(argv[0]); err != nil {
		t.Skip(err)
	}
	return &Awake{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), argv: argv, mains: mains.Load}
}

func (w *Awake) held() *exec.Cmd {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.helper
}

func within(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}

func TestMachineStaysAwakeWhileAJobRuns(t *testing.T) {
	h := testhub.New(t)
	cli, _ := client.New(h.Enroll(t, t.TempDir(), "laptop", h.URL, api.RoleClient))
	release := make(chan struct{})
	fake := runtime.NewFake()
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if !probeOK(s) {
			<-release
		}
		return 0, nil
	}
	var mains atomic.Bool
	mains.Store(true)
	w := awakeWith(t, &mains, "cat")
	startAgent(t, h.Enroll(t, t.TempDir(), "mac", h.URL, api.RoleAgent), fake, func(a *Agent) { a.Awake = w })
	if w.held() != nil {
		t.Fatal("held awake without a job")
	}
	j := submit(t, cli, snapshotBlob(t, cli))
	within(t, "not held awake while a job runs", func() bool { return w.held() != nil })
	helper := w.held()

	mains.Store(false)
	within(t, "held awake on battery", func() bool { return w.held() == nil })
	within(t, "the helper still runs", func() bool { return errors.Is(helper.Process.Signal(syscall.Signal(0)), os.ErrProcessDone) })
	mains.Store(true)
	within(t, "not held awake back on mains power", func() bool { return w.held() != nil })

	close(release)
	waitJob(t, cli, j.ID, 10*time.Second, func(j api.Job) bool { return j.State.Terminal() })
	within(t, "held awake after the job", func() bool { return w.held() == nil })
}

func TestAwakeGivesUpWhenTheSystemRefuses(t *testing.T) {
	var mains atomic.Bool
	mains.Store(true)
	w := awakeWith(t, &mains, "false")
	busy := func() bool { return true }
	w.Hold(busy)
	within(t, "still counts as held", func() bool { return w.held() == nil })
	w.Hold(busy)
	if w.held() != nil {
		t.Fatal("tries again and again")
	}
	(*Awake)(nil).Hold(busy)
}

func TestOnMains(t *testing.T) {
	for name, c := range map[string]struct {
		supplies map[string]map[string]string
		want     bool
	}{
		"desktop":           {nil, true},
		"laptop plugged in": {map[string]map[string]string{"AC": {"type": "Mains"}, "BAT0": {"type": "Battery", "status": "Charging"}}, true},
		"full and plugged":  {map[string]map[string]string{"BAT0": {"type": "Battery", "status": "Full"}}, true},
		"on battery":        {map[string]map[string]string{"AC": {"type": "Mains"}, "BAT0": {"type": "Battery", "status": "Discharging"}}, false},
		"wireless mouse":    {map[string]map[string]string{"hidpp": {"type": "Battery", "scope": "Device", "status": "Discharging"}}, true},
	} {
		dir := t.TempDir()
		for supply, files := range c.supplies {
			os.Mkdir(filepath.Join(dir, supply), 0o755)
			for f, v := range files {
				os.WriteFile(filepath.Join(dir, supply, f), []byte(v+"\n"), 0o644)
			}
		}
		if got := onMains(dir); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
