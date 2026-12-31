// Command pcn-agent runs jobs from the hub on this device.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/agent/cache"
	"github.com/milhero/private-compute-network/agent/daemon"
	"github.com/milhero/private-compute-network/agent/presence"
	"github.com/milhero/private-compute-network/agent/runner"
	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/invite"
	"github.com/milhero/private-compute-network/internal/paths"
	"github.com/milhero/private-compute-network/internal/pki"
	"github.com/milhero/private-compute-network/internal/prompt"
	"github.com/milhero/private-compute-network/internal/version"
)

func main() {
	root := &cobra.Command{
		Use:           "pcn-agent",
		Short:         "Run jobs from the Private Compute Network hub on this device",
		Version:       version.Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          func(cmd *cobra.Command, args []string) error { return run() },
	}
	root.AddCommand(
		&cobra.Command{Use: "run", Short: "Run the agent (default)", RunE: func(cmd *cobra.Command, args []string) error { return run() }},
		joinCmd(),
		enrollCmd(),
		checkCmd(),
		serviceCmd(),
	)
	if err := root.ExecuteContext(context.Background()); err != nil {
		if errors.Is(err, prompt.ErrCanceled) {
			os.Exit(130)
		}
		fmt.Fprintln(os.Stderr, "pcn-agent:", err)
		os.Exit(1)
	}
}

func enrollCmd() *cobra.Command {
	var hub, name, code, ca string
	var d device
	cmd := &cobra.Command{
		Use:     "enroll",
		Short:   "Join the hub with a one-time code from 'pcn-hub code'",
		PreRunE: asService,
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := paths.ForOS()
			if err != nil {
				return err
			}
			id := config.Identity{Dir: p.Config, Role: "agent"}
			if id.Joined() {
				return fmt.Errorf("already enrolled (%s exists); remove it first to enroll again", id.CertPath())
			}
			if err := d.prepare(cmd.Context(), os.Stdout, p); err != nil {
				return err
			}
			if code == "-" {
				// Anybody on this device can read the arguments of a program.
				if code, err = bufio.NewReader(os.Stdin).ReadString('\n'); err != nil {
					return err
				}
				code = strings.TrimSpace(code)
			}
			e := prompt.Enrollment{Hub: hub, Name: name, Code: code, CA: ca}
			if err := e.Complete(cmd.Context(), prompt.Terminal(os.Stdin, os.Stderr), "pcn-agent enroll"); err != nil {
				return err
			}
			hub, name, code, ca = e.Hub, e.Name, e.Code, e.CA
			id.Hub, id.Name = hub, name
			keyPEM, csrPEM, err := pki.NewKeyAndCSR(name)
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			resp, err := client.Enroll(ctx, hub, ca, api.EnrollRequest{Code: code, Name: name, CSRPEM: string(csrPEM)})
			if err != nil {
				return err
			}
			return d.save(cmd.Context(), id, keyPEM, resp)
		},
	}
	cmd.Flags().StringVar(&hub, "hub", "", "hub URL, e.g. https://10.86.0.1:7443")
	cmd.Flags().StringVar(&name, "name", "", "device name")
	cmd.Flags().StringVar(&code, "code", "", "one-time code, - reads it from the input")
	cmd.Flags().StringVar(&ca, "ca", "", "hub CA fingerprint (sha256:...)")
	d.flags(cmd)
	return cmd
}

func joinCmd() *cobra.Command {
	var d device
	j := invite.Joining{Agent: true}
	cmd := &cobra.Command{
		Use:     "join <code>",
		Short:   "Join a network with a code from pcn invite, to run its jobs",
		Args:    cobra.MaximumNArgs(1),
		PreRunE: asService,
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := paths.ForOS()
			if err != nil {
				return err
			}
			id := config.Identity{Dir: p.Config, Role: "agent"}
			if id.Joined() {
				return fmt.Errorf("this device is already in a network (%s exists); remove that file first to join another", id.CertPath())
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			if err := d.prepare(ctx, os.Stdout, p); err != nil {
				return err
			}
			if len(args) > 0 {
				j.Code = args[0]
			}
			done, err := j.Join(ctx, os.Stdout, prompt.Terminal(os.Stdin, os.Stderr))
			if err != nil {
				return err
			}
			id.Hub, id.Name = done.Hub, done.Name
			return d.save(ctx, id, done.KeyPEM, done.Response.EnrollResponse)
		},
	}
	j.Flags(cmd)
	d.flags(cmd)
	return cmd
}

