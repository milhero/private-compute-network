// Package daemon is the long-running part of pcn-agent: heartbeat, leasing jobs, running them,
// shipping logs and results, certificate renewal and the local API for desktop apps.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	goruntime "runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/agent/cache"
	"github.com/milhero/private-compute-network/agent/presence"
	"github.com/milhero/private-compute-network/agent/runner"
	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/fsutil"
	"github.com/milhero/private-compute-network/internal/lan"
	"github.com/milhero/private-compute-network/internal/pki"
	"github.com/milhero/private-compute-network/internal/portscan"
)

// Intervals.
const (
	isolationEvery = 30 * time.Minute
	renewEvery     = 6 * time.Hour
	hubStaleAfter  = 30 * time.Second
)

// Agent runs jobs for the hub.
type Agent struct {
	Cfg    config.Agent
	ID     config.Identity
	Client *client.Client
	// ProbeDial and ProbeRoute replace the connect and route lookup of port checks in tests.
	ProbeDial  portscan.Dial
	ProbeRoute func(netip.Addr) bool
	Runner     *runner.Runner
	Cache      *cache.Cache
	Log        *slog.Logger
	Version    string
	ConfigDir  string
	// Load measures the device; tests replace it.
	Load func() api.Load
	// Score is the benchmark result sent with every heartbeat (see Benchmark).
	Score float64
	// Presence tells when the person at the machine needs it; nil leaves the machine always free.
	Presence *presence.Monitor
	// GPUProbe tells whether the device has a GPU; nil asks nvidia-smi.
	GPUProbe func(context.Context) bool
	// Awake keeps the machine awake while jobs run; nil leaves it alone.
	Awake *Awake
	// HubIP is where a hub found by name showed its certificate; nil asks Client. Tests replace it.
	HubIP func() netip.Addr
	// PowerOff runs the shutdown command; tests replace it.
	PowerOff func(ctx context.Context, argv []string) error

	probedHub netip.Addr // the hub's address at the last isolation check

	mu     sync.Mutex
	paused api.PauseMode
	// forced is set while a job that a person started here waits on the hub.
	forced  bool
	blocked *api.Reason
	// diskLow says why the device takes no work while its disk is almost full.
	diskLow *api.Reason
	// inUse is what Presence saw last: blockedBy is why the machine takes no new jobs.
	blockedBy    *api.Reason
	inUse, known bool
	onBattery    bool
	shutdownSent time.Time
	shutdownLog  time.Time
	// renewAsked is when the agent last renewed because the hub asked.
	renewAsked time.Time
	// gentleLogged is set once the agent said that gentle acts as away on this runtime.
	gentleLogged bool
	// settingsMu orders changes to agent.local.yml.
	settingsMu sync.Mutex
	// runtimeMu keeps checks and starts of the engine apart.
	runtimeMu sync.Mutex
	// gpu is whether GPUProbe found a GPU when it last looked, at gpuChecked.
	gpuMu      sync.Mutex
	gpu        bool
	gpuChecked time.Time
	// now replaces the clock in tests; nil is time.Now.
	now func() time.Time
	// renewMu keeps renewals apart, so the key and certificate on disk belong together.
	renewMu sync.Mutex
	probes  probeState
	running map[string]*task
	lastHub time.Time
	// hubSince is when the hub last became reachable.
	hubSince time.Time
	wake     chan struct{}
	tasks    sync.WaitGroup
	hbErrLog time.Time
	// usageErr keeps the note that job usage cannot be read to one line per start.
	usageErr sync.Once
}

type task struct {
	job       api.Job
	gen       int64
	cancel    context.CancelFunc
	throttled bool
	// stopped is why the agent itself stopped the job; the job then fails with it.
	stopped string
}

func (a *Agent) init() {
	a.running = map[string]*task{}
	a.wake = make(chan struct{}, 1)
	if a.Log == nil {
		a.Log = slog.Default()
	}
	if a.Load == nil {
		a.Load = func() api.Load { return api.Load{} }
	}
	if a.PowerOff == nil {
		a.PowerOff = powerOff
	}
}

func (a *Agent) signal() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

// An engine that is down is tried again after runtimeRetryEvery; one start may take up to
// runtimeStartTimeout.
const (
	runtimeRetryEvery   = 30 * time.Second
	runtimeStartTimeout = 2 * time.Minute
)

