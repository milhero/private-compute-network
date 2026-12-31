package runtime

import (
	"context"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAppleRunArgs(t *testing.T) {
	args := AppleRunArgs(RunSpec{JobID: "j-1", Image: "pcn-toolbox/node:1", Command: []string{"bash", "-c", "pnpm test"},
		Network: "pcn-j-1", CPUs: 2.5, Memory: 3<<30 + 1, Mounts: []Mount{{Source: "/data/jobs/j-1/work", Target: "/work"}},
		EnvFile: "/data/jobs/j-1/env", DNS: []string{"9.9.9.9"}})
	joined := strings.Join(args, " ")
	for _, want := range []string{"--cap-drop ALL", "--label pcn.managed=true", "--label pcn.job=j-1", "--network pcn-j-1",
		"--cpus 3", "--memory 3073M", "--ulimit nproc=4096", "--dns 9.9.9.9", "--env-file /data/jobs/j-1/env",
		"--mount type=bind,source=/data/jobs/j-1/work,target=/work"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	for _, banned := range []string{"--detach", "--cap-add", "--ssh", "--virtualization", "--publish", "--rosetta"} {
		if slices.Contains(args, banned) {
			t.Errorf("unexpected %q", banned)
		}
	}
	if !strings.HasSuffix(joined, "pcn-toolbox/node:1 bash -c pnpm test") {
		t.Errorf("image and command not last: %s", joined)
	}
	// Without limits the VM still gets explicit ones.
	def := strings.Join(AppleRunArgs(RunSpec{JobID: "j", Image: "i", Network: "n"}), " ")
	if !strings.Contains(def, "--cpus 1") || !strings.Contains(def, "--memory 1024M") {
		t.Errorf("defaults: %s", def)
	}
	// The tool refuses less than 200 MiB, so a smaller limit (the isolation probe's) is raised.
	small := strings.Join(AppleRunArgs(RunSpec{JobID: "j", Image: "i", Network: "n", Memory: 64 << 20}), " ")
	if !strings.Contains(small, "--memory 200M") {
		t.Errorf("small limit: %s", small)
	}
	svc := strings.Join(AppleServiceArgs(ServiceSpec{JobID: "j", Name: "db", Network: "n", Memory: 32 << 20}), " ")
	if !strings.Contains(svc, "--memory 200M") {
		t.Errorf("small service limit: %s", svc)
	}
}

func TestAppleServiceArgs(t *testing.T) {
	joined := strings.Join(AppleServiceArgs(ServiceSpec{JobID: "j-1", Name: "db", Image: "mariadb:11", Network: "pcn-j-1", Memory: 1 << 30}), " ")
	for _, want := range []string{"--detach", "--network pcn-j-1 ", "--label pcn.managed=true", "--memory 1024M"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	// The tool turns down an alias without a dot, so a service called db would never start.
	if strings.Contains(joined, "alias=") {
		t.Errorf("alias in %s", joined)
	}
}

func TestAppleAddress(t *testing.T) {
	out := `[{"id":"pcn-j-1-svc-db","status":{"state":"running","networks":[
		{"network":"default","hostname":"pcn-j-1-svc-db","ipv4Address":"192.168.64.3/24","ipv4Gateway":"192.168.64.1"},
		{"network":"pcn-j-1","hostname":"pcn-j-1-svc-db","ipv4Address":"10.214.0.2/24","ipv4Gateway":"10.214.0.1"}]}}]`
	var asked []string
	a := &Apple{CLI: func(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
		asked = args
		_, err := io.WriteString(stdout, out)
		return err
	}}
	ip, err := a.Address(context.Background(), "pcn-j-1-svc-db", "pcn-j-1")
	if err != nil || ip.String() != "10.214.0.2" {
		t.Fatalf("%v %v", ip, err)
	}
	if strings.Join(asked, " ") != "inspect pcn-j-1-svc-db" {
		t.Errorf("asked %v", asked)
	}
	if _, err := a.Address(context.Background(), "pcn-j-1-svc-db", "pcn-j-2"); err == nil {
		t.Error("an address in a network the container is not in")
	}
	out = `[]`
	if _, err := a.Address(context.Background(), "pcn-j-1-svc-db", "pcn-j-1"); err == nil {
		t.Error("an address of a container that is gone")
	}
}

func TestAppleNetworkUsesBothPools(t *testing.T) {
	var calls [][]string
	a := &Apple{Pool: netip.MustParsePrefix("10.214.0.0/22"), Pool6: netip.MustParsePrefix("fd00:7063:6e00::/48")}
	a.CLI = func(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
		calls = append(calls, args)
		if len(calls) == 1 {
			return &CLIError{Args: args, Code: 1, Stderr: "subnet overlaps with network default"}
		}
		return nil
	}
	n, err := a.CreateNetwork(context.Background(), JobRef{ID: "j-1"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || !strings.HasPrefix(n.Subnet, "10.214.") {
		t.Fatalf("calls %v subnet %s", calls, n.Subnet)
	}
	i := slices.Index(calls[1], "--subnet-v6")
	if i < 0 || !strings.HasPrefix(calls[1][i+1], "fd00:7063:6e00:") || !strings.HasSuffix(calls[1][i+1], "::/64") {
		t.Fatalf("v6 subnet: %v", calls[1])
	}
	if _, err := (&Apple{Pool: a.Pool, Pool6: a.Pool6, CLI: func(context.Context, io.Reader, io.Writer, ...string) error {
		return &CLIError{Args: []string{"network"}, Code: 1, Stderr: "permission denied"}
	}}).CreateNetwork(context.Background(), JobRef{ID: "j"}, false); err == nil || !strings.Contains(err.Error(), "permission") {
		t.Fatalf("other errors must not be retried: %v", err)
	}
}

func TestNthSubnet6(t *testing.T) {
	p := netip.MustParsePrefix("fd00:7063:6e00::/48")
	if got := nthSubnet6(p, 0).String(); got != "fd00:7063:6e00::/64" {
		t.Fatal(got)
	}
	if got := nthSubnet6(p, 255).String(); got != "fd00:7063:6e00:ff::/64" {
		t.Fatal(got)
	}
}

func TestAppleSweepOnlyDeletesLabelledContainers(t *testing.T) {
	var deleted []string
	a := &Apple{}
	a.CLI = func(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
		switch {
		case args[0] == "list":
			io.WriteString(stdout, "pcn-a-main\npcn-b-main\nmy-own\npcn-ab-main\n")
		case args[0] == "inspect" && args[1] == "pcn-b-main":
			io.WriteString(stdout, `[{"configuration":{"labels":{"other":"x"}}}]`)
		case args[0] == "inspect":
			io.WriteString(stdout, `[{"configuration":{"labels":{"pcn.managed":"true","pcn.job":"a"}}}]`)
		case args[0] == "network" && args[1] == "list":
			io.WriteString(stdout, "default\npcn-a\npcn-ab\n")
		case args[0] == "delete" || (args[0] == "network" && args[1] == "delete"):
			deleted = append(deleted, strings.Join(args, " "))
		}
		return nil
	}
	if err := a.RemoveJob(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(deleted, "|") != "delete --force pcn-a-main|network delete pcn-a" {
		t.Fatalf("job removal: %v", deleted)
	}
	deleted = nil
	n, err := a.Sweep(context.Background())
	if err != nil || n != 4 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if strings.Contains(strings.Join(deleted, "|"), "my-own") || strings.Contains(strings.Join(deleted, "|"), "pcn-b-main") || strings.Contains(strings.Join(deleted, "|"), "default") {
		t.Fatalf("deleted foreign objects: %v", deleted)
	}
}

func TestAppleRunReturnsExitCodeAndKillsOnCancel(t *testing.T) {
	var killed bool
	release := make(chan struct{})
	a := &Apple{}
	a.CLI = func(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
		switch args[0] {
		case "run":
			if _, ok := stdout.(Combined); !ok {
				t.Error("run output is not combined")
			}
			if slices.Contains(args, "slow") {
				<-release
			}
			return &CLIError{Args: args, Code: 3}
		case "kill":
			killed = true
			close(release)
		}
		return nil
	}
	code, err := a.Run(context.Background(), RunSpec{JobID: "j", Image: "i", Network: "n"}, io.Discard)
	if err != nil || code != 3 {
		t.Fatalf("code %d err %v", code, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := a.Run(ctx, RunSpec{JobID: "j", Image: "i", Network: "n", Command: []string{"slow"}}, io.Discard); err == nil || !killed {
		t.Fatalf("err %v killed %v", err, killed)
	}
}

func TestAppleToolboxImages(t *testing.T) {
	a := &Apple{CLI: func(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
		io.WriteString(stdout, "docker.io/pcn-toolbox/node:2026.12.17\nbusybox:1.37\npcn-toolbox/base:local\n")
		return nil
	}}
	got, _ := a.ToolboxImages(context.Background())
	if strings.Join(got, ",") != "pcn-toolbox/node:2026.12.17,pcn-toolbox/base:local" {
		t.Fatal(got)
	}
}

func TestAppleNetworkWaitsForFirewall(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state")
	var calls [][]string
	a := &Apple{Pool: netip.MustParsePrefix("10.214.5.0/24"), Pool6: netip.MustParsePrefix("fd00:7063:6e00::/48"),
		FirewallState: state, FirewallWait: 600 * time.Millisecond}
	a.CLI = func(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
		calls = append(calls, args)
		return nil
	}
	// No rule yet: the network is removed again and the job does not start.
	if _, err := a.CreateNetwork(context.Background(), JobRef{ID: "j-1"}, false); err == nil || !strings.Contains(err.Error(), "firewall") {
		t.Fatalf("started without firewall rules: %v", err)
	}
	if last := calls[len(calls)-1]; last[0] != "network" || last[1] != "delete" {
		t.Fatalf("network left behind: %v", calls)
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		os.WriteFile(state, []byte("bridge101 10.214.5.0/24\n"), 0o644)
	}()
	if n, err := a.CreateNetwork(context.Background(), JobRef{ID: "j-2"}, false); err != nil || n.Subnet != "10.214.5.0/24" {
		t.Fatalf("%v %+v", err, n)
	}
}

// Apple's container tool makes a network's bridge on the Mac only when the first virtual machine
// joins it, and the isolation daemon can only cover a bridge that exists. A small gate container
// joins first; the job starts once the firewall lists the subnet.
func TestAppleNetworkStartsGateBeforeFirewall(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state")
	var calls [][]string
	a := &Apple{Pool: netip.MustParsePrefix("10.214.5.0/24"), Pool6: netip.MustParsePrefix("fd00:7063:6e00::/48"),
		FirewallState: state, FirewallWait: 600 * time.Millisecond, GateImage: "busybox@sha256:abc"}
	failGate := false
	a.CLI = func(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
		calls = append(calls, args)
		if args[0] == "run" {
			if failGate {
				return &CLIError{Args: args, Code: 1, Stderr: "no space"}
			}
			os.WriteFile(state, []byte("bridge100 10.214.5.0/24\n"), 0o644)
		}
		return nil
	}
	n, err := a.CreateNetwork(context.Background(), JobRef{ID: "j-1"}, true)
	if err != nil || n.Subnet != "10.214.5.0/24" {
		t.Fatalf("%v %+v", err, n)
	}
	create := slices.IndexFunc(calls, func(c []string) bool { return c[0] == "network" && c[1] == "create" })
	gate := slices.IndexFunc(calls, func(c []string) bool { return c[0] == "run" })
	if create < 0 || gate < create {
		t.Fatalf("gate must join the new network: %v", calls)
	}
	g := strings.Join(calls[gate], " ")
	for _, want := range []string{"--detach", "--name pcn-j-1-gate", "--network pcn-j-1", LabelManaged + "=true",
		LabelJob + "=j-1", "busybox@sha256:abc sleep"} {
		if !strings.Contains(g, want) {
			t.Fatalf("gate %q lacks %q", g, want)
		}
	}

	// A gate that cannot start leaves no network behind and starts no job.
	os.Remove(state)
	calls, failGate = nil, true
	if _, err := a.CreateNetwork(context.Background(), JobRef{ID: "j-2"}, false); err == nil {
		t.Fatal("network used without a gate")
	}
	if last := calls[len(calls)-1]; last[0] != "network" || last[1] != "delete" {
		t.Fatalf("network left behind: %v", calls)
	}
}
