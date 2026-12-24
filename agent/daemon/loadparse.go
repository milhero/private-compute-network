package daemon

import (
	"bufio"
	"bytes"
	"strconv"
	"strings"
)

// parseIostatCPU reads the busy share of the whole machine from `iostat -C -n 0 -w N -c 2`. Its
// first row is the average since boot, the last one covers the N seconds: user, system, idle.
func parseIostatCPU(out []byte) (float64, bool) {
	rows := strings.Split(strings.TrimSpace(string(out)), "\n")
	f := strings.Fields(rows[len(rows)-1])
	if len(rows) < 4 || len(f) < 3 {
		return 0, false
	}
	idle, err := strconv.ParseFloat(f[2], 64)
	if err != nil || idle < 0 || idle > 100 {
		return 0, false
	}
	return 100 - idle, true
}

// parseVMStat reads the memory a job can have from `vm_stat`, times the page size its first line names.
// macOS keeps files in memory as long as nobody needs it, so little of it is ever free. What it gives up at
// once counts too: files it holds and what programs marked as purgeable, the same that Activity Monitor
// leaves out of "memory used". Inactive pages are the older measure, and the larger one counts.
func parseVMStat(out []byte) (free uint64, ok bool) {
	var page uint64
	pages := map[string]uint64{}
	s := bufio.NewScanner(bytes.NewReader(out))
	for s.Scan() {
		line := s.Text()
		if _, after, found := strings.Cut(line, "page size of "); found {
			n, _, _ := strings.Cut(after, " ")
			page, _ = strconv.ParseUint(n, 10, 64)
			continue
		}
		name, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		if v, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(value), "."), 10, 64); err == nil {
			pages[strings.TrimSpace(name)] = v
		}
	}
	f, okFree := pages["Pages free"]
	if page == 0 || !okFree {
		return 0, false
	}
	inactive := pages["Pages inactive"] + pages["Pages speculative"]
	cached := pages["File-backed pages"] + pages["Pages purgeable"]
	return (f + max(inactive, cached)) * page, true
}
