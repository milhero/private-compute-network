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
	"github.com/milhero/private-compute-network/internal/prompt"
)

func (a *App) enrollCmd() *cobra.Command {
	var hub, name, code, ca string
	cmd := &cobra.Command{
		Use:   "enroll",
		Short: "Join the hub with a one-time code from 'pcn-hub code'",
		RunE: func(cmd *cobra.Command, args []string) error {
			id := config.Identity{Dir: a.Paths.Config, Role: "client"}
			if id.Joined() {
				return fmt.Errorf("already enrolled (%s exists)", id.CertPath())
			}
			e := prompt.Enrollment{Hub: hub, Name: name, Code: code, CA: ca}
			if err := e.Complete(cmd.Context(), a.Prompt, "pcn enroll"); err != nil {
				return err
			}
			hub, name, code, ca = e.Hub, e.Name, e.Code, e.CA
			id.Hub, id.Name = hub, name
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
		Short: "Show one job: what it uses, how long it took, and how long elsewhere",
		Args:  upTo(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			picked, _, err := a.pickJob(cmd, c, args, "Which job?", false)
			if err != nil {
				return err
			}
			j, err := c.Job(cmd.Context(), picked.ID)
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
			if j.Reused != "" {
				fmt.Fprintf(tw, "result of\t%s\n", j.Reused)
			}
			if j.Forecast > 0 {
				fmt.Fprintf(tw, "forecast\t%s run time\n", short(j.Forecast.D()))
			}
			for _, e := range j.Estimates {
				if why := runText(e); why != "" && e.Device == j.Device && !j.State.Terminal() {
					fmt.Fprintf(tw, "\t%s\n", why)
				}
			}
			if ends := endsText(j, time.Now()); ends != "" {
				fmt.Fprintf(tw, "done\t%s\n", ends)
			}
			if likely := usesLikely(j.Uses); likely != "" {
				fmt.Fprintf(tw, "needs\t%s\n", likely)
			}
			if est := jobEstimates(j, true); est != "" {
				fmt.Fprintf(tw, "per device\t%s\n", est)
			}
			if j.Timings != nil && j.Timings.Run > 0 {
				fmt.Fprintf(tw, "run time\t%s (fetch %s, prepare %s, collect %s)\n", short(j.Timings.Run.D()),
					short(j.Timings.Fetch.D()), short(j.Timings.Prepare.D()), short(j.Timings.Collect.D()))
			}
			if !j.State.Terminal() && j.Device != "" {
				// What it uses is a bonus; without the device list the job still shows.
				if devices, err := c.Devices(cmd.Context()); err == nil {
					if use := usageText(j, devices); use != "" {
						fmt.Fprintf(tw, "uses now\t%s\n", use)
					}
				}
			}
			for i, l := range measuredLines(j.Measured) {
				label := "used"
				if i > 0 {
					label = ""
				}
				fmt.Fprintf(tw, "%s\t%s\n", label, l)
			}
			if j.Error != "" {
				fmt.Fprintf(tw, "error\t%s\n", j.Error)
			}
			if err := tw.Flush(); err != nil {
				return err
			}
			if lines := comparison(j); len(lines) > 0 {
				fmt.Fprintln(a.Out, "\nrun time by device")
				for _, l := range lines {
					fmt.Fprintln(tw, strings.TrimRight("  "+l.Device+"\t"+l.Time+"\t"+l.Note, "\t"))
				}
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
		Args:  upTo(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			j, picked, err := a.pickJob(cmd, c, args, "Which job's log?", false)
			if err != nil {
				return err
			}
			// Someone who picks a job that still runs wants to watch it.
			rc, err := c.Logs(cmd.Context(), j.ID, 0, follow || picked && !j.State.Terminal())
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
				fmt.Fprintf(tw, "%s\t%s\t%s\t%.0f%%\t%s\t%s\t%s\n", d.Name, deviceStatus(d), jobSlots(d),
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
		Args:  upTo(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			j, picked, err := a.pickJob(cmd, c, args, "Cancel which job?", true)
			if err != nil {
				return err
			}
			if picked {
				yes, err := a.confirm(cmd.Context(), "Cancel "+j.Spec.Project+"/"+j.Spec.Label()+" ("+j.ID+")?", "Cancel it", "Let it run")
				if err != nil {
					return err
				}
				if !yes {
					return prompt.ErrCanceled
				}
			}
			j, err = c.Cancel(cmd.Context(), j.ID)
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
		Args:  upTo(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			target, picked, err := a.pickDevice(cmd, c, args, "Pause or resume which device?", deviceStatus)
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
			if picked && !resume && !afterJob {
				m, err := a.Prompt.Choose(cmd.Context(), "What about "+target.Name+"?", []prompt.Option{
					{Value: string(api.PauseAfterJob), Label: "Pause after its job", Detail: "running jobs finish first"},
					{Value: string(api.PauseNow), Label: "Pause now", Detail: "running jobs go back to the queue"},
					{Value: string(api.PauseOff), Label: "Resume", Detail: "takes jobs again"},
				})
				if err != nil {
					return err
				}
				mode = api.PauseMode(m)
			}
			d, err := c.Pause(cmd.Context(), target.Name, mode)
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
		Short: "Store a secret on the hub; the value is typed hidden or read from stdin",
		Example: `  printf %s "$NPM_TOKEN" | pcn secret set web-shop NPM_TOKEN
  pcn secret set website DEPLOY_KEY < key.pem`,
		Args: upTo(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, name, err := a.pickSecret(cmd, args)
			if err != nil {
				return err
			}
			var b []byte
			switch {
			case a.Prompt != nil:
				v, err := a.Prompt.Ask(cmd.Context(), prompt.Question{Label: "Value", Hint: "type or paste it, it stays hidden", Secret: true})
				if err != nil {
					return err
				}
				b = []byte(v)
			case prompt.IsTerminal(a.In):
				return errors.New("pipe the value in, so it does not end up in your shell history or on screen")
			default:
				if b, err = io.ReadAll(io.LimitReader(a.In, 64<<10+1)); err != nil {
					return err
				}
			}
			if len(b) > 64<<10 {
				return errors.New("secret larger than 64 KB")
			}
			c, err := a.client()
			if err != nil {
				return err
			}
			if err := c.PutSecret(cmd.Context(), project, name, string(b)); err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "stored %s for %s (%d bytes)\n", name, project, len(b))
			return nil
		},
	})
	return a.group(cmd, "Secrets")
}

func (a *App) toolboxCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "toolbox", Short: "Manage toolbox images"}
	cmd.AddCommand(&cobra.Command{
		Use:   "publish <name> <version> <arch> <file>",
		Short: "Upload a toolbox image archive (docker save | zstd) and make it current",
		Args:  upTo(4),
		RunE: func(cmd *cobra.Command, args []string) error {
			args, err := a.pickToolbox(cmd, args)
			if err != nil {
				return err
			}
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
	return a.group(cmd, "Toolboxes")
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
				status := fmt.Sprintf("%s for %s", id.Name, id.Hub)
				if b, err := os.ReadFile(id.CertPath()); err == nil {
					if cert, err := pki.ParseCert(b); err == nil {
						var roles []string
						for _, r := range pki.RolesFromCert(cert) {
							roles = append(roles, string(r))
						}
						status = fmt.Sprintf("%s (%s) for %s", id.Name, strings.Join(roles, ", "), id.Hub)
						status += fmt.Sprintf(", certificate valid until %s", cert.NotAfter.Local().Format(time.DateOnly))
						if time.Until(cert.NotAfter) < pki.RenewBefore {
							status += " (renewal due)"
						}
					}
				}
				report("identity", status, id.Joined())
				if c, err := a.connect(id); err != nil {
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

// jobSlots is "1/2", or "1/auto" where the device takes as many jobs as it has room for.
func jobSlots(d api.Device) string {
	if d.Limits.AutoJobs {
		return fmt.Sprintf("%d/auto", len(d.Running))
	}
	return fmt.Sprintf("%d/%d", len(d.Running), d.Limits.MaxJobs)
}
