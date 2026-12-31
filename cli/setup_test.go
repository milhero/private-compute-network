package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/pki"
	"github.com/milhero/private-compute-network/internal/testhub"
)

// bench stands for what the other programs do on a computer that is being set up.
type bench struct {
	t      *testing.T
	hub    *testhub.Hub
	config string
	ran    []string
	agent  api.EnrollResponse
	fails  string // the first two words of a command that does not work
}

func newComputer(t *testing.T, h *testhub.Hub, system string) (*testApp, *bench) {
	t.Helper()
	was, arch, root := thisSystem, thisArch, asRoot
	thisSystem, thisArch, asRoot = system, "arm64", false
	t.Cleanup(func() { thisSystem, thisArch, asRoot = was, arch, root })
	t.Setenv("PCN_HOME", t.TempDir()) // no hub of the machine the tests run on
	app := newApp(t, t.TempDir())
	c := &bench{t: t, hub: h, config: app.Paths.Config}
	app.Exec = c.exec
	return app, c
}

func (c *bench) exec(ctx context.Context, in io.Reader, out io.Writer, args ...string) error {
	c.ran = append(c.ran, strings.Join(args[:min(4, len(args))], " "))
	flag := func(name string) string { return args[slices.Index(args, name)+1] }
	if args[0] == "sudo" {
		args = args[1:]
	}
	if args[0]+" "+args[1] == c.fails {
		return errors.New("exit status 1")
	}
	switch args[0] + " " + args[1] {
	case "pcn-hub init", "pcn-hub service", "pcn-agent service":
		return nil
	case "pcn-hub code":
		var roles []api.Role
		for _, r := range strings.Split(flag("--roles"), ",") {
			roles = append(roles, api.Role(r))
		}
		g := store.Grant{Roles: roles}
		if slices.Contains(args, "--sender") {
			g.Sender = flag("--sender")
		}
		code, err := c.hub.Server.Store.CreateCode(flag("--name"), g, time.Minute)
		if err != nil {
			return err
		}
		ca, err := pki.Fingerprint(c.hub.Server.CA.CertPEM)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(map[string]string{"hub": c.hub.URL, "code": code, "ca": ca})
	case "pcn-agent enroll":
		code, err := io.ReadAll(in)
		if err != nil {
			return err
		}
		name := flag("--name")
		key, csr, err := pki.NewKeyAndCSR(name)
		if err != nil {
			return err
		}
		c.agent, err = client.Enroll(ctx, flag("--hub"), flag("--ca"), api.EnrollRequest{Code: strings.TrimSpace(string(code)), Name: name, CSRPEM: string(csr)})
		if err != nil {
			return err
		}
		id := config.Identity{Dir: c.t.TempDir(), Role: "agent", Hub: flag("--hub"), Name: name}
		if thisSystem == "darwin" { // the agent keeps its files where pcn does
			id.Dir = c.config
			cfg := config.AgentDefaults()
			cfg.Hub, cfg.Name = id.Hub, name
			if err := config.SaveAgent(id.Dir, cfg); err != nil {
				return err
			}
			return id.SaveEnrollment(key, c.agent)
		}
		if err := id.SaveEnrollment(key, c.agent); err != nil {
			return err
		}
		runAgent(c.t, id, greeter())
		return nil
	}
	return fmt.Errorf("unexpected: %s", strings.Join(args, " "))
}

func TestSetupStartsANetwork(t *testing.T) {
	h := testhub.New(t)
	app, pc := newComputer(t, h, "linux")
	app.answering(t, "new", "both", "pc", "no")
	if code := app.call("setup"); code != 0 {
		t.Fatal(app.err)
	}
	want := []string{
		"sudo pcn-agent service install", "pcn-hub init", "pcn-hub service install",
		"pcn-hub code --json --name", "sudo pcn-agent enroll --hub", "pcn-hub code --json --name",
	}
	if !slices.Equal(pc.ran, want) {
		t.Fatalf("%q", pc.ran)
	}
	if !slices.Equal(pc.agent.Roles, []api.Role{api.RoleAgent}) {
		t.Errorf("the agent may do more than run jobs: %v", pc.agent.Roles)
	}
	id, err := app.identity()
	if err != nil || id.Name != "pc-cli" {
		t.Fatalf("%+v %v", id, err)
	}
	if names, err := h.Server.Store.Identities("pc"); err != nil || !slices.Equal(names, []string{"pc", "pc-cli"}) {
		t.Errorf("the hub does not know that they are one computer: %v %v", names, err)
	}
	if out := app.out.String(); !strings.Contains(out, "Hello from a container") || !strings.Contains(out, "pcn invite") || strings.Contains(out, "sha256:") {
		t.Error(out)
	}
	// It may let the next one in.
	if _, err := app.adminClient(t.Context()); err != nil {
		t.Error(err)
	}
	if code := app.call("setup", "--new"); code == 0 || !strings.Contains(app.err.String(), "already in a network") {
		t.Errorf("%d %s", code, app.err)
	}
}

