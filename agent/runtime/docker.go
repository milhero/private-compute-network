package runtime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// Executor runs the engine's command line tool. Tests replace it. The tool's error output is kept
// for the returned error, unless stdout is a Combined writer, which receives both streams.
type Executor func(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error

// Combined asks an Executor to send the tool's error output to the same writer as its output. Job
// logs need this: test runners print failures on stderr.
type Combined struct{ io.Writer }

// runCLI runs an engine binary for an Executor.
func runCLI(ctx context.Context, binary string, stdin io.Reader, stdout io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Stdin = stdin
	var stderr bytes.Buffer
	cmd.Stdout = stdout
	cmd.Stderr = &stderr
	if c, ok := stdout.(Combined); ok {
		cmd.Stdout = c.Writer
		cmd.Stderr = c.Writer
	}
	if stdout == nil {
		cmd.Stdout = io.Discard
	}
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return &CLIError{Args: args, Code: ee.ExitCode(), Stderr: strings.TrimSpace(stderr.String())}
		}
		return err
	}
	return nil
}

// Docker drives the docker CLI. Using the CLI rather than the API library keeps the agent small and
// independent of the daemon's API version, and matches how the Apple container adapter works.
type Docker struct {
	Binary string
	// Pool is the address range job networks are cut from (one /24 per job). Firewall rules on the
	// device block this range from reaching private addresses.
	Pool netip.Prefix
	CLI  Executor
	// NoIPv6 turns IPv6 off inside job and service containers; set where the kernel has IPv6.
	NoIPv6 bool
}

// BridgePrefix starts the name of every job network's bridge, so the isolation rules can drop all
// IPv6 traffic on them. It must not be the start of any other interface name (the tunnel is pcn0).
const BridgePrefix = "pcnj"

// NewDocker returns an adapter using the docker binary on PATH.
func NewDocker(pool netip.Prefix) *Docker {
	d := &Docker{Binary: "docker", Pool: pool}
	d.CLI = d.execCLI
	// Without this folder the kernel has no IPv6, and setting the sysctl would fail every start.
	if _, err := os.Stat("/proc/sys/net/ipv6"); err == nil {
		d.NoIPv6 = true
	}
	return d
}

func (d *Docker) execCLI(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
	return runCLI(ctx, d.Binary, stdin, stdout, args...)
}

// CLIError is a failed engine command.
type CLIError struct {
	Args   []string
	Code   int
	Stderr string
}

func (e *CLIError) Error() string {
	return fmt.Sprintf("%s failed (%d): %s", strings.Join(e.Args[:min(2, len(e.Args))], " "), e.Code, e.Stderr)
}

func (d *Docker) out(ctx context.Context, args ...string) (string, error) {
	var buf bytes.Buffer
	err := d.CLI(ctx, nil, &buf, args...)
	return strings.TrimSpace(buf.String()), err
}

func labels(jobID string) []string {
	return []string{"--label", LabelManaged + "=true", "--label", LabelJob + "=" + jobID}
}

func (d *Docker) Name() string { return "docker" }

func (d *Docker) Ready(ctx context.Context) error {
	_, err := d.out(ctx, "version", "--format", "{{.Server.Version}}")
	return err
}

func (d *Docker) HasImage(ctx context.Context, ref string) bool {
	return d.CLI(ctx, nil, nil, "image", "inspect", "--format", "{{.Id}}", ref) == nil
}

func (d *Docker) PullImage(ctx context.Context, ref string) error {
	if err := checkImage(ref); err != nil {
		return err
	}
	return d.CLI(ctx, nil, nil, "pull", "--quiet", ref)
}

// InspectImage takes digests only from the repository the reference names: a reference can also be
// the ID of any image on the machine.
func (d *Docker) InspectImage(ctx context.Context, ref string) (Image, error) {
	out, err := d.out(ctx, "image", "inspect", "--format", "{{.Id}}\n{{range .RepoDigests}}{{println .}}{{end}}", ref)
	if err != nil {
		return Image{}, err
	}
	lines := strings.Fields(out)
	if len(lines) == 0 {
		return Image{}, fmt.Errorf("docker says nothing about image %s", ref)
	}
	img := Image{ID: lines[0]}
	for _, l := range lines[1:] {
		if _, digest, _ := strings.Cut(l, "@"); api.ImageRepository(l) == api.ImageRepository(ref) {
			img.Digests = append(img.Digests, digest)
		}
	}
	return img, nil
}