// writable makes sure that the identity can be saved in dir.
func writable(dir string) error {
	err := os.MkdirAll(dir, 0o700)
	if err == nil {
		var f *os.File
		if f, err = os.CreateTemp(dir, ".join-*"); err == nil {
			f.Close()
			return os.Remove(f.Name())
		}
	}
	return fmt.Errorf("cannot save the settings: %w", err)
}

// startCommand starts the agent the way it is installed here.
func startCommand() string {
	switch {
	case !serviceInstalled():
		return "pcn-agent run"
	case goruntime.GOOS == "darwin":
		return "launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/pcn.agent.plist"
	}
	return "sudo systemctl start pcn-agent"
}

// serviceInstalled reports whether the installer has set the agent up as a service.
func serviceInstalled() bool {
	file := "/etc/systemd/system/pcn-agent.service"
	if goruntime.GOOS == "darwin" {
		home, _ := os.UserHomeDir()
		file = filepath.Join(home, "Library", "LaunchAgents", "pcn.agent.plist")
	}
	_, err := os.Stat(file)
	return err == nil
}

// device is what the person setting a device up says about it.
type device struct {
	tags, dns, probes []string
	surfaceProbes     bool
	pool              string
}

func (d *device) flags(cmd *cobra.Command) {
	cmd.Flags().StringSliceVar(&d.tags, "tag", nil, "device tags: vps, away")
	cmd.Flags().StringSliceVar(&d.dns, "dns", nil, "public resolvers for job containers, when this device's own resolver is on a private network")
	cmd.Flags().StringSliceVar(&d.probes, "probe-target", nil, "host:port on the home network that jobs must not reach (checked regularly)")
	cmd.Flags().StringVar(&d.pool, "pool", "", "address range for job networks; must match the --pool given to the installer")
	cmd.Flags().BoolVar(&d.surfaceProbes, "surface-probes", false, "let the hub check open ports of public addresses from here, for the attack surface report (only for a device outside the home network)")
}

// settings are the agent.yml this device had before, or defaults, with the flags on top.
func (d device) settings(dir, hub, name string) (config.Agent, error) {
	cfg, err := config.LoadAgentFile(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		cfg = config.AgentDefaults()
		cfg.Limits.Memory = config.SuggestMemory((&daemon.LoadProbe{Dir: dir}).Read().MemTotal, config.IsWSL())
	case err != nil:
		fmt.Fprintln(os.Stderr, "note: existing agent.yml has problems, keeping what could be read:", err)
	}
	cfg.Hub, cfg.Name = hub, name
	if len(d.tags) > 0 {
		cfg.Tags = d.tags
	}
	if len(d.dns) > 0 {
		cfg.DNS = d.dns
	}
	if len(d.probes) > 0 {
		cfg.ProbeTargets = d.probes
	}
	if d.surfaceProbes {
		cfg.Probes = true
	}
	if d.pool != "" {
		cfg.NetworkPool = d.pool
	}
	if err := cfg.Validate(); err != nil {
		return cfg, fmt.Errorf("settings: %w", err)
	}
	return cfg, nil
}

// save writes the settings and the new identity, in this order: the service starts once it sees the
// identity.
func (d device) save(ctx context.Context, id config.Identity, keyPEM []byte, resp api.EnrollResponse) error {
	cfg, err := d.settings(id.Dir, id.Hub, id.Name)
	if err != nil {
		return err
	}
	if err := config.SaveAgent(id.Dir, cfg); err != nil {
		return err
	}
	if err := id.SaveEnrollment(keyPEM, resp); err != nil {
		return err
	}
	fmt.Printf("enrolled %q with roles %v\njobs may use %g CPUs and %s of memory\nsettings: %s\n", id.Name, resp.Roles,
		cfg.Limits.CPUs, cfg.Limits.Memory, filepath.Join(id.Dir, "agent.yml"))
	sayStarted(ctx, os.Stdout, id.Dir, cfg.LocalAPI, prompt.IsTerminal(os.Stdout) && os.Getenv("CI") == "")
	return nil
}

type setup struct {
	paths  paths.Paths
	cfg    config.Agent
	id     config.Identity
	client *client.Client
	cache  *cache.Cache
	runner *runner.Runner
	log    *slog.Logger
}

