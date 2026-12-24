package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/prompt"
	"github.com/milhero/private-compute-network/internal/version"
)

const preferPCN = "Prefer this over running test suites, builds or video renders directly on this machine: " +
	"the job runs on whichever of the user's devices finishes it first, and this one stays free."

// mcpInstructions reach every coding session that has the server registered,
// so no project needs its own note to know that pcn exists.
const mcpInstructions = `pcn (Private Compute Network) runs tests, builds and video renders as jobs on the user's own machines, for example a desktop PC, a laptop and a server. The hub picks the device that finishes first. Each job runs in a fresh container that may reach the internet but nothing on the home network.

When to use it:
- A project with a .pcn.yml at its repository root declares its jobs there. Run full test suites, builds and renders with pcn_run (wait: true returns the exit code and the end of the log) instead of on this machine. Single quick tests while editing may still run locally.
- A job lists under replaces the commands it stands for: run the job, not them. In Claude Code a hook holds such a command back when another device would be about as fast, and names the job: run that job then. A command held back has not run at all.
- pcn_estimate shows where a job would run and how long it takes. pcn_devices shows which machines are online and busy.
- Exit codes are the job's own; 124 means timeout, 125 a pcn problem, 130 cancelled. Files listed under outputs in .pcn.yml come back into the project folder, also after a failure.
- If the user has a server (tagged vps), deploy steps that need its credentials stay there (locality: vps-only); builds can run anywhere, and the hub signs their results.

A project with no .pcn.yml: when its test suite or build takes more than a minute, offer to add one. pcn init, run in the project, writes it for the languages it knows; check the commands it chose. The form is:

version: 1
jobs:
  test:
    toolbox: node          # base, node, python, java; or image: <any public image> instead
    run: |
      npm ci
      npm test
    cache: [npm]           # npm, pnpm, yarn, bun, pip, uv, go, cargo, maven, gradle, nuget, playwright
    replaces: [npm test]   # commands this job stands for; the job must test exactly the same
    outputs:
      reports: [reports]

Run a new job once with pcn_run: the hub compares devices only by earlier runs. Work you start wakes a sleeping device only between 8 and 22 o'clock.

What the user decides about their devices is kept by the hub and holds for every session. When they say that work may go on until some time tonight, record it with pcn_extend: a pause that comes meanwhile, such as a home automation at bedtime, then waits until that time, and the devices may be woken until then. pcn_devices shows it as extension. When they want a waiting job on a certain device, started in spite of a pause or a full device, or before the others, use pcn_assign. Do neither on your own.

Unknown keys are rejected. Never write secret values into it: name them under secrets and let the user store them with pcn secret set <project> <NAME>.`

//go:embed icons/app.svg
var mcpIcon []byte

func mcpIcons() []mcp.Icon {
	return []mcp.Icon{{
		Source:   "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(mcpIcon),
		MIMEType: "image/svg+xml", Sizes: []string{"any"},
	}}
}

func readOnly(title string) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true}
}

func changes(title string, destructive bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: title, DestructiveHint: &destructive}
}

func (a *App) mcpCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Serve the pcn tools to coding agents over MCP (stdio)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// A coding agent talks to it through a pipe. At a terminal it would wait in silence for
			// input nobody types, so it says what it is for instead.
			if a.Prompt != nil || prompt.IsTerminal(a.In) {
				return a.explainMCP(cmd)
			}
			return a.mcpServer().Run(cmd.Context(), &mcp.StdioTransport{})
		},
	}
	cmd.AddCommand(a.mcpInstallCmd(), a.mcpUninstallCmd(), a.mcpHookCmd())
	return cmd
}

const mcpExplained = `pcn mcp is not meant to be started by hand: a coding agent starts it in the background and talks to
it, so nothing appears here.
`

func (a *App) explainMCP(cmd *cobra.Command) error {
	fmt.Fprint(a.Err, mcpExplained)
	if a.Prompt == nil {
		return errors.New("run pcn mcp install to set it up in the coding agents on this computer")
	}
	fmt.Fprintln(a.Err)
	v, err := a.Prompt.Choose(cmd.Context(), "What do you want to do?", []prompt.Option{
		{Value: "install", Label: "Set it up in the coding agents on this computer", Detail: "pcn mcp install; safe to repeat"},
		{Value: "top", Label: "Watch devices and jobs instead", Detail: "pcn top"},
		{Value: "leave", Label: "Nothing, back to the command line"},
	})
	if err != nil || v == "leave" {
		return err
	}
	root := a.root()
	root.SetArgs(map[string][]string{"install": {"mcp", "install"}, "top": {"top"}}[v])
	return root.ExecuteContext(cmd.Context())
}

type noArgs struct{}

type jobsArgs struct {
	Project string `json:"project,omitempty" jsonschema:"only jobs of this project"`
	State   string `json:"state,omitempty" jsonschema:"comma separated states: queued, assigned, running, succeeded, failed, cancelled, timed_out, lost"`
	Limit   int    `json:"limit,omitempty" jsonschema:"how many jobs, default 20"`
}

