package store

import (
	"math"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// DefaultBusyPercent is the CPU load of other programs from which a device takes no new jobs.
const DefaultBusyPercent = 85

const (
	// overloadAfter is how long the load must stay that high: a program that starts, or a job that
	// just ended, fills the processor for a moment only.
	overloadAfter = 30 * time.Second
	// calmAfter is how long it must stay overloadGap points below again, so that a device whose
	// load swings around the limit does not come and go.
	calmAfter   = time.Minute
	overloadGap = 15
)

// overload watches how busy devices are with work that is not pcn's. A server that hosts
// applications has no presence rules to protect it, so the hub does it for every device.
type overload struct {
	mu  sync.Mutex
	dev map[string]overloadState
}

type overloadState struct {
	seen time.Time
	// since is when the load crossed the line that would change busy; zero while it has not.
	since time.Time
	busy  bool
	// percent is the load that made it busy; it stays the reason while the device calms down.
	percent int
}

// check takes one heartbeat and returns the reason to give the device no new jobs, or nil.
func (o *overload) check(name string, now time.Time, limit float64, hb api.Heartbeat) *api.Reason {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.dev == nil {
		o.dev = map[string]overloadState{}
	}
	st := o.dev[name]
	// Beside its own jobs a device's load cannot be told apart well enough, and there the
	// scheduler looks for room anyway.
	if limit <= 0 || len(hb.Running) > 0 || now.Sub(st.seen) > OnlineAfter {
		st = overloadState{}
	}
	st.seen = now
	load := hb.Load.ForeignCPU(hb.Limits.CPUs)
	if load >= limit {
		st.percent = int(math.Round(load))
	}
	crossed, long := load >= limit, overloadAfter
	if st.busy {
		crossed, long = load < limit-overloadGap, calmAfter
	}
	switch {
	case limit <= 0 || len(hb.Running) > 0 || !crossed:
		st.since = time.Time{}
	case st.since.IsZero():
		st.since = now
	case now.Sub(st.since) >= long:
		st.busy, st.since = !st.busy, time.Time{}
	}
	o.dev[name] = st
	if !st.busy {
		return nil
	}
	return api.ReasonCPUBusy(st.percent)
}