// Run works until ctx ends. Jobs still running then are stopped and cleaned up without a final
// report, so the hub hands them to another device.
func (a *Agent) Run(ctx context.Context) error {
	a.init()
	// The engine comes first: sweeping leftovers needs it.
	a.checkRuntime(ctx)
	if err := a.Runner.Sweep(ctx); err != nil {
		a.Log.Warn("startup sweep", "err", err)
	}
	a.checkIsolation(ctx)
	a.heartbeat(ctx)

	var loops sync.WaitGroup
	start := func(f func(context.Context)) {
		loops.Add(1)
		go func() { defer loops.Done(); f(ctx) }()
	}
	start(a.heartbeatLoop)
	start(a.leaseLoop)
	start(a.isolationLoop)
	start(a.every(renewEvery, a.renew))
	start(a.every(runtimeRetryEvery, a.retryRuntime))
	if a.Cfg.LocalAPI != "off" && a.Cfg.LocalAPI != "" {
		start(a.serveLocal)
	}
	<-ctx.Done()
	loops.Wait()
	done := make(chan struct{})
	go func() { a.tasks.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Minute):
		a.Log.Warn("jobs did not stop in time")
	}
	return nil
}

func (a *Agent) every(d time.Duration, f func(context.Context)) func(context.Context) {
	return func(ctx context.Context) {
		t := time.NewTicker(d)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				f(ctx)
			}
		}
	}
}

// blockReason is why the device takes no work now, or nil. The caller holds a.mu.
func (a *Agent) blockReason() *api.Reason {
	for _, r := range []*api.Reason{a.blocked, a.diskLow, a.blockedBy} {
		if r != nil {
			return r
		}
	}
	return nil
}

// checkDisk stops taking jobs while the disk that holds the job folders is almost full. It trims
// the cache first, by as much as is missing.
func (a *Agent) checkDisk(ctx context.Context) {
	floor := int64(a.Cfg.MinDiskFree)
	if floor <= 0 {
		return
	}
	free, ok := diskFree(a.Runner.JobsDir)
	if !ok {
		return
	}
	if int64(free) < floor && a.Cache != nil {
		target := max(a.Cache.Usage()-(floor-int64(free)), 0)
		if freed, err := a.Cache.TrimTo(target); freed > 0 || err != nil {
			a.Log.Info("cache trimmed, disk almost full", "freed", api.Bytes(freed).String(), "err", err)
			free, _ = diskFree(a.Runner.JobsDir)
		}
	}
	if int64(free) < floor {
		ictx, cancel := context.WithTimeout(ctx, 15*time.Second) // the heartbeat waits for this
		if n := a.Runner.TrimImages(ictx, 0); n > 0 {
			a.Log.Info("images deleted, disk almost full", "images", n)
			free, _ = diskFree(a.Runner.JobsDir)
		}
		cancel()
	}
	var reason *api.Reason
	if int64(free) < floor {
		reason = api.ReasonDiskLow(api.Bytes(free), api.Bytes(floor))
	}
	a.mu.Lock()
	if int64(free) < floor/2 {
		// Running jobs keep writing; stop them before the disk runs out for everything else on
		// this machine (on the server: its production services).
		for id, t := range a.running {
			if t.stopped == "" {
				t.stopped = fmt.Sprintf("stopped: disk almost full (%s free)", api.Bytes(free).Human())
				a.Log.Warn("stopping job, disk almost full", "job", id, "free", api.Bytes(free).Human())
				t.cancel()
			}
		}
	}
	if reason != nil && a.diskLow == nil {
		a.Log.Warn("taking no jobs: " + reason.Text())
	} else if reason == nil && a.diskLow != nil {
		a.Log.Info("disk space back, taking jobs again")
	}
	a.diskLow = reason
	a.mu.Unlock()
}

// imagesKept is how long an image pcn fetched stays after its last job.
const imagesKept = 30 * 24 * time.Hour

// diskFree measures free space; tests replace it.
var diskFree = fsutil.DiskFree

func (a *Agent) checkRuntime(ctx context.Context) {
	a.runtimeMu.Lock()
	defer a.runtimeMu.Unlock()
	err := a.Runner.RT.Ready(ctx)
	a.mu.Lock()
	paused := a.paused != ""
	a.mu.Unlock()
	// A paused device keeps a stopped engine stopped: its owner may have stopped it on purpose.
	if err != nil && !paused {
		if _, ok := a.Runner.RT.(runtime.Starter); ok {
			err = a.startRuntime(ctx)
		}
	}
	a.setRuntimeState(err)
}

