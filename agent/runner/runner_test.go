package runner

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/milhero/private-compute-network/agent/cache"
	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
)

func archive(t *testing.T, files map[string]string) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	zw, _ := zstd.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	zw.Close()
	return &buf
}

func newRunner(t *testing.T) (*Runner, *runtime.Fake) {
	t.Helper()
	fake := runtime.NewFake()
	fake.Images["pcn-toolbox/base:1"] = true
	c, err := cache.Open(filepath.Join(t.TempDir(), "cache"), 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{RT: fake, Cache: c, JobsDir: filepath.Join(t.TempDir(), "jobs"), User: "1000:1000", PublicDigest: fake.PublicDigest}
	r.SetIsolated(true)
	return r, fake
}

func lease(id string) api.Lease {
	return api.Lease{
		Job: api.Job{ID: id, Attempt: 1, Spec: api.JobSpec{Project: "proj", Name: "test", Kind: api.KindTest, Toolbox: "base",
			Run: "pnpm test", Timeout: api.Duration(time.Minute), Resources: api.Resources{CPUs: 2, Memory: 4 * api.GiB},
			Network: api.NetworkInternet, Cache: []string{"pnpm"},
			Outputs: api.Outputs{Reports: []string{"reports"}}}},
		LeaseGen: 1,
		Toolbox:  api.ToolboxRef{Name: "base", Version: "1", Arch: "amd64"},
	}
}

func jobDirGone(t *testing.T, r *Runner, id string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(r.JobsDir, id)); !os.IsNotExist(err) {
		t.Errorf("job dir still there: %v", err)
	}
}

func TestSuccessCollectsAndCleansUp(t *testing.T) {
	r, fake := newRunner(t)
	var logs bytes.Buffer
	l := lease("j-ok")
	l.Secrets = map[string]string{"NPM_TOKEN": "s3cr3t-token-value"}
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		os.MkdirAll(filepath.Join(s.Mounts[0].Source, "reports"), 0o755)
		os.WriteFile(filepath.Join(s.Mounts[0].Source, "reports", "junit.xml"), []byte("<ok/>"), 0o644)
		env, _ := os.ReadFile(s.EnvFile)
		if !strings.Contains(string(env), "npm_config_store_dir=/cache/pnpm") || !strings.Contains(string(env), "NPM_TOKEN=") {
			t.Errorf("env file: %s", env)
		}
		fmt.Fprintln(out, "token is s3cr3t-token-value")
		return 0, nil
	}
	res := r.Run(context.Background(), Job{Lease: l, Snapshot: archive(t, map[string]string{"package.json": "{}"}), Logs: &logs})
	if res.State != api.JobSucceeded || *res.ExitCode != 0 {
		t.Fatalf("%+v", res)
	}
	if strings.Contains(logs.String(), "s3cr3t") || !strings.Contains(logs.String(), "[redacted]") {
		t.Fatalf("logs not redacted: %s", logs.String())
	}
	if res.Outputs == "" {
		t.Fatal("no outputs")
	}
	defer os.Remove(res.Outputs)
	if fake.Leftovers() != 0 {
		t.Fatal("containers left behind")
	}
	jobDirGone(t, r, "j-ok")
	if r.Cache.Usage() < 0 {
		t.Fatal("cache")
	}
	run := fake.Runs[0]
	if run.User != "1000:1000" || run.Network != "pcn-j-ok" || run.Image != "pcn-toolbox/base:1" {
		t.Fatalf("run spec %+v", run)
	}
}

func TestFailureStillCollectsReport(t *testing.T) {
	r, fake := newRunner(t)
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		os.MkdirAll(filepath.Join(s.Mounts[0].Source, "reports"), 0o755)
		os.WriteFile(filepath.Join(s.Mounts[0].Source, "reports", "junit.xml"), []byte("<failed/>"), 0o644)
		return 3, nil
	}
	res := r.Run(context.Background(), Job{Lease: lease("j-fail"), Snapshot: archive(t, nil), Logs: io.Discard})
	if res.State != api.JobFailed || *res.ExitCode != 3 || res.Outputs == "" {
		t.Fatalf("%+v", res)
	}
	os.Remove(res.Outputs)
	jobDirGone(t, r, "j-fail")
}