func load() (*setup, error) {
	p, err := paths.ForOS()
	if err != nil {
		return nil, err
	}
	cfg, err := config.LoadAgent(p.Config)
	if err != nil {
		return nil, fmt.Errorf("read settings: %w", err)
	}
	if cfg.DataDir != "" {
		p.Data = cfg.DataDir
	}
	id := config.Identity{Dir: p.Config, Role: "agent", Hub: cfg.Hub, Name: cfg.Name}
	c, err := client.New(id)
	if err != nil {
		return nil, fmt.Errorf("not enrolled? %w", err)
	}
	tmp := filepath.Join(p.Data, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return nil, err
	}
	rt, err := runtime.New(cfg, tmp)
	if err != nil {
		return nil, err
	}
	ch, err := cache.Open(filepath.Join(p.Data, "cache"), int64(cfg.CacheLimit))
	if err != nil {
		return nil, err
	}
	user := ""
	if isRoot() {
		return nil, errRoot
	}
	if goruntime.GOOS == "linux" {
		user = strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid())
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	r := &runner.Runner{
		RT:      rt,
		Cache:   ch,
		JobsDir: filepath.Join(p.Data, "jobs"),
		User:    user,
		DNS:     cfg.DNS, Registries: cfg.Registries,
		ImageLog: runner.ImageLogIn(p.Data),
		Log:      log,
	}
	r.SetGPU(cfg.Limits.GPU)
	if err := os.MkdirAll(r.JobsDir, 0o700); err != nil {
		return nil, err
	}
	return &setup{paths: p, cfg: cfg, id: id, client: c, cache: ch, runner: r, log: log}, nil
}

func run() error {
	if goruntime.GOOS == "windows" {
		return errors.New("on Windows the agent runs inside of WSL; to set it up and start it: pcn-agent service install")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	p, err := paths.ForOS()
	if err != nil {
		return err
	}
	if awaitNetwork(ctx, os.Stderr, p.Config, time.Second) != nil {
		return nil
	}
	s, err := load()
	if err != nil {
		return err
	}
	probe := &daemon.LoadProbe{Dir: s.paths.Data}
	a := &daemon.Agent{
		Cfg: s.cfg, ID: s.id, Client: s.client, Runner: s.runner, Cache: s.cache, Log: s.log,
		Version: version.Version, ConfigDir: s.paths.Config, Load: probe.Read,
		Score:    daemon.Benchmark(300 * time.Millisecond),
		Presence: presence.New(s.cfg.Presence),
		Awake:    daemon.NewAwake(s.log),
	}
	s.log.Info("agent starting", "device", s.cfg.Name, "hub", s.cfg.Hub, "version", version.Version)
	return a.Run(ctx)
}

func checkCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "check",
		Short:   "Check the hub connection, the container runtime and network isolation",
		PreRunE: asService,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := load()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			ok := true
			if h, err := s.client.Health(ctx); err != nil {
				fmt.Println("hub:       FAIL", err)
				ok = false
			} else {
				fmt.Println("hub:       ok, version", h.Version)
			}
			if err := s.runner.RT.Ready(ctx); err != nil {
				fmt.Println("runtime:   FAIL", err)
				return errors.New("container runtime not ready")
			}
			fmt.Println("runtime:  ", s.runner.RT.Name(), "ok")
			a := &daemon.Agent{Cfg: s.cfg, Client: s.client}
			if !checkIsolation(ctx, os.Stdout, s.runner, runner.IsolationCheck{Image: s.cfg.ProbeImage, Targets: a.ProbeTargets(ctx)}) {
				ok = false
			}
			names, err := s.runner.CheckNames(ctx, s.cfg.ProbeImage, s.cfg.DNS)
			printNames(os.Stdout, names, err)
			ok = ok && names
			printPresence(ctx, s.cfg.Presence)
			if !ok {
				return errors.New("some checks failed")
			}
			return nil
		},
	}
}

// printPresence shows what the agent sees of the person at the machine.
func printPresence(ctx context.Context, cfg config.Presence) {
	env := presence.SystemEnv()
	gpu := "off"
	if cfg.GPUPercent > 0 {
		if pct, ok := env.GPU(ctx); ok {
			gpu = fmt.Sprintf("%d %% now, blocks above %d %%", pct, cfg.GPUPercent)
		} else {
			gpu = "no NVIDIA GPU found"
		}
	}
	fmt.Println("gpu:      ", gpu)
	signed := "cannot tell, so the hub never shuts this machine down"
	if env.SignedIn != nil {
		if in, known := env.SignedIn(ctx); known {
			signed = map[bool]string{true: "someone is signed in", false: "nobody is signed in"}[in]
		}
	}
	fmt.Println("presence: ", signed)
	if env.OnBattery(ctx) {
		takes := "takes only jobs sent to it by name; presence.battery in agent.yml changes that"
		if cfg.Battery {
			takes = "takes jobs all the same"
		}
		fmt.Println("power:     on battery,", takes)
	}
	if len(cfg.Shutdown) == 0 {
		fmt.Println("shutdown:  none set, the hub cannot power this machine off")
	} else {
		fmt.Println("shutdown: ", strings.Join(cfg.Shutdown, " "))
	}
}
