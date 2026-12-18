package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
)

func (a *App) surfaceCmd() *cobra.Command {
	var check, asJSON bool
	cmd := &cobra.Command{
		Use:   "surface",
		Short: "Show which ports of the home connection and the server are open to the internet",
		Long: `Shows the hub's last attack surface check: per configured place the open TCP ports of every
address, compared with the ports that are meant to be open, the enrolled devices and what changed
since the check before. The places are set in hub.yml (see docs/surface.md).

--check starts a check now and waits for it; a full check of all ports takes several minutes.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			r, err := c.Surface(ctx)
			if err != nil {
				return err
			}
			if check {
				before := r.Checked
				if r, err = c.CheckSurface(ctx); err != nil {
					return err
				}
				fmt.Fprintln(a.Err, "pcn: checking, this takes a few minutes")
				for !r.Checked.After(before) || r.Running {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(5 * time.Second):
					}
					rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
					r, err = c.Surface(rctx)
					cancel()
					if err != nil {
						return err
					}
				}
			}
			if asJSON {
				return printJSON(a.Out, r)
			}
			printSurface(a.Out, r, time.Now())
			return nil
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "check now and wait for the result")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the report as JSON")
	return cmd
}

func printSurface(w io.Writer, r api.SurfaceReport, now time.Time) {
	if len(r.Targets) == 0 && r.Checked.IsZero() {
		switch {
		case r.Running:
			fmt.Fprintln(w, "the first check is running")
		case r.Next.After(now):
			fmt.Fprintf(w, "no checks yet; the first check starts in %s\n", short(r.Next.Sub(now)))
		default:
			fmt.Fprintln(w, "no checks yet; set surface targets in hub.yml (docs/surface.md)")
		}
		return
	}
	if r.Checked.IsZero() {
		fmt.Fprintln(w, "not checked yet")
	} else {
		line := fmt.Sprintf("checked %s (%s ago)", r.Checked.Local().Format("2006-01-02 15:04"), short(now.Sub(r.Checked)))
		if !r.Next.IsZero() && r.Next.After(now) {
			line += ", next in " + short(r.Next.Sub(now))
		}
		if r.Running {
			line += ", checking now"
		}
		fmt.Fprintln(w, line)
	}
	for _, t := range r.Targets {
		fmt.Fprintf(w, "\n%s (from %s), meant to be open: %s\n", t.Name, t.From, portList(t.Expect))
		if t.Error != "" {
			fmt.Fprintf(w, "  check failed: %s\n", t.Error)
		}
		for _, ip := range t.Skipped {
			fmt.Fprintf(w, "  %-39s not checked: not reachable from the internet\n", ip)
		}
		for _, a := range t.Addresses {
			if a.Error != "" {
				fmt.Fprintf(w, "  %-39s not checked: %s\n", a.IP, a.Error)
				continue
			}
			line := fmt.Sprintf("  %-39s open %s", a.IP, portList(a.Open))
			if len(a.Unexpected) > 0 {
				line += "   NOT EXPECTED " + portList(a.Unexpected)
			}
			if len(a.Missing) > 0 {
				line += "   closed but expected " + portList(a.Missing)
			}
			fmt.Fprintln(w, line)
		}
	}
	if len(r.Devices) > 0 {
		fmt.Fprintf(w, "\nenrolled devices: %s\n", strings.Join(r.Devices, ", "))
	}
	if len(r.Changes) > 0 {
		fmt.Fprintln(w, "\nchanges since the check before:")
		for _, c := range r.Changes {
			fmt.Fprintln(w, "  "+c)
		}
	}
}

func portList(ports []int) string {
	if len(ports) == 0 {
		return "none"
	}
	s := make([]string, len(ports))
	for i, p := range ports {
		s[i] = strconv.Itoa(p)
	}
	return strings.Join(s, ", ")
}
