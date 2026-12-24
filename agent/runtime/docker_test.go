package runtime

import (
	"context"
	"io"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestRunArgsAreLockedDown(t *testing.T) {
	args := RunArgs(RunSpec{JobID: "j-1", Image: "img", Command: []string{"sh", "-lc", "pnpm test"}, Network: "pcn-j-1",
		User: "1000:1000", CPUs: 4, Memory: 4 << 30, GPU: false,
		Mounts:  []Mount{{Source: "/var/lib/pcn/jobs/j-1/work", Target: "/work"}, {Source: "/var/lib/pcn/cache/p/pnpm", Target: "/cache/pnpm"}},
		EnvFile: "/var/lib/pcn/jobs/j-1/env"})
	joined := strings.Join(args, " ")
	for _, banned := range []string{"--privileged", "--pid", "--ipc", "--cap-add", "--gpus", "--device", "--userns"} {
		if slices.Contains(args, banned) {
			t.Errorf("unexpected %q in %s", banned, joined)
		}
	}
	for _, banned := range []string{"--network host", "docker.sock"} {
		if strings.Contains(joined, banned) {
			t.Errorf("unexpected %q in %s", banned, joined)
		}
	}
	for _, want := range []string{"--cap-drop ALL", "--security-opt no-new-privileges", "--label pcn.managed=true", "--label pcn.job=j-1",
		"--network pcn-j-1", "--memory-swap 4294967296", "--pids-limit 4096", "--oom-score-adj 1000", "--user 1000:1000", "--env-file /var/lib/pcn/jobs/j-1/env"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	mounts := 0
	for i, a := range args {
		if a == "--mount" || a == "-v" || a == "--volume" {
			mounts++
			if !strings.Contains(args[i+1], "/var/lib/pcn/") {
				t.Errorf("host path outside pcn folders: %s", args[i+1])
			}
		}
	}
	if mounts != 2 {
		t.Errorf("%d mounts", mounts)
	}
	if !slices.Contains(RunArgs(RunSpec{JobID: "j", GPU: true}), "--gpus") {
		t.Error("gpu flag missing when requested")
	}
	for _, args := range [][]string{RunArgs(RunSpec{JobID: "j", NoIPv6: true}), ServiceArgs(ServiceSpec{JobID: "j", NoIPv6: true})} {
		if !strings.Contains(strings.Join(args, " "), "--sysctl net.ipv6.conf.all.disable_ipv6=1") {
			t.Errorf("IPv6 left on: %v", args)
		}
	}
}

func TestServiceArgs(t *testing.T) {
	args := ServiceArgs(ServiceSpec{JobID: "j-1", Name: "db", Image: "mariadb:10.11", Network: "pcn-j-1", Tmpfs: []string{"/var/lib/mysql"}})
	joined := strings.Join(args, " ")
	for _, want := range []string{"--network-alias db", "--label pcn.managed=true", "--tmpfs /var/lib/mysql:rw,noexec,nosuid,nodev", "--cap-drop ALL", "--cap-add CHOWN", "--oom-score-adj 1000", "--cpus 1"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	if strings.Contains(joined, "--privileged") {
		t.Error("privileged service")
	}
}

func TestCreateNetworkSkipsOverlaps(t *testing.T) {
	var calls [][]string
	d := &Docker{Pool: netip.MustParsePrefix("10.213.0.0/22")}
	d.CLI = func(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
		calls = append(calls, args)
		if len(calls) < 3 {
			return &CLIError{Args: args, Code: 1, Stderr: "Pool overlaps with other one on this address space"}
		}
		return nil
	}
	n, err := d.CreateNetwork(context.Background(), JobRef{ID: "j-1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 3 || !strings.HasPrefix(n.Subnet, "10.213.") || !strings.HasSuffix(n.Subnet, ".0/24") {
		t.Fatalf("calls %d subnet %s", len(calls), n.Subnet)
	}
	if !slices.Contains(calls[2], "--internal") || !slices.Contains(calls[2], "pcn.managed=true") {
		t.Fatalf("args %v", calls[2])
	}
	// The bridge name follows the subnet, which no other live network has, and starts with the
	// prefix the isolation rules match.
	third, _ := strconv.Atoi(strings.Split(n.Subnet, ".")[2])
	if !slices.Contains(calls[2], "com.docker.network.bridge.name="+BridgePrefix+strconv.Itoa(third)) {
		t.Fatalf("bridge name missing: %v", calls[2])
	}
}

func TestSweepOnlyTouchesLabelledObjects(t *testing.T) {
	var calls [][]string
	d := &Docker{Pool: netip.MustParsePrefix("10.213.0.0/16")}
	d.CLI = func(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
		calls = append(calls, args)
		if stdout != nil && args[0] == "ps" {
			io.WriteString(stdout, "abc\ndef\n")
		}
		return nil
	}
	n, err := d.Sweep(context.Background())
	if err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	for _, c := range calls {
		if (c[0] == "ps" || (c[0] == "network" && c[1] == "ls")) && !slices.Contains(c, "label=pcn.managed=true") {
			t.Fatalf("listing without label filter: %v", c)
		}
	}
}

func TestRunSendsJobErrorsToTheLog(t *testing.T) {
	d := &Docker{Pool: netip.MustParsePrefix("10.213.0.0/16")}
	var logsCombined bool
	d.CLI = func(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
		switch args[0] {
		case "run":
			io.WriteString(stdout, "cid\n")
		case "logs":
			_, logsCombined = stdout.(Combined)
		case "wait":
			io.WriteString(stdout, "0\n")
		}
		return nil
	}
	if _, err := d.Run(context.Background(), RunSpec{JobID: "j", Image: "img", Network: "n"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !logsCombined {
		t.Fatal("job stderr is not sent to the log")
	}
}

func TestCombinedExecutorCapturesStderr(t *testing.T) {
	var out strings.Builder
	if err := runCLI(context.Background(), "sh", nil, Combined{&out}, "-c", "echo out; echo err >&2"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "out") || !strings.Contains(out.String(), "err") {
		t.Fatalf("got %q", out.String())
	}
}

func TestThrottleAndRestore(t *testing.T) {
	var calls []string
	d := &Docker{}
	d.CLI = func(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
		calls = append(calls, strings.Join(args, " "))
		if args[0] == "ps" {
			io.WriteString(stdout, "aaa 6 4096\nbbb 1 1024\nccc 0\n") // the last one from an older agent
		}
		return nil
	}
	if err := d.Throttle(context.Background(), "j-1", 2); err != nil {
		t.Fatal(err)
	}
	want := []string{"update --cpus 2 --cpu-shares 2 aaa", "update --cpus 1 --cpu-shares 2 bbb", "update --cpus 2 --cpu-shares 2 ccc"}
	if strings.Join(calls[1:], "|") != strings.Join(want, "|") {
		t.Fatalf("throttle: %q", calls)
	}
	calls = nil
	d.Throttle(context.Background(), "j-1", 0)
	want = []string{"update --cpus 6 --cpu-shares 4096 aaa", "update --cpus 1 --cpu-shares 1024 bbb", "update --cpus 0 --cpu-shares 1024 ccc"}
	if strings.Join(calls[1:], "|") != strings.Join(want, "|") {
		t.Fatalf("restore: %q", calls)
	}
	args := strings.Join(RunArgs(RunSpec{JobID: "j", Image: "x", CPUs: 6, Memory: 6 << 30}), " ")
	if !strings.Contains(args, "--cpu-shares 1024 --label pcn.shares=1024") {
		t.Fatalf("an ordinary job: %s", args)
	}
	if first := strings.Join(RunArgs(RunSpec{JobID: "j", Image: "x", Preferred: true}), " "); !strings.Contains(first, "--cpu-shares 4096 --label pcn.shares=4096") {
		t.Fatalf("a job put first: %s", first)
	}
	if !strings.Contains(args, "--label pcn.cpus=6") || !strings.Contains(args, "--shm-size 1610612736") {
		t.Fatalf("main container args: %s", args)
	}
}