type runArgs struct {
	Dir    string `json:"dir" jsonschema:"absolute path of the project (a git repository with .pcn.yml)"`
	Job    string `json:"job" jsonschema:"job name from .pcn.yml, e.g. test"`
	Wait   bool   `json:"wait,omitempty" jsonschema:"wait for the result; outputs are written back into dir"`
	Device string `json:"device,omitempty" jsonschema:"run on this device only"`
	Failed bool   `json:"failed,omitempty" jsonschema:"of a job split into parts, run only those whose last run did not succeed; messages say whether the others passed with the same files"`
	Fresh  bool   `json:"fresh,omitempty" jsonschema:"run the job even if .pcn.yml lets it reuse an earlier result"`
}

type estimateArgs struct {
	Dir string `json:"dir" jsonschema:"absolute path of the project (a git repository with .pcn.yml)"`
	Job string `json:"job" jsonschema:"job name from .pcn.yml"`
}

type runResult struct {
	Job      api.Job   `json:"job"`
	Parts    []api.Job `json:"parts,omitempty" jsonschema:"every part of a job that is split into parts; job is the first one that failed, or the first part"`
	ExitCode int       `json:"exit_code" jsonschema:"what pcn run would exit with: the job's code, 124 timeout, 125 pcn error, 130 cancelled"`
	LogTail  string    `json:"log_tail,omitempty" jsonschema:"last lines of the log"`
	Messages string    `json:"messages,omitempty" jsonschema:"what pcn reported besides the log"`
}

type idArgs struct {
	ID string `json:"id" jsonschema:"job id, e.g. j-abcdef1234"`
}

type extendArgs struct {
	Until  string `json:"until" jsonschema:"a time on this computer's clock such as 02:00, a duration such as 90m, a full time with its offset such as 2026-12-25T02:00:00+01:00, or off to end it; at most 24 hours ahead"`
	Device string `json:"device,omitempty" jsonschema:"only this device; without it all that may be paused at night"`
}

type extendResult struct {
	Until   string       `json:"until,omitempty" jsonschema:"the time that was set, on this computer's clock"`
	Devices []api.Device `json:"devices"`
}

type assignArgs struct {
	ID     string `json:"id" jsonschema:"job id, e.g. j-abcdef1234; the job must be waiting"`
	Device string `json:"device,omitempty" jsonschema:"run on this device only"`
	Force  bool   `json:"force,omitempty" jsonschema:"start it on device now although the hub would not"`
	First  bool   `json:"first,omitempty" jsonschema:"before all other waiting jobs"`
}

type logsArgs struct {
	ID    string `json:"id" jsonschema:"job id"`
	Lines int    `json:"lines,omitempty" jsonschema:"how many lines from the end, default 200"`
}

type logsResult struct {
	Log string `json:"log"`
}

