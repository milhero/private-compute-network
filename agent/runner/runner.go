// Package runner executes one leased job: it unpacks the snapshot, prepares the toolbox image, the
// job network and helper services, runs the main container, collects outputs and always cleans up.
package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/milhero/private-compute-network/agent/cache"
	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/fsutil"
	"github.com/milhero/private-compute-network/internal/redact"
	"github.com/milhero/private-compute-network/internal/snapshot"
)

// Paths inside the job container.
const (
	WorkDir    = "/work"
	CacheDir   = "/cache"
	SecretsDir = "/run/secrets"
	HomeDir    = "/tmp/home"
)

// ExitTimeout is reported when a job runs past its timeout, like timeout(1) does.
const ExitTimeout = 124

// killed is the exit code of a program that was stopped by force, as the system does when memory runs out.
const killed = 137

var jobIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// Runner runs jobs on one device.
type Runner struct {
	RT      runtime.Runtime
	Cache   *cache.Cache
	JobsDir string
	// User is the uid:gid jobs run as, so files in the job directory stay owned by the agent.
	User string
	// DNS replaces the engine's resolvers in job and service containers.
	DNS []string
	// Registries are the hosts public images may be pulled from; empty means api.DefaultRegistries.
	Registries []string
	// PublicDigest asks a registry, without a login, for the digest of an image. Tests replace it.
	PublicDigest func(ctx context.Context, ref string) (string, error)
	// ImageLog is a file with the images pcn fetched and when they were last used; empty: remember
	// none, so none is refreshed or deleted.
	ImageLog string
	// MaxSnapshot and MaxResult bound unpacked snapshots and collected outputs.
	MaxSnapshot int64
	MaxResult   int64
	Log         *slog.Logger

	isolated  atomic.Bool
	gpu       atomic.Bool
	imageMu   sync.Mutex
	imageLock map[string]*sync.Mutex
	imageUse  map[string]int
}

// SetGPU says whether this device may pass its GPU to jobs. Video jobs then get it without asking,
// so they can encode in hardware here and in software elsewhere.
func (r *Runner) SetGPU(on bool) { r.gpu.Store(on) }

// UsesGPU reports whether a job gets the device's GPU.
func (r *Runner) UsesGPU(spec api.JobSpec) bool {
	return spec.Resources.GPU || (r.gpu.Load() && spec.Kind == api.KindVideo)
}

// SetIsolated records the result of the last isolation check.
func (r *Runner) SetIsolated(v bool) { r.isolated.Store(v) }

// Isolated reports whether jobs with internet access may run here.
func (r *Runner) Isolated() bool { return r.isolated.Load() }

// Job is everything needed to run one lease.
type Job struct {
	Lease    api.Lease
	Snapshot io.Reader
	// Toolbox opens the zstd-compressed image archive of Lease.Toolbox when the image is missing.
	Toolbox func(ctx context.Context) (io.ReadCloser, error)
	// Logs receives the job's output (already redacted) and status lines from pcn.
	Logs io.Writer
}

// Result is the outcome of a run. Outputs, when set, is an archive the caller uploads and deletes.
type Result struct {
	State    api.JobState
	ExitCode *int
	Error    string
	Outputs  string
	Timings  api.Timings
	// NoToolbox: the device has no way to get the job's toolbox; another one may.
	NoToolbox bool
	// ImageDigest says which image a job with a public image ran in.
	ImageDigest string
	// ServiceDigests is the same for its services, by name.
	ServiceDigests map[string]string
}

