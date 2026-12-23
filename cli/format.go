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
		return "waiting: " + j.Waiting
	}
	return j.Device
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
		return "busy (the devices that fit run other jobs)"
	}
	return j.Waiting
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
