package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/fsutil"
	"github.com/milhero/private-compute-network/internal/invite"
	"github.com/milhero/private-compute-network/internal/paths"
	"github.com/milhero/private-compute-network/internal/pki"
	"github.com/milhero/private-compute-network/internal/prompt"
	"github.com/milhero/private-compute-network/internal/snapshot"
)

// setup sets a computer up with the help of the other two programs.
type setup struct {
	*App
	invite.Joining
	purpose string
	system  string
	root    bool
}

// The kind of computer this is, whether root runs pcn and whether git is there; tests replace them.
var (
	thisSystem, thisArch, asRoot = runtime.GOOS, runtime.GOARCH, os.Geteuid() == 0
	hasGit                       = snapshot.HasGit
)

func (a *App) setupCmd() *cobra.Command {
	s := setup{App: a, system: thisSystem, root: asRoot}
	var fresh bool
	cmd := &cobra.Command{
		Use:   "setup [code]",
		Short: "Set this computer up: start a network or join one",
		Long: `Starts a network with its hub on this computer, or joins one with a code from pcn invite. Sets up what is
needed for that: the hub, the agent that runs jobs, and the certificates.`,
		Args: upTo(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if id, err := a.identity(); err == nil && id.Joined() {
				return fmt.Errorf("this computer is already in a network, as %q", id.Name)
			}
			s.Code = first(args)
			if !fresh && s.Code == "" {
				if a.Prompt == nil {
					return errors.New("what to do is missing: pcn setup CODE joins a network, pcn setup --new starts one")
				}
				v, err := a.Prompt.Choose(cmd.Context(), "Do you have a network already?", []prompt.Option{
					{Value: "new", Label: "No, start one", Detail: "this is your first computer; the hub will run here"},
					{Value: "join", Label: "Yes, join it", Detail: "with a code from pcn invite on one of the others"},
				})
				if err != nil {
					return err
				}
				fresh = v == "new"
			}
			if fresh {
				return s.start(cmd.Context())
			}
			return s.join(cmd.Context())
		},
	}
	cmd.Flags().BoolVar(&fresh, "new", false, "start a network, with the hub on this computer")
	cmd.Flags().StringVar(&s.purpose, "for", "", "with --new, what this computer is for: run (it runs jobs), send (it sends them) or both")
	s.Joining.Flags(cmd)
	return cmd
}

// start makes a network of which this computer is the first.
func (s *setup) start(ctx context.Context) error {
	if s.root && s.system == "linux" {
		return errors.New("start the network as yourself, without sudo; the hub runs in your account")
	}
	if err := s.choose(ctx); err != nil {
		return err
	}
	runs, sends := s.purpose != invite.Send, s.purpose != invite.Run
	if sends {
		if err := s.needsGit("pcn setup"); err != nil {
			return err
		}
	}
	s.Split = runs && sends && !s.shared()
	if err := s.AskName(ctx, s.Prompt); err != nil {
		return err
	}
	if runs {
		if err := s.installAgent(ctx, "pcn setup", "pcn setup --new --for send"); err != nil {
			return err
		}
	}
	dir, err := paths.Hub()
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir.Config, "hub.yml")); errors.Is(err, os.ErrNotExist) {
		if err := s.show(ctx, nil, "pcn-hub", "init"); err != nil {
			return err
		}
	}
	if err := s.show(ctx, nil, "pcn-hub", "service", "install"); err != nil {
		return err
	}
	var agent, sender []api.Role
	if runs {
		agent = []api.Role{api.RoleAgent}
	}
	if sends {
		sender = []api.Role{api.RoleClient, api.RoleAdmin}
	}
	if runs && (s.shared() || s.desktop()) {
		agent = append(agent, sender...)
	}
	if runs && s.shared() {
		sender = nil
	}
	if len(agent) > 0 {
		var flags []string
		if s.Split {
			// Whoever removes this computer means both.
			flags = []string{"--sender", api.SenderName(s.Name)}
		}
		code, err := s.code(ctx, s.Name, agent, flags...)
		if err != nil {
			return err
		}
		if err := s.enrollAgent(ctx, code); err != nil {
			return err
		}
	}
	if len(sender) > 0 {
		name := s.Name
		if s.Split {
			name = api.SenderName(name)
		}
		code, err := s.code(ctx, name, sender)
		if err != nil {
			return err
		}
		if err := s.enroll(ctx, code, name); err != nil {
			return err
		}
	}
	if !sends {
		fmt.Fprintf(s.Out, "\nYour network runs, and %s runs its jobs. Add the computer that sends them with: pcn-hub invite\n", s.Name)
		return nil
	}
	if runs {
		fmt.Fprintln(s.Out, "\nA first job:")
		if err := s.hello(ctx, s.Name, false); err != nil {
			return err
		}
	}
	return s.offerNext(ctx)
}

