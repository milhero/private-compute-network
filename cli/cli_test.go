package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/milhero/private-compute-network/agent/cache"
	"github.com/milhero/private-compute-network/agent/daemon"
	"github.com/milhero/private-compute-network/agent/runner"
	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/paths"
	"github.com/milhero/private-compute-network/internal/testhub"
)

const pcnYML = `version: 1
project: demo
jobs:
  test:
    run: npm test
    network: none
    timeout: 5m
    outputs:
      reports: [reports]
`

func gitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	os.WriteFile(filepath.Join(dir, ".pcn.yml"), []byte(pcnYML), 0o644)
	os.WriteFile(filepath.Join(dir, "index.js"), []byte("test"), 0o644)
	return dir
}

type testApp struct {
	*App
	out, err *bytes.Buffer
	fake     *runtime.Fake
}

func newApp(t *testing.T, repo string) *testApp {
	t.Helper()
	home := t.TempDir()
	fake := runtime.NewFake()
	fake.Images["pcn-toolbox/base:local"] = true
	out, errb := &bytes.Buffer{}, &bytes.Buffer{}
	a := &App{
		Out: out, Err: errb, In: strings.NewReader(""), Dir: repo,
		Paths:      paths.Paths{Config: filepath.Join(home, "config"), Data: filepath.Join(home, "data")},
		HubGrace:   time.Second,
		AgentAddr:  "127.0.0.1:0", // not the agent of the machine the tests run on
		NewRuntime: func(config.Agent, string) (runtime.Runtime, error) { return fake, nil },
		Open:       func(address string) error { t.Errorf("opened %s", address); return nil },
	}
	return &testApp{App: a, out: out, err: errb, fake: fake}
}

// enroll gives the app a client identity that talks to hubURL.
func (ta *testApp) enroll(t *testing.T, h *testhub.Hub, hubURL string) {
	t.Helper()
	id := h.Enroll(t, ta.Paths.Config, "laptop", hubURL, api.RoleClient)
	if err := config.SaveClient(id); err != nil {
		t.Fatal(err)
	}
}

func writeReport(s runtime.RunSpec, body string) {
	dir := filepath.Join(s.Mounts[0].Source, "reports")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "result.txt"), []byte(body), 0o644)
}

func closedPort(t *testing.T) string {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	return "https://" + addr
}

func TestRunFallsBackWhenHubDown(t *testing.T) {
	h := testhub.New(t)
	repo := gitRepo(t)
	app := newApp(t, repo)
	app.enroll(t, h, closedPort(t))
	app.fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		fmt.Fprintln(out, "ran here")
		writeReport(s, "local ok")
		return 0, nil
	}
	start := time.Now()
	code := app.Execute(context.Background(), []string{"run", "test", "--wait"})
	if code != 0 || time.Since(start) > 6*time.Second {
		t.Fatalf("code %d after %s\n%s", code, time.Since(start), app.err)
	}
	if !strings.Contains(app.err.String(), "hub unreachable, running locally") || !strings.Contains(app.out.String(), "ran here") {
		t.Fatalf("stdout %q stderr %q", app.out, app.err)
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "reports", "result.txt")); string(b) != "local ok" {
		t.Fatal("outputs not written back")
	}
	if entries, _ := os.ReadDir(app.spoolDir()); len(entries) != 1 {
		t.Fatalf("spool has %d entries", len(entries))
	}
}

func TestSpoolSentOnceAndClaimsExpire(t *testing.T) {
	h := testhub.New(t)
	app := newApp(t, gitRepo(t))
	app.enroll(t, h, h.URL)
	c, err := app.client()
	if err != nil {
		t.Fatal(err)
	}
	spec := api.JobSpec{Project: "demo", Name: "test", Run: "true"}
	spec.ApplyDefaults()
	const runs = 20
	for range runs {
		app.spool(spoolEntry{Report: api.LocalReport{Spec: spec, State: api.JobSucceeded, Started: time.Now(), Finished: time.Now()}})
	}
	// Another pcn has just taken one of them.
	entries, _ := os.ReadDir(app.spoolDir())
	taken := filepath.Join(app.spoolDir(), entries[0].Name())
	os.WriteFile(taken+claimSuffix, nil, 0o600)

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); app.flushSpool(context.Background(), c) }()
	}
	wg.Wait()
	local := func() int {
		jobs, _ := c.Jobs(context.Background(), client.JobQuery{})
		n := 0
		for _, j := range jobs {
			if j.Local {
				n++
			}
		}
		return n
	}
	if n := local(); n != runs-1 {
		t.Fatalf("%d local runs reported, want %d", n, runs-1)
	}
	// The other pcn never finished: after a while its claim no longer counts.
	old := time.Now().Add(-time.Hour)
	os.Chtimes(taken+claimSuffix, old, old)
	app.flushSpool(context.Background(), c)
	app.flushSpool(context.Background(), c)
	if n := local(); n != runs {
		t.Fatalf("%d local runs reported, want %d", n, runs)
	}
	if left, _ := os.ReadDir(app.spoolDir()); len(left) != 0 {
		t.Fatalf("spool not empty: %v", left)
	}
}