// On Windows nobody needs sudo; pcn-agent goes into WSL by itself.
func TestSetupOnWindows(t *testing.T) {
	h := testhub.New(t)
	app, pc := newComputer(t, h, "windows")
	if code := app.call("setup", "--new", "--for", "both", "--name", "pc"); code != 0 {
		t.Fatal(app.err)
	}
	if len(pc.ran) != 6 || pc.ran[0] != "pcn-agent service install" || pc.ran[4] != "pcn-agent enroll --hub "+h.URL {
		t.Errorf("%q", pc.ran)
	}
	if id, err := app.identity(); err != nil || id.Name != "pc-cli" {
		t.Errorf("%+v %v", id, err)
	}
	// The desktop app works through the agent.
	if want := []api.Role{api.RoleAgent, api.RoleClient, api.RoleAdmin}; !slices.Equal(pc.agent.Roles, want) {
		t.Errorf("the agent may do %v", pc.agent.Roles)
	}

	_, laptop := secondComputer(t, testhub.New(t), "windows", "both", "--name", "laptop")
	if want := []api.Role{api.RoleAgent, api.RoleClient}; !slices.Equal(laptop.agent.Roles, want) {
		t.Errorf("the agent of the second one may do %v", laptop.agent.Roles)
	}
}

// Without git a computer sends nothing, so setup says it before it changes anything and while an
// invitation is still good. One that only runs jobs does without.
func TestSetupNeedsGitToSend(t *testing.T) {
	h := testhub.New(t)
	first := newApp(t, t.TempDir())
	if err := config.SaveClient(h.Enroll(t, first.Paths.Config, "mac", h.URL, api.RoleClient, api.RoleAdmin)); err != nil {
		t.Fatal(err)
	}
	c, err := first.client()
	if err != nil {
		t.Fatal(err)
	}
	inv, err := c.Invite(t.Context(), api.InvitationRequest{Roles: []api.Role{api.RoleClient}})
	if err != nil {
		t.Fatal(err)
	}
	was := hasGit
	hasGit = func() error { return errors.New("git is missing") }
	t.Cleanup(func() { hasGit = was })

	app, pc := newComputer(t, h, "linux")
	for _, args := range [][]string{{"setup", "--new", "--for", "both", "--name", "pc"}, {"setup", inv.Code, "--hub", h.URL}} {
		if code := app.call(args...); code == 0 || !strings.Contains(app.err.String(), "git is missing. Then go on with: pcn setup") || len(pc.ran) > 0 {
			t.Errorf("%v: %d %s %q", args, code, app.err, pc.ran)
		}
	}
	if inv, err = c.Invitation(t.Context(), inv.ID); err != nil || inv.State != api.InvitationOpen {
		t.Errorf("%+v %v", inv, err)
	}
	if code := app.call("setup", "--new", "--for", "run", "--name", "pc"); code != 0 {
		t.Errorf("a computer that only runs jobs: %s", app.err)
	}
}

// The usual reason is that Docker or Apple container is missing, which the agent's installer says itself.
func TestSetupSaysHowToGoOnWithoutARuntime(t *testing.T) {
	h := testhub.New(t)
	app, pc := newComputer(t, h, "linux")
	pc.fails = "pcn-agent service"
	if code := app.call("setup", "--new", "--for", "both", "--name", "pc"); code == 0 {
		t.Fatal("setup went on without the agent")
	}
	for _, want := range []string{"cannot run jobs yet", "go on with: pcn setup\n", "only send jobs: pcn setup --new --for send"} {
		if !strings.Contains(app.err.String(), want) {
			t.Errorf("lacks %q: %s", want, app.err)
		}
	}
	if len(pc.ran) != 1 {
		t.Errorf("went on: %q", pc.ran)
	}
}

func TestSetupOnAnIntelMac(t *testing.T) {
	h := testhub.New(t)
	app, mac := newComputer(t, h, "darwin")
	thisArch = "amd64"
	if code := app.call("setup", "--new", "--for", "both"); code == 0 || !strings.Contains(app.err.String(), "Apple silicon") {
		t.Fatalf("%d %s", code, app.err)
	}
	if code := app.call("setup", "--new", "--name", "mac"); code != 0 {
		t.Fatal(app.err)
	}
	if id, err := app.identity(); err != nil || id.Name != "mac" || len(mac.ran) != 3 {
		t.Fatalf("%+v %v %q", id, err, mac.ran)
	}
}

// On a Mac the agent runs as the user, so one identity does for both.
func TestSetupGivesAMacOneIdentity(t *testing.T) {
	h := testhub.New(t)
	app, mac := newComputer(t, h, "darwin")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		s := setup{App: app.App, system: "darwin", purpose: "both"}
		s.Name = "mac"
		done <- s.start(ctx)
	}()
	// The first job waits for the agent, which does not run here.
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if jobs, err := h.Server.Store.ActiveJobs(); err == nil && len(jobs) == 1 {
			break
		} else if time.Now().After(deadline) {
			cancel()
			t.Fatalf("no first job: %v %s", <-done, app.out)
		}
	}
	cancel()
	<-done
	if want := []api.Role{api.RoleAgent, api.RoleClient, api.RoleAdmin}; !slices.Equal(mac.agent.Roles, want) {
		t.Errorf("%v", mac.agent.Roles)
	}
	if id, err := app.identity(); err != nil || id.Name != "mac" || id.Role != "agent" {
		t.Errorf("%+v %v", id, err)
	}
}

