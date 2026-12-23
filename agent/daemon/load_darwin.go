package daemon

import (
	"context"
	"log/slog"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/fsutil"
)

// LoadProbe measures CPU, memory and disk on macOS with the system tools, since the agent is
// built without cgo.
type LoadProbe struct {
	Dir string
	// Log gets one line per tool that fails; nil uses the default logger.
	Log *slog.Logger

	mu     sync.Mutex
	logged map[string]bool
	// cpu is the last finished measurement; measuring is set while the next one runs.
	cpu       float64
	measuring bool

	sensorMu sync.Mutex
	sensors  sensorState
}

// cpuWindow is how long one CPU measurement takes. It fills most of the time between two
// heartbeats, so a short burst counts for what it was.
const cpuWindow = 8 * time.Second

// Read returns the current load. A tool that fails leaves its field at 0.
func (p *LoadProbe) Read() api.Load {
	l := api.Load{CPUPercent: p.cpuPercent()}
	if out, ok := p.run("sysctl", "-n", "hw.memsize"); ok {
		if v, err := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64); err == nil {
			l.MemTotal = api.Bytes(v)
		}
	}
	if out, ok := p.run("vm_stat"); ok {
		if free, ok := parseVMStat(out); ok {
			l.MemFree = api.Bytes(free)
		}
	}
	if free, ok := fsutil.DiskFree(p.Dir); ok {
		l.DiskFree = api.Bytes(free)
	}
	p.sensorMu.Lock()
	defer p.sensorMu.Unlock()
	l.Sensors = p.sensors.read(time.Now(), p.run)
	return l
}

// cpuPercent returns the last measurement and starts the next in the background, so a heartbeat
// never waits for one. The first call returns 0, as on Linux.
func (p *LoadProbe) cpuPercent() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.measuring {
		p.measuring = true
		go p.measureCPU()
	}
	return p.cpu
}

// measureCPU asks iostat, which reads the counters of the kernel. They hold the time of every
// process; adding up what ps lists would miss those that start and end in between, such as the
// steps of a build.
func (p *LoadProbe) measureCPU() {
	window := strconv.Itoa(int(cpuWindow / time.Second))
	var cpu float64
	if out, ok := p.runFor(cpuWindow+5*time.Second, "iostat", "-C", "-n", "0", "-w", window, "-c", "2"); ok {
		cpu, _ = parseIostatCPU(out)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cpu, p.measuring = cpu, false
}

func (p *LoadProbe) run(name string, args ...string) ([]byte, bool) {
	return p.runFor(5*time.Second, name, args...)
}

func (p *LoadProbe) runFor(timeout time.Duration, name string, args ...string) ([]byte, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err == nil {
		return out, true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.logged[name] {
		if p.logged == nil {
			p.logged = map[string]bool{}
		}
		p.logged[name] = true
		log := p.Log
		if log == nil {
			log = slog.Default()
		}
		log.Warn("cannot read the load", "tool", name, "err", err)
	}
	return nil, false
}