// imageShell runs a job's command in an image pcn knows nothing about: with bash where there is one,
// else with sh, and with the programs that pip installs for a user who is not root.
const imageShell = `export PATH="$HOME/.local/bin:$PATH"
if command -v bash >/dev/null 2>&1; then exec bash --noprofile --norc -eo pipefail -c "$1"; fi
exec sh -ec "$1"`

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// Run executes the job. It never returns without removing the job's containers, network and
// directory, also when ctx is cancelled or something panics.
func (r *Runner) Run(ctx context.Context, j Job) (res Result) {
	job := j.Lease.Job
	spec := job.Spec
	if !jobIDPattern.MatchString(job.ID) {
		return Result{State: api.JobFailed, Error: fmt.Sprintf("invalid job id %q", job.ID)}
	}
	dir := filepath.Join(r.JobsDir, job.ID)
	work := filepath.Join(dir, "work")

	red := redact.New(j.Lease.Secrets).Writer(j.Logs)
	logs := &lineTracker{w: red, close: red.Close}
	status := func(format string, a ...any) {
		// pcn's own lines start on a line of their own, also after output without a last newline.
		logs.newline()
		fmt.Fprintf(logs, "[pcn] "+format+"\n", a...)
	}

	defer func() {
		if p := recover(); p != nil {
			res = Result{State: api.JobFailed, Error: fmt.Sprintf("agent panic: %v", p), Timings: res.Timings}
		}
		cctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := r.RT.RemoveJob(cctx, job.ID); err != nil {
			r.logger().Error("cleanup containers", "job", job.ID, "err", err)
		}
		if err := fsutil.RemoveAll(dir); err != nil {
			r.logger().Error("cleanup job dir", "job", job.ID, "err", err)
		}
		logs.Close()
	}()

	fail := func(err error) Result {
		if ctx.Err() != nil {
			res.State = api.JobCancelled
			status("cancelled")
			return res
		}
		res.State = api.JobFailed
		res.Error = err.Error()
		status("error: %s", res.Error)
		return res
	}

	_ = fsutil.RemoveAll(dir)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return fail(err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fail(err)
	}

	// Fetch: unpacking streams the snapshot from the hub.
	t0 := time.Now()
	cr := &countingReader{r: j.Snapshot}
	if err := snapshot.Extract(cr, work, r.maxSnapshot()); err != nil {
		return fail(fmt.Errorf("unpack snapshot: %w", err))
	}
	res.Timings.Snapshot = api.Bytes(cr.n)
	res.Timings.Fetch = api.Duration(time.Since(t0))

	// Prepare: image, network, services, environment.
	t1 := time.Now()
	if spec.Network != api.NetworkNone && !r.Isolated() {
		return fail(errors.New("this device has no verified network isolation, so only jobs with network: none may run here"))
	}
	image, public := r.jobImage(ctx, j.Lease)
	entrypoint, command := "", []string{"bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", spec.Run}
	if spec.Image != "" {
		entrypoint, command = "sh", []string{"-c", imageShell, "sh", spec.Run}
	}
	needs := map[string]bool{image: true}
	for _, svc := range spec.Services {
		needs[svc.Image] = true
	}
	for ref := range needs {
		defer r.holdImage(ref)()
	}
	imageID, digest, err := r.ensureImage(ctx, j, image, public, status)
	if err != nil {
		res.NoToolbox = errors.As(err, new(noToolbox))
		return fail(err)
	}
	res.ImageDigest = digest
	netw, err := r.RT.CreateNetwork(ctx, runtime.JobRef{ID: job.ID, Project: spec.Project, Name: spec.Label()}, spec.Network == api.NetworkNone)
	if err != nil {
		return fail(fmt.Errorf("create network: %w", err))
	}
	var hosts map[string]netip.Addr
	if res.ServiceDigests, hosts, err = r.startServices(ctx, job, dir, netw.Name, status); err != nil {
		return fail(err)
	}
	// /tmp is a folder of the job on disk, not memory: programs that check free space there see
	// the device's disk, and large temporary files do not count against the job's memory.
	tmp := filepath.Join(dir, "tmp")
	if err := os.MkdirAll(filepath.Join(tmp, "home"), 0o755); err != nil {
		return fail(err)
	}
	if err := os.Chmod(tmp, 0o777|os.ModeSticky); err != nil {
		return fail(err)
	}
	mounts := []runtime.Mount{{Source: work, Target: WorkDir}, {Source: tmp, Target: "/tmp"}}
	if len(hosts) > 0 {
		self := runtime.ContainerName(runtime.JobRef{ID: job.ID, Project: spec.Project, Name: spec.Label()}, "")
		path, err := writeHosts(dir, self, hosts)
		if err != nil {
			return fail(err)
		}
		mounts = append(mounts, runtime.Mount{Source: path, Target: "/etc/hosts", ReadOnly: true})
	}
	env := map[string]string{}
	if spec.TimeZone != "" {
		env["TZ"] = spec.TimeZone
	}
	for k, v := range spec.Env {
		env[k] = v
	}
	bucket := spec.Project
	if bucket == "" {
		bucket = "unnamed"
	}
	for _, kind := range spec.Cache {
		path, release, err := r.Cache.Acquire(kind, bucket)
		if err != nil {
			return fail(err)
		}
		defer release()
		target := CacheDir + "/" + kind
		mounts = append(mounts, runtime.Mount{Source: path, Target: target})
		for k, v := range cacheEnv(kind, target) {
			env[k] = v
		}
	}
	if len(j.Lease.Secrets) > 0 {
		sdir := filepath.Join(dir, "secrets")
		if err := writeSecrets(sdir, j.Lease.Secrets, env); err != nil {
			return fail(err)
		}
		mounts = append(mounts, runtime.Mount{Source: sdir, Target: SecretsDir, ReadOnly: true})
	}
	if r.User != "" {
		// The job's numeric uid gets a name, so programs that look it up (Python's pwd and
		// getpass, ssh, some build tools) work. The files replace the image's for this container.
		pw, gr, err := writeUserFiles(dir, r.User)
		if err != nil {
			return fail(err)
		}
		mounts = append(mounts, runtime.Mount{Source: pw, Target: "/etc/passwd", ReadOnly: true},
			runtime.Mount{Source: gr, Target: "/etc/group", ReadOnly: true})
	}
	env["CI"] = "true"
	env["HOME"] = HomeDir
	env["PCN"] = "1"
	env["PCN_JOB_ID"] = job.ID
	env["PCN_PROJECT"] = spec.Project
	env["PCN_JOB"] = spec.Name
	env["PCN_ATTEMPT"] = fmt.Sprint(job.Attempt)
	if c := spec.Resources.CPUs; c > 0 {
		env["PCN_CPUS"] = fmt.Sprint(max(1, int(c)))
	}
	if spec.Shards > 1 {
		env["PCN_SHARD"] = fmt.Sprint(spec.Shard)
		env["PCN_SHARDS"] = fmt.Sprint(spec.Shards)
	}
	envFile := filepath.Join(dir, "env")
	if err := writeEnvFile(envFile, env); err != nil {
		return fail(err)
	}
	res.Timings.Prepare = api.Duration(time.Since(t1))

	// Run.
	t2 := time.Now()
	runCtx, cancel := context.WithTimeout(ctx, spec.Timeout.D())
	defer cancel()
	status("running on %s (attempt %d)", r.RT.Name(), job.Attempt)
	code, runErr := r.RT.Run(runCtx, runtime.RunSpec{
		JobID:      job.ID,
		Project:    spec.Project,
		Job:        spec.Label(),
		Image:      imageID,
		Entrypoint: entrypoint,
		Command:    command,
		WorkDir:    WorkDir,
		EnvFile:    envFile,
		Mounts:     mounts,
		User:       r.User,
		CPUs:       spec.Resources.CPUs,
		Preferred:  job.Placement.Preferred(),
		Memory:     int64(spec.Resources.Memory),
		GPU:        r.UsesGPU(spec),
		Network:    netw.Name,
		DNS:        r.DNS,
	}, logs)
	res.Timings.Run = api.Duration(time.Since(t2))

	switch {
	case ctx.Err() != nil:
		res.State = api.JobCancelled
		status("cancelled")
		return res
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		c := ExitTimeout
		res.State, res.ExitCode = api.JobTimedOut, &c
		status("timed out after %s", spec.Timeout.D())
	case runErr != nil:
		return fail(fmt.Errorf("run: %w", runErr))
	default:
		c := code
		res.ExitCode = &c
		res.State = api.JobSucceeded
		if code != 0 {
			res.State = api.JobFailed
		}
		status("exit code %d", code)
		if code == killed {
			res.Error = fmt.Sprintf("killed, most likely because it needed more than the %s it may use on this device, or because the device itself ran out of memory", spec.Resources.Memory.Human())
			status("%s", res.Error)
		}
	}

	// Collect outputs, also after failures: the test report is most useful then.
	t3 := time.Now()
	paths := append(append([]string{}, spec.Outputs.Reports...), spec.Outputs.Artifacts...)
	if len(paths) > 0 {
		out := filepath.Join(r.JobsDir, job.ID+".result.tar.zst")
		if err := r.collect(work, paths, out, status); err != nil {
			status("collecting outputs failed: %v", err)
			_ = os.Remove(out)
			// Without its outputs a successful run is no success: a deploy would use old files.
			if res.State == api.JobSucceeded {
				res.State, res.Error = api.JobFailed, "collecting outputs: "+err.Error()
			}
		} else {
			res.Outputs = out
			if fi, err := os.Stat(out); err == nil {
				res.Timings.Result = api.Bytes(fi.Size())
			}
		}
	}
	res.Timings.Collect = api.Duration(time.Since(t3))
	return res
}

