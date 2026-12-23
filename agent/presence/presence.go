// Package presence tells whether the machine belongs to the person at it right now: a game or
// another heavy program of theirs runs, or someone is signed in. It looks at nothing more than
// that: GPU load, program names, sessions, and what the desktop app reports.
package presence

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/config"
)

// ReportTTL is how long a report from the desktop app counts.
const ReportTTL = time.Minute

// gpuSamples is how many samples in a row must be over the threshold; a single spike, such as a
// video starting, does not block.
const gpuSamples = 2

// Report is what the desktop app tells the agent about the signed-in user's session.
type Report struct {
	// Fullscreen is set while a full-screen program, usually a game, is in front.
	Fullscreen bool `json:"fullscreen"`
	// Idle is how long since the last keyboard or mouse input.
	Idle api.Duration `json:"idle"`
	// HostCPU is the CPU load of the whole machine, from an app that can see more than the agent
	// (the Windows app, while the agent runs inside WSL).
	HostCPU *float64 `json:"host_cpu_percent,omitempty"`
	// HostMemFree and HostMemTotal are the memory of the whole machine, from the same app.
	HostMemFree  api.Bytes `json:"host_mem_free,omitempty"`
	HostMemTotal api.Bytes `json:"host_mem_total,omitempty"`
}

// Env reads the machine; tests replace it.
type Env struct {
	// GPU returns the busiest GPU's utilization in percent; ok is false without a readable GPU.
	GPU func(ctx context.Context) (percent int, ok bool)
	// GPUSamples replaces gpuSamples where it is not 0.
	GPUSamples int
	// Programs lists running program names and command lines, in lower case.
	Programs func(ctx context.Context) ([]string, error)
	// SignedIn reports whether someone has a session on the machine; known is false when that
	// cannot be told.
	SignedIn func(ctx context.Context) (in, known bool)
	// OnBattery reports whether the machine runs on its own battery.
	OnBattery func(ctx context.Context) bool
	Now       func() time.Time
}

// State is one look at the machine.
type State struct {
	// Blocked says why the machine takes no new jobs, e.g. gaming; nil when free.
	Blocked *api.Reason
	// InUse is set while someone is signed in or the desktop app reports activity.
	InUse bool
	// Known is false when it cannot be told whether someone uses the machine.
	Known bool
	// Active is set while someone works at the machine: the desktop app reports recent input,
	// or, without a report, someone is signed in.
	Active bool
	// OnBattery is set while the machine runs on its own battery.
	OnBattery bool
}

// DefaultActiveIdle is how recent input must be to count as working at the machine.
const DefaultActiveIdle = 2 * time.Minute

// Monitor keeps the state between samples.
type Monitor struct {
	Cfg config.Presence
	Env Env

	mu       sync.Mutex
	report   Report
	reportAt time.Time
	gpuHigh  int
	busyAt   time.Time
	reason   *api.Reason
}

// New returns a monitor for this machine.
func New(cfg config.Presence) *Monitor {
	return &Monitor{Cfg: cfg, Env: SystemEnv()}
}

// SetReport stores a report from the desktop app.
func (m *Monitor) SetReport(r Report) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.report, m.reportAt = r, m.now()
}

// HostCPU returns the CPU load from the desktop app's report while that report is fresh.
func (m *Monitor) HostCPU() (float64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.report.HostCPU == nil || m.reportAt.IsZero() || m.now().Sub(m.reportAt) >= ReportTTL {
		return 0, false
	}
	return *m.report.HostCPU, true
}

// HostMemory returns the memory of the whole machine from the desktop app's report while that report
// is fresh.
func (m *Monitor) HostMemory() (free, total api.Bytes, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.report.HostMemTotal <= 0 || m.reportAt.IsZero() || m.now().Sub(m.reportAt) >= ReportTTL {
		return 0, 0, false
	}
	return m.report.HostMemFree, m.report.HostMemTotal, true
}

func (m *Monitor) now() time.Time {
	if m.Env.Now != nil {
		return m.Env.Now()
	}
	return time.Now()
}

// Check samples the machine. ownGPU is set while pcn itself runs a GPU job, whose load must not
// block the machine.
func (m *Monitor) Check(ctx context.Context, ownGPU bool) State {
	raw := m.busy(ctx, ownGPU)
	battery := m.Env.OnBattery != nil && m.Env.OnBattery(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if raw != nil {
		m.busyAt, m.reason = now, raw
	}
	st := State{OnBattery: battery}
	if !m.busyAt.IsZero() && now.Sub(m.busyAt) < max(m.Cfg.Calm.D(), time.Second) {
		st.Blocked = m.reason
	}
	fresh := !m.reportAt.IsZero() && now.Sub(m.reportAt) < ReportTTL
	if fresh {
		st.InUse, st.Known = true, true
		activeIdle := m.Cfg.ActiveIdle.D()
		if activeIdle <= 0 {
			activeIdle = DefaultActiveIdle
		}
		st.Active = m.report.Idle.D() < activeIdle
	}
	if m.Env.SignedIn != nil {
		if in, known := m.Env.SignedIn(ctx); known {
			st.InUse, st.Known = st.InUse || in, true
			if !fresh {
				st.Active = in
			}
		}
	}
	return st
}

// busy returns why the machine is busy at this moment, without the calm period.
func (m *Monitor) busy(ctx context.Context, ownGPU bool) *api.Reason {
	m.mu.Lock()
	rep, fresh := m.report, !m.reportAt.IsZero() && m.now().Sub(m.reportAt) < ReportTTL
	m.mu.Unlock()
	if m.Cfg.Fullscreen && fresh && rep.Fullscreen {
		return api.ReasonGaming()
	}
	if len(m.Cfg.Processes) > 0 && m.Env.Programs != nil {
		if progs, err := m.Env.Programs(ctx); err == nil {
			if p := matchProgram(m.Cfg.Processes, progs); p != "" {
				return api.ReasonProcess(p)
			}
		}
	}
	if m.Cfg.GPUPercent > 0 && !ownGPU && m.Env.GPU != nil {
		pct, ok := m.Env.GPU(ctx)
		m.mu.Lock()
		if ok && pct > m.Cfg.GPUPercent {
			m.gpuHigh++
		} else {
			m.gpuHigh = 0
		}
		need := gpuSamples
		if m.Env.GPUSamples > 0 {
			need = m.Env.GPUSamples
		}
		high := m.gpuHigh >= need
		m.mu.Unlock()
		if high {
			return api.ReasonGPUBusy(pct)
		}
	}
	return nil
}

// matchProgram returns the first configured name that is running. A name matches a program
// whose name is the same with or without ".exe", or, for a script like "train.py", any command
// line that contains it.
func matchProgram(names, progs []string) string {
	for _, n := range names {
		want := strings.ToLower(strings.TrimSpace(n))
		if want == "" {
			continue
		}
		bare := strings.TrimSuffix(want, ".exe")
		if slices.ContainsFunc(progs, func(p string) bool {
			if p == want || p == bare || p == bare+".exe" {
				return true
			}
			return strings.Contains(want, ".") && !strings.HasSuffix(want, ".exe") && strings.Contains(p, want)
		}) {
			return n
		}
	}
	return ""
}
