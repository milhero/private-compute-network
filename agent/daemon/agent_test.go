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
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	r := &runner.Runner{RT: fake, Cache: ch, JobsDir: filepath.Join(t.TempDir(), "jobs"), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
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

func TestBenchmarkGivesAScore(t *testing.T) {
	if s := Benchmark(20 * time.Millisecond); s <= 0 {
		t.Fatalf("score %f", s)
	}
}
