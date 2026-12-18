package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/pki"
)

func (a *App) enrollCmd() *cobra.Command {
	var hub, name, code, ca string
	cmd := &cobra.Command{
		Use:   "enroll",
		Short: "Join the hub with a one-time code from 'pcn-hub code'",
		RunE: func(cmd *cobra.Command, args []string) error {
			id := config.Identity{Dir: a.Paths.Config, Role: "client", Hub: hub, Name: name}
			if id.Exists() {
				return fmt.Errorf("already enrolled (%s exists)", id.CertPath())
			}
			keyPEM, csrPEM, err := pki.NewKeyAndCSR(name)
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
			defer cancel()
			resp, err := client.Enroll(ctx, hub, ca, api.EnrollRequest{Code: code, Name: name, CSRPEM: string(csrPEM)})
			if err != nil {
				return err
			}
			if err := id.SaveEnrollment(keyPEM, resp); err != nil {
				return err
			}
			if err := config.SaveClient(id); err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "enrolled %q with roles %v\n", name, resp.Roles)
			return nil
		},
	}
	cmd.Flags().StringVar(&hub, "hub", "", "hub URL, e.g. https://10.86.0.1:7443")
	cmd.Flags().StringVar(&name, "name", "", "device name")
	cmd.Flags().StringVar(&code, "code", "", "one-time code")
	cmd.Flags().StringVar(&ca, "ca", "", "hub CA fingerprint (sha256:...)")
	for _, f := range []string{"hub", "name", "code", "ca"} {
		cmd.MarkFlagRequired(f)
	}
	return cmd
}

func (a *App) jobsCmd() *cobra.Command {
	var asJSON bool
	var q client.JobQuery
	var states string
	cmd := &cobra.Command{
		Use:   "jobs",
		Short: "List recent jobs",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			for _, s := range strings.Split(states, ",") {
				if s != "" {
					q.States = append(q.States, api.JobState(s))
				}
			}
			jobs, err := c.Jobs(cmd.Context(), q)
			if err != nil {
				return err
			}
			a.flushSpool(cmd.Context(), c)
			if asJSON {
				return printJSON(a.Out, jobs)
			}
			tw := tabwriter.NewWriter(a.Out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tSTATE\tJOB\tDEVICE\tAGE\tTOOK\tEXIT")
			for _, j := range jobs {
				fmt.Fprintf(tw, "%s\t%s\t%s/%s\t%s\t%s\t%s\t%s\n", j.ID, j.State, j.Spec.Project, j.Spec.Label(),
					orDash(deviceLabel(j)), age(j.Created), took(j), exit(j))
			}
			return tw.Flush()
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	cmd.Flags().IntVar(&q.Limit, "limit", 20, "how many")
	cmd.Flags().StringVar(&states, "state", "", "filter by state, comma separated")
	cmd.Flags().StringVar(&q.Project, "project", "", "filter by project")
	return cmd
}

func (a *App) jobCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "job <id>",
		Short: "Show one job",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			j, err := c.Job(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(a.Out, j)
			}
			tw := tabwriter.NewWriter(a.Out, 0, 0, 2, ' ', 0)
			fmt.Fprintf(tw, "id\t%s\nstate\t%s\njob\t%s/%s (%s)\ndevice\t%s\nattempt\t%d\nexit\t%s\ncommit\t%s\ncreated\t%s\ntook\t%s\n",
				j.ID, j.State, j.Spec.Project, j.Spec.Label(), j.Spec.Kind, orDash(deviceLabel(j)), j.Attempt, exit(j),
				commitLabel(j), j.Created.Local().Format(time.DateTime), took(j))
			if j.Forecast > 0 {
				fmt.Fprintf(tw, "forecast\t%s run time\n", short(j.Forecast.D()))
			}
			if est := estimatesText(j.Estimates, true); est != "" {
				fmt.Fprintf(tw, "per device\t%s\n", est)
			}
			if j.Timings != nil && j.Timings.Run > 0 {
				fmt.Fprintf(tw, "run time\t%s (fetch %s, prepare %s, collect %s)\n", short(j.Timings.Run.D()),
					short(j.Timings.Fetch.D()), short(j.Timings.Prepare.D()), short(j.Timings.Collect.D()))
			}
			if j.Error != "" {
				fmt.Fprintf(tw, "error\t%s\n", j.Error)
			}
			return tw.Flush()
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

func (a *App) logsCmd() *cobra.Command {
	var follow bool
	cmd := &cobra.Command{
		Use:   "logs <id>",
		Short: "Print a job's log",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			rc, err := c.Logs(cmd.Context(), args[0], 0, follow)
			if err != nil {
				return err
			}
			defer rc.Close()
			_, err = io.Copy(a.Out, rc)
			if cmd.Context().Err() != nil {
				return nil
			}
			return err
		},
	}
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "keep streaming until the job ends")
	return cmd
}

func (a *App) devicesCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "devices",
		Short: "List devices and what they are doing",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			devices, err := c.Devices(cmd.Context())
			if err != nil {
				return err
			}
			a.flushSpool(cmd.Context(), c)
			if asJSON {
				return printJSON(a.Out, devices)
			}
			tw := tabwriter.NewWriter(a.Out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tSTATUS\tJOBS\tCPU\tMEMORY FREE\tISOLATED\tTAGS")
			for _, d := range devices {
				if !hasRole(d.Roles, api.RoleAgent) {
					continue
				}
				fmt.Fprintf(tw, "%s\t%s\t%d/%d\t%.0f%%\t%s\t%s\t%s\n", d.Name, deviceStatus(d), len(d.Running), d.Limits.MaxJobs,
					d.Load.CPUPercent, memCell(d.Load.MemFree), yesNo(d.Isolated), orDash(strings.Join(d.Tags, ",")))
			}
			return tw.Flush()
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

func (a *App) cancelCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "cancel <id>",
		Short: "Cancel a job",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			j, err := c.Cancel(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "%s: %s\n", j.ID, j.State)
			return nil
		},
	}
}

