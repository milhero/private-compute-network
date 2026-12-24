// Command pcn submits jobs to the Private Compute Network and shows what runs where.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/paths"
	"github.com/milhero/private-compute-network/internal/prompt"
	"github.com/milhero/private-compute-network/internal/version"
)

// Exit codes besides the job's own.
const (
	ExitPCNError = 125
	ExitTimeout  = 124
	ExitCanceled = 130
)

// exitError carries an exit code through cobra.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string {
	if e.err == nil {
		return fmt.Sprintf("exit %d", e.code)
	}
	return e.err.Error()
}

func exitCode(code int) error { return &exitError{code: code} }

// App holds what commands need, so tests can run them in-process.
type App struct {
	Out, Err io.Writer
	In       io.Reader
	Dir      string
	Paths    paths.Paths
	// HubGrace is how long the hub may be unreachable while waiting before pcn runs the job locally.
	HubGrace time.Duration
	// NewRuntime gives the container runtime for local runs.
	NewRuntime func(cfg config.Agent, tempDir string) (runtime.Runtime, error)
	// AgentAddr is where the agent of this device serves its local API; empty takes local_api from the settings.
	AgentAddr string
	// Prompt asks for what a command lacks; nil when nobody can answer (scripts, pipes).
	Prompt prompt.Prompter
	// Open opens an address in the browser.
	Open func(address string) error
	// Exec runs another program; in is nil for the terminal's input.
	Exec func(ctx context.Context, in io.Reader, out io.Writer, args ...string) error
}

func defaultApp() (*App, error) {
	p, err := paths.ForOS()
	if err != nil {
		return nil, err
	}
	dir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	return &App{
		Out: os.Stdout, Err: os.Stderr, In: os.Stdin, Dir: dir, Paths: p,
		HubGrace:   60 * time.Second,
		NewRuntime: runtime.New,
		Prompt:     prompt.Terminal(os.Stdin, os.Stderr),
		Open:       openBrowser,
		Exec:       execute,
	}, nil
}

// identity returns the enrolled identity the CLI uses.
func (a *App) identity() (config.Identity, error) { return config.ClientIdentity(a.Paths.Config) }

// client connects to the hub.
func (a *App) client() (*client.Client, error) {
	id, err := a.identity()
	if err != nil {
		return nil, err
	}
	return a.connect(id)
}

// agentConfig is this device's agent.yml, or defaults when there is none.
func (a *App) agentConfig() config.Agent {
	cfg, err := config.LoadAgent(a.Paths.Config)
	if err != nil {
		return config.AgentDefaults()
	}
	return cfg
}

func (a *App) root() *cobra.Command {
	root := &cobra.Command{
		Use:           "pcn",
		Short:         "Run tests, builds and renders on the devices of your Private Compute Network",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       version.Version,
	}
	root.SetOut(a.Out)
	root.SetErr(a.Err)
	root.SetIn(a.In)
	root.AddCommand(
		a.setupCmd(), a.inviteCmd(), a.confirmCmd(), a.joinCmd(), a.removeCmd(), a.enrollCmd(), a.initCmd(), a.demoCmd(), a.helloCmd(), a.runCmd(), a.estimateCmd(), a.uiCmd(), a.topCmd(), a.jobsCmd(), a.jobCmd(), a.logsCmd(), a.devicesCmd(), a.cancelCmd(), a.assignCmd(),
		a.pauseCmd(), a.extendCmd(), a.wakeCmd(), a.sensorsCmd(), a.verifyCmd(), a.surfaceCmd(), a.secretCmd(), a.toolboxCmd(), a.doctorCmd(), a.mcpCmd(),
	)
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return fmt.Errorf("%w; see %s --help", err, cmd.CommandPath())
	})
	return a.group(root, "What do you want to do?")
}

// Execute runs the command line and returns the process exit code.
func (a *App) Execute(ctx context.Context, args []string) int {
	root := a.root()
	root.SetArgs(args)
	err := root.ExecuteContext(ctx)
	if err == nil {
		return 0
	}
	var ee *exitError
	if errors.As(err, &ee) {
		if ee.err != nil {
			fmt.Fprintln(a.Err, "pcn:", ee.err)
		}
		return ee.code
	}
	if errors.Is(err, prompt.ErrCanceled) {
		return ExitCanceled
	}
	fmt.Fprintln(a.Err, "pcn:", err)
	var nothing nothingError
	if errors.As(err, &nothing) && a.Prompt != nil {
		return 0
	}
	return ExitPCNError
}

func main() {
	app, err := defaultApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, "pcn:", err)
		os.Exit(ExitPCNError)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := app.Execute(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
