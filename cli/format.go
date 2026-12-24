package main

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/agent/runner"
	"github.com/milhero/private-compute-network/api"
)

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func hasRole(roles []api.Role, r api.Role) bool { return slices.Contains(roles, r) }

func deviceLabel(j api.Job) string {
	if j.Local {
		return j.Device + " (local)"
	}
	if j.Reused != "" {
		return "reused"
	}
	if j.Device == "" && j.Waiting != "" {
		why := "waiting: " + j.Waiting
		if about(j) {
			why = "waiting for " + j.WaitingDevice + ": " + j.Waiting
		}
		if j.Placement != nil && j.Placement.Set() {
			return why + " (" + placementText(j) + ")"
		}
		return why
	}
	return j.Device
}

// about reports whether a waiting reason is about one device and does not name it itself.
func about(j api.Job) bool {
	return j.WaitingDevice != "" && !strings.Contains(j.Waiting, j.WaitingDevice)
}

// waitingText explains a waiting reason, with what the job asks for where that helps.
func waitingText(j api.Job) string {
	switch j.Waiting {
	case "too little memory":
		who := "the job asks"
		if len(j.Spec.Services) > 0 {
			who = "the job and its services ask"
		}
		_, memory := runner.JobLimits(j.Spec)
		return fmt.Sprintf("%s (%s for %s)", j.Waiting, who, memory.Human())
	case "too few CPUs":
		return fmt.Sprintf("%s (the job asks for %g)", j.Waiting, j.Spec.Resources.CPUs)
	case "busy":
		for _, e := range j.Estimates {
			if e.Device == j.WaitingDevice && e.Wait > 0 {
				return e.Device + ", its turn in about " + short(e.Wait.D())
			}
		}
		return "busy (the devices that fit run other jobs)"
	}
	if about(j) {
		return j.WaitingDevice + ": " + j.Waiting
	}
	return j.Waiting
}

// endsText says when a job that runs will be done: "in about 12m00s, at 14:32, 14:50 at the latest". Empty
// from older hubs.
func endsText(j api.Job, now time.Time) string {
	if j.State.Terminal() || j.Ends.IsZero() {
		return ""
	}
	s := "in about " + short(max(j.Ends.Sub(now), 0)) + ", at " + j.Ends.Local().Format("15:04")
	if late := j.EndsLate.Local().Format("15:04"); j.EndsLate.Sub(j.Ends) >= time.Minute {
		s += ", " + late + " at the latest"
	}
	return s
}

// runText says how a forecast differs from what the job usually takes on the device, and why: "usually
// 8m00s, other programs (90 % of the processor) +3m00s". Empty when it does not, by much.
func runText(e api.DeviceEstimate) string {
	var why []string
	for _, f := range e.Factors {
		if d := f.Extra.D(); d.Abs() >= max(leastFactor, e.Usual.D()/20) {
			sign := "+"
			if d < 0 {
				sign = "-"
			}
			why = append(why, f.Text()+" "+sign+short(d.Abs()))
		}
	}
	if len(why) == 0 {
		return ""
	}
	return "usually " + short(e.Usual.D()) + ", " + strings.Join(why, ", ")
}

// leastFactor is the time from which on it is worth saying why a job takes longer.
const leastFactor = 15 * time.Second

// getsText says what a device gives a job when that is less than it asks for.
func getsText(e api.DeviceEstimate) string {
	switch {
	case e.CPUs > 0 && e.Memory > 0:
		return fmt.Sprintf("gives it %g cores and %s", e.CPUs, e.Memory.Human())
	case e.CPUs > 0:
		return fmt.Sprintf("gives it %g cores", e.CPUs)
	case e.Memory > 0:
		return "gives it " + e.Memory.Human()
	}
	return ""
}