func (d *Docker) LoadImage(ctx context.Context, r io.Reader) error {
	return d.CLI(ctx, r, nil, "load", "--quiet")
}

// CreateNetwork picks a free /24 from the pool, starting at a position derived from the job ID.
func (d *Docker) CreateNetwork(ctx context.Context, job JobRef, internal bool) (Network, error) {
	if !d.Pool.Addr().Is4() || d.Pool.Bits() > 24 {
		return Network{}, fmt.Errorf("network pool %s must be IPv4 and at least /24", d.Pool)
	}
	count := 1 << (24 - d.Pool.Bits())
	h := fnv.New32a()
	h.Write([]byte(job.ID))
	start := int(h.Sum32()) % count
	name := "pcn-" + job.ID
	var lastErr error
	for i := 0; i < count; i++ {
		n := (start + i) % count
		subnet := nthSubnet(d.Pool, n)
		args := []string{"network", "create", "--driver", "bridge", "--ipv6=false", "--subnet", subnet.String(),
			"--opt", "com.docker.network.bridge.name=" + BridgePrefix + strconv.Itoa(n)}
		args = append(args, labels(job.ID)...)
		if internal {
			args = append(args, "--internal")
		}
		args = append(args, name)
		err := d.CLI(ctx, nil, nil, args...)
		if err == nil {
			return Network{Name: name, Subnet: subnet.String()}, nil
		}
		lastErr = err
		var ce *CLIError
		if !errors.As(err, &ce) || !strings.Contains(strings.ToLower(ce.Stderr), "overlap") {
			return Network{}, err
		}
	}
	return Network{}, fmt.Errorf("no free subnet in %s: %w", d.Pool, lastErr)
}

func nthSubnet(pool netip.Prefix, n int) netip.Prefix {
	a := pool.Masked().Addr().As4()
	base := uint32(a[0])<<24 | uint32(a[1])<<16 | uint32(a[2])<<8
	base += uint32(n) << 8
	return netip.PrefixFrom(netip.AddrFrom4([4]byte{byte(base >> 24), byte(base >> 16), byte(base >> 8), 0}), 24)
}

// firstToGo makes Linux end jobs before anything else when the whole device runs out of memory, and not the
// programs of the person who works on it.
var firstToGo = []string{"--oom-score-adj", "1000"}

// ServiceArgs builds the docker run arguments for a helper service.
func ServiceArgs(s ServiceSpec) []string {
	// Database images start as root to prepare their data directory and then drop to their own
	// user; these capabilities are all that needs. Everything else, NET_RAW included, is dropped.
	args := []string{"run", "--detach", "--name", s.container(), "--network", s.Network,
		"--network-alias", s.Name, "--security-opt", "no-new-privileges", "--cap-drop", "ALL",
		"--cap-add", "CHOWN", "--cap-add", "SETUID", "--cap-add", "SETGID", "--cap-add", "DAC_OVERRIDE", "--cap-add", "FOWNER",
		"--pids-limit", "4096", "--restart", "no"}
	args = append(args, firstToGo...)
	args = append(args, labels(s.JobID)...)
	if s.Memory > 0 {
		m := strconv.FormatInt(s.Memory, 10)
		args = append(args, "--memory", m, "--memory-swap", m)
	}
	cpus := s.CPUs
	if cpus <= 0 {
		cpus = 1
	}
	c := strconv.FormatFloat(cpus, 'f', -1, 64)
	args = append(args, "--cpus", c, "--label", LabelCPUs+"="+c)
	args = append(args, "--cpu-shares", shares(s.Preferred), "--label", LabelShares+"="+shares(s.Preferred))
	for _, t := range s.Tmpfs {
		args = append(args, "--tmpfs", t+":rw,noexec,nosuid,nodev")
	}
	for _, ip := range s.DNS {
		args = append(args, "--dns", ip)
	}
	if s.NoIPv6 {
		args = append(args, noIPv6Args...)
	}
	if s.EnvFile != "" {
		args = append(args, "--env-file", s.EnvFile)
	}
	args = append(args, s.Image)
	return append(args, s.Command...)
}

