package main

import (
	"fmt"
	"net/netip"
	"slices"
	"time"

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
	if j.Device == "" && j.Waiting != "" {
		return "waiting: " + j.Waiting
	}
	return j.Device
}

// waitingText explains a waiting reason, with what the job asks for where that helps.
func waitingText(j api.Job) string {
	switch j.Waiting {
	case "too little memory":
		return fmt.Sprintf("%s (the job asks for %s)", j.Waiting, j.Spec.Resources.Memory.Human())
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