func (r *Runner) logger() *slog.Logger {
	if r.Log != nil {
		return r.Log
	}
	return slog.Default()
}

func (r *Runner) maxSnapshot() int64 {
	if r.MaxSnapshot > 0 {
		return r.MaxSnapshot
	}
	return snapshot.DefaultMaxBytes
}

func (r *Runner) maxResult() int64 {
	if r.MaxResult > 0 {
		return r.MaxResult
	}
	return 1 << 30
}

func (r *Runner) collect(work string, paths []string, out string, status func(string, ...any)) error {
	f, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	missing, err := snapshot.Pack(work, paths, f, r.maxResult())
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	for _, m := range missing {
		status("output %s not found", m)
	}
	return err
}

// jobImage is the image a job runs in and whether it comes from a public registry: the job's own, or
// the released toolbox when neither the hub nor this device has one.
func (r *Runner) jobImage(ctx context.Context, l api.Lease) (ref string, public bool) {
	if l.Job.Spec.Image != "" {
		return l.Job.Spec.Image, true
	}
	ref = l.Toolbox.Image()
	if l.Toolbox.Blob == "" && !r.RT.HasImage(ctx, ref) {
		if released, ok := api.PublicToolbox(l.Toolbox.Name); ok {
			return released, true
		}
	}
	return ref, false
}

