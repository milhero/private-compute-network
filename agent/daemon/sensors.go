package daemon

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// counters turns numbers that only ever grow into rates per second.
type counters struct {
	at   time.Time
	last map[string]float64
}

// rates returns the growth per second of each counter since the previous call. A counter that is
// new or went back, after a restart of its source, is left out.
func (c *counters) rates(now time.Time, cur map[string]float64) map[string]float64 {
	out := map[string]float64{}
	if dt := now.Sub(c.at).Seconds(); c.last != nil && dt > 0 {
		for name, v := range cur {
			if before, ok := c.last[name]; ok && v >= before {
				out[name] = (v - before) / dt
			}
		}
	}
	c.at, c.last = now, cur
	return out
}

// parseStat reads /proc/stat: the jiffies of all cores and of each, by kind.
type cpuTimes struct{ total, idle, iowait, steal float64 }

func parseStat(text string) (all cpuTimes, cores []cpuTimes, runnable float64) {
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "procs_running" {
			runnable, _ = strconv.ParseFloat(f[1], 64)
		}
		if len(f) < 9 || !strings.HasPrefix(f[0], "cpu") {
			continue
		}
		var t cpuTimes
		// user nice system idle iowait irq softirq steal; guest time is already part of user.
		for i, s := range f[1:9] {
			v, _ := strconv.ParseFloat(s, 64)
			t.total += v
			switch i {
			case 3:
				t.idle = v
			case 4:
				t.iowait = v
			case 7:
				t.steal = v
			}
		}
		if f[0] == "cpu" {
			all = t
		} else {
			cores = append(cores, t)
		}
	}
	return all, cores, runnable
}

// cpuShares compares two readings of /proc/stat.
func cpuShares(all, allBefore cpuTimes, cores, coresBefore []cpuTimes) map[string]float64 {
	out := map[string]float64{}
	if dt := all.total - allBefore.total; dt > 0 {
		out[api.SensorIOWait] = 100 * max(0, all.iowait-allBefore.iowait) / dt
		out[api.SensorSteal] = 100 * max(0, all.steal-allBefore.steal) / dt
	}
	if len(cores) == len(coresBefore) {
		busiest, known := 0.0, false
		for i, c := range cores {
			if dt := c.total - coresBefore[i].total; dt > 0 {
				idle := c.idle + c.iowait - coresBefore[i].idle - coresBefore[i].iowait
				busiest, known = max(busiest, 100*(1-idle/dt)), true
			}
		}
		if known {
			out[api.SensorBusiestCore] = busiest
		}
	}
	return out
}

// parsePressure reads the ten-second shares from /proc/pressure/*.
func parsePressure(text string) (some, full float64, ok bool) {
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimPrefix(f[1], "avg10="), 64)
		if err != nil {
			continue
		}
		switch f[0] {
		case "some":
			some, ok = v, true
		case "full":
			full = v
		}
	}
	return some, full, ok
}

// parseDiskstats sums what whole disks read and wrote in bytes and returns the milliseconds each
// was busy. disks names the whole disks; partitions would count twice.
func parseDiskstats(text string, disks map[string]bool) (read, written float64, busy map[string]float64) {
	busy = map[string]float64{}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 13 || !disks[f[2]] {
			continue
		}
		r, _ := strconv.ParseFloat(f[5], 64)
		w, _ := strconv.ParseFloat(f[9], 64)
		b, _ := strconv.ParseFloat(f[12], 64)
		read, written = read+r*512, written+w*512
		busy["disk "+f[2]] = b
	}
	return read, written, busy
}

// virtualNet are interfaces whose traffic passes a real one as well or never leaves the machine.
var virtualNet = []string{"lo", "docker", "br-", "veth", "virbr", "bridge", "vmenet", "utun", "gif", "stf", "anpi", "awdl", "llw", "ap"}

func realNet(name string) bool {
	for _, p := range virtualNet {
		if strings.HasPrefix(name, p) {
			return false
		}
	}
	return true
}

