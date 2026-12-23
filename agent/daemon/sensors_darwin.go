package daemon

import (
	"bytes"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/agent/presence"
	"github.com/milhero/private-compute-network/api"
)

// sensorState is what the previous reading left for the next one.
type sensorState struct{ counters counters }

// read asks the system tools. macOS gives temperatures only to programs of the administrator;
// whether heat slows the processor down it tells everyone.
func (s *sensorState) read(now time.Time, run func(string, ...string) ([]byte, bool)) map[string]float64 {
	out := map[string]float64{}
	if b, ok := run("sysctl", "-n", "vm.loadavg"); ok {
		if f := strings.Fields(strings.Trim(strings.TrimSpace(string(b)), "{}")); len(f) > 0 {
			if v, err := strconv.ParseFloat(strings.ReplaceAll(f[0], ",", "."), 64); err == nil {
				out[api.SensorLoad1] = v
			}
		}
	}
	if b, ok := run("sysctl", "-n", "vm.swapusage"); ok {
		if v, ok := parseSwapUsage(strings.ReplaceAll(string(b), ",", ".")); ok {
			out[api.SensorSwapUsed] = v
		}
	}
	if b, ok := run("sysctl", "-n", "kern.memorystatus_vm_pressure_level"); ok {
		if v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64); err == nil {
			out[api.SensorMemPressure] = v
		}
	}
	if b, ok := run("pmset", "-g", "therm"); ok {
		out[api.SensorCPULimit] = parseSpeedLimit(string(b))
	}
	if b, ok := run("ioreg", presence.MacGPUArgs...); ok {
		if v, ok := presence.ParseMacGPU(string(b)); ok {
			out[api.SensorGPU] = float64(v)
		}
	}
	grows := map[string]float64{}
	if b, ok := run("netstat", "-ibn"); ok {
		grows[api.SensorNetIn], grows[api.SensorNetOut] = parseNetstat(string(b))
	}
	if b, ok := run("vm_stat"); ok {
		if v, ok := parseSwaps(b); ok {
			grows[api.SensorSwapIO] = v
		}
	}
	maps.Copy(out, s.counters.rates(now, grows))
	return out
}

// parseSwaps reads the bytes `vm_stat` counted to and from the swap files.
func parseSwaps(out []byte) (float64, bool) {
	page, sum, found := 0.0, 0.0, false
	for _, line := range strings.Split(string(bytes.TrimSpace(out)), "\n") {
		if _, after, ok := strings.Cut(line, "page size of "); ok {
			n, _, _ := strings.Cut(after, " ")
			page, _ = strconv.ParseFloat(n, 64)
		}
		if name, v, ok := strings.Cut(line, ":"); ok && (name == "Swapins" || name == "Swapouts") {
			if x, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(v), "."), 64); err == nil {
				sum, found = sum+x, true
			}
		}
	}
	return sum * page, found && page > 0
}