// noToolbox is the error of a job whose toolbox this device cannot get.
type noToolbox struct{ error }

func (r *Runner) ensureImage(ctx context.Context, j Job, ref string, public bool, status func(string, ...any)) (id, digest string, err error) {
	if !public {
		return ref, "", r.ensureToolbox(ctx, j, ref, status)
	}
	id, digest, err = r.ensurePublic(ctx, ref, status)
	if err != nil && j.Lease.Job.Spec.Image == "" {
		return "", "", noToolbox{fmt.Errorf("this network has no %s toolbox for %s and the released one is out of reach: %w", j.Lease.Toolbox.Name, j.Lease.Toolbox.Arch, err)}
	}
	return id, digest, err
}

// ensureToolbox loads the toolbox image once per device, also when several jobs need it at once.
func (r *Runner) ensureToolbox(ctx context.Context, j Job, ref string, status func(string, ...any)) error {
	mu := r.imageMutex(ref)
	mu.Lock()
	defer mu.Unlock()
	if j.Lease.Toolbox.Blob != "" {
		// The hub has it, so it may be deleted here once no job needs it.
		defer r.noteImages(func(m map[string]imageNote) { m[ref] = imageNote{Own: true, Used: time.Now()} })
	}
	if r.RT.HasImage(ctx, ref) {
		return nil
	}
	if j.Lease.Toolbox.Blob == "" || j.Toolbox == nil {
		return noToolbox{fmt.Errorf("toolbox %s is not published for %s (pcn toolbox publish); a job can also name a public image, such as image: node:22", j.Lease.Toolbox.Name, j.Lease.Toolbox.Arch)}
	}
	status("loading toolbox %s", ref)
	rc, err := j.Toolbox(ctx)
	if err != nil {
		return fmt.Errorf("download toolbox: %w", err)
	}
	defer rc.Close()
	// Keep the compressed archive on disk: it is read once to check its names, then loaded.
	f, err := os.CreateTemp(r.JobsDir, "toolbox-*.tar.zst")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := io.Copy(f, rc); err != nil {
		return fmt.Errorf("download toolbox: %w", err)
	}
	decompressed := func() (*zstd.Decoder, error) {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		return zstd.NewReader(f)
	}
	zr, err := decompressed()
	if err != nil {
		return err
	}
	err = checkImageArchive(zr, ref)
	zr.Close()
	if err != nil {
		return err
	}
	if zr, err = decompressed(); err != nil {
		return err
	}
	defer zr.Close()
	if err := r.RT.LoadImage(ctx, zr); err != nil {
		return fmt.Errorf("load toolbox: %w", err)
	}
	if !r.RT.HasImage(ctx, ref) {
		return fmt.Errorf("toolbox archive did not contain %s", ref)
	}
	return nil
}