var noIPv6Args = []string{"--sysctl", "net.ipv6.conf.all.disable_ipv6=1", "--sysctl", "net.ipv6.conf.default.disable_ipv6=1"}

func (d *Docker) StartService(ctx context.Context, s ServiceSpec) (string, error) {
	if err := checkImage(s.Image); err != nil {
		return "", err
	}
	s.NoIPv6 = s.NoIPv6 || d.NoIPv6
	return d.out(ctx, ServiceArgs(s)...)
}

// checkImage keeps an image reference from being read as a docker flag.
func checkImage(ref string) error {
	if ref == "" || strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, " \t\n") {
		return fmt.Errorf("invalid image reference %q", ref)
	}
	return nil
}

func (d *Docker) Exec(ctx context.Context, id string, cmd []string) (int, error) {
	err := d.CLI(ctx, nil, nil, append([]string{"exec", id}, cmd...)...)
	var ce *CLIError
	if errors.As(err, &ce) {
		return ce.Code, nil
	}
	if err != nil {
		return -1, err
	}
	return 0, nil
}

// RunArgs builds the docker run arguments for the main container. It never adds privileged mode,
// host networking or host paths other than the given mounts.
func RunArgs(s RunSpec) []string {
	args := []string{"run", "--detach", "--name", s.container(), "--network", s.Network,
		"--security-opt", "no-new-privileges", "--cap-drop", "ALL", "--restart", "no", "--init"}
	args = append(args, firstToGo...)
	args = append(args, labels(s.JobID)...)
	if s.User != "" {
		args = append(args, "--user", s.User)
	}
	if s.WorkDir != "" {
		args = append(args, "--workdir", s.WorkDir)
	}
	if s.CPUs > 0 {
		args = append(args, "--cpus", strconv.FormatFloat(s.CPUs, 'f', -1, 64))
	}
	args = append(args, "--label", LabelCPUs+"="+strconv.FormatFloat(max(s.CPUs, 0), 'f', -1, 64))
	args = append(args, "--cpu-shares", shares(s.Preferred), "--label", LabelShares+"="+shares(s.Preferred))
	if s.Memory > 0 {
		m := strconv.FormatInt(s.Memory, 10)
		args = append(args, "--memory", m, "--memory-swap", m)
	}
	pids := s.Pids
	if pids <= 0 {
		pids = 4096
	}
	args = append(args, "--pids-limit", strconv.Itoa(pids), "--shm-size", strconv.FormatInt(shmSize(s.Memory), 10))
	if s.GPU {
		args = append(args, "--gpus", "all")
	}
	for _, t := range s.Tmpfs {
		args = append(args, "--tmpfs", t)
	}
	for _, m := range s.Mounts {
		spec := "type=bind,source=" + m.Source + ",target=" + m.Target
		if m.ReadOnly {
			spec += ",readonly"
		}
		args = append(args, "--mount", spec)
	}
	for _, ip := range s.DNS {
		args = append(args, "--dns", ip)
	}
	if s.NoIPv6 {
		args = append(args, noIPv6Args...)
	}
	if s.EnvFile != "" {
		args = append(args, "--env-file", s.EnvFile)
	}
	if s.Entrypoint != "" {
		args = append(args, "--entrypoint", s.Entrypoint)
	}
	args = append(args, s.Image)
	return append(args, s.Command...)
}

// shmSize gives browsers room in /dev/shm (Docker's 64 MB default makes Chromium crash): a quarter
// of the job's memory, between 64 MB and 2 GB. Only what is used counts against the memory limit.
func shmSize(memory int64) int64 {
	if memory <= 0 {
		return 1 << 30
	}
	return min(max(memory/4, 64<<20), 2<<30)
}