func TestRunFallsBackWhenHubIsFull(t *testing.T) {
	h := testhub.New(t)
	h.Server.Blobs.MinFree = 1 << 30
	h.Server.Blobs.DiskFree = func(string) (uint64, bool) { return 1 << 20, true }
	app := newApp(t, gitRepo(t))
	app.enroll(t, h, h.URL)
	app.fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		writeReport(s, "local ok")
		return 0, nil
	}
	if code := app.Execute(context.Background(), []string{"run", "test", "--wait"}); code != 0 {
		t.Fatalf("code %d\n%s", code, app.err)
	}
	if !strings.Contains(app.err.String(), "hub out of space, running locally") {
		t.Fatalf("stderr %q", app.err)
	}
	// The report waiting for the hub names the submit, so the hub could end a job it took anyway.
	spooled, _ := filepath.Glob(filepath.Join(app.Paths.Data, "spool", "*.json"))
	if len(spooled) != 1 {
		t.Fatalf("spool %v", spooled)
	}
	if b, _ := os.ReadFile(spooled[0]); !strings.Contains(string(b), `"replaces":"`) {
		t.Fatalf("submit key missing from the local report: %s", b)
	}
}

func TestNoFallbackExits125(t *testing.T) {
	h := testhub.New(t)
	app := newApp(t, gitRepo(t))
	app.enroll(t, h, closedPort(t))
	if code := app.Execute(context.Background(), []string{"run", "test", "--wait", "--no-fallback"}); code != ExitPCNError || len(app.fake.Runs) != 0 {
		t.Fatalf("code %d runs %d", code, len(app.fake.Runs))
	}
}

func TestRunWithoutWaitDoesNotRunLocally(t *testing.T) {
	h := testhub.New(t)
	app := newApp(t, gitRepo(t))
	app.enroll(t, h, closedPort(t))
	if code := app.Execute(context.Background(), []string{"run", "test"}); code != ExitPCNError || len(app.fake.Runs) != 0 {
		t.Fatalf("code %d runs %d", code, len(app.fake.Runs))
	}
}

func TestRunExitCode(t *testing.T) {
	app := newApp(t, gitRepo(t))
	app.fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) { return 3, nil }
	if code := app.Execute(context.Background(), []string{"run", "test", "--wait", "--local"}); code != 3 {
		t.Fatalf("code %d: %s", code, app.err)
	}
	app.fake.RunFunc = runtime.SleepRun(time.Minute, 0)
	os.WriteFile(filepath.Join(app.Dir, ".pcn.yml"), []byte(strings.Replace(pcnYML, "timeout: 5m", "timeout: 1s", 1)), 0o644)
	if code := app.Execute(context.Background(), []string{"run", "test", "--local"}); code != ExitTimeout {
		t.Fatalf("timeout code %d: %s", code, app.err)
	}
	if code := app.Execute(context.Background(), []string{"run", "nope", "--local"}); code != ExitPCNError {
		t.Fatalf("unknown job code %d", code)
	}
}