// All a job that ran out of memory leaves behind is an exit code few people know.
func TestAKilledJobSaysWhy(t *testing.T) {
	r, fake := newRunner(t)
	fake.RunFunc = func(context.Context, runtime.RunSpec, io.Writer) (int, error) { return 137, nil }
	var log bytes.Buffer
	res := r.Run(context.Background(), Job{Lease: lease("j-killed"), Snapshot: archive(t, nil), Logs: &log})
	if res.State != api.JobFailed || !strings.Contains(res.Error, "more than the "+(4*api.GiB).Human()) || !strings.Contains(log.String(), res.Error) {
		t.Fatalf("%s %q %s", res.State, res.Error, log.String())
	}
}

func TestOutputsTooLargeFailTheJob(t *testing.T) {
	r, fake := newRunner(t)
	r.MaxResult = 1 << 10
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		os.MkdirAll(filepath.Join(s.Mounts[0].Source, "reports"), 0o755)
		os.WriteFile(filepath.Join(s.Mounts[0].Source, "reports", "big.bin"), bytes.Repeat([]byte{1}, 64<<10), 0o644)
		return 0, nil
	}
	res := r.Run(context.Background(), Job{Lease: lease("j-big"), Snapshot: archive(t, nil), Logs: io.Discard})
	if res.State != api.JobFailed || res.Outputs != "" || !strings.Contains(res.Error, "collecting outputs") {
		t.Fatalf("%+v", res)
	}
	jobDirGone(t, r, "j-big")
}

func TestTimeout(t *testing.T) {
	r, fake := newRunner(t)
	fake.RunFunc = runtime.SleepRun(5*time.Second, 0)
	l := lease("j-slow")
	l.Job.Spec.Timeout = api.Duration(50 * time.Millisecond)
	res := r.Run(context.Background(), Job{Lease: l, Snapshot: archive(t, nil), Logs: io.Discard})
	if res.State != api.JobTimedOut || *res.ExitCode != ExitTimeout {
		t.Fatalf("%+v", res)
	}
	if res.Outputs != "" {
		os.Remove(res.Outputs)
	}
	if fake.Leftovers() != 0 {
		t.Fatal("containers left behind")
	}
	jobDirGone(t, r, "j-slow")
}

func TestCancel(t *testing.T) {
	r, fake := newRunner(t)
	fake.RunFunc = runtime.SleepRun(5*time.Second, 0)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	res := r.Run(ctx, Job{Lease: lease("j-cancel"), Snapshot: archive(t, nil), Logs: io.Discard})
	if res.State != api.JobCancelled || res.Outputs != "" {
		t.Fatalf("%+v", res)
	}
	if fake.Leftovers() != 0 {
		t.Fatal("containers left behind")
	}
	jobDirGone(t, r, "j-cancel")
}

func TestPanicIsCleanedUp(t *testing.T) {
	r, fake := newRunner(t)
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) { panic("boom") }
	res := r.Run(context.Background(), Job{Lease: lease("j-panic"), Snapshot: archive(t, nil), Logs: io.Discard})
	if res.State != api.JobFailed || !strings.Contains(res.Error, "boom") {
		t.Fatalf("%+v", res)
	}
	if fake.Leftovers() != 0 {
		t.Fatal("containers left behind")
	}
	jobDirGone(t, r, "j-panic")
}

func TestInternetNeedsIsolation(t *testing.T) {
	r, fake := newRunner(t)
	r.SetIsolated(false)
	res := r.Run(context.Background(), Job{Lease: lease("j-net"), Snapshot: archive(t, nil), Logs: io.Discard})
	if res.State != api.JobFailed || len(fake.Runs) != 0 {
		t.Fatalf("%+v", res)
	}
	l := lease("j-none")
	l.Job.Spec.Network = api.NetworkNone
	res = r.Run(context.Background(), Job{Lease: l, Snapshot: archive(t, nil), Logs: io.Discard})
	if res.State != api.JobSucceeded {
		t.Fatalf("%+v", res)
	}
}

func TestTwoJobsSameProject(t *testing.T) {
	r, fake := newRunner(t)
	fake.RunFunc = runtime.SleepRun(50*time.Millisecond, 0)
	var wg sync.WaitGroup
	for _, id := range []string{"j-a", "j-b"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l := lease(id)
			l.Job.Spec.Outputs = api.Outputs{}
			if res := r.Run(context.Background(), Job{Lease: l, Snapshot: archive(t, nil), Logs: io.Discard}); res.State != api.JobSucceeded {
				t.Errorf("%s: %+v", id, res)
			}
		}()
	}
	wg.Wait()
	if len(fake.Networks) != 2 || fake.Networks[0].Name == fake.Networks[1].Name || fake.Networks[0].Subnet == fake.Networks[1].Subnet {
		t.Fatalf("networks %+v", fake.Networks)
	}
}

