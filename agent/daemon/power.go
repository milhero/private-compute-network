package daemon

import (
	"context"
	"errors"
	"os/exec"
	"time"

	"github.com/milhero/private-compute-network/agent/presence"
	"github.com/milhero/private-compute-network/agent/runtime"
)

// shutdownRetry is how long the agent waits before trying the shutdown command again.
const shutdownRetry = 5 * time.Minute

// checkPresence looks at the machine, blocks new jobs while its user needs it, and throttles
// running jobs meanwhile.
func (a *Agent) checkPresence(ctx context.Context) {
	if a.Presence == nil {
		return
	}
	a.mu.Lock()
	ownGPU := false
	for _, t := range a.running {
		ownGPU = ownGPU || a.Runner.UsesGPU(t.job.Spec)
	}
	a.mu.Unlock()
	st := a.Presence.Check(ctx, ownGPU)
	a.mu.Lock()
	if st.Blocked.Text() != a.blockedBy.Text() {
		if st.Blocked != nil {
			a.Log.Info("machine in use, taking no new jobs", "reason", st.Blocked.Text())
		} else {
			a.Log.Info("machine free again")
		}
	}
	a.blockedBy, a.inUse, a.known = st.Blocked, st.InUse, st.Known
	var change []*task
	want := st.Blocked != nil && a.Cfg.Presence.ThrottleCPUs > 0
	for _, t := range a.running {
		if want || t.throttled {
			change = append(change, t)
		}
	}
	a.mu.Unlock()
	th, ok := a.Runner.RT.(runtime.Throttler)
	if !ok {
		return
	}
	for _, t := range change {
		cpus := 0.0
		if want {
			// Applied on every heartbeat while blocked, so containers that started since are
			// throttled too; docker update with unchanged values costs little.
			cpus = a.Cfg.Presence.ThrottleCPUs
		}
		if err := th.Throttle(ctx, t.job.ID, cpus); err != nil {
			a.Log.Warn("throttle job", "job", t.job.ID, "err", err)
			continue
		}
		a.mu.Lock()
		if want != t.throttled {
			a.Log.Info("job throttled", "job", t.job.ID, "on", want)
		}
		t.throttled = want
		a.mu.Unlock()
	}
}

// SetPresenceReport takes the desktop app's report about the user's session.
func (a *Agent) SetPresenceReport(r presence.Report) {
	if a.Presence != nil {
		a.Presence.SetReport(r)
	}
}

// shutdown powers the machine off when the hub asks for it. The hub only asks when it woke the
// machine itself and the machine sat idle; the agent still refuses while jobs run, while someone
// is signed in, or when it cannot tell.
func (a *Agent) shutdown(ctx context.Context) {
	a.mu.Lock()
	argv := a.Cfg.Presence.Shutdown
	busy, inUse, known := len(a.running) > 0, a.inUse, a.known
	recent := !a.shutdownSent.IsZero() && time.Since(a.shutdownSent) < shutdownRetry
	a.mu.Unlock()
	switch {
	case recent || busy:
		return
	case len(argv) == 0:
		a.logOnce("hub asked to shut down, but presence.shutdown in agent.yml names no command")
		return
	case !known || inUse:
		a.logOnce("hub asked to shut down; refusing while someone may use this machine")
		return
	}
	a.mu.Lock()
	a.shutdownSent = time.Now()
	a.mu.Unlock()
	a.Log.Info("shutting the machine down, as the hub asked after waking it", "command", argv)
	if err := a.PowerOff(ctx, argv); err != nil {
		a.Log.Error("shutdown", "err", err)
	}
}

func (a *Agent) logOnce(msg string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Since(a.shutdownLog) > shutdownRetry {
		a.Log.Warn(msg)
		a.shutdownLog = time.Now()
	}
}

func powerOff(ctx context.Context, argv []string) error {
	if len(argv) == 0 {
		return errors.New("no command")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, argv[0], argv[1:]...).CombinedOutput()
	if err != nil {
		return errors.New(err.Error() + ": " + string(out))
	}
	return nil
}