func TestWaitFallsBackAfterHubLoss(t *testing.T) {
	h := testhub.New(t)
	px := testhub.NewProxy(t, strings.TrimPrefix(h.URL, "https://"))
	app := newApp(t, gitRepo(t))
	app.enroll(t, h, px.URL())
	app.fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		fmt.Fprintln(out, "local after loss")
		return 0, nil
	}
	done := make(chan int)
	go func() { done <- app.Execute(context.Background(), []string{"run", "test", "--wait"}) }()

	var remote api.Job
	for i := 0; i < 100; i++ {
		jobs, _ := h.Server.Store.Jobs(store.JobFilter{})
		if len(jobs) == 1 {
			remote = jobs[0]
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if remote.ID == "" {
		t.Fatal("job never queued")
	}
	px.Cut()
	select {
	case code := <-done:
		if code != 0 || !strings.Contains(app.err.String(), "running locally") {
			t.Fatalf("code %d: %s", code, app.err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("no local fallback")
	}

	// Back online: the next command reports the local run and cancels the queued remote job.
	px.Restore()
	if code := app.Execute(context.Background(), []string{"jobs"}); code != 0 {
		t.Fatalf("jobs: %s", app.err)
	}
	j, _ := h.Server.Store.Job(remote.ID)
	if j.State != api.JobCancelled {
		t.Fatalf("remote job %s", j.State)
	}
	jobs, _ := h.Server.Store.Jobs(store.JobFilter{})
	local := 0
	for _, j := range jobs {
		if j.Local && j.State == api.JobSucceeded {
			local++
		}
	}
	if local != 1 {
		t.Fatalf("local runs recorded: %d", local)
	}
}

func startAgent(t *testing.T, h *testhub.Hub, name string, fake *runtime.Fake, tags ...string) {
	t.Helper()
	id := h.Enroll(t, t.TempDir(), name, h.URL, api.RoleAgent)
	cfg := config.AgentDefaults()
	cfg.Hub, cfg.Name, cfg.LocalAPI, cfg.Tags = id.Hub, id.Name, "off", tags
	cfg.Heartbeat = api.Duration(200 * time.Millisecond)
	c, err := client.New(id)
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := cache.Open(filepath.Join(t.TempDir(), "cache"), 1<<30)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := &runner.Runner{RT: fake, PublicDigest: fake.PublicDigest, Cache: ch, JobsDir: filepath.Join(t.TempDir(), "jobs"), Log: log}
	a := &daemon.Agent{Cfg: cfg, ID: id, Client: c, Runner: r, Cache: ch, Log: log, Version: "test", ConfigDir: id.Dir}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); a.Run(ctx) }()
	t.Cleanup(func() { cancel(); wg.Wait() })
}

func TestRunRemoteWritesOutputs(t *testing.T) {
	h := testhub.New(t)
	agentRT := runtime.NewFake()
	agentRT.Images["pcn-toolbox/base:local"] = true
	agentRT.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if strings.HasPrefix(s.JobID, "probe-") {
			return 0, nil
		}
		fmt.Fprintln(out, "remote output")
		writeReport(s, "remote ok")
		os.WriteFile(filepath.Join(s.Mounts[0].Source, "not-declared.txt"), []byte("x"), 0o644)
		return 2, nil
	}
	startAgent(t, h, "box", agentRT)
	repo := gitRepo(t)
	app := newApp(t, repo)
	app.enroll(t, h, h.URL)

	code := app.Execute(context.Background(), []string{"run", "test", "--wait", "--json"})
	if code != 2 {
		t.Fatalf("code %d: %s", code, app.err)
	}
	var j api.Job
	if err := json.Unmarshal(app.out.Bytes(), &j); err != nil || j.Device != "box" || j.State != api.JobFailed {
		t.Fatalf("json %v: %s", err, app.out)
	}
	if !strings.Contains(app.err.String(), "remote output") {
		t.Fatalf("log not streamed to stderr in --json mode: %s", app.err)
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "reports", "result.txt")); string(b) != "remote ok" {
		t.Fatal("outputs not written back")
	}
	if _, err := os.Stat(filepath.Join(repo, "not-declared.txt")); err == nil {
		t.Fatal("undeclared file written into the project")
	}
	if len(app.fake.Runs) != 0 {
		t.Fatal("ran locally although the hub was up")
	}
}

func TestOutputsThatDidNotArriveFailTheRun(t *testing.T) {
	h := testhub.New(t)
	agentRT := runtime.NewFake()
	agentRT.Images["pcn-toolbox/base:local"] = true
	agentRT.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if strings.HasPrefix(s.JobID, "probe-") {
			return 0, nil
		}
		writeReport(s, "remote ok")
		// The hub's disk fills up while the job runs: the result upload is refused.
		h.Server.Blobs.MinFree = 1 << 30
		h.Server.Blobs.DiskFree = func(string) (uint64, bool) { return 1 << 20, true }
		return 0, nil
	}
	startAgent(t, h, "box", agentRT)
	repo := gitRepo(t)
	app := newApp(t, repo)
	app.enroll(t, h, h.URL)
	if code := app.Execute(context.Background(), []string{"run", "test", "--wait"}); code != ExitPCNError {
		t.Fatalf("code %d: %s", code, app.err)
	}
	if !strings.Contains(app.err.String(), "uploading outputs") {
		t.Fatalf("reason not shown: %s", app.err)
	}
}