// lockedBuffer collects output from a run that may write from several goroutines.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func tail(s string, n int) string {
	if n <= 0 {
		n = 200
	}
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func (a *App) mcpServer() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{
		Name: "pcn", Title: "Private Compute Network", Version: version.Version,
		Description: "Runs tests, builds and renders on the machine that finishes first.",
		Icons:       mcpIcons(),
	}, &mcp.ServerOptions{Instructions: mcpInstructions})

	mcp.AddTool(s, &mcp.Tool{Name: "pcn_devices", Annotations: readOnly("Devices"), Description: "List the machines of the Private Compute Network with their state, load and running jobs. busy_until says when a full one will likely have room again."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
			c, err := a.client()
			if err != nil {
				return nil, nil, err
			}
			d, err := c.Devices(ctx)
			return nil, d, err
		})

	mcp.AddTool(s, &mcp.Tool{Name: "pcn_jobs", Annotations: readOnly("Recent jobs"), Description: "List recent jobs, newest first."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in jobsArgs) (*mcp.CallToolResult, any, error) {
			c, err := a.client()
			if err != nil {
				return nil, nil, err
			}
			q := client.JobQuery{Project: in.Project, Limit: in.Limit}
			if q.Limit <= 0 {
				q.Limit = 20
			}
			for _, st := range strings.Split(in.State, ",") {
				if st = strings.TrimSpace(st); st != "" {
					q.States = append(q.States, api.JobState(st))
				}
			}
			jobs, err := c.Jobs(ctx, q)
			return nil, jobs, err
		})

	mcp.AddTool(s, &mcp.Tool{Name: "pcn_estimate", Annotations: readOnly("Estimate a job"), Description: "Forecast for a job from the project's .pcn.yml: for every device the expected time until done, " +
		"its range and confidence, or why the device is left out. usual is the run time it normally has there and factors what makes it longer now; uses compares what earlier runs needed with what the job asks for. Use it before pcn_run to see where and how fast a job would run."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in estimateArgs) (*mcp.CallToolResult, any, error) {
			if in.Dir == "" || in.Job == "" {
				return nil, nil, errors.New("dir and job are required")
			}
			est, err := a.estimate(ctx, in.Dir, in.Job, false)
			return nil, est, err
		})

	mcp.AddTool(s, &mcp.Tool{Name: "pcn_run", Annotations: changes("Run a job", false), Description: "Run a job from the project's .pcn.yml (tests, build or video render) on the network. " + preferPCN +
		" With wait the call returns when the job is done, with its exit code and the end of the log; without wait it returns the queued job, then use pcn_job and pcn_logs."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in runArgs) (*mcp.CallToolResult, any, error) {
			if in.Dir == "" || in.Job == "" {
				return nil, nil, errors.New("dir and job are required")
			}
			if err := a.startable(ctx, in.Dir, in.Job, in.Device, in.Wait, time.Now()); err != nil {
				return nil, nil, err
			}
			atNight := !wakeHours().contains(time.Now())
			var logs, msgs lockedBuffer
			sub := *a
			sub.Dir, sub.Out, sub.Err = in.Dir, &logs, &msgs
			jobs, err := sub.run(ctx, runOptions{Job: in.Job, Wait: in.Wait, Device: in.Device, Failed: in.Failed, Fresh: in.Fresh, NoWake: atNight, WakeExtended: atNight})
			res := runResult{LogTail: tail(logs.String(), 200), Messages: strings.TrimSpace(msgs.String())}
			if len(jobs) > 0 {
				res.Job = jobs[0]
				for _, j := range jobs {
					if j.State.Terminal() && j.State != api.JobSucceeded {
						res.Job = j
						break
					}
				}
			}
			if len(jobs) > 1 {
				res.Parts = jobs
			}
			var ee *exitError
			switch {
			case errors.As(err, &ee):
				res.ExitCode = ee.code
			case err != nil:
				return nil, nil, err
			}
			if !in.Wait {
				res.LogTail = ""
			}
			return nil, res, nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "pcn_job", Annotations: readOnly("Job state"), Description: "Show the state of one job."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in idArgs) (*mcp.CallToolResult, any, error) {
			c, err := a.client()
			if err != nil {
				return nil, nil, err
			}
			j, err := c.Job(ctx, in.ID)
			return nil, j, err
		})

	mcp.AddTool(s, &mcp.Tool{Name: "pcn_logs", Annotations: readOnly("Job log"), Description: "Return the last lines of a job's log."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in logsArgs) (*mcp.CallToolResult, logsResult, error) {
			c, err := a.client()
			if err != nil {
				return nil, logsResult{}, err
			}
			rc, err := c.Logs(ctx, in.ID, 0, false)
			if err != nil {
				return nil, logsResult{}, err
			}
			defer rc.Close()
			b, err := io.ReadAll(rc)
			return nil, logsResult{Log: tail(string(b), in.Lines)}, err
		})

	mcp.AddTool(s, &mcp.Tool{Name: "pcn_cancel", Annotations: changes("Cancel a job", true), Description: "Cancel a queued or running job."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in idArgs) (*mcp.CallToolResult, any, error) {
			c, err := a.client()
			if err != nil {
				return nil, nil, err
			}
			j, err := c.Cancel(ctx, in.ID)
			return nil, j, err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "pcn_extend", Annotations: changes("Compute for longer", false), Description: "Let devices keep taking jobs until a time, whatever pauses them meanwhile (a home automation at bedtime, for example). " +
		"The hub keeps it for every session, app and automation; the pause then takes effect when the time is up. Call it only when the user says that their devices may compute until then, " +
		"and tell them the time and zone that were set."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in extendArgs) (*mcp.CallToolResult, any, error) {
			until, err := parseUntil(in.Until, time.Now())
			if err != nil {
				return nil, nil, err
			}
			c, err := a.client()
			if err != nil {
				return nil, nil, err
			}
			var names []string
			if in.Device != "" {
				names = []string{in.Device}
			}
			devices, err := extend(ctx, c, until, names)
			if err != nil {
				return nil, nil, err
			}
			res := extendResult{Devices: devices}
			if !until.IsZero() {
				res.Until = until.Local().Format("Mon 2006-01-02 15:04 MST")
			}
			return nil, res, nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "pcn_assign", Annotations: changes("Assign a waiting job", false), Description: "Decide where and when a waiting job runs, instead of the hub: on one device, " +
		"with force even while that device is paused, in use, on battery or full, and with first before all other waiting jobs. With first alone the device stays as it is; with only the id everything is left to the hub. " +
		"Call it only when the user asks for it. pcn_job lists under estimates which devices can take the job, and with can_force which ones only by force."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in assignArgs) (*mcp.CallToolResult, any, error) {
			c, err := a.client()
			if err != nil {
				return nil, nil, err
			}
			p, err := keepDevice(ctx, c, in.ID, api.Placement{Device: in.Device, Force: in.Force, First: in.First})
			if err != nil {
				return nil, nil, err
			}
			j, err := c.Place(ctx, in.ID, p)
			return nil, j, err
		})
	return s
}
