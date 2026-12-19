package daemon

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// LoadProbe measures CPU, memory and disk from /proc and statfs.
type LoadProbe struct {
	Dir string

	mu        sync.Mutex
	idle, tot uint64
	hasPrev   bool

	sensorMu sync.Mutex
	sensors  sensorState
}

// Read returns the current load. CPU is averaged since the previous call.
func (p *LoadProbe) Read() api.Load {
	var l api.Load
	if f, err := os.Open("/proc/meminfo"); err == nil {
		s := bufio.NewScanner(f)
		for s.Scan() {
			fields := strings.Fields(s.Text())
			if len(fields) < 2 {
				continue
			}
			kb, _ := strconv.ParseInt(fields[1], 10, 64)
			switch fields[0] {
			case "MemTotal:":
				l.MemTotal = api.Bytes(kb << 10)
			case "MemAvailable:":
				l.MemFree = api.Bytes(kb << 10)
			}
		}
		f.Close()
	}
	if b, err := os.ReadFile("/proc/stat"); err == nil {
		line, _, _ := strings.Cut(string(b), "\n")
		fields := strings.Fields(line)
		if len(fields) > 5 && fields[0] == "cpu" {
			var tot, idle uint64
			for i, f := range fields[1:] {
				v, _ := strconv.ParseUint(f, 10, 64)
				tot += v
				if i == 3 || i == 4 { // idle and iowait
					idle += v
				}
			}
			p.mu.Lock()
			if p.hasPrev && tot > p.tot {
				l.CPUPercent = 100 * (1 - float64(idle-p.idle)/float64(tot-p.tot))
			}
			p.idle, p.tot, p.hasPrev = idle, tot, true
			p.mu.Unlock()
		}
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(p.Dir, &st); err == nil {
		l.DiskFree = api.Bytes(st.Bavail * uint64(st.Bsize))
	}
	p.sensorMu.Lock()
	defer p.sensorMu.Unlock()
	l.Sensors = p.sensors.read(time.Now())
	return l
}