func (a *App) pauseCmd() *cobra.Command {
	var afterJob, resume bool
	cmd := &cobra.Command{
		Use:   "pause <device>",
		Short: "Stop a device from taking jobs (now, after the current job, or resume)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			mode := api.PauseNow
			switch {
			case resume:
				mode = api.PauseOff
			case afterJob:
				mode = api.PauseAfterJob
			}
			d, err := c.Pause(cmd.Context(), args[0], mode)
			if err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "%s: %s\n", d.Name, deviceStatus(d))
			return nil
		},
	}
	cmd.Flags().BoolVar(&afterJob, "after-job", false, "let running jobs finish first")
	cmd.Flags().BoolVar(&resume, "resume", false, "take jobs again")
	return cmd
}

func (a *App) secretCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "secret", Short: "Manage job secrets"}
	cmd.AddCommand(&cobra.Command{
		Use:   "set <project> <name>",
		Short: "Store a secret on the hub; the value is read from stdin",
		Example: `  printf %s "$NPM_TOKEN" | pcn secret set web-shop NPM_TOKEN
  pcn secret set website DEPLOY_KEY < key.pem`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if f, ok := a.In.(*os.File); ok {
				if fi, err := f.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
					return errors.New("pipe the value in, so it does not end up in your shell history or on screen")
				}
			}
			b, err := io.ReadAll(io.LimitReader(a.In, 64<<10+1))
			if err != nil {
				return err
			}
			if len(b) > 64<<10 {
				return errors.New("secret larger than 64 KB")
			}
			c, err := a.client()
			if err != nil {
				return err
			}
			if err := c.PutSecret(cmd.Context(), args[0], args[1], string(b)); err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "stored %s for %s (%d bytes)\n", args[1], args[0], len(b))
			return nil
		},
	})
	return cmd
}

func (a *App) toolboxCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "toolbox", Short: "Manage toolbox images"}
	cmd.AddCommand(&cobra.Command{
		Use:   "publish <name> <version> <arch> <file>",
		Short: "Upload a toolbox image archive (docker save | zstd) and make it current",
		Args:  cobra.ExactArgs(4),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			sha, size, err := c.PutFile(cmd.Context(), args[3])
			if err != nil {
				return err
			}
			t, err := c.PutToolbox(cmd.Context(), args[0], args[1], args[2], sha)
			if err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "published %s for %s (%s)\n", t.Image(), t.Arch, api.Bytes(size).Human())
			return nil
		},
	}, &cobra.Command{
		Use:   "list",
		Short: "Show the current toolbox versions",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			list, err := c.Toolboxes(cmd.Context())
			if err != nil {
				return err
			}
			tw := tabwriter.NewWriter(a.Out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tVERSION\tARCH")
			for _, t := range list {
				fmt.Fprintf(tw, "%s\t%s\t%s\n", t.Name, t.Version, t.Arch)
			}
			return tw.Flush()
		},
	})
	return cmd
}

func (a *App) doctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check enrollment, hub connection and the local container runtime",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
			defer cancel()
			ok := true
			report := func(name, status string, good bool) {
				if !good {
					ok = false
				}
				fmt.Fprintf(a.Out, "%-10s %s\n", name+":", status)
			}
			report("config", a.Paths.Config, true)
			report("data", a.Paths.Data, true)
			id, err := a.identity()
			if err != nil {
				report("identity", err.Error(), false)
			} else {
				status := fmt.Sprintf("%s (%s) for %s", id.Name, id.Role, id.Hub)
				if b, err := os.ReadFile(id.CertPath()); err == nil {
					if cert, err := pki.ParseCert(b); err == nil {
						status += fmt.Sprintf(", certificate valid until %s", cert.NotAfter.Local().Format(time.DateOnly))
						if pki.NeedsRenewal(cert, time.Now()) {
							status += " (renewal due)"
						}
					}
				}
				report("identity", status, true)
				if c, err := client.New(id); err != nil {
					report("hub", err.Error(), false)
				} else if h, err := c.Health(ctx); err != nil {
					report("hub", err.Error(), false)
				} else {
					report("hub", fmt.Sprintf("ok, version %s, %d queued, %d running, blobs %s of %s", h.Version, h.Queued, h.Running, h.BlobsUsed, h.BlobQuota), true)
				}
			}
			cfg := a.agentConfig()
			rt, err := a.NewRuntime(cfg, filepath.Join(a.Paths.Data, "tmp"))
			if err != nil {
				report("runtime", err.Error(), false)
			} else if err := rt.Ready(ctx); err != nil {
				report("runtime", rt.Name()+" not ready, local runs are not possible: "+err.Error(), false)
			} else {
				report("runtime", rt.Name()+" ok", true)
			}
			if entries, err := os.ReadDir(a.spoolDir()); err == nil && len(entries) > 0 {
				report("spool", fmt.Sprintf("%d local runs not yet reported to the hub", len(entries)), true)
			}
			if !ok {
				return exitCode(1)
			}
			return nil
		},
	}
}

// memCell shows a size for people, or a dash when the device has not reported one.
func memCell(b api.Bytes) string {
	if b <= 0 {
		return "-"
	}
	return b.Human()
}
