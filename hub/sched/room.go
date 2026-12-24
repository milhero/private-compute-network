package sched

import (
	"fmt"
	"slices"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/forecast"
	"github.com/milhero/private-compute-network/hub/store"
)

// A device takes another job beside running ones only while there is room for it. Its first job needs no
// more than the limits.
const (
	// autoCPUShare is how far the cores jobs likely keep busy may exceed the device's limit, and fixedCPUShare
	// the same for a fixed max_jobs, where a person decided how many jobs fit.
	autoCPUShare  = 1.1
	fixedCPUShare = 1.5
	// fullCPU is the measured load from which another job would only slow the others down.
	fullCPU = 85.0
	// memoryReserve stays free for the system and the programs of the person at the device.
	memoryReserve = 2 * api.GiB
	// peakRuns is how many measured runs it takes to know a job well. Then peakMargin is added to the most
	// memory it was seen using, and cpuMargin to the cores its busiest run used on average.
	peakRuns   = 3
	peakMargin = 1.3
	cpuMargin  = 1.2
	minExpect  = 512 * api.MiB
)

// margin is what planning adds to the most that n measured runs used. The first run of a job already says
// more than what somebody wrote down for it, but it gets twice as much: another one may need more.
func margin(n int, known float64) float64 {
	switch {
	case n >= peakRuns:
		return known
	case n == 2:
		return known + 0.3
	}
	return 2
}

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
// never more than it may use. Runs that did not succeed may have ended before the job needed most: they
// count only while there are no others, and then it takes several. Without measured runs it is all the job
// may use. What one of them ran out of counts whatever became of it.
func expectedMemory(spec api.JobSpec, history []store.Run) api.Bytes {
	var peak, tried, needs api.Bytes
	n, failed := 0, 0
	for _, r := range history {
		needs = max(needs, r.NeedsMemory)
		switch {
		case r.PeakMemory <= 0:
		case r.State == api.JobSucceeded:
			n++
			peak = max(peak, r.PeakMemory)
		default:
			failed++
			tried = max(tried, r.PeakMemory)
		}
	}
	if n == 0 && failed >= peakRuns {
		n, peak = failed, tried
	}
	declared := declaredMemory(spec)
	if n == 0 {
		return declared
	}
	return min(declared, max(minExpect, needs, api.Bytes(float64(peak)*margin(n, peakMargin))))
}

// doesWith reports whether earlier runs show that a job makes do with less memory than it asks for.
func doesWith(j store.JobRow, memory api.Bytes) bool { return j.Expected > 0 && j.Expected <= memory }

// Leased is a job as a device runs it. It never gets more cores and memory than the device gives to jobs:
// fewer cores only make it slower, and less memory is given only where earlier runs show that it is enough,
// see doesWith, or where a person put the job.
func Leased(j store.JobRow, d api.Device) api.JobSpec {
	spec := j.Spec.Within(d.Limits.Memory)
	if j.ForcedOn(d.Name) {
		return spec.CappedTo(d.Limits)
	}
	if d.Limits.CPUs > 0 {
		spec.Resources.CPUs = min(spec.Resources.CPUs, d.Limits.CPUs)
	}
	if m := d.Limits.Memory; m > 0 && declaredMemory(spec) > m {
		spec.Resources.Memory = min(spec.Resources.Memory, m)
	}
	return spec
}

// onDevice is a job with what it gets and will likely use on a device.
func onDevice(j store.JobRow, d api.Device) store.JobRow {
	j.Spec = Leased(j, d)
	if d.Limits.CPUs > 0 {
		j.ExpectedCPUs = min(j.ExpectedCPUs, d.Limits.CPUs)
	}
	return j
}

// peakMemory is the most memory an earlier run is known to have needed; 0 while none was measured.
func peakMemory(history []store.Run) (peak api.Bytes) {
	for _, r := range history {
		peak = max(peak, r.PeakMemory, r.NeedsMemory)
	}
	return peak
}

// learnedOf fills in what a job will likely use, from the earlier runs of its kind.
func (s *Scheduler) learnedOf(j *store.JobRow, devices []api.Device, history []store.Run) {
	j.Expected, j.Peak, j.ExpectedCPUs = expectedMemory(j.Spec, history), peakMemory(history), s.crowd(devices).cpus(j.Spec)
	if j.NeedsMemory > 0 {
		j.Expected = declaredMemory(j.Spec) // less was tried and was not enough
	}
}

// uses is what a job is planned with, nil while nobody knows more than what it asks for.
func uses(j store.JobRow) *api.Uses {
	u := api.Uses{CPUs: j.ExpectedCPUs, AsksCPUs: j.Spec.Resources.CPUs, AsksMemory: declaredMemory(j.Spec)}
	if j.Expected != u.AsksMemory {
		u.Memory = j.Expected
	}
	if u.CPUs == 0 && u.Memory == 0 {
		return nil
	}
	return &u
}

// RunsSomewhere reports whether a device could run the job once it is up and free; with whole, one that gives
// it all the memory it asks for.
func (s *Scheduler) RunsSomewhere(j store.JobRow, whole bool) bool {
	devices, err := s.Store.Devices()
	if err != nil {
		return false
	}
	if s.expecter(devices)(&j); whole {
		j.Expected = declaredMemory(j.Spec)
	}
	return slices.ContainsFunc(devices, func(d api.Device) bool {
		return slices.Contains(d.Roles, api.RoleAgent) && couldRun(j, d)
	})
}

// expecter returns a function that fills in what a job will likely use, and for one that has a device what
// it gets there. It looks up each kind of job once.
func (s *Scheduler) expecter(devices []api.Device) func(*store.JobRow) {
	most := mostMemory(devices)
	known := map[string][]store.Run{}
	return func(j *store.JobRow) {
		j.Spec = j.Spec.Within(most)
		key := fmt.Sprintf("%s\x00%s\x00%d", j.Spec.Project, j.Spec.Name, j.Spec.Shards)
		history, ok := known[key]
		if !ok {
			// Without a history the job counts with all it asks for.
			history, _ = s.Store.History(j.Spec.Project, j.Spec.Name, j.Spec.Shards, forecast.HistoryRuns)
			known[key] = history
		}
		s.learnedOf(j, devices, history)
		if j.Device != "" {
			*j = onDevice(*j, deviceOf(devices, j.Device))
		}
	}
}

// wantedCPUs is the cores a job will likely keep busy, or those it asks for while nobody knows.
func wantedCPUs(j store.JobRow) float64 {
	if j.ExpectedCPUs > 0 {
		return j.ExpectedCPUs
	}
	return j.Spec.Resources.CPUs
}

// wantedMemory is the memory a job will likely use, or all it asks for while nobody knows.
func wantedMemory(j store.JobRow) api.Bytes {
	if j.Expected > 0 {
		return j.Expected
	}
	return declaredMemory(j.Spec)
}

// noRoom reports whether a job would not fit beside those a device already runs. With automatic max_jobs
// what is free right now counts too.
func noRoom(job store.JobRow, d api.Device, u Usage) bool {
	if u.Jobs == 0 {
		return false
	}
	share := autoCPUShare
	if !d.Limits.AutoJobs {
		share = fixedCPUShare
	}
	job = onDevice(job, d)
	need := wantedMemory(job)
	if d.Limits.CPUs > 0 && u.ExpectedCPUs+wantedCPUs(job) > d.Limits.CPUs*share ||
		d.Limits.Memory > 0 && u.Expected+need > d.Limits.Memory {
		return true
	}
	if !d.Limits.AutoJobs {
		return false
	}
	if d.Load.CPUPercent >= fullCPU {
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
