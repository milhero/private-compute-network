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

// parseVMStat reads the memory that can be had at once from `vm_stat`: free, inactive and
// speculative pages times the page size its first line names.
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
	return (f + pages["Pages inactive"] + pages["Pages speculative"]) * page, true
}
