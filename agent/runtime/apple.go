package runtime

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
)

// Apple drives Apple's container tool on macOS. Every container is a small virtual machine with its
// own kernel, so containers share nothing with the Mac but the mounted folders. Network rules come
// from a pf anchor on the Mac (deploy/macos), which blocks Pool and Pool6 from private addresses.
type Apple struct {
	Binary string
	// Pool and Pool6 are the ranges job networks are cut from: one /24 and one /64 per job.
	Pool  netip.Prefix
	Pool6 netip.Prefix
	// TempDir holds image archives while they are loaded; the tool reads them from a file.
	TempDir string
	CLI     Executor
	// FirewallState is written by the pcn-isolation daemon and lists the job networks its rules
	// cover. A network is used only once its subnet appears there; empty skips the wait.
	FirewallState string
	FirewallWait  time.Duration
	// GateImage runs a small container that joins each job network first. The tool makes a
	// network's bridge on the Mac only when a virtual machine joins it, and the daemon can only
	// cover a bridge that exists, so the job itself starts after the gate. Pinned by digest.
	GateImage string
}

// NewApple returns an adapter using the container binary on PATH.
func NewApple(pool, pool6 netip.Prefix, tempDir string) *Apple {
	a := &Apple{Binary: "container", Pool: pool, Pool6: pool6, TempDir: tempDir}
	a.CLI = func(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
		return runCLI(ctx, a.Binary, stdin, stdout, args...)
	}
	return a
}

func (a *Apple) out(ctx context.Context, args ...string) (string, error) {
	var buf bytes.Buffer
	err := a.CLI(ctx, nil, &buf, args...)
	return strings.TrimSpace(buf.String()), err
}

func (a *Apple) Name() string { return "apple-container" }

func (a *Apple) Ready(ctx context.Context) error {
	_, err := a.out(ctx, "system", "status")
	return err
}

// Start registers and starts the tool's services for the signed-in user. The kernel option keeps the
// command from asking a question nobody can answer.
func (a *Apple) Start(ctx context.Context) error {
	_, err := a.out(ctx, "system", "start", "--enable-kernel-install")
	return err
}

func (a *Apple) HasImage(ctx context.Context, ref string) bool {
	return a.CLI(ctx, nil, nil, "image", "inspect", ref) == nil
}

func (a *Apple) PullImage(ctx context.Context, ref string) error {
	if err := checkImage(ref); err != nil {
		return err
	}
	return a.CLI(ctx, nil, nil, "image", "pull", "--progress", "none", ref)
}

func (a *Apple) InspectImage(ctx context.Context, ref string) (Image, error) {
	out, err := a.out(ctx, "image", "inspect", ref)
	if err != nil {
		return Image{}, err
	}
	digests, err := appleDigests(out)
	return Image{ID: ref, Digests: digests}, err
}

// appleDigests reads the digest of the image itself. Where it stands differs between tool versions. For
// an image that its registry has for one platform only, the tool makes up an index of its own; the
// registry knows such an image by the digest of its only variant.
func appleDigests(inspect string) ([]string, error) {
	type descriptor struct {
		Digest string `json:"digest"`
	}
	var images []struct {
		Index         descriptor `json:"index"`
		Descriptor    descriptor `json:"descriptor"`
		Configuration struct {
			Descriptor descriptor `json:"descriptor"`
		} `json:"configuration"`
		Variants []descriptor `json:"variants"`
	}
	if err := json.Unmarshal([]byte(inspect), &images); err != nil {
		return nil, err
	}
	for _, i := range images {
		if d := cmp.Or(i.Index.Digest, i.Descriptor.Digest, i.Configuration.Descriptor.Digest); d != "" {
			digests := []string{d}
			if len(i.Variants) == 1 && i.Variants[0].Digest != "" {
				digests = append(digests, i.Variants[0].Digest)
			}
			return digests, nil
		}
	}
	return nil, errors.New("no digest in the answer of container image inspect")
}

// LoadImage copies the archive to a private file first: the tool only loads from a path.
func (a *Apple) LoadImage(ctx context.Context, r io.Reader) error {
	f, err := os.CreateTemp(a.TempDir, "image-*.tar")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return a.CLI(ctx, nil, nil, "image", "load", "--input", f.Name())
}

