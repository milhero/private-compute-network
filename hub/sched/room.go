package sched

import (
	"fmt"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/forecast"
	"github.com/milhero/private-compute-network/hub/store"
)

// A device with automatic max_jobs takes another job beside running ones only while there is room
// for it. Its first job needs no more than the limits, as everywhere.
const (
	// autoCPUShare is how far the cores jobs ask for may exceed the device's limit. Less than for a
	// fixed max_jobs, where a person decided how many jobs fit.
	autoCPUShare = 1.1
	// fullCPU is the measured load from which another job would only slow the others down.
	fullCPU = 85.0
	// memoryReserve stays free for the system and the programs of the person at the device.
	memoryReserve = 2 * api.GiB
	// peakRuns is how many measured runs it takes to plan with less memory than a job asks for, and
	// peakMargin what is added to the highest of them.
	peakRuns   = 3
	peakMargin = 1.3
	// cpuMargin is added to the cores the busiest measured run used on average.
	cpuMargin = 1.2
	minExpect = 512 * api.MiB
)

// declaredMemory is the most a job and its services can use.
func declaredMemory(spec api.JobSpec) api.Bytes { return spec.Resources.Memory + spec.ServiceMemory() }

// mostMemory is what the jobs of the largest device may use; 0 while there is none or it has no limit. In a
// network of small devices a job that leaves its memory open makes do with that, see api.JobSpec.Within.
func mostMemory(devices []api.Device) (most api.Bytes) {
	for _, d := range devices {
		if d.Limits.MaxJobs <= 0 {
			continue
		}
		if d.Limits.Memory <= 0 {
			return 0
		}
		most = max(most, d.Limits.Memory)
	}
	return most
}

// expectedMemory is what a job will likely use: the highest of its measured runs plus a margin, and
// never more than it may use. Without enough measured runs it is all the job may use.
func expectedMemory(spec api.JobSpec, history []store.Run) api.Bytes {
	var peak api.Bytes
	n := 0
	for _, r := range history {
		if r.PeakMemory > 0 {
			n++
			peak = max(peak, r.PeakMemory)
		}
	}
	declared := declaredMemory(spec)
	if n < peakRuns {
		return declared
	}
	return min(declared, max(minExpect, api.Bytes(float64(peak)*peakMargin)))
}

// expecter returns a function that fills in what a job will likely use. It looks up each kind of job
// once.
func (s *Scheduler) expecter(devices []api.Device) func(*store.JobRow) {
	learned := s.crowd(devices)
	memory := s.memoryExpecter()
	most := mostMemory(devices)
	return func(j *store.JobRow) {
		j.Spec = j.Spec.Within(most)
		j.Expected, j.ExpectedCPUs = memory(j.Spec), learned.cpus(j.Spec)
	}
}

func (s *Scheduler) memoryExpecter() func(api.JobSpec) api.Bytes {
	known := map[string]api.Bytes{}
	return func(spec api.JobSpec) api.Bytes {
		key := fmt.Sprintf("%s\x00%s\x00%d\x00%d", spec.Project, spec.Name, spec.Shards, declaredMemory(spec))
		if b, ok := known[key]; ok {
			return b
		}
		history, err := s.Store.History(spec.Project, spec.Name, spec.Shards, forecast.HistoryRuns)
		if err != nil {
			return declaredMemory(spec)
		}
		known[key] = expectedMemory(spec, history)
		return known[key]
	}
}

// wantedCPUs is the cores a job will likely keep busy, or those it asks for while nobody knows.
func wantedCPUs(j store.JobRow) float64 {
	if j.ExpectedCPUs > 0 {
		return j.ExpectedCPUs
	}
	return j.Spec.Resources.CPUs
}

// noRoom reports whether a job would not fit beside those a device with automatic max_jobs already
// runs.
func noRoom(job store.JobRow, d api.Device, u Usage) bool {
	if u.Jobs == 0 {
		return false
	}
	if d.Limits.CPUs > 0 && u.ExpectedCPUs+wantedCPUs(job) > d.Limits.CPUs*autoCPUShare {
		return true
	}
	if d.Load.CPUPercent >= fullCPU {
		return true
	}
	need := job.Expected
	if need <= 0 {
		need = declaredMemory(job.Spec)
	}
	if d.Limits.Memory > 0 && u.Expected+need > d.Limits.Memory {
		return true
	}
	// What is free now still has to hold what the running jobs have yet to take.
	free := d.Load.MemFree
	if d.Load.HostMemTotal > 0 {
		// Windows counts the file cache inside WSL as used, though a job gets it without asking Windows.
		free = min(free, d.Load.HostMemFree+api.Bytes(d.Load.Sensors[api.SensorMemCached]))
	}
	return d.Load.MemTotal > 0 && need+u.Growth+memoryReserve > free
}