// Run starts the container detached, follows its logs and waits for it. Detaching first means a
// cancelled context can still kill the container instead of leaving it behind.
func (d *Docker) Run(ctx context.Context, s RunSpec, out io.Writer) (int, error) {
	if err := checkImage(s.Image); err != nil {
		return -1, err
	}
	s.NoIPv6 = s.NoIPv6 || d.NoIPv6
	id, err := d.out(ctx, RunArgs(s)...)
	if err != nil {
		return -1, err
	}
	logsDone := make(chan struct{})
	logCtx, stopLogs := context.WithCancel(context.WithoutCancel(ctx))
	defer stopLogs()
	go func() {
		defer close(logsDone)
		_ = d.CLI(logCtx, nil, Combined{out}, "logs", "--follow", id)
	}()
	waitCh := make(chan struct {
		code int
		err  error
	}, 1)
	go func() {
		code, err := d.out(context.WithoutCancel(ctx), "wait", id)
		n, perr := strconv.Atoi(code)
		if err == nil && perr != nil {
			err = perr
		}
		waitCh <- struct {
			code int
			err  error
		}{n, err}
	}()
	select {
	case r := <-waitCh:
		// Give the log follower a moment to drain the last lines.
		select {
		case <-logsDone:
		case <-time.After(5 * time.Second):
		}
		return r.code, r.err
	case <-ctx.Done():
		kctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = d.CLI(kctx, nil, nil, "kill", id)
		return -1, ctx.Err()
	}
}

func (d *Docker) remove(ctx context.Context, filter string) (int, error) {
	ids, err := d.out(ctx, "ps", "--all", "--quiet", "--filter", "label="+filter)
	if err != nil {
		return 0, err
	}
	n := 0
	if ids != "" {
		list := strings.Fields(ids)
		if err := d.CLI(ctx, nil, nil, append([]string{"rm", "--force", "--volumes"}, list...)...); err != nil {
			return 0, err
		}
		n += len(list)
	}
	nets, err := d.out(ctx, "network", "ls", "--quiet", "--filter", "label="+filter)
	if err != nil {
		return n, err
	}
	if nets != "" {
		list := strings.Fields(nets)
		if err := d.CLI(ctx, nil, nil, append([]string{"network", "rm"}, list...)...); err != nil {
			return n, err
		}
		n += len(list)
	}
	return n, nil
}

// Throttle implements Throttler with docker update. The CPU weight only matters against other
// containers, the CPU limit is what leaves cores to a game.
func (d *Docker) Throttle(ctx context.Context, jobID string, cpus float64) error {
	out, err := d.out(ctx, "ps", "--quiet", "--filter", "label="+LabelJob+"="+jobID, "--format", "{{.ID}} {{.Label \""+LabelCPUs+"\"}} {{.Label \""+LabelShares+"\"}}")
	if err != nil || out == "" {
		return err
	}
	var errs []error
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		own := 0.0
		if len(f) > 1 {
			own, _ = strconv.ParseFloat(f[1], 64)
		}
		limit, weight := own, strconv.Itoa(sharesNormal)
		if len(f) > 2 {
			weight = f[2]
		}
		if cpus > 0 {
			limit, weight = cpus, strconv.Itoa(sharesThrottled)
			if own > 0 && own < cpus {
				limit = own
			}
		}
		errs = append(errs, d.CLI(ctx, nil, nil, "update", "--cpus", strconv.FormatFloat(limit, 'f', -1, 64), "--cpu-shares", weight, f[0]))
	}
	return errors.Join(errs...)
}

func (d *Docker) RemoveJob(ctx context.Context, jobID string) error {
	_, err := d.remove(ctx, LabelJob+"="+jobID)
	return err
}

func (d *Docker) Sweep(ctx context.Context) (int, error) {
	return d.remove(ctx, LabelManaged+"=true")
}

func (d *Docker) ToolboxImages(ctx context.Context) ([]string, error) {
	out, err := d.out(ctx, "image", "ls", "--format", "{{.Repository}}:{{.Tag}}", "--filter", "reference=pcn-toolbox/*")
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Fields(out), nil
}

func (d *Docker) RemoveImage(ctx context.Context, ref string) error {
	return d.CLI(ctx, nil, nil, "image", "rm", ref)
}