func TestServiceReadiness(t *testing.T) {
	r, fake := newRunner(t)
	calls := 0
	fake.ExecFunc = func(id string, cmd []string) int {
		calls++
		if calls < 2 {
			return 1
		}
		return 0
	}
	l := lease("j-svc")
	l.Job.Spec.Services = map[string]api.Service{"db": {Image: "mariadb:10.11", Ready: "mariadb-admin ping", ReadyTimeout: api.Duration(5 * time.Second),
		Env: map[string]string{"MARIADB_ROOT_PASSWORD": "x"}}}
	var logs bytes.Buffer
	res := r.Run(context.Background(), Job{Lease: l, Snapshot: archive(t, nil), Logs: &logs})
	if res.State != api.JobSucceeded || !strings.Contains(logs.String(), "service db ready") {
		t.Fatalf("%+v %s", res, logs.String())
	}
	if !fake.Images["mariadb:10.11"] || fake.Services[0].Memory != int64(api.GiB) {
		t.Fatal("service image not pulled or memory default missing")
	}

	fake.ExecFunc = func(string, []string) int { return 1 }
	l = lease("j-svc2")
	l.Job.Spec.Services = map[string]api.Service{"db": {Image: "mariadb:10.11", Ready: "false", ReadyTimeout: api.Duration(1500 * time.Millisecond)}}
	res = r.Run(context.Background(), Job{Lease: l, Snapshot: archive(t, nil), Logs: io.Discard})
	if res.State != api.JobFailed || !strings.Contains(res.Error, "not ready") || fake.Leftovers() != 0 {
		t.Fatalf("%+v", res)
	}
}

// addressed is an engine that gives services no names, as Apple container does.
type addressed struct {
	*runtime.Fake
	err error
}

func (a addressed) Address(ctx context.Context, id, network string) (netip.Addr, error) {
	if strings.HasSuffix(id, "-svc-cache") {
		return netip.MustParseAddr("10.214.0.2"), a.err
	}
	return netip.MustParseAddr("10.214.0.3"), a.err
}

func TestServicesWithoutNamesAreInTheHostsFile(t *testing.T) {
	r, fake := newRunner(t)
	var hosts, name string
	var beside []os.DirEntry
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		hosts, beside = "", nil
		name = runtime.ContainerName(runtime.JobRef{ID: s.JobID, Project: s.Project, Name: s.Job}, "")
		for _, m := range s.Mounts {
			if m.Target != "/etc/hosts" {
				continue
			}
			if !m.ReadOnly {
				t.Error("hosts mounted writable")
			}
			b, _ := os.ReadFile(m.Source)
			hosts = string(b)
			beside, _ = os.ReadDir(filepath.Dir(m.Source))
		}
		return 0, nil
	}
	services := map[string]api.Service{"db": {Image: "mariadb:10.11"}, "cache": {Image: "redis:8"}}
	run := func(id string, services map[string]api.Service) Result {
		l := lease(id)
		l.Job.Spec.Services = services
		return r.Run(context.Background(), Job{Lease: l, Snapshot: archive(t, nil), Logs: io.Discard})
	}

	// Docker names the services itself, so the container keeps its own file.
	if res := run("j-docker", services); res.State != api.JobSucceeded || hosts != "" {
		t.Fatalf("%+v hosts:\n%s", res, hosts)
	}

	r.RT = addressed{Fake: fake}
	if res := run("j-apple", services); res.State != api.JobSucceeded {
		t.Fatalf("%+v", res)
	}
	want := "127.0.0.1 localhost\n127.0.1.1 " + name + "\n10.214.0.2 cache\n10.214.0.3 db\n"
	if hosts != want {
		t.Errorf("hosts:\n%s\nwant:\n%s", hosts, want)
	}
	// Apple container shares the whole folder of a mounted file, so secrets must not be beside it.
	if len(beside) != 1 {
		t.Errorf("beside the hosts file: %v", beside)
	}
	if res := run("j-none", nil); res.State != api.JobSucceeded || hosts != "" {
		t.Errorf("%+v hosts without a service:\n%s", res, hosts)
	}

	r.RT = addressed{Fake: fake, err: errors.New("no address")}
	if res := run("j-lost", services); res.State != api.JobFailed || !strings.Contains(res.Error, "service cache: no address") {
		t.Errorf("%+v", res)
	}
	if fake.Leftovers() != 0 {
		t.Error("containers left behind")
	}
}