// choose asks what the first computer is for.
func (s *setup) choose(ctx context.Context) error {
	if why := s.cannotRun(); why != "" {
		if s.purpose != "" && s.purpose != invite.Send {
			return errors.New(why)
		}
		fmt.Fprintf(s.Out, "This computer will send jobs and run the hub: %s.\n", why)
		s.purpose = invite.Send
		return nil
	}
	if s.purpose == "" {
		if s.Prompt == nil {
			return errors.New("--for is missing: run (it runs jobs), send (it sends them) or both")
		}
		var err error
		s.purpose, err = s.Prompt.Choose(ctx, "What is this computer for?", []prompt.Option{
			{Value: invite.Both, Label: "Run jobs and send them", Detail: "a computer you work on"},
			{Value: invite.Send, Label: "Send jobs", Detail: "a computer you work on that shall not run any"},
			{Value: invite.Run, Label: "Run jobs", Detail: "a server or a computer that helps out"},
		})
		return err
	}
	if !slices.Contains([]string{invite.Both, invite.Send, invite.Run}, s.purpose) {
		return fmt.Errorf("--for is run, send or both, not %q", s.purpose)
	}
	return nil
}

// cannotRun says why this computer cannot run jobs, "" when it can.
func (s *setup) cannotRun() string {
	if s.system == "darwin" && thisArch != "arm64" {
		return "running jobs on a Mac needs Apple silicon"
	}
	return ""
}

// needsGit stops before anything is set up when this computer could not send a job afterwards.
func (s *setup) needsGit(again string) error {
	if err := hasGit(); err != nil {
		return fmt.Errorf("%w. Then go on with: %s", err, again)
	}
	return nil
}

// again is the command that takes up the same invitation once more.
func (s *setup) again() string { return "pcn setup " + s.Code + " --hub " + s.Hub }

// join answers an invitation. What this computer is for was said where it was made.
func (s *setup) join(ctx context.Context) error {
	roles, err := s.Look(ctx, s.Prompt)
	if err != nil {
		return err
	}
	runs := slices.Contains(roles, api.RoleAgent)
	sends := slices.Contains(roles, api.RoleClient) || slices.Contains(roles, api.RoleSubmit)
	if !runs && !sends {
		return errors.New("this code is for Home Assistant; type it there")
	}
	if sends {
		if err := s.needsGit(s.again()); err != nil {
			return err
		}
	}
	if !runs {
		return s.joinToSend(ctx, s.Joining)
	}
	if why := s.cannotRun(); why != "" {
		return errors.New("this code is for a computer that runs jobs, but " + why + ". For a computer that only sends them: pcn invite --for send")
	}
	if err := s.installAgent(ctx, s.again(), "pcn invite --for send on the other computer"); err != nil {
		return err
	}
	if !sends || s.shared() {
		args := []string{"join", s.Code, "--hub", s.Hub}
		if s.Name != "" {
			args = append(args, "--name", s.Name)
		}
		return s.agent(ctx, nil, args...)
	}
	s.Agent, s.Split, s.Desktop = true, true, s.desktop()
	done, err := s.Joining.Join(ctx, s.Out, s.Prompt)
	if err != nil {
		return err
	}
	if err := s.save(done); err != nil {
		return err
	}
	ca, err := pki.Fingerprint([]byte(done.Response.CAPEM))
	if err != nil {
		return err
	}
	s.Name = done.Name
	if err := s.enrollAgent(ctx, joinCode{Hub: done.Hub, Code: done.Response.AgentCode, CA: ca}); err != nil {
		return fmt.Errorf("%w. This computer can send jobs already; to let it run some too, make a code with pcn invite --for run and type it after: %s", err, strings.Join(s.withRights("pcn-agent", "join"), " "))
	}
	fmt.Fprintf(s.Out, "\n%s is in. See your devices with pcn devices, and try them with pcn hello.\n", s.Name)
	return nil
}

// joinToSend lets this computer in as one that sends jobs.
func (a *App) joinToSend(ctx context.Context, j invite.Joining) error {
	done, err := j.Join(ctx, a.Out, a.Prompt)
	if err != nil {
		return err
	}
	if err := a.save(done); err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "%s is in. See your devices with pcn devices, and try them with pcn hello.\n", done.Name)
	return nil
}

func (a *App) save(done invite.Joined) error {
	id := config.Identity{Dir: a.Paths.Config, Role: "client", Hub: done.Hub, Name: done.Subject}
	if err := id.SaveEnrollment(done.KeyPEM, done.Response.EnrollResponse); err != nil {
		return err
	}
	return config.SaveClient(id)
}

// shared reports whether the agent and pcn use the same identity. On a Mac both run as the user.
func (s *setup) shared() bool { return s.system == "darwin" }

// desktop reports whether a desktop app works through an agent with an identity of its own. The agent then
// may do what the user may, which the app needs to show all jobs and to manage devices.
func (s *setup) desktop() bool { return s.system == "windows" }

func (s *setup) installAgent(ctx context.Context, again, sendOnly string) error {
	if name := s.askAgent(ctx); name != "" {
		return fmt.Errorf("this computer runs jobs of a network already, as %q. To let it send some too, make a code with: pcn invite --for send", name)
	}
	if err := s.agent(ctx, nil, "service", "install"); err != nil {
		return fmt.Errorf("%w\nThis computer cannot run jobs yet; the lines above say why. Afterwards go on with: %s\nIf it shall only send jobs: %s", err, again, sendOnly)
	}
	return nil
}

