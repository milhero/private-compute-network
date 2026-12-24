package daemon

import (
	"context"
	"errors"
	"math"
	"os/exec"
	"time"

	"github.com/milhero/private-compute-network/agent/presence"
	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/config"
)

// shutdownRetry is how long the agent waits before trying the shutdown command again.
const shutdownRetry = 5 * time.Minute

// checkPresence looks at the machine, blocks new jobs while its user needs it, and throttles
// running jobs meanwhile. While someone works at the machine, presence.while_active decides what
// jobs do: run as usual (full), run throttled (gentle) or start no new ones (away). On battery the
// machine takes only jobs that name it, unless presence.battery is set.
func (a *Agent) checkPresence(ctx context.Context) {
	if a.Presence == nil {
		return
	}
	a.mu.Lock()
	ownGPU := false
	for _, t := range a.running {
		ownGPU = ownGPU || a.Runner.UsesGPU(t.job.Spec)
	}
	// The desktop app may change these settings at any time.
	pc, limitCPUs := a.Cfg.Presence, a.Cfg.Limits.CPUs
	a.mu.Unlock()
	st := a.Presence.Check(ctx, ownGPU)
	th, canThrottle := a.Runner.RT.(runtime.Throttler)
	mode := a.whileActive(pc.WhileActive, canThrottle)
	blocked := st.Blocked
	if blocked == nil && st.Active && mode == config.WhileActiveAway {
		blocked = api.ReasonInUse()
	}
	if blocked == nil && st.OnBattery && !pc.Battery {
		blocked = api.NewReason(api.ReasonCodeOnBattery)
	}
	// What a running job keeps: the throttle while blocked, or a share of the machine while
	// someone works at it in gentle mode; 0 leaves it alone.
	cpus := 0.0
	switch {
	case st.Blocked != nil && pc.ThrottleCPUs > 0:
		cpus = pc.ThrottleCPUs
	case st.Active && mode == config.WhileActiveGentle:
		cpus = pc.ThrottleCPUs
		if cpus <= 0 {
			cpus = max(1, math.Floor(limitCPUs/4))
		}
	}
	want := cpus > 0
	a.mu.Lock()
	if blocked.Text() != a.blockedBy.Text() {
		if blocked != nil {
			a.Log.Info("taking no new jobs", "reason", blocked.Text())
		} else {
			a.Log.Info("taking new jobs again")
		}
	}
	a.blockedBy, a.inUse, a.known, a.onBattery = blocked, st.InUse, st.Known, st.OnBattery
	var change []*task
	for _, t := range a.running {
		// A job a person started here anyway keeps what it asked for.
		forced := t.job.Placement != nil && t.job.Placement.Force
		if want && !forced || t.throttled {
			change = append(change, t)
		}
	}
	a.mu.Unlock()
	if !canThrottle {
		return
	}
	for _, t := range change {
		// Applied on every heartbeat while wanted, so containers that started since are throttled
		// too; docker update with unchanged values costs little.
		if err := th.Throttle(ctx, t.job.ID, cpus); err != nil {
			a.Log.Warn("throttle job", "job", t.job.ID, "err", err)
			continue
		}
		a.mu.Lock()
		if want != t.throttled {
			a.Log.Info("job throttled", "job", t.job.ID, "on", want, "cpus", cpus)
		}
		t.throttled = want
		a.mu.Unlock()
	}
}

// whileActive is the mode in effect: gentle needs a runtime that can throttle and acts as away
// without one.
func (a *Agent) whileActive(mode string, canThrottle bool) string {
	if mode == "" {
		mode = config.WhileActiveFull
	}
	if mode == config.WhileActiveGentle && !canThrottle {
		a.mu.Lock()
		if !a.gentleLogged {
			a.gentleLogged = true
			a.Log.Warn("this container runtime cannot throttle jobs; while_active gentle acts as away")
		}
		a.mu.Unlock()
		return config.WhileActiveAway
	}
	return mode
}

// Modes lists the while_active modes this device supports, for the app.
func (a *Agent) Modes() []string {
	if _, ok := a.Runner.RT.(runtime.Throttler); ok {
		return []string{config.WhileActiveFull, config.WhileActiveGentle, config.WhileActiveAway}
	}
	return []string{config.WhileActiveFull, config.WhileActiveAway}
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
