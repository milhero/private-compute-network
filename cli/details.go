package main

import (
	"fmt"

	"github.com/milhero/private-compute-network/api"
)

// usageText is what a running job uses right now: "2.8 of 4 cores, 3.1 GiB of 8.0 GiB". Empty when
// the job does not run or its agent does not say.
func usageText(j api.Job, devices []api.Device) string {
	if j.State.Terminal() {
		return ""
	}
	for _, d := range devices {
		u, ok := d.Load.Jobs[j.ID]
		if d.Name != j.Device || !ok {
			continue
		}
		cpu := fmt.Sprintf("%.1f cores", u.CPUs)
		if u.CPULimit > 0 {
			cpu = fmt.Sprintf("%.1f of %g cores", u.CPUs, u.CPULimit)
		}
		mem := u.Memory.Human()
		if u.MemoryLimit > 0 {
			mem += " of " + u.MemoryLimit.Human()
		}
		return cpu + ", " + mem
	}
	return ""
}

// comparisonLine is one device in the comparison: how long the job runs there, and why it did not.
type comparisonLine struct{ Device, Time, Note string }

// comparison lists what the hub expected of every device when it assigned the job, the job's own
// device first. Empty before that and from older hubs.
func comparison(j api.Job) []comparisonLine {
	var own, others []comparisonLine
	for _, e := range j.Comparison {
		if e.Device == j.Device {
			l := comparisonLine{Device: e.Device, Time: "no history"}
			switch {
			case j.State.Terminal() && j.Timings != nil && j.Timings.Run > 0:
				l.Time = "took " + short(j.Timings.Run.D())
			case j.State.Terminal() && !j.Started.IsZero() && !j.Finished.IsZero():
				l.Time = "took " + short(j.Finished.Sub(j.Started))
			case j.Forecast > 0:
				l.Time = "expected " + short(j.Forecast.D())
			}
			own = append(own, l)
			continue
		}
		l := comparisonLine{Device: e.Device, Time: "no history"}
		// Without earlier runs the hub works with a default per kind of job, which says nothing here.
		if e.Run > 0 && (e.BasisCode == nil || e.BasisCode.Code != api.ReasonCodeNoHistory) {
			l.Time = "about " + short(e.Run.D())
		}
		switch {
		case !e.Eligible:
			l.Note = e.Reason
		case e.Wake > 0:
			l.Note = "was asleep"
		case e.Busy:
			l.Note = "was busy"
		}
		others = append(others, l)
	}
	return append(own, others...)
}