// CreateNetwork picks a free /24 (and /64) from the pools, starting at a position derived from the
// job ID. An internal network is host-only; the pf anchor still keeps it away from the Mac itself.
func (a *Apple) CreateNetwork(ctx context.Context, job JobRef, internal bool) (Network, error) {
	if !a.Pool.Addr().Is4() || a.Pool.Bits() > 24 {
		return Network{}, fmt.Errorf("network pool %s must be IPv4 and at least /24", a.Pool)
	}
	if !a.Pool6.Addr().Is6() || a.Pool6.Bits() > 64 {
		return Network{}, fmt.Errorf("IPv6 network pool %s must be at least /64", a.Pool6)
	}
	count := 1 << (24 - a.Pool.Bits())
	h := fnv.New32a()
	h.Write([]byte(job.ID))
	start := int(h.Sum32()) % count
	name := "pcn-" + job.ID
	var lastErr error
	for i := 0; i < count && i < 64; i++ {
		n := (start + i) % count
		subnet := nthSubnet(a.Pool, n)
		args := []string{"network", "create", "--subnet", subnet.String(), "--subnet-v6", nthSubnet6(a.Pool6, n).String()}
		args = append(args, labels(job.ID)...)
		if internal {
			args = append(args, "--internal")
		}
		args = append(args, name)
		err := a.CLI(ctx, nil, nil, args...)
		if err == nil {
			err = a.openGate(ctx, job, name)
			if err == nil {
				err = a.waitFirewall(ctx, subnet)
			}
			if err != nil {
				cleanup := context.WithoutCancel(ctx)
				if a.gated() {
					a.CLI(cleanup, nil, nil, "delete", "--force", ContainerName(job, "gate"))
				}
				a.CLI(cleanup, nil, nil, "network", "delete", name)
				return Network{}, err
			}
			return Network{Name: name, Subnet: subnet.String()}, nil
		}
		lastErr = err
		var ce *CLIError
		if !errors.As(err, &ce) || !subnetTaken(ce.Stderr) {
			return Network{}, err
		}
	}
	return Network{}, fmt.Errorf("no free subnet in %s: %w", a.Pool, lastErr)
}

func (a *Apple) gated() bool { return a.GateImage != "" && a.FirewallState != "" }

// openGate starts the gate container on network. It only waits; it carries the job's labels, so
// removing the job removes it too.
func (a *Apple) openGate(ctx context.Context, job JobRef, network string) error {
	if !a.gated() {
		return nil
	}
	if !a.HasImage(ctx, a.GateImage) {
		if err := a.PullImage(ctx, a.GateImage); err != nil {
			return fmt.Errorf("pull gate image: %w", err)
		}
	}
	args := []string{"run", "--detach", "--name", ContainerName(job, "gate"), "--network", network, "--cpus", "1", "--memory", appleMemory(appleMinMemory)}
	args = append(args, labels(job.ID)...)
	args = append(args, a.GateImage, "sleep", "2147483647")
	if err := a.CLI(ctx, nil, nil, args...); err != nil {
		return fmt.Errorf("start gate container: %w", err)
	}
	return nil
}

