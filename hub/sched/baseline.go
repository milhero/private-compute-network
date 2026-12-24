package sched

import (
	"slices"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/forecast"
	"github.com/milhero/private-compute-network/hub/store"
)

// DefaultBaselineTag marks the devices whose run time other devices are compared against.
const DefaultBaselineTag = api.TagVPS

// baselineRun is how long a job would run on the fastest device with the tag that could take it
// by its hard limits. Whether that device is up, paused, blocked or busy does not matter, and
// neither do pinned and avoid_tags: those are the submitter's choice, not a limit of the device.
// Only run times drawn from earlier runs count: a default for the kind of job is a guess, and a
// guess stored here would show up as time saved or lost in every statistic.
func baselineRun(job store.JobRow, devices []api.Device, history []store.Run, tag string) (time.Duration, bool) {
	scores := map[string]float64{}
	for _, d := range devices {
		scores[d.Name] = d.Score
	}
	j := job
	j.Placement = nil
	j.Spec.AvoidTags = nil
	var best time.Duration
	found := false
	for _, d := range devices {
		if !slices.Contains(d.Roles, api.RoleAgent) || !slices.Contains(d.Tags, tag) || !couldRun(j, d) {
			continue
		}
		run, known := forecast.RunTime(j.Spec, forecast.DeviceState{Device: d}, history, scores)
		if !known {
			continue
		}
		if !found || run < best {
			best, found = run, true
		}
	}
	return best, found
}

// couldRun reports whether a device could run a job once it is up, idle and free.
func couldRun(j store.JobRow, d api.Device) bool { return lasting(j, d) == nil }

// lasting is why a device could not run a job even once it is up, idle and free, or nil.
func lasting(j store.JobRow, d api.Device) *api.Reason { return ineligible(j, reachable(d), Usage{}) }

// reachable is a device without what passes by itself.
func reachable(d api.Device) api.Device {
	d.Online, d.Paused, d.Blocked, d.BlockedReason, d.Wake = true, api.PauseOff, "", nil, nil
	d.Limits.MaxJobs = max(d.Limits.MaxJobs, 1)
	return d
}
