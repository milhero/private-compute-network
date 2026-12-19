package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/prompt"
	"github.com/milhero/private-compute-network/internal/testhub"
)

// person answers questions in order and keeps what was asked. "!" leaves the question.
type person struct {
	t       *testing.T
	answers []string
	asked   []string
	offered [][]prompt.Option
}

func (p *person) next(title string) (string, error) {
	p.t.Helper()
	p.asked = append(p.asked, title)
	if len(p.answers) == 0 {
		p.t.Fatalf("asked once too often: %q", title)
	}
	a := p.answers[0]
	p.answers = p.answers[1:]
	if a == "!" {
		return "", prompt.ErrCanceled
	}
	return a, nil
}

func (p *person) Choose(_ context.Context, title string, options []prompt.Option) (string, error) {
	p.offered = append(p.offered, options)
	v, err := p.next(title)
	if err == nil && !slices.ContainsFunc(options, func(o prompt.Option) bool { return o.Value == v }) {
		p.t.Fatalf("%q does not offer %q: %+v", title, v, options)
	}
	return v, err
}

func (p *person) Ask(_ context.Context, q prompt.Question) (string, error) {
	v, err := p.next(q.Label)
	if err == nil && q.Check != nil {
		if cerr := q.Check(v); cerr != nil {
			p.t.Fatalf("%q refuses %q: %v", q.Label, v, cerr)
		}
	}
	return v, err
}

func (ta *testApp) answering(t *testing.T, answers ...string) *person {
	p := &person{t: t, answers: answers}
	ta.Prompt = p
	ta.out.Reset()
	ta.err.Reset()
	return p
}

func (ta *testApp) call(args ...string) int { return ta.Execute(context.Background(), args) }

// menuHub is a hub with two devices and a running job on pc.
func menuHub(t *testing.T) (*testApp, api.Job) {
	t.Helper()
	h := testhub.New(t)
	app := newApp(t, gitRepo(t))
	app.enroll(t, h, h.URL)
	for _, n := range []string{"mac", "pc"} {
		h.Enroll(t, t.TempDir(), n, h.URL, api.RoleAgent)
	}
	if code := app.call("run", "test"); code != 0 {
		t.Fatalf("submit: %d %s", code, app.err)
	}
	c, err := app.client()
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := c.Jobs(context.Background(), client.JobQuery{})
	if err != nil || len(jobs) != 1 {
		t.Fatalf("%d jobs, %v", len(jobs), err)
	}
	return app, jobs[0]
}

func TestMissingArgumentsInScriptsSayWhatIsMissing(t *testing.T) {
	app, job := menuHub(t)
	for _, c := range []struct {
		args string
		want []string
	}{
		{"wake", []string{"the device is missing: pcn wake <device>", "available: mac, pc"}},
		{"pause", []string{"the device is missing: pcn pause <device>", "available: mac, pc"}},
		{"job", []string{"the job ID is missing: pcn job <id>", job.ID}},
		{"logs", []string{"the job ID is missing: pcn logs <id>", job.ID}},
		{"cancel", []string{"the job ID is missing: pcn cancel <id>", job.ID}},
		{"run", []string{"the job is missing: pcn run <job>", "available: test"}},
		{"estimate", []string{"the job is missing: pcn estimate <job>", "available: test"}},
		{"secret set", []string{"the project is missing: pcn secret set <project> <name>", "available: demo"}},
		{"secret set demo", []string{"the secret's name is missing"}},
		{"toolbox publish node", []string{"name, version, architecture and file are needed: pcn toolbox publish"}},
		{"wake a b", []string{"too many arguments: pcn wake <device>"}},
		{"wkae", []string{`unknown command "wkae"`, "did you mean pcn wake?"}},
		{"run --device", []string{"flag needs an argument", "see pcn run --help"}},
	} {
		app.out.Reset()
		app.err.Reset()
		if code := app.call(strings.Fields(c.args)...); code != ExitPCNError {
			t.Errorf("pcn %s: exit %d", c.args, code)
		}
		for _, w := range c.want {
			if !strings.Contains(app.err.String(), w) {
				t.Errorf("pcn %s: %q lacks %q", c.args, app.err, w)
			}
		}
	}
	// Without a command a script still gets the help.
	app.out.Reset()
	if code := app.call(); code != 0 || !strings.Contains(app.out.String(), "Usage:") {
		t.Fatalf("pcn alone: exit %d, %q", code, app.out)
	}
}