// joinCode is what pcn-hub code --json prints.
type joinCode struct{ Hub, Code, CA string }

// code makes a code on the hub of this computer. Whoever runs it owns the hub, so nobody has to
// confirm anything.
func (s *setup) code(ctx context.Context, name string, roles []api.Role, flags ...string) (c joinCode, err error) {
	list := make([]string, len(roles))
	for i, r := range roles {
		list[i] = string(r)
	}
	var out bytes.Buffer
	args := append([]string{"pcn-hub", "code", "--json", "--name", name, "--roles", strings.Join(list, ",")}, flags...)
	if err := s.Exec(ctx, nil, &out, args...); err != nil {
		return c, err
	}
	return c, json.Unmarshal(out.Bytes(), &c)
}

// enroll gives pcn on this computer its identity.
func (s *setup) enroll(ctx context.Context, c joinCode, name string) error {
	key, csr, err := pki.NewKeyAndCSR(name)
	if err != nil {
		return err
	}
	var resp api.EnrollResponse
	for try := 0; ; try++ {
		resp, err = client.Enroll(ctx, c.Hub, c.CA, api.EnrollRequest{Code: c.Code, Name: name, CSRPEM: string(csr)})
		if err == nil || !client.IsUnreachable(err) || try == 20 {
			break
		}
		// The hub has only just started.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	if err != nil {
		return err
	}
	return s.save(invite.Joined{Hub: c.Hub, Name: name, Subject: name, KeyPEM: key, Response: api.JoinResponse{EnrollResponse: resp}})
}

// enrollAgent gives the agent its identity. The code goes through its input, because the arguments of a
// program are no secret.
func (s *setup) enrollAgent(ctx context.Context, c joinCode) error {
	return s.agent(ctx, strings.NewReader(c.Code+"\n"), "enroll", "--hub", c.Hub, "--name", s.Name, "--ca", c.CA, "--code", "-")
}

// agent runs pcn-agent with the rights it needs.
func (s *setup) agent(ctx context.Context, in io.Reader, args ...string) error {
	return s.show(ctx, in, s.withRights(append([]string{"pcn-agent"}, args...)...)...)
}

// withRights puts sudo in front where the agent has a user of its own.
func (s *setup) withRights(args ...string) []string {
	if s.system == "linux" && !s.root {
		return append([]string{"sudo"}, args...)
	}
	return args
}

// show runs a program and says so, because it may ask for a password.
func (s *setup) show(ctx context.Context, in io.Reader, args ...string) error {
	line := args
	if i := slices.IndexFunc(args, func(a string) bool { return strings.HasPrefix(a, "-") }); i > 0 {
		line = args[:i]
	}
	fmt.Fprintf(s.Out, "\n> %s\n", strings.Join(line, " "))
	return s.Exec(ctx, in, s.Out, args...)
}

// execute runs a program at this terminal.
func execute(ctx context.Context, in io.Reader, out io.Writer, args ...string) error {
	args = slices.Clone(args)
	for i, a := range args[:min(2, len(args))] {
		if a == "pcn-hub" || a == "pcn-agent" {
			var err error
			if args[i], err = companion(a); err != nil {
				return err
			}
		}
	}
	c := exec.CommandContext(ctx, args[0], args[1:]...)
	c.Stdin, c.Stdout, c.Stderr = in, out, os.Stderr
	if in == nil {
		c.Stdin = os.Stdin
	}
	if err := c.Run(); err != nil {
		if e := (*exec.ExitError)(nil); errors.As(err, &e) {
			return errors.New("that did not work, see above")
		}
		return err
	}
	return nil
}

// companion finds one of the programs that come with pcn: next to it, or on the PATH.
func companion(name string) (string, error) {
	file := name
	if runtime.GOOS == "windows" {
		file += ".exe"
	}
	if self, err := fsutil.Executable(); err == nil {
		if _, err := os.Stat(filepath.Join(filepath.Dir(self), file)); err == nil {
			return filepath.Join(filepath.Dir(self), file), nil
		}
	}
	exe, err := exec.LookPath(file)
	if err != nil {
		return "", fmt.Errorf("%s is missing; it belongs next to pcn", name)
	}
	return exe, nil
}

// offerNext goes on with the second computer.
func (s *setup) offerNext(ctx context.Context) error {
	fmt.Fprintln(s.Out, "\nYour network runs. For the next computer: install pcn there, and make a code here with pcn invite.")
	if s.Prompt == nil {
		return nil
	}
	v, err := s.Prompt.Choose(ctx, "Add the next computer now?", []prompt.Option{{Value: "yes", Label: "Yes"}, {Value: "no", Label: "Later"}})
	if err != nil || v != "yes" {
		return err
	}
	root := s.App.root()
	root.SetArgs([]string{"invite"})
	return root.ExecuteContext(ctx)
}