// startRuntime starts the engine and checks that it answers. The caller holds runtimeMu.
func (a *Agent) startRuntime(ctx context.Context) error {
	s, ok := a.Runner.RT.(runtime.Starter)
	if !ok {
		return errors.New("this engine cannot be started by the agent")
	}
	ctx, cancel := context.WithTimeout(ctx, runtimeStartTimeout)
	defer cancel()
	a.Log.Info("starting container runtime", "runtime", a.Runner.RT.Name())
	if err := s.Start(ctx); err != nil {
		return fmt.Errorf("start %s: %w", a.Runner.RT.Name(), err)
	}
	return a.Runner.RT.Ready(ctx)
}

func (a *Agent) setRuntimeState(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		if a.blocked == nil {
			a.Log.Error("container runtime not ready", "runtime", a.Runner.RT.Name(), "err", err)
		}
		a.blocked = api.ReasonRuntimeDown(a.Runner.RT.Name())
		return
	}
	a.blocked = nil
}

// retryRuntime looks again soon while the engine is down, instead of waiting for the next
// isolation check, and verifies isolation once it is back.
func (a *Agent) retryRuntime(ctx context.Context) {
	if !a.runtimeDown() {
		return
	}
	a.checkRuntime(ctx)
	if !a.runtimeDown() {
		a.checkIsolation(ctx)
	}
}

func (a *Agent) runtimeDown() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.blocked != nil
}

// ProbeTargets are the configured targets plus the hub itself, which every device must reach and
// no job may.
func (a *Agent) ProbeTargets(ctx context.Context) []string {
	targets := append([]string{}, a.Cfg.ProbeTargets...)
	u, err := url.Parse(a.Cfg.Hub)
	if err != nil {
		return targets
	}
	host, port := u.Hostname(), u.Port()
	if port == "" {
		port = "443"
	}
	if lan.IsHubName(host) {
		// Anyone on the network can claim the name; only an address that showed the hub's certificate
		// is worth a check. A hub on this machine is covered by the check of the machine itself.
		if !a.hubIP().IsValid() {
			hctx, cancel := context.WithTimeout(ctx, client.ConnectTimeout)
			_, _ = a.Client.Health(hctx)
			cancel()
		}
		if ip := a.hubIP(); ip.IsValid() && !ip.IsLoopback() {
			targets = append(targets, net.JoinHostPort(ip.String(), port))
		}
		return targets
	}
	if ips, err := net.LookupIP(host); err == nil {
		for _, ip := range ips {
			if ip.To4() != nil {
				targets = append(targets, net.JoinHostPort(ip.String(), port))
			}
		}
	}
	return targets
}

func (a *Agent) checkIsolation(ctx context.Context) {
	targets := a.ProbeTargets(ctx)
	a.probedHub = a.hubIP()
	ok, why, err := a.Runner.CheckIsolation(ctx, runner.IsolationCheck{Image: a.Cfg.ProbeImage, Targets: targets})
	if err != nil {
		a.Log.Warn("isolation check failed", "err", err)
		ok = false
	}
	if ok != a.Runner.Isolated() || !ok {
		a.Log.Info("network isolation", "verified", ok, "detail", why)
	}
	a.Runner.SetIsolated(ok)
}

// isolationLoop repeats the check every isolationEvery, and at once when the hub turns up at an address
// that has not been tried from a job yet.
func (a *Agent) isolationLoop(ctx context.Context) {
	last := time.Now()
	a.every(a.Cfg.Heartbeat.D(), func(ctx context.Context) {
		if time.Since(last) < isolationEvery && a.hubIP() == a.probedHub {
			return
		}
		a.checkRuntime(ctx)
		a.checkIsolation(ctx)
		last = time.Now()
	})(ctx)
}

func (a *Agent) hubIP() netip.Addr {
	if a.HubIP != nil {
		return a.HubIP()
	}
	return a.Client.HubIP()
}

func (a *Agent) hubReachable() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return time.Since(a.lastHub) < hubStaleAfter
}

func (a *Agent) heartbeatLoop(ctx context.Context) {
	t := time.NewTicker(a.Cfg.Heartbeat.D())
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.heartbeat(ctx)
		}
	}
}