// defaultServiceCPUs applies to a service that asks for nothing.
const defaultServiceCPUs = 1

// JobLimits is what a job may use at most: its own limits and those of its services.
func JobLimits(spec api.JobSpec) (cpus float64, memory api.Bytes) {
	cpus = spec.Resources.CPUs
	for _, svc := range spec.Services {
		if svc.CPUs > 0 {
			cpus += svc.CPUs
		} else {
			cpus += defaultServiceCPUs
		}
	}
	return cpus, spec.Resources.Memory + spec.ServiceMemory()
}

// startServices starts the services one after the other and returns the digests of their images and,
// where the engine gives services no names, their addresses.
func (r *Runner) startServices(ctx context.Context, job api.Job, dir, network string, status func(string, ...any)) (map[string]string, map[string]netip.Addr, error) {
	spec := job.Spec
	digests := map[string]string{}
	hosts := map[string]netip.Addr{}
	names := make([]string, 0, len(spec.Services))
	for n := range spec.Services {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		svc := spec.Services[name]
		imageID, digest, err := r.ensurePublic(ctx, svc.Image, status)
		if err != nil {
			return nil, nil, fmt.Errorf("service %s: %w", name, err)
		}
		digests[name] = digest
		envFile := ""
		if len(svc.Env) > 0 {
			envFile = filepath.Join(dir, "svc-"+name+".env")
			if err := writeEnvFile(envFile, svc.Env); err != nil {
				return nil, nil, err
			}
		}
		mem := int64(svc.Memory)
		if mem <= 0 {
			mem = int64(api.DefaultServiceMemory)
		}
		id, err := r.RT.StartService(ctx, runtime.ServiceSpec{JobID: job.ID, Project: spec.Project, Job: spec.Label(), Name: name, Image: imageID, Command: svc.Command,
			EnvFile: envFile, Tmpfs: svc.Tmpfs, Memory: mem, CPUs: svc.CPUs, Preferred: job.Placement.Preferred(), Network: network, DNS: r.DNS})
		if err != nil {
			return nil, nil, fmt.Errorf("service %s: %w", name, err)
		}
		if a, ok := r.RT.(runtime.Addresser); ok {
			if hosts[name], err = a.Address(ctx, id, network); err != nil {
				return nil, nil, fmt.Errorf("service %s: %w", name, err)
			}
		}
		if svc.Ready == "" {
			continue
		}
		timeout := svc.ReadyTimeout.D()
		if timeout <= 0 {
			timeout = time.Minute
		}
		start := time.Now()
		for {
			code, err := r.RT.Exec(ctx, id, []string{"sh", "-c", svc.Ready})
			if err != nil {
				return nil, nil, fmt.Errorf("service %s: readiness check: %w", name, err)
			}
			if code == 0 {
				status("service %s ready after %s", name, time.Since(start).Round(100*time.Millisecond))
				break
			}
			if time.Since(start) > timeout {
				return nil, nil, fmt.Errorf("service %s not ready after %s", name, timeout)
			}
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-time.After(time.Second):
			}
		}
	}
	return digests, hosts, nil
}

