package daemon

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// sensorState is what the previous reading left for the next one.
type sensorState struct {
	counters counters
	all      cpuTimes
	cores    []cpuTimes
}

func readText(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

// sensors reads everything the kernel and the graphics driver say. What a machine does not have,
// such as temperatures inside a virtual machine, is left out.
func (s *sensorState) read(now time.Time) map[string]float64 {
	out := map[string]float64{}
	if all, cores, runnable := parseStat(readText("/proc/stat")); all.total > 0 {
		if s.all.total > 0 {
			maps.Copy(out, cpuShares(all, s.all, cores, s.cores))
		}
		out[api.SensorRunnable] = runnable
		s.all, s.cores = all, cores
	}
	if f := strings.Fields(readText("/proc/loadavg")); len(f) > 0 {
		if v, err := strconv.ParseFloat(f[0], 64); err == nil {
			out[api.SensorLoad1] = v
		}
	}
	for _, p := range []struct{ file, some, full string }{
		{"cpu", api.SensorCPUWait, ""}, {"memory", api.SensorMemWait, api.SensorMemStall}, {"io", api.SensorDiskWait, api.SensorDiskStall},
	} {
		if some, full, ok := parsePressure(readText("/proc/pressure/" + p.file)); ok {
			out[p.some] = some
			if p.full != "" {
				out[p.full] = full
			}
		}
	}
	if v, ok := meanMHz(readText("/proc/cpuinfo")); ok {
		out[api.SensorCPUMHz] = v
	}
	if v, ok := cpuTemp("/sys/class/hwmon"); ok {
		out[api.SensorCPUTemp] = v
	}
	mem := map[string]float64{}
	for _, line := range strings.Split(readText("/proc/meminfo"), "\n") {
		if f := strings.Fields(line); len(f) >= 2 {
			v, _ := strconv.ParseFloat(f[1], 64)
			mem[f[0]] = v * 1024
		}
	}
	if total, ok := mem["SwapTotal:"]; ok {
		out[api.SensorSwapUsed] = total - mem["SwapFree:"]
	}
	if available, ok := mem["MemAvailable:"]; ok {
		out[api.SensorMemCached] = max(0, available-mem["MemFree:"])
	}

	grows := map[string]float64{}
	for _, line := range strings.Split(readText("/proc/vmstat"), "\n") {
		if f := strings.Fields(line); len(f) == 2 && (f[0] == "pswpin" || f[0] == "pswpout") {
			v, _ := strconv.ParseFloat(f[1], 64)
			grows[api.SensorSwapIO] += v * float64(os.Getpagesize())
		}
	}
	read, written, busy := parseDiskstats(readText("/proc/diskstats"), wholeDisks("/sys/block"))
	grows[api.SensorDiskRead], grows[api.SensorDiskWrite] = read, written
	maps.Copy(grows, busy)
	grows[api.SensorNetIn], grows[api.SensorNetOut] = parseNetDev(readText("/proc/net/dev"))
	var busiest float64
	for name, v := range s.counters.rates(now, grows) {
		if strings.HasPrefix(name, "disk ") {
			busiest = max(busiest, min(100, v/10)) // milliseconds per second
			out[api.SensorDiskBusy] = busiest
			continue
		}
		out[name] = v
	}
	maps.Copy(out, readNvidia())
	return out
}

// wholeDisks lists the disks that are neither made of memory nor of other disks.
func wholeDisks(dir string) map[string]bool {
	out := map[string]bool{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !slices.ContainsFunc([]string{"loop", "ram", "zram", "dm-", "md"}, func(p string) bool { return strings.HasPrefix(e.Name(), p) }) {
			out[e.Name()] = true
		}
	}
	return out
}

func meanMHz(cpuinfo string) (float64, bool) {
	var sum, n float64
	for _, line := range strings.Split(cpuinfo, "\n") {
		if name, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(name) == "cpu MHz" {
			if x, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
				sum, n = sum+x, n+1
			}
		}
	}
	return sum / max(n, 1), n > 0
}

// cpuTemp reads the hottest sensor of the processor in degrees Celsius.
func cpuTemp(dir string) (float64, bool) {
	var hottest float64
	names, _ := filepath.Glob(filepath.Join(dir, "*", "name"))
	for _, name := range names {
		switch strings.TrimSpace(readText(name)) {
		case "coretemp", "k10temp", "zenpower", "cpu_thermal":
		default:
			continue
		}
		inputs, _ := filepath.Glob(filepath.Join(filepath.Dir(name), "temp*_input"))
		for _, in := range inputs {
			if v, err := strconv.ParseFloat(strings.TrimSpace(readText(in)), 64); err == nil {
				hottest = max(hottest, v/1000)
			}
		}
	}
	return hottest, hottest > 0
}