// waitFirewall blocks until the isolation daemon reports rules for subnet.
func (a *Apple) waitFirewall(ctx context.Context, subnet netip.Prefix) error {
	if a.FirewallState == "" {
		return nil
	}
	wait := a.FirewallWait
	if wait <= 0 {
		wait = 15 * time.Second
	}
	deadline := time.Now().Add(wait)
	for {
		if b, err := os.ReadFile(a.FirewallState); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				if f := strings.Fields(line); len(f) == 2 && f[1] == subnet.String() {
					return nil
				}
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the isolation firewall did not cover job network %s within %s (is the pcn.isolation daemon running? see /var/log/pcn-isolation.log)", subnet, wait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func subnetTaken(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "overlap") || strings.Contains(m, "in use") || strings.Contains(m, "conflict")
}

// nthSubnet6 returns the n-th /64 of pool.
func nthSubnet6(pool netip.Prefix, n int) netip.Prefix {
	b := pool.Masked().Addr().As16()
	v := uint64(b[0])<<56 | uint64(b[1])<<48 | uint64(b[2])<<40 | uint64(b[3])<<32 |
		uint64(b[4])<<24 | uint64(b[5])<<16 | uint64(b[6])<<8 | uint64(b[7])
	v += uint64(n)
	for i := 0; i < 8; i++ {
		b[i] = byte(v >> (56 - 8*i))
	}
	for i := 8; i < 16; i++ {
		b[i] = 0
	}
	return netip.PrefixFrom(netip.AddrFrom16(b), 64)
}

// appleMinMemory is the least the tool gives a virtual machine; it refuses smaller limits.
const appleMinMemory = 200 << 20

// appleMemory converts bytes to the tool's MiB notation, rounding up, and raises a limit below
// the tool's minimum to it.
func appleMemory(b int64) string {
	b = max(b, appleMinMemory)
	return strconv.FormatInt((b+(1<<20)-1)>>20, 10) + "M"
}

// appleCPUs rounds up: each container is a VM with whole virtual CPUs.
func appleCPUs(c float64) string {
	return strconv.Itoa(max(1, int(math.Ceil(c))))
}

// AppleServiceArgs builds the arguments for a helper service.
func AppleServiceArgs(s ServiceSpec) []string {
	args := []string{"run", "--detach", "--name", s.container(),
		"--network", s.Network, "--cap-drop", "NET_RAW", "--cpus", appleCPUs(max(s.CPUs, 1))}
	args = append(args, labels(s.JobID)...)
	if s.Memory > 0 {
		args = append(args, "--memory", appleMemory(s.Memory))
	}
	for _, t := range s.Tmpfs {
		args = append(args, "--tmpfs", t)
	}
	for _, ip := range s.DNS {
		args = append(args, "--dns", ip)
	}
	if s.EnvFile != "" {
		args = append(args, "--env-file", s.EnvFile)
	}
	args = append(args, s.Image)
	return append(args, s.Command...)
}

func (a *Apple) StartService(ctx context.Context, s ServiceSpec) (string, error) {
	if err := checkImage(s.Image); err != nil {
		return "", err
	}
	if _, err := a.out(ctx, AppleServiceArgs(s)...); err != nil {
		return "", err
	}
	return s.container(), nil
}

// Address reads the address the tool gave a container. The tool's own names are no way to a service:
// an alias needs at least two parts, must be unique among all containers of the Mac, and is answered
// by the Mac itself, which the isolation keeps from the job.
func (a *Apple) Address(ctx context.Context, id, network string) (netip.Addr, error) {
	out, err := a.out(ctx, "inspect", id)
	if err != nil {
		return netip.Addr{}, err
	}
	var found []struct {
		Status struct {
			Networks []struct {
				Network     string `json:"network"`
				IPv4Address string `json:"ipv4Address"`
			} `json:"networks"`
		} `json:"status"`
	}
	if err := json.Unmarshal([]byte(out), &found); err != nil {
		return netip.Addr{}, fmt.Errorf("container inspect %s: %w", id, err)
	}
	for _, c := range found {
		for _, n := range c.Status.Networks {
			if n.Network != network {
				continue
			}
			p, err := netip.ParsePrefix(n.IPv4Address)
			if err != nil {
				return netip.Addr{}, fmt.Errorf("container inspect %s: %w", id, err)
			}
			return p.Addr(), nil
		}
	}
	return netip.Addr{}, fmt.Errorf("container %s has no address in %s", id, network)
}

func (a *Apple) Exec(ctx context.Context, id string, cmd []string) (int, error) {
	err := a.CLI(ctx, nil, nil, append([]string{"exec", id}, cmd...)...)
	var ce *CLIError
	if errors.As(err, &ce) {
		return ce.Code, nil
	}
	if err != nil {
		return -1, err
	}
	return 0, nil
}

// AppleRunArgs builds the arguments for the main container. The virtual machine always gets explicit
// CPU and memory limits, because the tool's defaults would otherwise apply.
func AppleRunArgs(s RunSpec) []string {
	args := []string{"run", "--name", s.container(), "--network", s.Network,
		"--cap-drop", "ALL", "--init"}
	args = append(args, labels(s.JobID)...)
	if s.User != "" {
		args = append(args, "--user", s.User)
	}
	if s.WorkDir != "" {
		args = append(args, "--workdir", s.WorkDir)
	}
	cpus := s.CPUs
	if cpus <= 0 {
		cpus = 1
	}
	args = append(args, "--cpus", appleCPUs(cpus))
	mem := s.Memory
	if mem <= 0 {
		mem = 1 << 30
	}
	args = append(args, "--memory", appleMemory(mem))
	pids := s.Pids
	if pids <= 0 {
		pids = 4096
	}
	args = append(args, "--ulimit", "nproc="+strconv.Itoa(pids))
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
	if s.EnvFile != "" {
		args = append(args, "--env-file", s.EnvFile)
	}
	if s.Entrypoint != "" {
		args = append(args, "--entrypoint", s.Entrypoint)
	}
	args = append(args, s.Image)
	return append(args, s.Command...)
}

// Run runs the container in the foreground, so the tool's exit code is the job's. When ctx ends the
// container is killed by name; the tool process is left to notice on its own.
func (a *Apple) Run(ctx context.Context, s RunSpec, out io.Writer) (int, error) {
	if err := checkImage(s.Image); err != nil {
		return -1, err
	}
	if s.GPU {
		return -1, errors.New("GPU jobs are not supported with Apple container")
	}
	name := s.container()
	done := make(chan error, 1)
	go func() { done <- a.CLI(context.WithoutCancel(ctx), nil, Combined{out}, AppleRunArgs(s)...) }()
	select {
	case err := <-done:
		var ce *CLIError
		if errors.As(err, &ce) {
			return ce.Code, nil
		}
		if err != nil {
			return -1, err
		}
		return 0, nil
	case <-ctx.Done():
		kctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = a.CLI(kctx, nil, nil, "kill", name)
		select {
		case <-done:
		case <-kctx.Done():
		}
		return -1, ctx.Err()
	}
}

// managed lists what pcn created for one job, or for every job when jobID is empty. A container
// counts only when its configuration carries the pcn label, so nothing else is ever deleted.
func (a *Apple) managed(ctx context.Context, jobID string) (containers, networks []string, err error) {
	ownContainer := func(name string) bool { return strings.HasPrefix(name, "pcn-") }
	ownNetwork := ownContainer
	if jobID != "" {
		ownContainer = func(name string) bool { return ofJob(name, jobID) }
		ownNetwork = func(name string) bool { return name == "pcn-"+jobID }
	}
	ids, err := a.out(ctx, "list", "--all", "--quiet")
	if err != nil {
		return nil, nil, err
	}
	for _, id := range strings.Fields(ids) {
		if !ownContainer(id) {
			continue
		}
		info, err := a.out(ctx, "inspect", id)
		if err != nil || !hasManagedLabel(info) {
			continue
		}
		containers = append(containers, id)
	}
	nets, err := a.out(ctx, "network", "list", "--quiet")
	if err != nil {
		return containers, nil, err
	}
	for _, n := range strings.Fields(nets) {
		if ownNetwork(n) {
			networks = append(networks, n)
		}
	}
	return containers, networks, nil
}

// hasManagedLabel looks for the pcn label anywhere in the inspect output, without depending on the
// exact layout, which differs between tool versions.
func hasManagedLabel(inspect string) bool {
	var v any
	if json.Unmarshal([]byte(inspect), &v) != nil {
		return false
	}
	var walk func(any) bool
	walk = func(v any) bool {
		switch t := v.(type) {
		case map[string]any:
			if s, ok := t[LabelManaged].(string); ok && s == "true" {
				return true
			}
			for _, c := range t {
				if walk(c) {
					return true
				}
			}
		case []any:
			for _, c := range t {
				if walk(c) {
					return true
				}
			}
		}
		return false
	}
	return walk(v)
}

func (a *Apple) remove(ctx context.Context, jobID string) (int, error) {
	containers, networks, err := a.managed(ctx, jobID)
	n := 0
	if len(containers) > 0 {
		if derr := a.CLI(ctx, nil, nil, append([]string{"delete", "--force"}, containers...)...); derr != nil {
			return 0, derr
		}
		n += len(containers)
	}
	if err != nil {
		return n, err
	}
	if len(networks) > 0 {
		if derr := a.CLI(ctx, nil, nil, append([]string{"network", "delete"}, networks...)...); derr != nil {
			return n, derr
		}
		n += len(networks)
	}
	return n, nil
}

func (a *Apple) RemoveJob(ctx context.Context, jobID string) error {
	if jobID == "" {
		return errors.New("empty job ID")
	}
	_, err := a.remove(ctx, jobID)
	return err
}

func (a *Apple) Sweep(ctx context.Context) (int, error) {
	return a.remove(ctx, "")
}

func (a *Apple) ToolboxImages(ctx context.Context) ([]string, error) {
	out, err := a.out(ctx, "image", "list", "--quiet")
	if err != nil {
		return nil, err
	}
	var refs []string
	for _, r := range strings.Fields(out) {
		r = strings.TrimPrefix(r, "docker.io/")
		if strings.HasPrefix(r, "pcn-toolbox/") {
			refs = append(refs, r)
		}
	}
	return refs, nil
}

func (a *Apple) RemoveImage(ctx context.Context, ref string) error {
	return a.CLI(ctx, nil, nil, "image", "delete", ref)
}