// cacheEnv points the usual tools at the mounted cache directory.
func cacheEnv(kind, dir string) map[string]string {
	switch kind {
	case "pnpm":
		return map[string]string{"npm_config_store_dir": dir, "pnpm_config_store_dir": dir}
	case "npm":
		return map[string]string{"npm_config_cache": dir}
	case "maven":
		return map[string]string{"MAVEN_OPTS": "-Dmaven.repo.local=" + dir}
	case "gradle":
		return map[string]string{"GRADLE_USER_HOME": dir}
	case "pip":
		return map[string]string{"PIP_CACHE_DIR": dir}
	case "uv":
		// Pythons that uv downloads are kept too, so a job pinned to another Python version than
		// the toolbox's fetches it once per device.
		return map[string]string{"UV_CACHE_DIR": dir + "/cache", "UV_PYTHON_INSTALL_DIR": dir + "/python"}
	case "go":
		return map[string]string{"GOMODCACHE": dir + "/mod", "GOCACHE": dir + "/build"}
	case "playwright":
		return map[string]string{"PLAYWRIGHT_BROWSERS_PATH": dir}
	case "yarn":
		return map[string]string{"YARN_CACHE_FOLDER": dir + "/classic", "YARN_GLOBAL_FOLDER": dir + "/berry"}
	case "bun":
		return map[string]string{"BUN_INSTALL_CACHE_DIR": dir}
	case "cargo":
		return map[string]string{"CARGO_HOME": dir}
	case "nuget":
		return map[string]string{"NUGET_PACKAGES": dir}
	}
	return nil
}

