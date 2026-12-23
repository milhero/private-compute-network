package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
)

// lastRuns is how many earlier jobs --failed looks through for the last run of every part.
const lastRuns = 200

// notPassed picks the parts whose last run did not succeed, for --failed, and returns the last run of
// every part it leaves out. Without any part to repeat it keeps them all.
func (a *App) notPassed(ctx context.Context, c *client.Client, specs []api.JobSpec) (run []api.JobSpec, passed []api.Job, err error) {
	jobs, err := c.Jobs(ctx, client.JobQuery{Project: specs[0].Project, Name: specs[0].Name, Limit: lastRuns})
	if err != nil {
		return nil, nil, err
	}
	for _, sp := range specs {
		// Newest first. A part that still runs says nothing yet, so the run before it counts.
		i := slices.IndexFunc(jobs, func(j api.Job) bool {
			return j.State.Terminal() && j.Spec.Project == sp.Project && j.Spec.Name == sp.Name && j.Spec.Shard == sp.Shard && j.Spec.Shards == sp.Shards
		})
		if i >= 0 && jobs[i].State == api.JobSucceeded {
			passed = append(passed, jobs[i])
		} else {
			run = append(run, sp)
		}
	}
	name := specs[0].Name
	switch {
	case len(run) == 0:
		fmt.Fprintf(a.Err, "pcn: nothing of %s failed last time, so all of it runs\n", name)
		return specs, nil, nil
	case len(passed) > 0:
		fmt.Fprintf(a.Err, "pcn: repeating %d of %d parts of %s: %s\n", len(run), len(specs), name, parts(run))
	}
	return run, passed, nil
}

// leftOut says after --failed what is known about the parts that did not run again: a change since then
// may have broken one of them.
func (a *App) leftOut(specs []api.JobSpec, passed []api.Job, tree string) {
	var same, other []api.JobSpec
	for _, j := range passed {
		i := slices.IndexFunc(specs, func(s api.JobSpec) bool { return s.Shard == j.Spec.Shard })
		if tree != "" && j.Tree == tree && i >= 0 && j.Spec.Key() == specs[i].Key() {
			same = append(same, j.Spec)
		} else {
			other = append(other, j.Spec)
		}
	}
	if len(same) > 0 {
		fmt.Fprintf(a.Err, "pcn: not repeated, passed before with the same files: %s\n", parts(same))
	}
	if len(other) > 0 {
		fmt.Fprintf(a.Err, "pcn: not repeated, passed before the last changes: %s; pcn run %s runs everything\n", parts(other), other[0].Name)
	}
}

// sayPassed points out that the same files already passed. The job runs all the same.
func (a *App) sayPassed(jobs []api.Job) {
	var passed []api.JobSpec
	var last api.PassedRun
	for _, j := range jobs {
		if j.Passed == nil {
			continue
		}
		passed = append(passed, j.Spec)
		if j.Passed.Finished.After(last.Finished) {
			last = *j.Passed
		}
	}
	switch {
	case len(passed) == 0:
	case len(jobs) == 1:
		fmt.Fprintf(a.Err, "pcn: the same files already passed this job on %s, %s (%s)\n", last.Device, age(last.Finished), last.Job)
	default:
		fmt.Fprintf(a.Err, "pcn: the same files already passed %d of these %d parts, the last one %s: %s\n", len(passed), len(jobs), age(last.Finished), parts(passed))
	}
}

// parts lists the parts of a split job as "2/4, 3/4", and a job that is not split by its name.
func parts(specs []api.JobSpec) string {
	out := make([]string, len(specs))
	for i, s := range specs {
		if out[i] = s.Name; s.Shards > 1 {
			out[i] = strconv.Itoa(s.Shard) + "/" + strconv.Itoa(s.Shards)
		}
	}
	return strings.Join(out, ", ")
}