func TestEveryCommandIsInTheMenuAndLeadsOn(t *testing.T) {
	app, _ := menuHub(t)
	p := app.answering(t, "devices")
	if code := app.call(); code != 0 || !strings.Contains(app.out.String(), "mac") {
		t.Fatalf("exit %d, %s %s", code, app.out, app.err)
	}
	var names []string
	for _, o := range p.offered[0] {
		names = append(names, o.Value)
		if o.Detail == "" {
			t.Errorf("%s has no explanation", o.Value)
		}
	}
	for _, c := range app.root().Commands() {
		if n := c.Name(); n != "help" && n != "completion" && !slices.Contains(names, n) {
			t.Errorf("%s is not in the menu", n)
		}
	}
	// From the menu into a command that needs more: secret, set, project, name, value.
	app.answering(t, "secret", "set", "demo", "NPM_TOKEN", "hunter2")
	if code := app.call(); code != 0 || !strings.Contains(app.out.String(), "stored NPM_TOKEN for demo (7 bytes)") {
		t.Fatalf("exit %d, %s %s", code, app.out, app.err)
	}
	// Leaving a question does nothing and is not an error message.
	app.answering(t, "pause", "!")
	if code := app.call(); code != ExitCanceled || app.err.Len() > 0 {
		t.Fatalf("exit %d, %q", code, app.err)
	}
}

