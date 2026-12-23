package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/testhub"
)

func repoWith(t *testing.T, yml string) string {
	t.Helper()
	repo := gitRepo(t)
	if err := os.WriteFile(filepath.Join(repo, ".pcn.yml"), []byte(yml), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestRunSaysThatTheSameFilesPassed(t *testing.T) {
	h := testhub.New(t)
	rt := runtime.NewFake()
	rt.Images["pcn-toolbox/base:local"] = true
	startAgent(t, h, "box", rt)
	repo := gitRepo(t)
	app := newApp(t, repo)
	app.enroll(t, h, h.URL)
	run := func() string {
		t.Helper()
		app.err.Reset()
		if code := app.Execute(context.Background(), []string{"run", "test", "--wait"}); code != 0 {
			t.Fatalf("%d %s", code, app.err)
		}
		return app.err.String()
	}
	const hint = "the same files already passed this job on box"
	if log := run(); strings.Contains(log, hint) {
		t.Fatalf("first run: %s", log)
	}
	// Another time on a file is not another file.
	old := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(repo, "index.js"), old, old)
	if log := run(); !strings.Contains(log, hint) {
		t.Fatalf("second run: %s", log)
	}
	os.WriteFile(filepath.Join(repo, "index.js"), []byte("changed"), 0o644)
	if log := run(); strings.Contains(log, hint) {
		t.Fatalf("changed file: %s", log)
	}
	os.WriteFile(filepath.Join(repo, ".pcn.yml"), []byte(strings.Replace(pcnYML, "npm test", "npm run all", 1)), 0o644)
	run()
	if log := run(); !strings.Contains(log, hint) {
		t.Fatalf("changed job, second run: %s", log)
	}
}

func TestFailedRunsOnlyWhatFailed(t *testing.T) {
	h := testhub.New(t)
	rt := runtime.NewFake()
	rt.Images["pcn-toolbox/base:local"] = true
	var seen sync.Map
	rt.RunFunc = shardRun("2", &seen)
	startAgent(t, h, "box", rt)
	repo := repoWith(t, strings.Replace(pcnYML, "timeout: 5m", "timeout: 5m\n    shards: 3", 1))
	os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("reports/\n"), 0o644)
	app := newApp(t, repo)
	app.enroll(t, h, h.URL)
	run := func(want int, args ...string) string {
		t.Helper()
		seen.Clear()
		app.err.Reset()
		if code := app.Execute(context.Background(), append([]string{"run", "test", "--wait"}, args...)); code != want {
			t.Fatalf("exit %d, not %d: %s", code, want, app.err)
		}
		return app.err.String()
	}
	ran := func() string {
		var out []string
		seen.Range(func(k, _ any) bool { out = append(out, k.(string)); return true })
		return strings.Join(sortStrings(out), " ")
	}
	if log := run(4, "--failed"); ran() != "1 2 3" || !strings.Contains(log, "pcn run test --failed repeats only those") {
		t.Fatalf("no run before: %s\n%s", ran(), log)
	}
	if log := run(4, "--failed"); ran() != "2" || !strings.Contains(log, "repeating 1 of 3 parts of test: 2/3") || !strings.Contains(log, "passed before with the same files: 1/3, 3/3") {
		t.Fatalf("same files: %s\n%s", ran(), log)
	}
	// The fix may have broken a part that passed before it; that must not go unsaid.
	os.WriteFile(filepath.Join(repo, "index.js"), []byte("fixed"), 0o644)
	rt.RunFunc = shardRun("", &seen)
	if log := run(0, "--failed"); ran() != "2" || !strings.Contains(log, "passed before the last changes: 1/3, 3/3") {
		t.Fatalf("after a fix: %s\n%s", ran(), log)
	}
	if log := run(0, "--failed"); ran() != "1 2 3" || !strings.Contains(log, "nothing of test failed last time") {
		t.Fatalf("all passed: %s\n%s", ran(), log)
	}
	for _, args := range [][]string{{"--local"}, {"--shard", "2"}} {
		if code := app.Execute(context.Background(), append([]string{"run", "test", "--failed"}, args...)); code != ExitPCNError {
			t.Errorf("--failed %v: %d", args, code)
		}
	}
}