func TestOffload(t *testing.T) {
	h := testhub.New(t)
	vpsRT := runtime.NewFake()
	vpsRT.Images["pcn-toolbox/base:local"] = true
	startAgent(t, h, "vps", vpsRT, api.TagVPS)
	app := newApp(t, gitRepo(t))
	app.enroll(t, h, h.URL)
	waitOnline(t, h, "vps")

	// Only the server is there: give up at once, submit nothing.
	if code := app.Execute(context.Background(), []string{"run", "test", "--wait", "--offload"}); code != ExitPCNError {
		t.Fatalf("code %d: %s", code, app.err)
	}
	if jobs, _ := h.Server.Store.Jobs(store.JobFilter{}); len(jobs) != 0 {
		t.Fatalf("%d jobs submitted", len(jobs))
	}

	pcRT := runtime.NewFake()
	pcRT.Images["pcn-toolbox/base:local"] = true
	startAgent(t, h, "pc", pcRT)
	waitOnline(t, h, "pc")
	if code := app.Execute(context.Background(), []string{"run", "test", "--wait", "--offload"}); code != 0 {
		t.Fatalf("code %d: %s", code, app.err)
	}
	ran := 0
	for _, r := range vpsRT.Runs {
		if !strings.HasPrefix(r.JobID, "probe-") {
			ran++
		}
	}
	if ran != 0 || len(app.fake.Runs) != 0 {
		t.Fatalf("ran on the server (%d) or locally (%d)", ran, len(app.fake.Runs))
	}
}

func TestOffloadCountsOnASleepingDevice(t *testing.T) {
	spec := api.JobSpec{AvoidTags: []string{api.TagVPS}}
	server := api.Device{Name: "vps", Roles: []api.Role{api.RoleAgent}, Tags: []string{api.TagVPS}, Online: true}
	asleep := api.Device{Name: "pc", Roles: []api.Role{api.RoleAgent}, Wake: &api.Wake{Auto: true, BootTime: api.Duration(2 * time.Minute)}}
	byHand := asleep
	byHand.Wake = &api.Wake{}
	stale := asleep
	stale.Blocked = "gaming"
	paused := asleep
	paused.Paused = api.PauseAfterJob
	up := api.Device{Name: "mac", Roles: []api.Role{api.RoleAgent}, Online: true}

	for _, c := range []struct {
		name    string
		devices []api.Device
		ok      bool
		wait    time.Duration
	}{
		{"only the server", []api.Device{server}, false, 0},
		{"one that is up", []api.Device{server, up}, true, 2 * time.Minute},
		{"one the hub may wake", []api.Device{server, asleep}, true, 6 * time.Minute},
		{"up and asleep: the hub may still wake the quicker one", []api.Device{up, asleep}, true, 6 * time.Minute},
		{"asleep, only woken by hand", []api.Device{byHand}, false, 0},
		{"asleep, switched off during a game", []api.Device{stale}, true, 6 * time.Minute},
		{"asleep and paused", []api.Device{paused}, false, 0},
	} {
		if wait, ok := offloadWait(c.devices, spec); ok != c.ok || wait != c.wait {
			t.Errorf("%s: %v %v, want %v %v", c.name, wait, ok, c.wait, c.ok)
		}
	}
}