func TestPickDeviceThenAction(t *testing.T) {
	app, _ := menuHub(t)
	app.answering(t, "pc", string(api.PauseNow))
	if code := app.call("pause"); code != 0 {
		t.Fatalf("exit %d %s", code, app.err)
	}
	c, _ := app.client()
	paused := func() api.PauseMode {
		devices, err := c.Devices(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return devices[slices.IndexFunc(devices, func(d api.Device) bool { return d.Name == "pc" })].Paused
	}
	if paused() != api.PauseNow {
		t.Fatalf("pc is %q", paused())
	}
	app.answering(t, "pc", string(api.PauseOff))
	if code := app.call("pause"); code != 0 || paused() != api.PauseOff {
		t.Fatalf("exit %d, pc is %q", code, paused())
	}

	// A device the hub cannot wake yet is only offered its setup.
	p := app.answering(t, "pc", "mac", "AA:BB:CC:DD:EE:FF", "192.168.1.255")
	if code := app.call("wake"); code != 0 || len(p.offered[1]) != 1 {
		t.Fatalf("exit %d %s, offered %+v", code, app.err, p.offered)
	}
	p = app.answering(t, "pc", "idle", "20m")
	if code := app.call("wake"); code != 0 || !strings.Contains(app.out.String(), "off after 20m00s idle") {
		t.Fatalf("exit %d %s %s", code, app.out, app.err)
	}
	if len(p.offered[1]) != 5 {
		t.Fatalf("offered %+v", p.offered[1])
	}
	// A typed device is not asked about.
	app.answering(t)
	if code := app.call("wake", "pc", "--auto", "on"); code != 0 || !strings.Contains(app.out.String(), "automatic waking") {
		t.Fatalf("exit %d %s %s", code, app.out, app.err)
	}
}

func TestPickJob(t *testing.T) {
	app, job := menuHub(t)
	app.answering(t, job.ID)
	if code := app.call("job"); code != 0 || !strings.Contains(app.out.String(), "demo/test") {
		t.Fatalf("exit %d %s %s", code, app.out, app.err)
	}
	// Picked by hand, cancelling is confirmed once.
	app.answering(t, job.ID, "no")
	if code := app.call("cancel"); code != ExitCanceled {
		t.Fatalf("exit %d", code)
	}
	app.answering(t, job.ID, "yes")
	if code := app.call("cancel"); code != 0 || !strings.Contains(app.out.String(), "cancelled") {
		t.Fatalf("exit %d %s %s", code, app.out, app.err)
	}
	app.answering(t)
	if code := app.call("cancel"); code != 0 || !strings.Contains(app.err.String(), "no job is running or waiting") {
		t.Fatalf("exit %d %s", code, app.err)
	}
}

func TestPickProjectJob(t *testing.T) {
	app, _ := menuHub(t)
	p := app.answering(t, "test", "queue")
	if code := app.call("run"); code != 0 || !strings.Contains(app.err.String(), "queued (demo/test") {
		t.Fatalf("exit %d %s", code, app.err)
	}
	if d := p.offered[0][0].Detail; d != "test, base toolbox, at most 5m" {
		t.Fatalf("detail %q", d)
	}
	app.answering(t, "test", "estimate")
	if code := app.call("run"); code != 0 || !strings.Contains(app.out.String(), "demo/test") {
		t.Fatalf("exit %d %s", code, app.err)
	}
	// How it runs is settled by the flag.
	app.answering(t, "test")
	if code := app.call("estimate"); code != 0 {
		t.Fatalf("exit %d %s", code, app.err)
	}
}

func TestPublishReadsTheArchiveName(t *testing.T) {
	app, _ := menuHub(t)
	dist := filepath.Join(app.Dir, "images", "dist")
	os.MkdirAll(dist, 0o755)
	file := filepath.Join(dist, "node-2026.12.18.4-arm64.tar.zst")
	os.WriteFile(file, []byte("image"), 0o644)
	p := app.answering(t, file, "yes")
	if code := app.call("toolbox", "publish"); code != 0 || !strings.Contains(app.out.String(), "published") {
		t.Fatalf("exit %d %s %s", code, app.out, app.err)
	}
	if p.asked[1] != "Make node 2026.12.18.4 the current node toolbox for arm64?" {
		t.Fatalf("asked %q", p.asked)
	}
}

func TestMCPAtATerminalExplainsItself(t *testing.T) {
	app, _ := menuHub(t)
	app.answering(t, "leave")
	done := make(chan int, 1)
	go func() { done <- app.call("mcp") }()
	select {
	case code := <-done:
		if code != 0 || !strings.Contains(app.err.String(), "not meant to be started by hand") {
			t.Fatalf("exit %d %q", code, app.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("pcn mcp waits in silence")
	}
}

func TestEnrollAsksForWhatIsMissing(t *testing.T) {
	app := newApp(t, t.TempDir())
	if code := app.call("enroll", "--hub", "https://x:1"); code != ExitPCNError || !strings.Contains(app.err.String(), "--name, --code, --ca missing") {
		t.Fatalf("exit %d %s", code, app.err)
	}
	p := app.answering(t, "laptop", "abc", "!")
	if code := app.call("enroll", "--hub", "https://x:1"); code != ExitCanceled || fmt.Sprint(p.asked) != "[Device name One-time code CA fingerprint]" {
		t.Fatalf("exit %d, asked %q", code, p.asked)
	}
}

func TestShortLimit(t *testing.T) {
	for d, want := range map[time.Duration]string{30 * time.Minute: "30m", 2 * time.Hour: "2h", 90 * time.Minute: "1h30m", 45 * time.Second: "45s", 10 * time.Second: "10s", 70 * time.Minute: "1h10m"} {
		if got := shortLimit(d); got != want {
			t.Errorf("%s: %q, want %q", d, got, want)
		}
	}
}