func TestToolboxLoadedOnce(t *testing.T) {
	r, fake := newRunner(t)
	delete(fake.Images, "pcn-toolbox/base:1")
	loads := 0
	var mu sync.Mutex
	toolbox := func(ctx context.Context) (io.ReadCloser, error) {
		mu.Lock()
		loads++
		mu.Unlock()
		var buf bytes.Buffer
		zw, _ := zstd.NewWriter(&buf)
		zw.Write(runtime.ImageArchive("pcn-toolbox/base:1"))
		zw.Close()
		return io.NopCloser(&buf), nil
	}
	var wg sync.WaitGroup
	for _, id := range []string{"j-t1", "j-t2", "j-t3"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l := lease(id)
			l.Toolbox.Blob = "abc"
			l.Job.Spec.Outputs = api.Outputs{}
			if res := r.Run(context.Background(), Job{Lease: l, Snapshot: archive(t, nil), Toolbox: toolbox, Logs: io.Discard}); res.State != api.JobSucceeded {
				t.Errorf("%+v", res)
			}
		}()
	}
	wg.Wait()
	if loads != 1 {
		t.Fatalf("loaded %d times", loads)
	}

	delete(fake.Images, "pcn-toolbox/base:1")
	unknown := lease("j-t4")
	unknown.Toolbox.Name = "mine"
	res := r.Run(context.Background(), Job{Lease: unknown, Snapshot: archive(t, nil), Logs: io.Discard})
	if res.State != api.JobFailed || !strings.Contains(res.Error, "not published") {
		t.Fatalf("%+v", res)
	}
}

func TestBadSnapshotFails(t *testing.T) {
	r, _ := newRunner(t)
	res := r.Run(context.Background(), Job{Lease: lease("j-bad"), Snapshot: strings.NewReader("garbage"), Logs: io.Discard})
	if res.State != api.JobFailed || !strings.Contains(res.Error, "snapshot") {
		t.Fatalf("%+v", res)
	}
	jobDirGone(t, r, "j-bad")
	if res := r.Run(context.Background(), Job{Lease: lease("../etc"), Snapshot: archive(t, nil), Logs: io.Discard}); res.State != api.JobFailed {
		t.Fatal("accepted path-like job id")
	}
}

func TestSweep(t *testing.T) {
	r, fake := newRunner(t)
	os.MkdirAll(filepath.Join(r.JobsDir, "j-old", "work"), 0o755)
	os.WriteFile(filepath.Join(r.JobsDir, "j-old.result.tar.zst"), []byte("x"), 0o600)
	fake.Objects["j-old"] = []string{"pcn-j-old-main"}
	if err := r.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(r.JobsDir)
	if len(entries) != 0 || fake.Leftovers() != 0 {
		t.Fatalf("left: %v %d", entries, fake.Leftovers())
	}
}

func TestIsolationCheck(t *testing.T) {
	r, fake := newRunner(t)
	reach := func(ctx context.Context, addr string) error { return nil }
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) { return 0, nil }
	ok, why, err := r.CheckIsolation(context.Background(), IsolationCheck{Image: "busybox:1.37", Targets: []string{"10.86.0.1:7443"}, Dial: reach})
	if err != nil || !ok {
		t.Fatalf("%v %s %v", ok, why, err)
	}
	if fake.Leftovers() != 0 || fake.Runs[0].User != "65534:65534" {
		t.Fatal("probe not cleaned up or not unprivileged")
	}

	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		fmt.Fprintln(out, "reached 10.86.0.1:7443")
		return 1, nil
	}
	ok, why, _ = r.CheckIsolation(context.Background(), IsolationCheck{Image: "busybox:1.37", Targets: []string{"10.86.0.1:7443"}, Dial: reach})
	if ok || !strings.Contains(why, "10.86.0.1:7443") {
		t.Fatalf("%v %s", ok, why)
	}

	unreachable := func(ctx context.Context, addr string) error { return errors.New("refused") }
	noListen := func(string) (net.Listener, error) { return nil, errors.New("not here") }
	ok, _, _ = r.CheckIsolation(context.Background(), IsolationCheck{Image: "busybox:1.37", Targets: []string{"10.0.0.1:53"}, Dial: unreachable, Listen: noListen})
	if ok {
		t.Fatal("isolation claimed without a reachable target")
	}
}

