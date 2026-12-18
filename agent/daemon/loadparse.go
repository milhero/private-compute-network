package daemon

import (
	"bufio"
	"bytes"
	"strconv"
	"strings"
)

// parsePSCPU sums the per-process CPU column of `ps -A -o %cpu=` and turns it into a share of
// the whole machine: ps counts 100 per busy core.
func parsePSCPU(out []byte, ncpu int) float64 {
	if ncpu <= 0 {
		return 0
	}
	var sum float64
	s := bufio.NewScanner(bytes.NewReader(out))
	for s.Scan() {
		if v, err := strconv.ParseFloat(strings.TrimSpace(s.Text()), 64); err == nil && v > 0 {
			sum += v
		}
	}
	return min(sum/float64(ncpu), 100)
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