func waitOnline(t *testing.T, h *testhub.Hub, name string) {
	t.Helper()
	for i := 0; i < 100; i++ {
		devs, _ := h.Server.Store.Devices()
		for _, d := range devs {
			if d.Name == name && d.Online && d.Isolated {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s never came online", name)
}

func TestJSONOutputs(t *testing.T) {
	h := testhub.New(t)
	app := newApp(t, gitRepo(t))
	app.enroll(t, h, h.URL)
	if code := app.Execute(context.Background(), []string{"run", "test"}); code != 0 {
		t.Fatalf("submit: %s", app.err)
	}
	app.out.Reset()
	if code := app.Execute(context.Background(), []string{"jobs", "--json"}); code != 0 {
		t.Fatal(app.err)
	}
	var jobs []api.Job
	if err := json.Unmarshal(app.out.Bytes(), &jobs); err != nil || len(jobs) != 1 || jobs[0].State != api.JobQueued {
		t.Fatalf("%v %s", err, app.out)
	}
	app.out.Reset()
	if code := app.Execute(context.Background(), []string{"devices", "--json"}); code != 0 {
		t.Fatal(app.err)
	}
	var devices []api.Device
	if err := json.Unmarshal(app.out.Bytes(), &devices); err != nil || len(devices) == 0 {
		t.Fatalf("%v %s", err, app.out)
	}
}

func TestMCPTools(t *testing.T) {
	h := testhub.New(t)
	app := newApp(t, gitRepo(t))
	app.enroll(t, h, h.URL)
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := app.mcpServer().Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range tools.Tools {
		names = append(names, tl.Name)
	}
	want := "pcn_cancel pcn_devices pcn_estimate pcn_job pcn_jobs pcn_logs pcn_run"
	got := strings.Join(sortStrings(names), " ")
	if got != want {
		t.Fatalf("tools %s", got)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "pcn_devices", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("%v %+v", err, res)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(text, `"laptop"`) {
		t.Fatalf("devices: %s", text)
	}
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "pcn_run", Arguments: map[string]any{"dir": app.Dir, "job": "test"}})
	if err != nil || res.IsError {
		t.Fatalf("%v %+v", err, res)
	}
	if !strings.Contains(res.Content[0].(*mcp.TextContent).Text, `"queued"`) {
		t.Fatalf("run: %s", res.Content[0].(*mcp.TextContent).Text)
	}
}

func TestMCPServerIntroducesItself(t *testing.T) {
	app := newApp(t, gitRepo(t))
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := app.mcpServer().Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	init := cs.InitializeResult()
	info := init.ServerInfo
	if info.Name != "pcn" || info.Title != "Private Compute Network" || info.Description == "" {
		t.Fatalf("server info %+v", info)
	}
	themes := map[mcp.IconTheme]bool{}
	for _, ic := range info.Icons {
		if !strings.HasPrefix(ic.Source, "data:image/svg+xml;base64,") || ic.MIMEType != "image/svg+xml" {
			t.Fatalf("icon %+v", ic)
		}
		themes[ic.Theme] = true
	}
	if !themes["light"] || !themes["dark"] {
		t.Fatalf("icons for both themes: %+v", info.Icons)
	}
	for _, w := range []string{".pcn.yml", "pcn_run", "pcn_estimate", "no .pcn.yml"} {
		if !strings.Contains(init.Instructions, w) {
			t.Fatalf("instructions lack %q:\n%s", w, init.Instructions)
		}
	}
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	readOnly := map[string]bool{"pcn_devices": true, "pcn_jobs": true, "pcn_estimate": true, "pcn_job": true, "pcn_logs": true}
	for _, tl := range tools.Tools {
		a := tl.Annotations
		if a == nil || a.Title == "" {
			t.Fatalf("%s has no title", tl.Name)
		}
		if a.ReadOnlyHint != readOnly[tl.Name] {
			t.Fatalf("%s read-only %v", tl.Name, a.ReadOnlyHint)
		}
		if tl.Name == "pcn_cancel" && (a.DestructiveHint == nil || !*a.DestructiveHint) {
			t.Fatalf("pcn_cancel must be marked destructive")
		}
	}
}

func sortStrings(s []string) []string {
	out := append([]string{}, s...)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func TestEstimateWithoutDevices(t *testing.T) {
	h := testhub.New(t)
	app := newApp(t, gitRepo(t))
	app.enroll(t, h, h.URL)
	if code := app.Execute(context.Background(), []string{"estimate", "test"}); code != 0 || !strings.Contains(app.out.String(), "no device runs jobs yet") {
		t.Fatalf("code %d: %s%s", code, app.out, app.err)
	}
}

func TestEstimate(t *testing.T) {
	h := testhub.New(t)
	vpsRT := runtime.NewFake()
	startAgent(t, h, "vps", vpsRT, api.TagVPS)
	app := newApp(t, gitRepo(t))
	app.enroll(t, h, h.URL)
	waitOnline(t, h, "vps")
	if code := app.Execute(context.Background(), []string{"estimate", "test"}); code != 0 {
		t.Fatalf("code %d: %s", code, app.err)
	}
	out := app.out.String()
	if !strings.Contains(out, "vps") || !strings.Contains(out, "<- best") || !strings.Contains(out, "no history") {
		t.Fatalf("estimate output:\n%s", out)
	}
	app.out.Reset()
	if code := app.Execute(context.Background(), []string{"estimate", "test", "--offload", "--json"}); code != 0 {
		t.Fatalf("code %d: %s", code, app.err)
	}
	var est api.Estimate
	if err := json.Unmarshal(app.out.Bytes(), &est); err != nil {
		t.Fatal(err)
	}
	if est.Best != "" || len(est.Devices) != 1 || est.Devices[0].Reason != "avoided" {
		t.Fatalf("offload estimate %+v", est)
	}
	if jobs, _ := h.Server.Store.Jobs(store.JobFilter{}); len(jobs) != 0 {
		t.Fatal("estimate submitted a job")
	}
}

func TestSignedArtifactsAndVerify(t *testing.T) {
	h := testhub.New(t)
	agentRT := runtime.NewFake()
	agentRT.Images["pcn-toolbox/base:local"] = true
	agentRT.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if strings.HasPrefix(s.JobID, "probe-") {
			return 0, nil
		}
		dist := filepath.Join(s.Mounts[0].Source, "dist")
		os.MkdirAll(dist, 0o755)
		os.WriteFile(filepath.Join(dist, "app.js"), []byte("built"), 0o644)
		return 0, nil
	}
	startAgent(t, h, "box", agentRT)
	repo := gitRepo(t)
	os.WriteFile(filepath.Join(repo, ".pcn.yml"), []byte(`version: 1
project: demo
jobs:
  build:
    kind: build
    run: make
    network: none
    outputs:
      artifacts: [dist]
`), 0o644)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("dist/\n"), 0o644)
	git("add", ".")
	git("commit", "-qm", "init")
	// A file left from an older build must not survive the new result.
	os.MkdirAll(filepath.Join(repo, "dist"), 0o755)
	os.WriteFile(filepath.Join(repo, "dist", "old.js"), []byte("stale"), 0o644)

	app := newApp(t, repo)
	app.enroll(t, h, h.URL)
	if code := app.Execute(context.Background(), []string{"run", "build", "--wait"}); code != 0 {
		t.Fatalf("run: %d %s", code, app.err)
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "dist", "app.js")); string(b) != "built" {
		t.Fatalf("artifact not written: %s", app.err)
	}
	if _, err := os.Stat(filepath.Join(repo, "dist", "old.js")); err == nil {
		t.Fatal("stale artifact kept")
	}

	verify := func(args ...string) (int, string) {
		app.out.Reset()
		app.err.Reset()
		code := app.Execute(context.Background(), append([]string{"verify"}, args...))
		return code, app.out.String() + app.err.String()
	}
	if code, out := verify("build", "--commit", "HEAD"); code != 0 || !strings.Contains(out, "ok   build") || !strings.Contains(out, "on box") {
		t.Fatalf("verify: %d %s", code, out)
	}
	git("commit", "-q", "--allow-empty", "-m", "next")
	if code, out := verify("build", "--commit", "HEAD"); code != ExitVerifyFailed || !strings.Contains(out, "built from commit") {
		t.Fatalf("other commit accepted: %d %s", code, out)
	}
	os.WriteFile(filepath.Join(repo, "dist", "app.js"), []byte("patched"), 0o644)
	if code, out := verify(); code != ExitVerifyFailed || !strings.Contains(out, "dist/app.js: changed") {
		t.Fatalf("changed artifact accepted: %d %s", code, out)
	}
}

