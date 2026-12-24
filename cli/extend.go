package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
)

func (a *App) extendCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "extend <time|duration|off> [device]...",
		Short: "Let devices compute until a time, whatever pauses them meanwhile",
		Long: `Something may pause your devices every evening, such as a home automation at bedtime. This makes an
exception for once: until the time given, the devices keep taking jobs. A pause that comes meanwhile
waits and takes effect when the time is up; running jobs then finish and no new ones start.

The hub keeps the exception, so it holds for every session, app and automation. Until then the hub
may also wake the devices for work outside the usual hours. "Pause now" ends it at once.

Without a device it holds for all of them, except servers, which nothing pauses at night.`,
		Example: `  pcn extend 02:00        all devices until 2 o'clock
  pcn extend 90m pc       pc for the next hour and a half
  pcn extend off          back to what was planned`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			until, err := parseUntil(args[0], time.Now())
			if err != nil {
				return err
			}
			c, err := a.client()
			if err != nil {
				return err
			}
			devices, err := extend(cmd.Context(), c, until, args[1:])
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(a.Out, devices)
			}
			for _, d := range devices {
				fmt.Fprintf(a.Out, "%s: %s\n", d.Name, deviceStatus(d))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

// extend sets or, with a zero time, ends the exception for the named devices, or for every device that
// may be paused at night.
func extend(ctx context.Context, c *client.Client, until time.Time, names []string) ([]api.Device, error) {
	if len(names) == 0 {
		all, err := c.Devices(ctx)
		if err != nil {
			return nil, err
		}
		if names = extendable(all, until.IsZero()); len(names) == 0 {
			if until.IsZero() {
				return nil, errors.New("no device computes for longer than planned")
			}
			return nil, errors.New("no device here runs jobs and may be paused; name one")
		}
	}
	out := make([]api.Device, 0, len(names))
	var set []string
	var failed []error
	for _, name := range names {
		d, err := c.Extend(ctx, name, until)
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", name, err))
			continue
		}
		out, set = append(out, d), append(set, name)
	}
	if len(failed) > 0 && len(set) > 0 {
		failed = append(failed, fmt.Errorf("done for %s", strings.Join(set, ", ")))
	}
	return out, errors.Join(failed...)
}

func extendable(devices []api.Device, end bool) []string {
	var names []string
	for _, d := range devices {
		server := slices.Contains(d.Tags, api.TagVPS) && d.Paused == api.PauseOff
		if end && d.Extension != nil || !end && slices.Contains(d.Roles, api.RoleAgent) && !server {
			names = append(names, d.Name)
		}
	}
	return names
}

// parseUntil reads "02:00" (the next time the clock here shows that), "90m" or a full time with its offset;
// "off" is the zero time.
func parseUntil(s string, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "off" {
		return time.Time{}, nil
	}
	var until time.Time
	if d, err := time.ParseDuration(s); err == nil {
		until = now.Add(d)
	} else if t, err := time.Parse(time.RFC3339, s); err == nil {
		until = t
	} else if t, err := time.Parse("15:04", s); err == nil {
		until = time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
		if !until.After(now) {
			until = time.Date(now.Year(), now.Month(), now.Day()+1, t.Hour(), t.Minute(), 0, 0, now.Location())
		}
	} else {
		return time.Time{}, fmt.Errorf("%q is no time; use 02:00, 90m, 2026-12-25T02:00:00+01:00 or off", s)
	}
	if !until.After(now) || until.Sub(now) > api.MaxExtension {
		return time.Time{}, errors.New("the time must be within the next 24 hours")
	}
	return until, nil
}

// clock is a time as the clock here shows it, with the day when it is not within the next hours.
func clock(t, now time.Time) string {
	t = t.In(now.Location())
	if t.Sub(now) < 20*time.Hour {
		return t.Format("15:04")
	}
	return t.Format("Mon 15:04")
}

// extensionText says how long a device computes for longer than planned, and what follows.
func extensionText(d api.Device, now time.Time) string {
	if !d.Extended(now) {
		return ""
	}
	s := "computes until " + clock(d.Extension.Until, now)
	if d.Extension.Then != api.PauseOff {
		s += ", then paused"
	}
	return s
}
