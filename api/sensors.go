package api

import (
	"encoding/json"
	"math"
	"time"
)

// Names of what a device measures, in Load.Sensors and in stored measurements. A device sends what
// it can read; a missing name means unknown, never zero. Shares are percent, sizes bytes, rates
// per second.
const (
	SensorCPU         = "cpu_percent"
	SensorForeignCPU  = "foreign_cpu_percent" // the part that is not from pcn's own jobs
	SensorBusiestCore = "busiest_core_percent"
	SensorIOWait      = "iowait_percent"
	SensorSteal       = "steal_percent" // time a server's host gave to other virtual machines
	SensorLoad1       = "load1"
	SensorRunnable    = "runnable"
	SensorCPUMHz      = "cpu_mhz"
	SensorCPUTemp     = "cpu_temp"
	SensorCPULimit    = "cpu_speed_limit_percent" // below 100 while macOS slows the processor down

	// The share of the last ten seconds in which some work waited for a resource, and in which all
	// work did.
	SensorCPUWait   = "cpu_wait_percent"
	SensorMemWait   = "mem_wait_percent"
	SensorDiskWait  = "disk_wait_percent"
	SensorMemStall  = "mem_stall_percent"
	SensorDiskStall = "disk_stall_percent"

	SensorMemFree     = "mem_free"
	SensorHostMemFree = "host_mem_free"
	SensorMemCached   = "mem_cached"   // the part of mem_free that holds file cache until a program needs it
	SensorMemPressure = "mem_pressure" // macOS: 1 normal, 2 warning, 4 critical
	SensorSwapUsed    = "swap_used"
	SensorSwapIO      = "swap_io"

	SensorDiskFree  = "disk_free"
	SensorDiskRead  = "disk_read"
	SensorDiskWrite = "disk_write"
	SensorDiskBusy  = "disk_busy_percent"
	SensorNetIn     = "net_in"
	SensorNetOut    = "net_out"

	SensorGPU        = "gpu_percent"
	SensorGPUMemUsed = "gpu_mem_used"
	SensorGPUTemp    = "gpu_temp"
	SensorGPUWatts   = "gpu_watts"
	SensorGPUMHz     = "gpu_mhz"

	SensorJobs    = "jobs"
	SensorJobCPUs = "job_cpus" // cores all jobs of the device use

	// Of one job. The last four count from its start, so their maximum is the total.
	JobCPUs      = "cpus"
	JobMemory    = "memory"
	JobProcesses = "processes"
	JobNetIn     = "net_in_total"
	JobNetOut    = "net_out_total"
	JobDiskRead  = "disk_read_total"
	JobDiskWrite = "disk_write_total"
)

// Values is everything a load report says as one flat list of numbers.
func (l Load) Values() map[string]float64 {
	v := make(map[string]float64, len(l.Sensors)+8)
	for name, x := range l.Sensors {
		if !math.IsNaN(x) && !math.IsInf(x, 0) {
			v[name] = x
		}
	}
	var cpus float64
	for _, u := range l.Jobs {
		cpus += u.CPUs
	}
	v[SensorCPU], v[SensorForeignCPU] = l.CPUPercent, l.ForeignCPU(0)
	v[SensorJobs], v[SensorJobCPUs] = float64(len(l.Jobs)), cpus
	if l.MemTotal > 0 {
		v[SensorMemFree] = float64(l.MemFree)
	}
	if l.HostMemTotal > 0 {
		v[SensorHostMemFree] = float64(l.HostMemFree)
	}
	if l.DiskFree > 0 {
		v[SensorDiskFree] = float64(l.DiskFree)
	}
	return v
}

// Busiest is the load of the processor or of the graphics processor, whichever is higher. A device
// is as slow as its fullest part, so the two are never averaged.
func (l Load) Busiest() float64 { return max(l.CPUPercent, l.Sensors[SensorGPU]) }

