package daemon

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/milhero/private-compute-network/agent/runner"
	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
)

// downRuntime is an engine that answers only after Start, like Apple container after a reboot.
type downRuntime struct {
	*runtime.Fake
	up     bool
	starts int
}

func (d *downRuntime) Ready(context.Context) error {
	if d.up {
		return nil
	}
	return errors.New("not running")
}

func (d *downRuntime) Start(context.Context) error {
	d.starts++
	d.up = true
	return nil
}

func TestCheckRuntimeStartsAStoppedEngine(t *testing.T) {
	rt := &downRuntime{Fake: runtime.NewFake()}
	a := &Agent{Runner: &runner.Runner{RT: rt}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	a.checkRuntime(t.Context())
	if rt.starts != 1 || a.blocked != nil {
		t.Fatalf("starts = %d, blocked = %v", rt.starts, a.blocked)
	}
}

// A paused device keeps a stopped engine stopped: its owner may have stopped it on purpose.
func TestCheckRuntimeLeavesAPausedDeviceAlone(t *testing.T) {
	rt := &downRuntime{Fake: runtime.NewFake()}
	a := &Agent{Runner: &runner.Runner{RT: rt}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), paused: api.PauseNow}
	a.checkRuntime(t.Context())
	if rt.starts != 0 || a.blocked == nil {
		t.Fatalf("starts = %d, blocked = %v", rt.starts, a.blocked)
	}
}