func (a *Agent) heartbeat(ctx context.Context) {
	a.checkPresence(ctx)
	a.checkDisk(ctx)
	a.checkAwake() // the power cord may have been pulled or plugged in
	a.mu.Lock()
	running := make(map[string]int64, len(a.running))
	specs := make(map[string]api.JobSpec, len(a.running))
	for id, t := range a.running {
		running[id], specs[id] = t.gen, t.job.Spec
	}
	blocked := a.blockReason()
	inUse := a.inUse
	limits := effectiveLimits(a.Cfg.Limits)
	a.mu.Unlock()
	load := a.Load()
	load.Cores = goruntime.NumCPU()
	if a.Presence != nil {
		// Memory stays the agent's own reading: jobs run inside its VM.
		if cpu, ok := a.Presence.HostCPU(); ok {
			load.CPUPercent = cpu
		}
		if free, total, ok := a.Presence.HostMemory(); ok {
			load.HostMemFree, load.HostMemTotal = free, total
		}
	}
	load.CacheUsed = api.Bytes(a.Cache.Usage())
	load.Jobs = a.jobUsage(ctx, specs)
	hb := api.Heartbeat{
		OS: goruntime.GOOS, Arch: goruntime.GOARCH, Runtime: a.Runner.RT.Name(), Tags: a.Cfg.Tags,
		Isolated: a.Runner.Isolated(), Blocked: blocked.Text(), BlockedReason: blocked, Limits: limits, Load: load,
		Running: running, Version: a.Version, Score: a.Score, InUse: inUse, Features: api.AgentFeatures(),
	}
	resp, err := a.Client.Heartbeat(ctx, hb)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		a.mu.Lock()
		if time.Since(a.hbErrLog) > time.Minute {
			a.Log.Warn("heartbeat failed", "err", err)
			a.hbErrLog = time.Now()
		}
		a.mu.Unlock()
		return
	}
	a.mu.Lock()
	if time.Since(a.lastHub) > hubStaleAfter && !a.lastHub.IsZero() {
		a.Log.Info("hub reachable again")
	}
	if a.lastHub.IsZero() || time.Since(a.lastHub) > hubStaleAfter {
		a.hubSince = time.Now()
	}
	a.lastHub = time.Now()
	a.paused, a.forced = resp.Paused, resp.Forced
	for _, id := range resp.Cancel {
		if t := a.running[id]; t != nil {
			a.Log.Info("hub asked to stop job", "job", id)
			t.cancel()
		}
	}
	a.mu.Unlock()
	if resp.Shutdown {
		a.shutdown(ctx)
	}
	if resp.Probe != nil {
		a.probe(ctx, *resp.Probe)
	}
	if resp.Renew {
		a.renewOnRequest(ctx)
	}
	a.signal()
}

// usageTimeout bounds how long a slow container engine may hold up a heartbeat.
const usageTimeout = 5 * time.Second

// jobUsage asks the engine what each running job uses. An engine that cannot say, or fails, only
// leaves the figures out of the heartbeat.
func (a *Agent) jobUsage(ctx context.Context, running map[string]api.JobSpec) map[string]api.JobUsage {
	m, ok := a.Runner.RT.(runtime.Meter)
	if !ok || len(running) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, usageTimeout)
	defer cancel()
	usage, err := m.Usage(ctx)
	if err != nil {
		a.usageErr.Do(func() { a.Log.Warn("cannot read what jobs use", "err", err) })
		return nil
	}
	out := map[string]api.JobUsage{}
	for id, spec := range running {
		// Anything else the engine reports is a leftover or the isolation probe.
		if u, ok := usage[id]; ok {
			u.CPULimit, u.MemoryLimit = runner.JobLimits(spec)
			out[id] = u
		}
	}
	return out
}

// renewAskedEvery limits renewals the hub asks for, in case a renewal does not end the asking.
const renewAskedEvery = 10 * time.Minute

// renewOnRequest renews the certificate at once because the hub granted a new role.
func (a *Agent) renewOnRequest(ctx context.Context) {
	a.mu.Lock()
	if !a.renewAsked.IsZero() && time.Since(a.renewAsked) < renewAskedEvery {
		a.mu.Unlock()
		return
	}
	a.renewAsked = time.Now()
	a.mu.Unlock()
	a.renewCert(ctx, true)
}