func TestFailedRunsEverythingWithoutTheHub(t *testing.T) {
	h := testhub.New(t)
	app := newApp(t, repoWith(t, strings.Replace(pcnYML, "timeout: 5m", "timeout: 5m\n    shards: 2", 1)))
	app.enroll(t, h, closedPort(t))
	var seen sync.Map
	app.fake.RunFunc = shardRun("", &seen)
	if code := app.Execute(context.Background(), []string{"run", "test", "--wait", "--failed"}); code != 0 || !strings.Contains(app.err.String(), "the hub cannot say what failed") {
		t.Fatalf("%d %s", code, app.err)
	}
	if len(app.fake.Runs) != 2 {
		t.Fatalf("%d runs", len(app.fake.Runs))
	}
}

const reuseYML = `version: 1
project: demo
jobs:
  build:
    run: make
    image: node:22
    network: none
    reuse: 7d
    services: {db: {image: "postgres:18", memory: 256M}}
    resources: {cpus: 1, memory: 1G}
    outputs: {artifacts: [dist]}
  lint:
    run: make lint
    image: node:22
    network: none
    reuse: 1d
  tool:
    run: make
    network: none
    reuse: 1d
`

// reuseNet is a network whose device counts the jobs that really run there.
func reuseNet(t *testing.T) (*testhub.Hub, *testApp, func(want bool, args ...string) string) {
	t.Helper()
	h := testhub.New(t)
	rt := runtime.NewFake()
	rt.Images["pcn-toolbox/base:local"] = true
	var ran atomic.Int32
	rt.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if strings.HasPrefix(s.JobID, "probe-") {
			return 0, nil
		}
		dist := filepath.Join(s.Mounts[0].Source, "dist")
		os.MkdirAll(dist, 0o755)
		os.WriteFile(filepath.Join(dist, "app.js"), fmt.Appendf(nil, "build %d", ran.Add(1)), 0o644)
		return 0, nil
	}
	h.Server.PublicDigest = rt.PublicDigest
	startAgent(t, h, "box", rt)
	repo := repoWith(t, reuseYML)
	os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("dist/\n"), 0o644)
	app := newApp(t, repo)
	app.enroll(t, h, h.URL)
	return h, app, func(want bool, args ...string) string {
		t.Helper()
		before := ran.Load()
		app.out.Reset()
		app.err.Reset()
		if code := app.Execute(context.Background(), append([]string{"run", "--wait", "--queue-timeout", "20s"}, args...)); code != 0 {
			t.Fatalf("%v: %d %s", args, code, app.err)
		}
		if got := ran.Load() > before; got != want {
			t.Fatalf("%v: ran %v, want %v\n%s%s", args, got, want, app.out, app.err)
		}
		return app.out.String() + app.err.String()
	}
}

func TestReuse(t *testing.T) {
	h, app, run := reuseNet(t)
	built := func() string {
		b, _ := os.ReadFile(filepath.Join(app.Dir, "dist", "app.js"))
		return string(b)
	}
	run(true, "build")
	os.RemoveAll(filepath.Join(app.Dir, "dist"))
	log := run(false, "build")
	if built() != "build 1" || !strings.Contains(log, "nothing ran: this is the result of j-") || !strings.Contains(log, "succeeded without running") {
		t.Fatalf("%q\n%s", built(), log)
	}
	// The hub signs the result under the new job as well.
	app.out.Reset()
	if code := app.Execute(context.Background(), []string{"verify", "build", "--allow-dirty"}); code != 0 || !strings.Contains(app.out.String(), "signed by the hub, result of j-") {
		t.Fatalf("verify: %d %s%s", code, app.out, app.err)
	}
	run(true, "build", "--fresh")
	if run(false, "build"); built() != "build 2" {
		t.Fatalf("not the newest result: %q", built())
	}
	run(true, "build", "--device", "box")

	// A job without outputs, and one in a toolbox only its device has.
	run(true, "lint")
	run(false, "lint")
	run(true, "tool")
	run(true, "tool")

	os.WriteFile(filepath.Join(app.Dir, "index.js"), []byte("changed"), 0o644)
	run(true, "lint")
	run(false, "lint")
	h.Offset.Store(int64(25 * time.Hour))
	run(true, "lint")
}