// parseNetDev sums the bytes of the real interfaces in /proc/net/dev.
func parseNetDev(text string) (in, out float64) {
	for _, line := range strings.Split(text, "\n") {
		name, rest, ok := strings.Cut(line, ":")
		f := strings.Fields(rest)
		if !ok || len(f) < 9 || !realNet(strings.TrimSpace(name)) {
			continue
		}
		a, _ := strconv.ParseFloat(f[0], 64)
		b, _ := strconv.ParseFloat(f[8], 64)
		in, out = in+a, out+b
	}
	return in, out
}

// parseNetstat sums the bytes of the real interfaces in `netstat -ibn` of macOS. Each interface has
// one line per address with the same numbers; only its link line counts.
func parseNetstat(text string) (in, out float64) {
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 10 || !strings.HasPrefix(f[2], "<Link#") || !realNet(f[0]) {
			continue
		}
		n := len(f)
		a, _ := strconv.ParseFloat(f[n-5], 64)
		b, _ := strconv.ParseFloat(f[n-2], 64)
		in, out = in+a, out+b
	}
	return in, out
}

// nvidiaQuery is what parseNvidia reads, in this order.
const nvidiaQuery = "utilization.gpu,memory.used,temperature.gpu,power.draw,clocks.gr"

// parseNvidia reads `nvidia-smi --query-gpu=... --format=csv,noheader,nounits`. With several cards
// the busiest counts for the load and the hottest for the temperature; memory and power add up.
func parseNvidia(text string) map[string]float64 {
	out := map[string]float64{}
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		f := strings.Split(line, ",")
		if len(f) != 5 {
			continue
		}
		for i, name := range []string{api.SensorGPU, api.SensorGPUMemUsed, api.SensorGPUTemp, api.SensorGPUWatts, api.SensorGPUMHz} {
			v, err := strconv.ParseFloat(strings.TrimSpace(f[i]), 64)
			if err != nil {
				continue // "[N/A]": this card does not say
			}
			switch name {
			case api.SensorGPUMemUsed:
				out[name] += v * float64(api.MiB)
			case api.SensorGPUWatts:
				out[name] += v
			default:
				out[name] = max(out[name], v)
			}
		}
	}
	return out
}

// parseSpeedLimit reads `pmset -g therm`: without a recorded limit the processor runs at full speed.
func parseSpeedLimit(text string) float64 {
	for _, line := range strings.Split(text, "\n") {
		if name, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(name) == "CPU_Speed_Limit" {
			if x, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
				return x
			}
		}
	}
	return 100
}

// parseSwapUsage reads the used part of `sysctl -n vm.swapusage` in bytes.
func parseSwapUsage(text string) (float64, bool) {
	_, rest, ok := strings.Cut(text, "used = ")
	if !ok {
		return 0, false
	}
	n, _, _ := strings.Cut(rest, "M")
	v, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
	return v * float64(api.MiB), err == nil
}

// parseDeviceUtilization reads the load of the graphics processor from `ioreg -c IOAccelerator`.
func parseDeviceUtilization(text string) (float64, bool) {
	_, rest, ok := strings.Cut(text, `"Device Utilization %"=`)
	if !ok {
		return 0, false
	}
	end := strings.IndexFunc(rest, func(r rune) bool { return r < '0' || r > '9' })
	if end < 0 {
		end = len(rest)
	}
	v, err := strconv.ParseFloat(rest[:end], 64)
	return v, err == nil
}

// readNvidia asks the driver's tool; nil without one or when it does not answer in time.
func readNvidia() map[string]float64 {
	path, err := exec.LookPath("nvidia-smi")
	if err != nil {
		// Where WSL keeps the tools of the Windows driver; services do not have it in their path.
		if path, err = exec.LookPath("/usr/lib/wsl/lib/nvidia-smi"); err != nil {
			return nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--query-gpu="+nvidiaQuery, "--format=csv,noheader,nounits").Output()
	if err != nil {
		return nil
	}
	return parseNvidia(string(out))
}