// writeHosts makes the hosts file of a job whose engine gives its services no names. The file is alone
// in its folder: Apple container shares the whole folder of a mounted file with the virtual machine.
func writeHosts(dir, self string, services map[string]netip.Addr) (string, error) {
	var b strings.Builder
	b.WriteString("127.0.0.1 localhost\n127.0.1.1 " + self + "\n")
	for _, name := range slices.Sorted(maps.Keys(services)) {
		b.WriteString(services[name].String() + " " + name + "\n")
	}
	folder := filepath.Join(dir, "hosts")
	if err := os.Mkdir(folder, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(folder, "hosts")
	return path, os.WriteFile(path, []byte(b.String()), 0o644)
}

// writeUserFiles writes passwd and group files with root, nobody and the job user ("uid:gid").
func writeUserFiles(dir, user string) (passwd, group string, err error) {
	uid, gid, ok := strings.Cut(user, ":")
	if !ok {
		gid = uid
	}
	var pw, gr strings.Builder
	for _, line := range strings.Split(strings.TrimSpace(systemPasswd), "\n") {
		if f := strings.Split(line, ":"); f[2] != uid && f[0] != "nobody" {
			pw.WriteString(line + "\n")
		}
	}
	pw.WriteString("job:x:" + uid + ":" + gid + ":pcn job:" + HomeDir + ":/bin/bash\n")
	pw.WriteString("nobody:x:65534:65534:nobody:/nonexistent:/usr/sbin/nologin\n")
	for _, line := range strings.Split(strings.TrimSpace(systemGroup), "\n") {
		if f := strings.Split(line, ":"); f[2] != gid && f[0] != "nogroup" {
			gr.WriteString(line + "\n")
		}
	}
	gr.WriteString("job:x:" + gid + ":\nnogroup:x:65534:\n")
	passwd, group = filepath.Join(dir, "passwd"), filepath.Join(dir, "group")
	if err := os.WriteFile(passwd, []byte(pw.String()), 0o644); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(group, []byte(gr.String()), 0o644); err != nil {
		return "", "", err
	}
	return passwd, group, nil
}

// The system accounts and groups of a Debian image (base-passwd), which scripts may name, for
// example to grant www-data or daemon access. An entry whose id the job's own user or group has
// gives way to it.
const systemPasswd = `
root:x:0:0:root:/root:/bin/bash
daemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin
bin:x:2:2:bin:/bin:/usr/sbin/nologin
sys:x:3:3:sys:/dev:/usr/sbin/nologin
sync:x:4:65534:sync:/bin:/bin/sync
games:x:5:60:games:/usr/games:/usr/sbin/nologin
man:x:6:12:man:/var/cache/man:/usr/sbin/nologin
lp:x:7:7:lp:/var/spool/lpd:/usr/sbin/nologin
mail:x:8:8:mail:/var/mail:/usr/sbin/nologin
news:x:9:9:news:/var/spool/news:/usr/sbin/nologin
uucp:x:10:10:uucp:/var/spool/uucp:/usr/sbin/nologin
proxy:x:13:13:proxy:/bin:/usr/sbin/nologin
www-data:x:33:33:www-data:/var/www:/usr/sbin/nologin
backup:x:34:34:backup:/var/backups:/usr/sbin/nologin
list:x:38:38:Mailing List Manager:/var/list:/usr/sbin/nologin
irc:x:39:39:ircd:/run/ircd:/usr/sbin/nologin
_apt:x:42:65534::/nonexistent:/usr/sbin/nologin
`

const systemGroup = `
root:x:0:
daemon:x:1:
bin:x:2:
sys:x:3:
adm:x:4:
tty:x:5:
disk:x:6:
lp:x:7:
mail:x:8:
news:x:9:
uucp:x:10:
man:x:12:
proxy:x:13:
kmem:x:15:
dialout:x:20:
fax:x:21:
voice:x:22:
cdrom:x:24:
floppy:x:25:
tape:x:26:
sudo:x:27:
audio:x:29:
dip:x:30:
www-data:x:33:
backup:x:34:
operator:x:37:
list:x:38:
irc:x:39:
src:x:40:
shadow:x:42:
utmp:x:43:
video:x:44:
sasl:x:45:
plugdev:x:46:
staff:x:50:
games:x:60:
users:x:100:
`

// writeSecrets puts every secret in a file below dir. Single-line values also go into env; values
// with line breaks (keys, certificates) are announced through NAME_FILE instead.
func writeSecrets(dir string, secrets map[string]string, env map[string]string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for name, value := range secrets {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0o400); err != nil {
			return err
		}
		if strings.ContainsAny(value, "\r\n") {
			env[name+"_FILE"] = SecretsDir + "/" + name
		} else {
			env[name] = value
		}
	}
	return nil
}

func writeEnvFile(path string, env map[string]string) error {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		v := env[k]
		if strings.ContainsAny(v, "\r\n") || strings.ContainsAny(k, "=\r\n") {
			return fmt.Errorf("env %s must be a single line", k)
		}
		b.WriteString(k + "=" + v + "\n")
	}
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

// Sweep removes everything a previous agent process left behind.
func (r *Runner) Sweep(ctx context.Context) error {
	n, err := r.RT.Sweep(ctx)
	if n > 0 {
		r.logger().Info("removed leftover containers and networks", "count", n)
	}
	entries, rerr := os.ReadDir(r.JobsDir)
	if rerr != nil && !os.IsNotExist(rerr) {
		return errors.Join(err, rerr)
	}
	for _, e := range entries {
		if e2 := fsutil.RemoveAll(filepath.Join(r.JobsDir, e.Name())); e2 != nil {
			err = errors.Join(err, e2)
		}
	}
	return err
}

// lineTracker remembers whether the log ends in the middle of a line.
type lineTracker struct {
	mu    sync.Mutex
	w     io.Writer
	close func() error
	open  bool
}

func (l *lineTracker) Close() error { return l.close() }

func (l *lineTracker) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(b) > 0 {
		l.open = b[len(b)-1] != '\n'
	}
	return l.w.Write(b)
}

func (l *lineTracker) newline() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open {
		l.w.Write([]byte{'\n'})
		l.open = false
	}
}