func TestIsolationCheckTestsTheDeviceItself(t *testing.T) {
	r, fake := newRunner(t)
	var listened string
	listen := func(addr string) (net.Listener, error) {
		listened = addr
		return net.Listen("tcp", "127.0.0.1:0")
	}
	// The hub is out of reach for other reasons (the tunnel's rules), but the job network's
	// gateway is not filtered: the check must fail.
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		for _, a := range s.Command[4:] {
			if strings.HasSuffix(strings.Split(a, ":")[0], ".1") {
				fmt.Fprintln(out, "reached "+a)
				return 1, nil
			}
		}
		return 0, nil
	}
	unreachable := func(ctx context.Context, addr string) error { return errors.New("refused") }
	ok, why, err := r.CheckIsolation(context.Background(), IsolationCheck{Image: "busybox:1.37", Targets: []string{"10.86.0.1:7443"}, Dial: unreachable, Listen: listen})
	if err != nil || ok || !strings.HasPrefix(listened, "10.213.") || !strings.Contains(why, ".1:") {
		t.Fatalf("ok %v why %q listened %q err %v", ok, why, listened, err)
	}
	if fake.Leftovers() != 0 {
		t.Fatal("probe left behind")
	}
}

func TestNameCheck(t *testing.T) {
	r, fake := newRunner(t)
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if len(s.DNS) == 0 { // the router
			return 1, nil
		}
		return 0, nil
	}
	if ok, err := r.CheckNames(context.Background(), "busybox:1.37", nil); ok || err != nil {
		t.Fatalf("own resolver: %v %v", ok, err)
	}
	if ok, err := r.CheckNames(context.Background(), "busybox:1.37", []string{"9.9.9.9"}); !ok || err != nil {
		t.Fatalf("public resolver: %v %v", ok, err)
	}
	if fake.Leftovers() != 0 || fake.Runs[0].User != "65534:65534" {
		t.Fatal("probe not cleaned up or not unprivileged")
	}
}

func TestToolboxMayNotNameOtherImages(t *testing.T) {
	r, fake := newRunner(t)
	delete(fake.Images, "pcn-toolbox/base:1")
	delete(fake.Images, "busybox:1.37")
	toolbox := func(ctx context.Context) (io.ReadCloser, error) {
		var buf bytes.Buffer
		zw, _ := zstd.NewWriter(&buf)
		zw.Write(runtime.ImageArchive("pcn-toolbox/base:1", "busybox:1.37"))
		zw.Close()
		return io.NopCloser(&buf), nil
	}
	l := lease("j-evil")
	l.Toolbox.Blob = "abc"
	res := r.Run(context.Background(), Job{Lease: l, Snapshot: archive(t, nil), Toolbox: toolbox, Logs: io.Discard})
	if res.State != api.JobFailed || !strings.Contains(res.Error, "busybox:1.37") || fake.Images["busybox:1.37"] {
		t.Fatalf("%+v", res)
	}
}

func TestArchiveNamesFromOCIIndex(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	idx := `{"manifests":[{"annotations":{"io.containerd.image.name":"docker.io/pcn-toolbox/node:2","org.opencontainers.image.ref.name":"2"}}]}`
	tw.WriteHeader(&tar.Header{Name: "index.json", Mode: 0o644, Size: int64(len(idx))})
	tw.Write([]byte(idx))
	tw.Close()
	if err := checkImageArchive(bytes.NewReader(buf.Bytes()), "pcn-toolbox/node:2"); err != nil {
		t.Fatal(err)
	}
	if err := checkImageArchive(bytes.NewReader(buf.Bytes()), "pcn-toolbox/node:3"); err == nil {
		t.Fatal("accepted an archive for another version")
	}
}

