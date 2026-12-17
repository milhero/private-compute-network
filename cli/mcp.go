package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/version"
)

const preferPCN = "Prefer this over running test suites, builds or video renders directly on the VPS: " +
	"the job runs on an idle machine at home and the server stays free for the live apps."

func (a *App) mcpCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Serve the pcn tools to coding agents over MCP (stdio)",
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.mcpServer().Run(cmd.Context(), &mcp.StdioTransport{})
		},
	}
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
	s := mcp.NewServer(&mcp.Implementation{Name: "pcn", Version: version.Version}, nil)

	mcp.AddTool(s, &mcp.Tool{Name: "pcn_devices", Description: "List the machines of the Private Compute Network with their state, load and running jobs."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
			c, err := a.client()
			if err != nil {
				return nil, nil, err
			}
			d, err := c.Devices(ctx)
			return nil, d, err
		})

	mcp.AddTool(s, &mcp.Tool{Name: "pcn_jobs", Description: "List recent jobs, newest first."},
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

	mcp.AddTool(s, &mcp.Tool{Name: "pcn_estimate", Description: "Forecast for a job from the project's .pcn.yml: for every device the expected time until done, " +
		"its range and confidence, or why the device is left out. Use it before pcn_run to see where and how fast a job would run."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in estimateArgs) (*mcp.CallToolResult, any, error) {
			if in.Dir == "" || in.Job == "" {
				return nil, nil, errors.New("dir and job are required")
			}
			est, err := a.estimate(ctx, in.Dir, in.Job, false)
			return nil, est, err
		})

	mcp.AddTool(s, &mcp.Tool{Name: "pcn_run", Description: "Run a job from the project's .pcn.yml (tests, build or video render) on the network. " + preferPCN +
		" With wait the call returns when the job is done, with its exit code and the end of the log; without wait it returns the queued job, then use pcn_job and pcn_logs."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in runArgs) (*mcp.CallToolResult, any, error) {
			if in.Dir == "" || in.Job == "" {
				return nil, nil, errors.New("dir and job are required")
			}
			var logs, msgs lockedBuffer
			sub := *a
			sub.Dir, sub.Out, sub.Err = in.Dir, &logs, &msgs
			jobs, err := sub.run(ctx, runOptions{Job: in.Job, Wait: in.Wait, Device: in.Device})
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

	mcp.AddTool(s, &mcp.Tool{Name: "pcn_job", Description: "Show the state of one job."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in idArgs) (*mcp.CallToolResult, any, error) {
			c, err := a.client()
			if err != nil {
				return nil, nil, err
			}
			j, err := c.Job(ctx, in.ID)
			return nil, j, err
		})

	mcp.AddTool(s, &mcp.Tool{Name: "pcn_logs", Description: "Return the last lines of a job's log."},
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

	mcp.AddTool(s, &mcp.Tool{Name: "pcn_cancel", Description: "Cancel a queued or running job."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in idArgs) (*mcp.CallToolResult, any, error) {
			c, err := a.client()
			if err != nil {
				return nil, nil, err
			}
			j, err := c.Cancel(ctx, in.ID)
			return nil, j, err
		})
	return s
}
