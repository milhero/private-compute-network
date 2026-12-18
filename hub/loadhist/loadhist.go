// Package loadhist keeps the recent CPU load of each device in memory, one mean per minute.
package loadhist

import (
	"slices"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// History holds minute means per device for a fixed window.
type History struct {
	window time.Duration
	mu     sync.Mutex
	dev    map[string][]minute
}

type minute struct {
	start time.Time
	sum   float64
	n     int
}

// New keeps the given window of history.
func New(window time.Duration) *History {
	return &History{window: window, dev: map[string][]minute{}}
}

// Add records one load sample of a device.
func (h *History) Add(device string, at time.Time, cpu float64) {
	start := at.UTC().Truncate(time.Minute)
	h.mu.Lock()
	defer h.mu.Unlock()
	ms := h.dev[device]
	// Samples nearly always arrive in order; keep the minutes sorted when one does not.
	i, found := slices.BinarySearchFunc(ms, start, func(m minute, t time.Time) int { return m.start.Compare(t) })
	if found {
		ms[i].sum += cpu
		ms[i].n++
	} else {
		ms = slices.Insert(ms, i, minute{start: start, sum: cpu, n: 1})
	}
	latest := ms[len(ms)-1].start.Add(time.Minute)
	h.dev[device] = prune(ms, latest.Add(-h.window))
}

// prune drops the minutes that ended before cutoff.
func prune(ms []minute, cutoff time.Time) []minute {
	i := 0
	for i < len(ms) && !ms[i].start.Add(time.Minute).After(cutoff) {
		i++
	}
	return ms[i:]
}

// Points returns the minute means of the last given minutes up to now, the current minute
// included, oldest first. Devices with no point in that time are left out.
func (h *History) Points(minutes int, now time.Time) map[string][]api.LoadPoint {
	from := now.UTC().Truncate(time.Minute).Add(-time.Duration(minutes-1) * time.Minute)
	h.mu.Lock()
	defer h.mu.Unlock()
	out := map[string][]api.LoadPoint{}
	for name, ms := range h.dev {
		ms = prune(ms, now.Add(-h.window))
		h.dev[name] = ms
		var p []api.LoadPoint
		for _, m := range ms {
			if !m.start.Before(from) && !m.start.After(now) {
				p = append(p, api.LoadPoint{At: m.start, CPUPercent: m.sum / float64(m.n)})
			}
		}
		if len(ms) == 0 {
			delete(h.dev, name)
		}
		if len(p) > 0 {
			out[name] = p
		}
	}
	return out
}
