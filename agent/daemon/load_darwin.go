package daemon

import (
	"context"
	"log/slog"
	"os/exec"
	goruntime "runtime"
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

	sensorMu sync.Mutex
	sensors  sensorState
}

// Read returns the current load. A tool that fails leaves its field at 0.
func (p *LoadProbe) Read() api.Load {
	var l api.Load
	if out, ok := p.run("ps", "-A", "-o", "%cpu="); ok {
		l.CPUPercent = parsePSCPU(out, goruntime.NumCPU())
	}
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

func (p *LoadProbe) run(name string, args ...string) ([]byte, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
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