// TestManyRunsLeaveNothingBehind runs many jobs side by side that end in every way a job can end
// and checks that no container, network, job folder, open file or goroutine is left.
func TestManyRunsLeaveNothingBehind(t *testing.T) {
	r, fake := newRunner(t)
	r.Log = nil
	fake.ExecFunc = func(string, []string) int { return 0 }
	var mu sync.Mutex
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case strings.HasSuffix(s.JobID, "-ok"), strings.HasSuffix(s.JobID, "-svc"):
			os.MkdirAll(filepath.Join(s.Mounts[0].Source, "reports"), 0o755)
			os.WriteFile(filepath.Join(s.Mounts[0].Source, "reports", "r.xml"), []byte("<ok/>"), 0o644)
			return 0, nil
		case strings.HasSuffix(s.JobID, "-fail"):
			fmt.Fprintln(out, "1 failing")
			return 1, nil
		case strings.HasSuffix(s.JobID, "-panic"):
			panic("boom")
		}
		mu.Unlock()
		defer mu.Lock()
		return runtime.SleepRun(5*time.Second, 0)(ctx, s, out)
	}
	fdsBefore := openFiles()
	goBefore := goruntime.NumGoroutine()

	kinds := []string{"ok", "fail", "timeout", "cancel", "panic", "svc", "badsnap"}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i := range 140 {
		kind := kinds[i%len(kinds)]
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			l := lease(fmt.Sprintf("j%03d-%s", i, kind))
			snap := io.Reader(archive(t, map[string]string{"package.json": "{}"}))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch kind {
			case "timeout":
				l.Job.Spec.Timeout = api.Duration(30 * time.Millisecond)
			case "cancel":
				time.AfterFunc(30*time.Millisecond, cancel)
			case "svc":
				l.Job.Spec.Services = map[string]api.Service{"db": {Image: "mariadb:10.11", Ready: "true", ReadyTimeout: api.Duration(time.Second)}}
			case "badsnap":
				snap = strings.NewReader("not an archive")
			}
			res := r.Run(ctx, Job{Lease: l, Snapshot: snap, Logs: io.Discard})
			want := map[string]api.JobState{"ok": api.JobSucceeded, "svc": api.JobSucceeded, "fail": api.JobFailed,
				"timeout": api.JobTimedOut, "cancel": api.JobCancelled, "panic": api.JobFailed, "badsnap": api.JobFailed}[kind]
			if res.State != want {
				t.Errorf("%s: state %s, want %s (%s)", l.Job.ID, res.State, want, res.Error)
			}
			if res.Outputs != "" {
				os.Remove(res.Outputs)
			}
		}()
	}
	wg.Wait()

	if n := fake.Leftovers(); n != 0 {
		t.Fatalf("%d containers or networks left", n)
	}
	entries, _ := os.ReadDir(r.JobsDir)
	for _, e := range entries {
		t.Errorf("left in the jobs folder: %s", e.Name())
	}
	if used := r.Cache.Usage(); used > r.Cache.Limit() {
		t.Errorf("cache over its limit: %d", used)
	}
	deadline := time.Now().Add(5 * time.Second)
	for goruntime.NumGoroutine() > goBefore+2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if n := goruntime.NumGoroutine(); n > goBefore+2 {
		t.Errorf("goroutines: %d before, %d after", goBefore, n)
	}
	if fdsBefore >= 0 {
		if n := openFiles(); n > fdsBefore+2 {
			t.Errorf("open files: %d before, %d after", fdsBefore, n)
		}
	}
}

// openFiles counts the open file descriptors of the test process, or -1 where it cannot.
func openFiles() int {
	for _, dir := range []string{"/proc/self/fd", "/dev/fd"} {
		if e, err := os.ReadDir(dir); err == nil {
			return len(e)
		}
	}
	return -1
}

func TestUVCacheKeepsDownloadedPythons(t *testing.T) {
	env := cacheEnv("uv", "/cache/uv")
	if env["UV_CACHE_DIR"] != "/cache/uv/cache" || env["UV_PYTHON_INSTALL_DIR"] != "/cache/uv/python" {
		t.Fatalf("%v", env)
	}
}