// secondComputer invites a computer from a first one and lets it in as soon as it shows its number.
func secondComputer(t *testing.T, h *testhub.Hub, system, purpose string, args ...string) (*testApp, *bench) {
	t.Helper()
	first := newApp(t, t.TempDir())
	id := h.Enroll(t, first.Paths.Config, "mac", h.URL, api.RoleClient, api.RoleAdmin)
	if err := config.SaveClient(id); err != nil {
		t.Fatal(err)
	}
	if code := first.call("invite", "--for", purpose); code != 0 {
		t.Fatal(first.err)
	}
	m := regexp.MustCompile(`pcn setup (\S+) --hub (\S+)`).FindStringSubmatch(first.out.String())
	if m == nil {
		t.Fatal(first.out)
	}
	app, c := newComputer(t, h, system)
	out := &output{}
	app.Out = out
	var wg sync.WaitGroup
	wg.Add(1)
	code := 0
	go func() {
		defer wg.Done()
		code = app.call(append([]string{"setup", m[1], "--hub", m[2]}, args...)...)
	}()
	number := out.find(t, `(?m)^  (\d{3} \d{3})$`)
	first.out.Reset()
	if code := first.call("confirm", number); code != 0 || !strings.Contains(first.out.String(), " is in. It may ") {
		t.Fatalf("%d %s %s", code, first.out, first.err)
	}
	wg.Wait()
	if code != 0 {
		t.Fatal(app.err)
	}
	return app, c
}

func TestSetupJoinsToRunAndSend(t *testing.T) {
	h := testhub.New(t)
	app, pc := secondComputer(t, h, "linux", "both", "--name", "pc")
	if want := []string{"sudo pcn-agent service install", "sudo pcn-agent enroll --hub"}; !slices.Equal(pc.ran, want) {
		t.Fatalf("%q", pc.ran)
	}
	if !slices.Equal(pc.agent.Roles, []api.Role{api.RoleAgent}) {
		t.Errorf("the agent may do more than run jobs: %v", pc.agent.Roles)
	}
	id, err := app.identity()
	if err != nil || id.Name != "pc-cli" {
		t.Fatalf("%+v %v", id, err)
	}
	if roles, err := id.Roles(); err != nil || !slices.Equal(roles, []api.Role{api.RoleClient}) {
		t.Errorf("%v %v", roles, err)
	}
	app.Out = app.out
	if code := app.call("hello", "pc"); code != 0 {
		t.Fatal(app.err)
	}

	// Whoever removes one of the two names removes the computer.
	mac := newApp(t, t.TempDir())
	if err := config.SaveClient(h.Enroll(t, mac.Paths.Config, "studio", h.URL, api.RoleClient, api.RoleAdmin)); err != nil {
		t.Fatal(err)
	}
	if code := mac.call("remove", "pc"); code != 0 || !strings.Contains(mac.out.String(), "pc and pc-cli are removed") {
		t.Fatalf("%d %s %s", code, mac.out, mac.err)
	}
	if code := app.call("devices"); code == 0 {
		t.Error("the removed computer still gets answers")
	}
}

func TestSetupJoinsToSend(t *testing.T) {
	h := testhub.New(t)
	app, air := secondComputer(t, h, "darwin", "send", "--name", "air")
	if len(air.ran) > 0 {
		t.Fatalf("%q", air.ran)
	}
	if id, err := app.identity(); err != nil || id.Name != "air" {
		t.Fatalf("%+v %v", id, err)
	}
}

func TestSetupLeavesTheInvitationOpen(t *testing.T) {
	h := testhub.New(t)
	first := newApp(t, t.TempDir())
	if err := config.SaveClient(h.Enroll(t, first.Paths.Config, "mac", h.URL, api.RoleClient, api.RoleAdmin)); err != nil {
		t.Fatal(err)
	}
	c, err := first.client()
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		system, want string
		roles        []api.Role
	}{
		{"darwin", "Apple silicon", []api.Role{api.RoleAgent}},
		{"linux", "Home Assistant", []api.Role{api.RoleObserver}},
	} {
		inv, err := c.Invite(t.Context(), api.InvitationRequest{Roles: x.roles})
		if err != nil {
			t.Fatal(err)
		}
		app, _ := newComputer(t, h, x.system)
		thisArch = "amd64"
		if code := app.call("setup", inv.Code, "--hub", h.URL); code == 0 || !strings.Contains(app.err.String(), x.want) {
			t.Errorf("%s: %d %s", x.system, code, app.err)
		}
		if inv, err = c.Invitation(t.Context(), inv.ID); err != nil || inv.State != api.InvitationOpen {
			t.Errorf("%s: %+v %v", x.system, inv, err)
		}
	}
	app, _ := newComputer(t, h, "linux")
	if code := app.call("setup"); code == 0 || !strings.Contains(app.err.String(), "pcn setup --new") {
		t.Errorf("%d %s", code, app.err)
	}
}