// effectiveLimits turns an automatic max_jobs into the most jobs the cores could hold, one core
// each. The hub decides how many of them start, by what is really free.
func effectiveLimits(l api.Limits) api.Limits {
	if l.MaxJobs == 0 {
		l.MaxJobs, l.AutoJobs = max(1, int(l.CPUs)), true
	}
	return l
}

func (a *Agent) canTake() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.forced {
		// A person started the job here. The hub gives out no other while the device takes none by itself.
		return a.blocked == nil && a.diskLow == nil && time.Since(a.lastHub) < hubStaleAfter
	}
	r := a.blockReason()
	// On battery the hub still sends the jobs that name this device.
	free := r == nil || r.Code == api.ReasonCodeOnBattery
	return a.paused == "" && free && len(a.running) < effectiveLimits(a.Cfg.Limits).MaxJobs && time.Since(a.lastHub) < hubStaleAfter
}

func (a *Agent) leaseLoop(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil {
		if !a.canTake() {
			select {
			case <-ctx.Done():
				return
			case <-a.wake:
			case <-time.After(2 * time.Second):
			}
			continue
		}
		l, err := a.Client.Lease(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 30*time.Second)
			continue
		}
		backoff = time.Second
		a.mu.Lock()
		a.forced = false // the next heartbeat tells whether another one waits
		a.mu.Unlock()
		if l != nil {
			a.startTask(ctx, l)
		}
	}
}

func (a *Agent) startTask(ctx context.Context, l *api.Lease) {
	jobCtx, cancel := context.WithCancel(ctx)
	job := l.Job
	job.State = api.JobRunning
	t := &task{job: job, gen: l.LeaseGen, cancel: cancel}
	a.mu.Lock()
	if _, dup := a.running[l.Job.ID]; dup {
		// Two runs of one job would share its folder and containers and wipe each other's.
		a.mu.Unlock()
		cancel()
		a.Log.Warn("hub handed out a job that already runs here; ignoring it", "job", l.Job.ID)
		return
	}
	a.running[l.Job.ID] = t
	a.mu.Unlock()
	a.checkAwake()
	a.tasks.Add(1)
	go func() {
		defer a.tasks.Done()
		defer func() {
			cancel()
			a.mu.Lock()
			delete(a.running, l.Job.ID)
			a.mu.Unlock()
			a.checkAwake()
			if freed, err := a.Cache.Enforce(); err != nil || freed > 0 {
				a.Log.Info("cache trimmed", "freed", api.Bytes(freed).String(), "err", err)
			}
			if n := a.Runner.TrimImages(ctx, imagesKept); n > 0 {
				a.Log.Info("unused images deleted", "images", n)
			}
			a.signal()
		}()
		a.runTask(ctx, jobCtx, cancel, l)
	}()
}

func (a *Agent) runTask(agentCtx, jobCtx context.Context, cancel context.CancelFunc, l *api.Lease) {
	id, gen := l.Job.ID, l.LeaseGen
	report := context.WithoutCancel(agentCtx)
	log := a.Log.With("job", id, "project", l.Job.Spec.Project, "name", l.Job.Spec.Name)
	if err := a.Client.Start(report, id, gen); err != nil {
		log.Warn("could not start job", "err", err)
		return
	}
	l.Job.Attempt++ // the hub counts it since the start
	log.Info("job started", "attempt", l.Job.Attempt)
	ship := newShipper(a.Client, id, gen, log, cancel)

	var res runner.Result
	snap, err := a.Client.Blob(jobCtx, l.Job.SnapshotBlob)
	if err != nil {
		res = runner.Result{State: api.JobFailed, Error: "download snapshot: " + err.Error()}
		fmt.Fprintf(ship, "[pcn] error: %s\n", res.Error)
	} else {
		res = a.Runner.Run(jobCtx, runner.Job{
			Lease:    *l,
			Snapshot: snap,
			Toolbox:  func(ctx context.Context) (io.ReadCloser, error) { return a.Client.Blob(ctx, l.Toolbox.Blob) },
			Logs:     ship,
		})
		snap.Close()
	}
	if agentCtx.Err() != nil {
		// Shutting down: no report, the hub requeues the job once the heartbeat stops.
		ship.Close(agentCtx)
		if res.Outputs != "" {
			os.Remove(res.Outputs)
		}
		log.Info("job interrupted by agent shutdown")
		return
	}
	a.mu.Lock()
	if t := a.running[id]; t != nil && t.stopped != "" && res.State == api.JobCancelled {
		res.State, res.Error = api.JobFailed, t.stopped
	}
	a.mu.Unlock()
	rep := api.FinishReport{LeaseGen: gen, State: res.State, ExitCode: res.ExitCode, Error: res.Error, Timings: res.Timings, NoToolbox: res.NoToolbox, ImageDigest: res.ImageDigest, ServiceDigests: res.ServiceDigests}
	if res.Outputs != "" {
		var sha string
		err := a.whileUnreachable(agentCtx, log, "upload outputs", func() (err error) {
			sha, _, err = a.Client.PutFile(report, res.Outputs)
			return err
		})
		os.Remove(res.Outputs)
		if err != nil {
			log.Warn("upload outputs", "err", err)
			fmt.Fprintf(ship, "[pcn] uploading outputs failed: %v\n", err)
			if rep.State == api.JobSucceeded {
				rep.State, rep.Error = api.JobFailed, "uploading outputs: "+err.Error()
			}
		} else {
			rep.ResultBlob = sha
		}
	}
	ship.Close(agentCtx)

	err = a.whileUnreachable(agentCtx, log, "report result", func() error { return a.Client.Finish(report, id, rep) })
	switch {
	case err == nil:
		log.Info("job finished", "state", rep.State, "run", rep.Timings.Run.D().Round(time.Second))
	case client.IsCode(err, api.ErrCodeStaleLease):
		log.Info("result dropped, the job was handed to another device")
	default:
		log.Error("could not report result", "err", err)
	}
}