// ForeignCPU is the processor load in percent that does not come from pcn's own jobs. cores is used
// when the device did not say how many it has.
func (l Load) ForeignCPU(cores float64) float64 {
	if l.Cores > 0 {
		cores = float64(l.Cores)
	}
	p := l.CPUPercent
	if cores > 0 {
		for _, u := range l.Jobs {
			p -= 100 * u.CPUs / cores
		}
	}
	return max(0, p)
}

// Values is what one job uses as a flat list of numbers.
func (u JobUsage) Values() map[string]float64 {
	v := map[string]float64{JobCPUs: u.CPUs, JobMemory: float64(u.Memory)}
	for name, x := range map[string]float64{JobProcesses: float64(u.Processes), JobNetIn: float64(u.NetIn),
		JobNetOut: float64(u.NetOut), JobDiskRead: float64(u.DiskRead), JobDiskWrite: float64(u.DiskWrite)} {
		if x > 0 {
			v[name] = x
		}
	}
	return v
}

// Measure sums up samples of one value. It is written as [samples, mean, highest].
type Measure struct {
	N         int
	Mean, Max float64
}

// Add counts one more sample.
func (m Measure) Add(x float64) Measure {
	if m.N == 0 {
		return Measure{N: 1, Mean: x, Max: x}
	}
	m.N++
	m.Mean += (x - m.Mean) / float64(m.N)
	m.Max = max(m.Max, x)
	return m
}

func (m Measure) MarshalJSON() ([]byte, error) {
	return json.Marshal([3]float64{float64(m.N), short(m.Mean), short(m.Max)})
}

func (m *Measure) UnmarshalJSON(b []byte) error {
	var v [3]float64
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	m.N, m.Mean, m.Max = int(v[0]), v[1], v[2]
	return nil
}

// short keeps five digits: more would be noise and only fill the database.
func short(x float64) float64 {
	if x == 0 {
		return 0
	}
	p := math.Pow(10, 4-math.Floor(math.Log10(math.Abs(x))))
	if math.IsInf(p, 0) || p == 0 {
		return x
	}
	return math.Round(x*p) / p
}

// Measures maps names to what was measured.
type Measures map[string]Measure

// Add counts one sample of each value.
func (m Measures) Add(values map[string]float64) {
	for name, x := range values {
		m[name] = m[name].Add(x)
	}
}

// JobMeasured is what was measured for one run of a job.
type JobMeasured struct {
	// Start is the device's state when the job was assigned, before it changed anything.
	Start map[string]float64 `json:"start,omitempty"`
	// Device is the device's state during the run, Job what the job itself used.
	Device Measures `json:"device,omitempty"`
	Job    Measures `json:"job,omitempty"`
}

// Influence is a measured value that changes how long jobs take on a device.
type Influence struct {
	Sensor string `json:"sensor"`
	// Effect is how much longer a job takes when the value is high (one standard deviation above its
	// mean) instead of average: 0.1 is 10 % longer, negative is quicker.
	Effect float64 `json:"effect"`
	Mean   float64 `json:"mean"`
	Spread float64 `json:"spread"`
	// Runs is how many runs it was learned from.
	Runs int `json:"runs"`
}

// DeviceMeasurements is what the hub knows about one device over time.
type DeviceMeasurements struct {
	Device string `json:"device"`
	// Now holds the last report.
	Now map[string]float64 `json:"now,omitempty"`
	// Points are minutes or hours, oldest first.
	Points []MeasurePoint `json:"points,omitempty"`
	// Slowdown is how much longer a job takes beside others that ask for all cores: 0.8 is 80 %.
	Slowdown   float64     `json:"slowdown"`
	Influences []Influence `json:"influences,omitempty"`
	// Runs is how many measured runs the hub could learn from.
	Runs int `json:"runs"`
}

// MeasurePoint is one minute or hour of a device.
type MeasurePoint struct {
	At     time.Time `json:"at"`
	Values Measures  `json:"values"`
}