func TestResultMustMatchItsSignature(t *testing.T) {
	h := testhub.New(t)
	agentRT := runtime.NewFake()
	agentRT.Images["pcn-toolbox/base:local"] = true
	agentRT.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if !strings.HasPrefix(s.JobID, "probe-") {
			writeReport(s, "remote ok")
		}
		return 0, nil
	}
	startAgent(t, h, "box", agentRT)
	repo := gitRepo(t)
	app := newApp(t, repo)
	app.enroll(t, h, h.URL)
	if code := app.Execute(context.Background(), []string{"run", "test", "--wait", "--json"}); code != 0 {
		t.Fatalf("run: %d %s", code, app.err)
	}
	var j api.Job
	if err := json.Unmarshal(app.out.Bytes(), &j); err != nil {
		t.Fatal(err)
	}
	os.RemoveAll(filepath.Join(repo, "reports"))
	c, err := app.client()
	if err != nil {
		t.Fatal(err)
	}
	// Another archive under the same job: the signature names a different one.
	other := j
	other.ResultBlob = strings.Repeat("0", 64)
	if err := app.fetchOutputs(context.Background(), c, other, repo, "demo"); err == nil || !strings.Contains(err.Error(), "another result") {
		t.Fatalf("foreign archive: %v", err)
	}
	// A job the hub never signed.
	other.ID = "j-unknown"
	if err := app.fetchOutputs(context.Background(), c, other, repo, "demo"); err == nil || !strings.Contains(err.Error(), "no signature") {
		t.Fatalf("unsigned: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "reports")); err == nil {
		t.Fatal("outputs written without a valid signature")
	}
}

