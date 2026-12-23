package daemon

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/milhero/private-compute-network/agent/cache"
	"github.com/milhero/private-compute-network/agent/runner"
	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/testhub"
)

func startAgent(t *testing.T, id config.Identity, fake *runtime.Fake, opts ...func(*Agent)) (stop func()) {
	t.Helper()
	cfg := config.AgentDefaults()
	cfg.Hub, cfg.Name = id.Hub, id.Name
	cfg.Heartbeat = api.Duration(200 * time.Millisecond)
	cfg.LocalAPI = "off"
	c, err := client.New(id)
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := cache.Open(filepath.Join(t.TempDir(), "cache"), 1<<30)
	fake.Images["pcn-toolbox/base:local"] = true
	r := &runner.Runner{RT: fake, PublicDigest: fake.PublicDigest, Cache: ch, JobsDir: filepath.Join(t.TempDir(), "jobs"), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	a := &Agent{Cfg: cfg, ID: id, Client: c, Runner: r, Cache: ch, Log: r.Log, Version: "test", ConfigDir: id.Dir}
	for _, o := range opts {
		o(a)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.Run(ctx); close(done) }()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			select {
			case <-done:
			case <-time.After(20 * time.Second):
				t.Error("agent did not stop")
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

func snapshotBlob(t *testing.T, c *client.Client) string {
	var buf bytes.Buffer
	zw, _ := zstd.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	body := "console.log('hi')"
	tw.WriteHeader(&tar.Header{Name: "index.js", Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
	tw.Write([]byte(body))
	tw.Close()
	zw.Close()
	sum := sha256.Sum256(buf.Bytes())
	sha := hex.EncodeToString(sum[:])
	if err := c.PutBlob(context.Background(), bytes.NewReader(buf.Bytes()), sha, int64(buf.Len())); err != nil {
		t.Fatal(err)
	}
	return sha
}

func submit(t *testing.T, c *client.Client, snap string) api.Job {
	s := api.JobSpec{Project: "demo", Name: "test", Run: "node index.js", Network: api.NetworkNone,
		Outputs: api.Outputs{Reports: []string{"report.txt"}}}
	s.ApplyDefaults()
	j, err := c.Submit(context.Background(), api.SubmitRequest{Spec: s, SnapshotBlob: snap})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func waitJob(t *testing.T, c *client.Client, id string, timeout time.Duration, ok func(api.Job) bool) api.Job {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var j api.Job
	for time.Now().Before(deadline) {
		var err error
		j, err = c.Job(context.Background(), id)
		if err == nil && ok(j) {
			return j
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("job %s stuck: %+v", id, j)
	return j
}

func probeOK(s runtime.RunSpec) bool { return strings.HasPrefix(s.JobID, "probe-") }

func TestIsolationIsCheckedAgainWhenTheHubMoves(t *testing.T) {
	h := testhub.New(t)
	fake := runtime.NewFake()
	probes := make(chan string, 10)
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		probes <- s.JobID
		return 0, nil
	}
	var ip atomic.Pointer[netip.Addr]
	ip.Store(&netip.Addr{})
	startAgent(t, h.Enroll(t, t.TempDir(), "box", h.URL, api.RoleAgent), fake, func(a *Agent) {
		a.HubIP = func() netip.Addr { return *ip.Load() }
		// A target that answers: without one there is nothing to try from a job.
		a.Cfg.ProbeTargets = []string{strings.TrimPrefix(h.URL, "https://")}
	})
	next := func(what string) {
		t.Helper()
		select {
		case <-probes:
		case <-time.After(10 * time.Second):
			t.Fatal(what)
		}
	}
	next("not checked at the start")
	select {
	case <-probes:
		t.Fatal("checked again although the hub is where it was")
	case <-time.After(700 * time.Millisecond):
	}
	moved := netip.MustParseAddr("192.0.2.7")
	ip.Store(&moved)
	next("not checked after the hub moved")
}

func TestJobRoundTrip(t *testing.T) {
	h := testhub.New(t)
	cliID := h.Enroll(t, t.TempDir(), "laptop", h.URL, api.RoleClient)
	cli, err := client.New(cliID)
	if err != nil {
		t.Fatal(err)
	}
	fake := runtime.NewFake()
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if probeOK(s) {
			return 0, nil
		}
		b, err := os.ReadFile(filepath.Join(s.Mounts[0].Source, "index.js"))
		if err != nil {
			return 1, err
		}
		fmt.Fprintf(out, "ran %s\n", b)
		os.WriteFile(filepath.Join(s.Mounts[0].Source, "report.txt"), []byte("1 passed"), 0o644)
		return 0, nil
	}
	startAgent(t, h.Enroll(t, t.TempDir(), "box", h.URL, api.RoleAgent), fake)

	j := submit(t, cli, snapshotBlob(t, cli))
	j = waitJob(t, cli, j.ID, 15*time.Second, func(j api.Job) bool { return j.State.Terminal() })
	if j.State != api.JobSucceeded || j.Device != "box" || j.ResultBlob == "" || *j.ExitCode != 0 {
		t.Fatalf("%+v", j)
	}
	rc, err := cli.Logs(context.Background(), j.ID, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	logs, _ := io.ReadAll(rc)
	rc.Close()
	if !strings.Contains(string(logs), "ran console.log('hi')") || !strings.Contains(string(logs), "[pcn] exit code 0") {
		t.Fatalf("logs: %s", logs)
	}
	if fake.Leftovers() != 0 {
		t.Fatal("containers left behind")
	}
}

func TestSeveralJobsRunOnceEach(t *testing.T) {
	h := testhub.New(t)
	cli, err := client.New(h.Enroll(t, t.TempDir(), "laptop", h.URL, api.RoleClient))
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	runs := map[string]int{}
	fake := runtime.NewFake()
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if probeOK(s) {
			return 0, nil
		}
		mu.Lock()
		runs[s.JobID]++
		mu.Unlock()
		time.Sleep(300 * time.Millisecond)
		os.WriteFile(filepath.Join(s.Mounts[0].Source, "report.txt"), []byte("ok"), 0o644)
		return 0, nil
	}
	startAgent(t, h.Enroll(t, t.TempDir(), "box", h.URL, api.RoleAgent), fake, func(a *Agent) { a.Cfg.Limits.MaxJobs = 3 })
	snap := snapshotBlob(t, cli)
	var ids []string
	for range 3 {
		ids = append(ids, submit(t, cli, snap).ID)
	}
	for _, id := range ids {
		if j := waitJob(t, cli, id, 20*time.Second, func(j api.Job) bool { return j.State.Terminal() }); j.State != api.JobSucceeded {
			t.Fatalf("%s: %s %s", id, j.State, j.Error)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for _, id := range ids {
		if runs[id] != 1 {
			t.Fatalf("runs per job: %v", runs)
		}
	}
}

func TestLostAgentIsReplacedAndLateResultRejected(t *testing.T) {
	h := testhub.New(t)
	cli, _ := client.New(h.Enroll(t, t.TempDir(), "laptop", h.URL, api.RoleClient))

	release := make(chan struct{})
	fakeA := runtime.NewFake()
	fakeA.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if probeOK(s) {
			return 0, nil
		}
		fmt.Fprintln(out, "a working")
		<-release
		fmt.Fprintln(out, "a late")
		return 0, nil
	}
	px := testhub.NewProxy(t, strings.TrimPrefix(h.URL, "https://"))
	startAgent(t, h.Enroll(t, t.TempDir(), "a", px.URL(), api.RoleAgent), fakeA)

	j := submit(t, cli, snapshotBlob(t, cli))
	waitJob(t, cli, j.ID, 15*time.Second, func(j api.Job) bool { return j.State == api.JobRunning && j.Device == "a" })

	// Agent a loses the network; b comes up; time moves past the lease timeout.
	px.Cut()
	fakeB := runtime.NewFake()
	fakeB.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if !probeOK(s) {
			fmt.Fprintln(out, "b done")
		}
		return 0, nil
	}
	startAgent(t, h.Enroll(t, t.TempDir(), "b", h.URL, api.RoleAgent), fakeB)
	time.Sleep(500 * time.Millisecond)
	h.Offset.Store(int64(time.Minute))

	done := waitJob(t, cli, j.ID, 20*time.Second, func(j api.Job) bool { return j.State.Terminal() })
	if done.State != api.JobSucceeded || done.Device != "b" || done.Attempt != 2 {
		t.Fatalf("%+v", done)
	}

	// a comes back and finishes its stale attempt: the hub must keep b's result.
	px.Restore()
	close(release)
	time.Sleep(2 * time.Second)
	after, _ := cli.Job(context.Background(), j.ID)
	if after.State != api.JobSucceeded || after.Device != "b" || after.LeaseGen != done.LeaseGen {
		t.Fatalf("late result changed the job: %+v", after)
	}
	rc, _ := cli.Logs(context.Background(), j.ID, 0, false)
	logs, _ := io.ReadAll(rc)
	rc.Close()
	if strings.Contains(string(logs), "a late") {
		t.Fatalf("stale log accepted: %s", logs)
	}
	if fakeA.Leftovers() != 0 {
		t.Fatal("agent a left containers behind")
	}
}

func TestHubOutageKeepsJobAndResult(t *testing.T) {
	defer func(c time.Duration) { retryCap = c }(retryCap)
	retryCap = 20 * time.Millisecond
	h := testhub.New(t)
	cli, _ := client.New(h.Enroll(t, t.TempDir(), "laptop", h.URL, api.RoleClient))

	cut, release := make(chan struct{}), make(chan struct{})
	fake := runtime.NewFake()
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if probeOK(s) {
			return 0, nil
		}
		fmt.Fprintln(out, "before the outage")
		<-cut
		fmt.Fprintln(out, "while the hub is away")
		<-release
		os.WriteFile(filepath.Join(s.WorkDir, "report.txt"), []byte("rendered"), 0o644)
		return 0, nil
	}
	px := testhub.NewProxy(t, strings.TrimPrefix(h.URL, "https://"))
	startAgent(t, h.Enroll(t, t.TempDir(), "pc", px.URL(), api.RoleAgent), fake)
	j := submit(t, cli, snapshotBlob(t, cli))
	waitJob(t, cli, j.ID, 15*time.Second, func(j api.Job) bool { return j.State == api.JobRunning })

	// The hub goes away; the job keeps running, ends, and its result waits for the hub.
	px.Cut()
	close(cut)
	close(release)
	time.Sleep(3 * time.Second)
	if got, _ := cli.Job(context.Background(), j.ID); got.State != api.JobRunning {
		t.Fatalf("job changed while the hub was away: %s", got.State)
	}
	px.Restore()
	done := waitJob(t, cli, j.ID, 20*time.Second, func(j api.Job) bool { return j.State.Terminal() })
	if done.State != api.JobSucceeded || done.Device != "pc" || done.Attempt != 1 || done.ResultBlob == "" {
		t.Fatalf("%+v", done)
	}
	time.Sleep(500 * time.Millisecond)
	rc, _ := cli.Logs(context.Background(), j.ID, 0, false)
	logs, _ := io.ReadAll(rc)
	rc.Close()
	if !strings.Contains(string(logs), "before the outage") || !strings.Contains(string(logs), "while the hub is away") {
		t.Fatalf("log lost: %q", logs)
	}
	if fake.Leftovers() != 0 {
		t.Fatal("containers left behind")
	}
}

func TestDiskAlmostFullStopsNewJobs(t *testing.T) {
	var mu sync.Mutex
	free := uint64(1 << 30)
	defer func(f func(string) (uint64, bool)) { diskFree = f }(diskFree)
	diskFree = func(string) (uint64, bool) {
		mu.Lock()
		defer mu.Unlock()
		return free, true
	}
	h := testhub.New(t)
	cli, _ := client.New(h.Enroll(t, t.TempDir(), "laptop", h.URL, api.RoleClient))
	startAgent(t, h.Enroll(t, t.TempDir(), "pc", h.URL, api.RoleAgent), runtime.NewFake())
	var d api.Device
	for range 100 {
		ds, _ := cli.Devices(context.Background())
		if i := slices.IndexFunc(ds, func(d api.Device) bool { return d.Name == "pc" }); i >= 0 && ds[i].Blocked != "" {
			d = ds[i]
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.HasPrefix(d.Blocked, "disk almost full (1.0 GiB free") {
		t.Fatalf("blocked %q", d.Blocked)
	}
	j := submit(t, cli, snapshotBlob(t, cli))
	time.Sleep(time.Second)
	if got, _ := cli.Job(context.Background(), j.ID); got.State != api.JobQueued {
		t.Fatalf("job taken on a full disk: %s", got.State)
	}
	// Space is freed: the device takes the job.
	mu.Lock()
	free = 50 << 30
	mu.Unlock()
	waitJob(t, cli, j.ID, 15*time.Second, func(j api.Job) bool { return j.State == api.JobSucceeded })
}

func TestDiskFillingUpStopsRunningJob(t *testing.T) {
	var mu sync.Mutex
	free := uint64(50 << 30)
	defer func(f func(string) (uint64, bool)) { diskFree = f }(diskFree)
	diskFree = func(string) (uint64, bool) {
		mu.Lock()
		defer mu.Unlock()
		return free, true
	}
	h := testhub.New(t)
	cli, _ := client.New(h.Enroll(t, t.TempDir(), "laptop", h.URL, api.RoleClient))
	started := make(chan struct{}, 1)
	fake := runtime.NewFake()
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if probeOK(s) {
			return 0, nil
		}
		started <- struct{}{}
		<-ctx.Done()
		return -1, ctx.Err()
	}
	startAgent(t, h.Enroll(t, t.TempDir(), "pc", h.URL, api.RoleAgent), fake)
	j := submit(t, cli, snapshotBlob(t, cli))
	select {
	case <-started:
	case <-time.After(15 * time.Second):
		t.Fatal("job did not start")
	}
	// The job fills the disk below half the floor.
	mu.Lock()
	free = 1 << 30
	mu.Unlock()
	got := waitJob(t, cli, j.ID, 15*time.Second, func(j api.Job) bool { return j.State.Terminal() })
	if got.State != api.JobFailed || !strings.Contains(got.Error, "disk almost full") {
		t.Fatalf("%s %q", got.State, got.Error)
	}
	if fake.Leftovers() != 0 {
		t.Fatal("containers left behind")
	}
}

func TestBenchmarkGivesAScore(t *testing.T) {
	if s := Benchmark(20 * time.Millisecond); s <= 0 {
		t.Fatalf("score %f", s)
	}
}

func TestAgentRenewsWhenHubAsks(t *testing.T) {
	h := testhub.New(t)
	id := h.Enroll(t, t.TempDir(), "pc", h.URL, api.RoleAgent, api.RoleObserver)
	startAgent(t, id, runtime.NewFake())
	if err := h.Server.Store.GrantRole("pc", api.RoleOperator); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		roles, err := id.Roles()
		if err == nil && slices.Contains(roles, api.RoleOperator) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("certificate roles %v, %v", roles, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Heartbeats say what the jobs of this agent use, with their limits, and nothing about containers
// of other jobs.
func TestJobUsage(t *testing.T) {
	fake := runtime.NewFake()
	fake.Usages = map[string]api.JobUsage{"j-mine": {CPUs: 2.5, Memory: api.GiB}, "probe-1": {CPUs: 1}}
	a := &Agent{Runner: &runner.Runner{RT: fake}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	spec := api.JobSpec{Resources: api.Resources{CPUs: 4, Memory: 6 * api.GiB}, Services: map[string]api.Service{"db": {Memory: 2 * api.GiB}}}
	got := a.jobUsage(t.Context(), map[string]api.JobSpec{"j-mine": spec, "j-starting": {}})
	want := api.JobUsage{CPUs: 2.5, Memory: api.GiB, CPULimit: 5, MemoryLimit: 8 * api.GiB}
	if len(got) != 1 || got["j-mine"] != want {
		t.Fatalf("got %+v", got)
	}
	if got := a.jobUsage(t.Context(), nil); got != nil {
		t.Fatalf("idle agent asked the engine: %+v", got)
	}
}