func TestReuseNeedsATrustedDevice(t *testing.T) {
	h, _, run := reuseNet(t)
	run(true, "lint", "--json")
	run(false, "lint")
	jobs, err := h.Server.Store.Jobs(store.JobFilter{Name: "lint", Limit: 10})
	if err != nil || len(jobs) != 2 {
		t.Fatalf("%v %+v", err, jobs)
	}
	first := jobs[1]
	passed := func() int {
		t.Helper()
		rows, err := h.Server.Store.Passed(first.Tree, first.Spec.Key(), 10)
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	if passed() != 1 {
		t.Fatal("the run does not count")
	}
	if _, err := h.Server.Store.Revoke("box"); err != nil {
		t.Fatal(err)
	}
	if passed() != 0 {
		t.Error("the result of a removed device still counts")
	}
}

func TestReuseStaysWithThoseWhoMaySeeTheJob(t *testing.T) {
	h, app, run := reuseNet(t)
	run(true, "lint")
	run(false, "lint")
	// Another device submits the same files, but may see only its own jobs.
	owner := app.Paths.Config
	app.Paths.Config = filepath.Join(t.TempDir(), "config")
	ci := store.Grant{Roles: []api.Role{api.RoleSubmit}, Projects: []string{"demo"}}
	if err := config.SaveClient(h.EnrollGrant(t, app.Paths.Config, "ci", h.URL, ci)); err != nil {
		t.Fatal(err)
	}
	if log := run(true, "lint"); strings.Contains(log, "passed") {
		t.Errorf("tells about the job of somebody else:\n%s", log)
	}
	run(false, "lint")
	app.Paths.Config = owner
	run(false, "lint")
}

func TestReuseNeedsIgnoredOutputs(t *testing.T) {
	_, app, run := reuseNet(t)
	if log := run(true, "build"); strings.Contains(log, ".gitignore") {
		t.Fatal(log)
	}
	os.Remove(filepath.Join(app.Dir, ".gitignore"))
	if log := run(true, "build"); !strings.Contains(log, "dist is not in .gitignore") {
		t.Fatal(log)
	}
}

func TestReuseNeedsTheSameImages(t *testing.T) {
	for _, moved := range []string{"postgres:18", "node:22"} {
		h, _, run := reuseNet(t)
		run(true, "build")
		h.Server.PublicDigest = func(ctx context.Context, ref string) (string, error) {
			if ref == moved {
				ref += "-new"
			}
			return runtime.FakeDigest(ref), nil
		}
		run(true, "build")
	}
	h, _, run := reuseNet(t)
	run(true, "build")
	h.Server.PublicDigest = func(context.Context, string) (string, error) { return "", errors.New("registry away") }
	run(true, "build")
}

func TestReusedJobsStayOutOfTheHistory(t *testing.T) {
	h, app, run := reuseNet(t)
	run(true, "build")
	run(false, "build", "--json")
	var j api.Job
	if err := json.Unmarshal(app.out.Bytes(), &j); err != nil || j.Reused == "" || j.Device != "" || j.State != api.JobSucceeded || j.ResultBlob == "" {
		t.Fatalf("%v %+v", err, j)
	}
	runs, err := h.Server.Store.History("demo", "build", 1, 10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("%v %+v", err, runs)
	}
	app.out.Reset()
	if code := app.Execute(context.Background(), []string{"jobs"}); code != 0 || !strings.Contains(app.out.String(), "reused") {
		t.Fatalf("%d %s", code, app.out)
	}
	app.out.Reset()
	if code := app.Execute(context.Background(), []string{"job", j.ID}); code != 0 || !strings.Contains(app.out.String(), j.Reused) {
		t.Fatalf("%d %s", code, app.out)
	}
}