func TestVerifyLocalBuildOnlyWhenAllowed(t *testing.T) {
	h := testhub.New(t)
	repo := gitRepo(t)
	os.WriteFile(filepath.Join(repo, ".pcn.yml"), []byte("version: 1\nproject: demo\njobs:\n  build:\n    kind: build\n    run: make\n    network: none\n    outputs:\n      artifacts: [dist]\n"), 0o644)
	app := newApp(t, repo)
	app.enroll(t, h, closedPort(t))
	app.fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		os.MkdirAll(filepath.Join(s.Mounts[0].Source, "dist"), 0o755)
		os.WriteFile(filepath.Join(s.Mounts[0].Source, "dist", "app.js"), []byte("local"), 0o644)
		return 0, nil
	}
	if code := app.Execute(context.Background(), []string{"run", "build", "--wait"}); code != 0 {
		t.Fatalf("run: %d %s", code, app.err)
	}
	app.err.Reset()
	if code := app.Execute(context.Background(), []string{"verify", "build"}); code != ExitVerifyFailed || !strings.Contains(app.err.String(), "--allow-local") {
		t.Fatalf("unsigned local build accepted: %d %s", code, app.err)
	}
	app.out.Reset()
	if code := app.Execute(context.Background(), []string{"verify", "build", "--allow-local", "--allow-dirty"}); code != 0 || !strings.Contains(app.out.String(), "built here, not signed") {
		t.Fatalf("local build: %d %s %s", code, app.out, app.err)
	}
	os.WriteFile(filepath.Join(repo, "dist", "app.js"), []byte("patched"), 0o644)
	if code := app.Execute(context.Background(), []string{"verify", "build", "--allow-local", "--allow-dirty"}); code != ExitVerifyFailed {
		t.Fatal("changed local build accepted")
	}
}

func TestDevicesShowMemoryForPeople(t *testing.T) {
	h := testhub.New(t)
	app := newApp(t, gitRepo(t))
	app.enroll(t, h, h.URL)
	agent, err := client.New(h.Enroll(t, t.TempDir(), "box", h.URL, api.RoleAgent))
	if err != nil {
		t.Fatal(err)
	}
	free := 18*api.GiB + 300*api.MiB
	if _, err := agent.Heartbeat(context.Background(), api.Heartbeat{OS: "linux", Arch: "amd64",
		Limits: api.Limits{MaxJobs: 1}, Load: api.Load{MemFree: free, MemTotal: 32 * api.GiB}}); err != nil {
		t.Fatal(err)
	}
	if code := app.Execute(context.Background(), []string{"devices"}); code != 0 {
		t.Fatal(app.err)
	}
	if out := app.out.String(); !strings.Contains(out, "18.3 GiB") || strings.Contains(out, fmt.Sprint(int64(free))) {
		t.Fatalf("memory not readable:\n%s", out)
	}
}