// retryCap bounds the wait between attempts to reach the hub; tests shorten it.
var retryCap = 30 * time.Second

// whileUnreachable repeats call as long as the hub cannot be reached and the agent runs. The job
// stays in the heartbeat meanwhile, so the hub, once back, keeps it here and takes the result.
func (a *Agent) whileUnreachable(ctx context.Context, log *slog.Logger, what string, call func() error) error {
	backoff := min(time.Second, retryCap)
	var warned time.Time
	for {
		err := call()
		if err == nil || !client.IsUnreachable(err) || ctx.Err() != nil {
			return err
		}
		if time.Since(warned) > 5*time.Minute {
			log.Warn(what+": hub unreachable, retrying", "err", err)
			warned = time.Now()
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, retryCap)
	}
}

// renew replaces the certificate with a new key well before it expires.
func (a *Agent) renew(ctx context.Context) { a.renewCert(ctx, false) }

// renewCert replaces the certificate with a new key when that is due, or at once with force.
func (a *Agent) renewCert(ctx context.Context, force bool) {
	a.renewMu.Lock()
	defer a.renewMu.Unlock()
	certPEM, err := os.ReadFile(a.ID.CertPath())
	if err != nil {
		a.Log.Error("read certificate", "err", err)
		return
	}
	cert, err := pki.ParseCert(certPEM)
	if err != nil || (!force && !pki.NeedsRenewal(cert, time.Now())) {
		return
	}
	keyPEM, csrPEM, err := pki.NewKeyAndCSR(a.ID.Name)
	if err != nil {
		a.Log.Error("renewal key", "err", err)
		return
	}
	resp, err := a.Client.Renew(ctx, csrPEM)
	if err != nil {
		if gone := a.ID.Expired(); gone != nil {
			err = gone
		}
		a.Log.Warn("certificate renewal failed", "err", err)
		return
	}
	if err := a.ID.SaveEnrollment(keyPEM, resp); err != nil {
		a.Log.Error("save renewed certificate", "err", err)
		return
	}
	if err := a.Client.SetCertificate([]byte(resp.CertPEM), keyPEM); err != nil {
		a.Log.Error("load renewed certificate", "err", err)
		return
	}
	a.Log.Info("certificate renewed", "roles", joinRoles(resp.Roles))
}

func joinRoles(roles []api.Role) string {
	s := make([]string, len(roles))
	for i, r := range roles {
		s[i] = string(r)
	}
	return strings.Join(s, ",")
}

// RunningJobs returns the jobs this agent is working on, oldest first.
func (a *Agent) RunningJobs() []api.Job {
	a.mu.Lock()
	defer a.mu.Unlock()
	jobs := make([]api.Job, 0, len(a.running))
	for _, t := range a.running {
		jobs = append(jobs, t.job)
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].Created.Before(jobs[j].Created) })
	return jobs
}