// usesLikely compares what the hub plans with to what a job asks for: "about 1.7 cores and 2.5 GiB, asks for 4
// and 8.0 GiB". Empty while no run has shown it.
func usesLikely(u *api.Uses) string {
	switch {
	case u == nil:
		return ""
	case u.CPUs > 0 && u.Memory > 0:
		return fmt.Sprintf("about %.1f cores and %s, asks for %g and %s", u.CPUs, u.Memory.Human(), u.AsksCPUs, u.AsksMemory.Human())
	case u.CPUs > 0:
		return fmt.Sprintf("about %.1f cores, asks for %g", u.CPUs, u.AsksCPUs)
	}
	return "about " + u.Memory.Human() + ", asks for " + u.AsksMemory.Human()
}

func commitLabel(j api.Job) string {
	c := j.Commit
	if len(c) > 10 {
		c = c[:10]
	}
	if j.Dirty {
		c += " + local changes"
	}
	return orDash(c)
}

func age(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return short(time.Since(t)) + " ago"
}

func took(j api.Job) string {
	switch {
	case j.Started.IsZero():
		return "-"
	case j.Finished.IsZero():
		return short(time.Since(j.Started)) + "…"
	default:
		return short(j.Finished.Sub(j.Started))
	}
}

func exit(j api.Job) string {
	if j.ExitCode == nil {
		return "-"
	}
	return fmt.Sprint(*j.ExitCode)
}

func short(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

// jobEstimates is estimatesText for one job: all devices while it waits, and only the others once
// a device has it ("elsewhere: mac ~14m00s; not on vps"). Empty for finished jobs.
func jobEstimates(j api.Job, reasons bool) string {
	if j.State.Terminal() {
		return ""
	}
	if j.State == api.JobQueued || j.Device == "" {
		return estimatesText(j.Estimates, reasons)
	}
	var others []api.DeviceEstimate
	for _, e := range j.Estimates {
		if e.Device != j.Device {
			others = append(others, e)
		}
	}
	if s := estimatesText(others, reasons); s != "" {
		return "elsewhere: " + s
	}
	return ""
}

// estimatesText says when an open job would be done on each device, best first:
// "pc ~18m00s (busy, waits ~9m00s), mac ~25m00s; not on vps". With reasons, the devices that cannot
// take the job say why.
func estimatesText(es []api.DeviceEstimate, reasons bool) string {
	var can, cannot []string
	for _, e := range es {
		if !e.Eligible {
			name := e.Device
			if reasons && e.Reason != "" {
				name += " (" + e.Reason + ")"
			}
			cannot = append(cannot, name)
			continue
		}
		s := e.Device + " ~" + short(e.Finish.D())
		switch {
		case e.Wake > 0:
			s += " (asleep, wakes in ~" + short(e.Wake.D()) + ")"
		case e.Busy:
			s += " (busy, waits ~" + short(e.Wait.D()) + ")"
		}
		can = append(can, s)
	}
	out := strings.Join(can, ", ")
	if len(cannot) > 0 {
		if out != "" {
			out += "; "
		}
		out += "not on " + strings.Join(cannot, ", ")
	}
	return out
}

func deviceStatus(d api.Device) string {
	s := deviceState(d)
	if e := extensionText(d, time.Now()); e != "" {
		s += ", " + e
	}
	return s
}

func deviceState(d api.Device) string {
	switch {
	case !d.Online:
		return "offline"
	case d.Paused == api.PauseNow:
		return "paused"
	case d.Paused == api.PauseAfterJob:
		return "pausing after job"
	case d.Blocked != "":
		return "blocked: " + d.Blocked
	case len(d.Running) > 0:
		if left := time.Until(d.BusyUntil); left > 0 {
			return "busy, room in ~" + short(left)
		}
		return "busy"
	default:
		return "idle"
	}
}

func mustPrefix(s string) netip.Prefix {
	p, err := netip.ParsePrefix(s)
	if err != nil {
		return netip.MustParsePrefix("10.213.0.0/16")
	}
	return p
}