func TestRunSaysWhyTheJobWaits(t *testing.T) {
	h := testhub.New(t)
	repo := gitRepo(t)
	os.WriteFile(filepath.Join(repo, ".pcn.yml"), []byte(strings.Replace(pcnYML, "    timeout: 5m\n",
		"    timeout: 5m\n    resources:\n      memory: 6G\n", 1)), 0o644)
	app := newApp(t, repo)
	app.enroll(t, h, h.URL)
	agent, err := client.New(h.Enroll(t, t.TempDir(), "box", h.URL, api.RoleAgent))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := agent.Heartbeat(context.Background(), api.Heartbeat{OS: "linux", Arch: "amd64",
		Limits: api.Limits{MaxJobs: 1, CPUs: 4, Memory: 4 * api.GiB}}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	app.Execute(ctx, []string{"run", "test", "--wait"})
	if !strings.Contains(app.err.String(), "waiting for a device: too little memory (the job asks for 6.0 GiB)") {
		t.Fatalf("stderr %q", app.err)
	}
	// Stopping the waiting run cancelled that job; one submitted without --wait stays queued.
	if code := app.Execute(context.Background(), []string{"run", "test"}); code != 0 {
		t.Fatal(app.err)
	}
	app.out.Reset()
	if code := app.Execute(context.Background(), []string{"jobs"}); code != 0 {
		t.Fatal(app.err)
	}
	if !strings.Contains(app.out.String(), "waiting: too little memory") {
		t.Fatalf("jobs:\n%s", app.out)
	}
}

// Short hub restarts while a job runs must not add up to one long outage: once the log streams
// again, the next outage counts from its own start.
func TestBriefHubOutagesDoNotAddUp(t *testing.T) {
	h := testhub.New(t)
	px := testhub.NewProxy(t, strings.TrimPrefix(h.URL, "https://"))
	app := newApp(t, gitRepo(t))
	app.enroll(t, h, px.URL())
	app.HubGrace = 3 * time.Second
	app.fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		fmt.Fprintln(out, "ran locally")
		return 0, nil
	}
	done := make(chan int)
	go func() { done <- app.Execute(context.Background(), []string{"run", "test", "--wait"}) }()

	var remote api.Job
	for i := 0; i < 100 && remote.ID == ""; i++ {
		if jobs, _ := h.Server.Store.Jobs(store.JobFilter{}); len(jobs) == 1 {
			remote = jobs[0]
		}
		time.Sleep(50 * time.Millisecond)
	}
	if remote.ID == "" {
		t.Fatal("job never queued")
	}
	// A device takes the job, so the log stream stays open while it runs.
	agent, err := client.New(h.Enroll(t, t.TempDir(), "box", h.URL, api.RoleAgent))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := agent.Heartbeat(ctx, api.Heartbeat{OS: "linux", Arch: "amd64",
		Limits: api.Limits{MaxJobs: 1, CPUs: 4, Memory: 8 * api.GiB}}); err != nil {
		t.Fatal(err)
	}
	h.Server.Sched.Pass()
	lease, err := agent.Lease(ctx)
	if err != nil || lease == nil || lease.Job.ID != remote.ID {
		t.Fatalf("lease: %v %+v", err, lease)
	}
	if err := agent.Start(ctx, remote.ID, lease.Job.LeaseGen); err != nil {
		t.Fatal(err)
	}
	outage := func() {
		px.Cut()
		time.Sleep(1500 * time.Millisecond)
		px.Restore()
	}
	time.Sleep(500 * time.Millisecond)
	outage()
	time.Sleep(4 * time.Second) // the log streams again for longer than the grace
	outage()
	time.Sleep(2 * time.Second)
	one := 1
	if err := agent.Finish(ctx, remote.ID, api.FinishReport{LeaseGen: lease.Job.LeaseGen, State: api.JobFailed, ExitCode: &one}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
		if strings.Contains(app.err.String(), "running locally") {
			t.Fatalf("fell back after two short outages: %s", app.err)
		}
		if !strings.Contains(app.err.String(), "failed on box") {
			t.Fatalf("did not follow the job to its end: %s", app.err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("run did not end")
	}
}

// A job runs in the time zone of the machine that submits it, so dates print as they do there.
func TestRunSendsTheLocalTimeZone(t *testing.T) {
	t.Setenv("TZ", "Europe/Lisbon")
	h := testhub.New(t)
	app := newApp(t, gitRepo(t))
	app.enroll(t, h, h.URL)
	if code := app.Execute(context.Background(), []string{"run", "test"}); code != 0 {
		t.Fatalf("run: %s", app.err)
	}
	jobs, _ := h.Server.Store.Jobs(store.JobFilter{})
	if len(jobs) != 1 || jobs[0].Spec.TimeZone != "Europe/Lisbon" {
		t.Fatalf("jobs %+v", jobs)
	}
}

func TestMCPInstallRegistersAndWritesOneBlock(t *testing.T) {
	bin := t.TempDir()
	calls := filepath.Join(bin, "calls")
	name, fake := "claude", "#!/bin/sh\necho \"$@\" >> "+calls+"\n"
	if goruntime.GOOS == "windows" {
		name, fake = "claude.bat", "@echo %* >> \""+calls+"\"\r\n"
	}
	if err := os.WriteFile(filepath.Join(bin, name), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	conf := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CLAUDE_CONFIG_DIR", conf)
	md := filepath.Join(conf, "CLAUDE.md")
	if err := os.WriteFile(md, []byte("# Mine\n\nKeep this.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := newApp(t, gitRepo(t))
	for i := 0; i < 2; i++ {
		if code := app.Execute(context.Background(), []string{"mcp", "install"}); code != 0 {
			t.Fatalf("code %d: %s", code, app.err)
		}
	}
	b, _ := os.ReadFile(md)
	text := string(b)
	if !strings.HasPrefix(text, "# Mine\n\nKeep this.\n") || strings.Count(text, "<!-- pcn") != 1 ||
		!strings.Contains(text, ".pcn.yml") || !strings.Contains(text, "<!-- /pcn -->") {
		t.Fatalf("CLAUDE.md:\n%s", text)
	}
	c, _ := os.ReadFile(calls)
	exe, _ := os.Executable()
	if !strings.Contains(string(c), "mcp remove --scope user pcn") ||
		!strings.Contains(string(c), "mcp add --scope user pcn -- "+exe+" mcp") {
		t.Fatalf("claude calls:\n%s", c)
	}
}