// Programs that ask for the user's name (Python's pwd, getpass, ssh) find the job's uid.
func TestJobUserHasAName(t *testing.T) {
	r, fake := newRunner(t)
	var passwd, group string
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		for _, m := range s.Mounts {
			b, _ := os.ReadFile(m.Source)
			switch m.Target {
			case "/etc/passwd":
				passwd = string(b)
				if !m.ReadOnly {
					t.Error("passwd mounted writable")
				}
			case "/etc/group":
				group = string(b)
			}
		}
		return 0, nil
	}
	res := r.Run(context.Background(), Job{Lease: lease("j-user"), Snapshot: archive(t, map[string]string{"a": "b"}), Logs: io.Discard})
	if res.State != api.JobSucceeded {
		t.Fatalf("%+v", res)
	}
	if !strings.Contains(passwd, "\njob:x:1000:1000:pcn job:/tmp/home:/bin/bash\n") || !strings.HasPrefix(passwd, "root:x:0:0:") {
		t.Fatalf("passwd:\n%s", passwd)
	}
	if !strings.Contains(group, "\njob:x:1000:\n") {
		t.Fatalf("group:\n%s", group)
	}
	// Scripts may name the usual system accounts, for example to grant www-data access.
	for _, want := range []string{"\ndaemon:x:1:1:", "\nwww-data:x:33:33:", "\nnobody:x:65534:"} {
		if !strings.Contains(passwd, want) {
			t.Errorf("passwd lacks %q", want)
		}
	}
	if !strings.Contains(group, "\nstaff:x:50:\n") || !strings.Contains(group, "\nnogroup:x:65534:\n") {
		t.Errorf("group:\n%s", group)
	}
}

func TestJobUserTakesPrecedenceOverASystemAccount(t *testing.T) {
	passwd, group, err := writeUserFiles(t.TempDir(), "33:100")
	if err != nil {
		t.Fatal(err)
	}
	pw, _ := os.ReadFile(passwd)
	gr, _ := os.ReadFile(group)
	if strings.Contains(string(pw), "www-data") || !strings.Contains(string(pw), "\njob:x:33:100:") {
		t.Fatalf("passwd:\n%s", pw)
	}
	if strings.Contains(string(gr), "users:") || !strings.Contains(string(gr), "\njob:x:100:\n") {
		t.Fatalf("group:\n%s", gr)
	}
	if n := strings.Count(string(pw), "\nnobody:"); n != 1 {
		t.Fatalf("%d nobody lines", n)
	}
}

// /tmp lives on disk in the job's folder, so a program that checks free space there sees the
// device's disk, and large temporary files do not count against the job's memory. HOME exists.
func TestTmpIsOnDisk(t *testing.T) {
	r, fake := newRunner(t)
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if len(s.Tmpfs) != 0 {
			t.Errorf("tmpfs %v", s.Tmpfs)
		}
		for _, m := range s.Mounts {
			if m.Target == "/tmp" {
				fi, err := os.Stat(filepath.Join(m.Source, "home"))
				if err != nil || !fi.IsDir() || m.ReadOnly {
					t.Errorf("home: %v %+v", err, m)
				}
				return 0, nil
			}
		}
		t.Error("no /tmp mount")
		return 0, nil
	}
	if res := r.Run(context.Background(), Job{Lease: lease("j-tmp"), Snapshot: archive(t, map[string]string{"a": "b"}), Logs: io.Discard}); res.State != api.JobSucceeded {
		t.Fatalf("%+v", res)
	}
	jobDirGone(t, r, "j-tmp")
}

// The job runs in the time zone it was submitted with, unless its env sets TZ itself.
func TestJobTimeZone(t *testing.T) {
	for _, c := range []struct{ zone, envTZ, want string }{
		{"Europe/Berlin", "", "TZ=Europe/Berlin"},
		{"Europe/Berlin", "UTC", "TZ=UTC"},
		{"", "", ""},
	} {
		r, fake := newRunner(t)
		var env string
		fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
			b, _ := os.ReadFile(s.EnvFile)
			env = string(b)
			return 0, nil
		}
		l := lease("j-tz")
		l.Job.Spec.TimeZone = c.zone
		if c.envTZ != "" {
			l.Job.Spec.Env = map[string]string{"TZ": c.envTZ}
		}
		r.Run(context.Background(), Job{Lease: l, Snapshot: archive(t, map[string]string{"a": "b"}), Logs: io.Discard})
		got := ""
		for _, line := range strings.Split(env, "\n") {
			if strings.HasPrefix(line, "TZ=") {
				got = line
			}
		}
		if got != c.want {
			t.Errorf("zone %q env %q: got %q, want %q", c.zone, c.envTZ, got, c.want)
		}
	}
}
