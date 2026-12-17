package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/agent/cache"
	"github.com/milhero/private-compute-network/agent/runner"
	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/snapshot"
)

// runLocal runs the job on this machine with the same runner the agent uses. remoteID names a job
// that was queued on the hub before it became unreachable; it is cancelled once the hub is back.
func (a *App) runLocal(ctx context.Context, p *project, spec api.JobSpec, snapPath string, info snapshot.Info, o runOptions, logOut io.Writer, remoteID string) (api.Job, error) {
	cfg := a.agentConfig()
	tmp := filepath.Join(a.Paths.Data, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return api.Job{}, err
	}
	rt, err := a.NewRuntime(cfg, tmp)
	if err != nil {
		return api.Job{}, err
	}
	if err := rt.Ready(ctx); err != nil {
		return api.Job{}, fmt.Errorf("cannot run locally, %s is not ready: %w", rt.Name(), err)
	}
	tb, err := localToolbox(ctx, rt, spec.Toolbox)
	if err != nil {
		return api.Job{}, err
	}
	secrets := map[string]string{}
	for _, name := range spec.Secrets {
		v, ok := os.LookupEnv(name)
		if !ok {
			return api.Job{}, fmt.Errorf("job needs secret %s; without the hub it must be set in the environment", name)
		}
		secrets[name] = v
	}
	ch, err := cache.Open(filepath.Join(a.Paths.Data, "cache"), int64(cfg.CacheLimit))
	if err != nil {
		return api.Job{}, err
	}
	user := ""
	if goruntime.GOOS == "linux" {
		user = strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid())
	}
	r := &runner.Runner{RT: rt, Cache: ch, JobsDir: filepath.Join(a.Paths.Data, "local-jobs"), User: user, DNS: cfg.DNS, Registries: cfg.Registries}
	// This is the user's own machine running the user's own code, as it would without pcn.
	r.SetIsolated(true)
	if err := os.MkdirAll(r.JobsDir, 0o700); err != nil {
		return api.Job{}, err
	}

	b := make([]byte, 5)
	rand.Read(b)
	id := "local-" + hex.EncodeToString(b)
	f, err := os.Open(snapPath)
	if err != nil {
		return api.Job{}, err
	}
	defer f.Close()
	host, _ := os.Hostname()
	job := api.Job{ID: id, Spec: spec, Attempt: 1, Local: true, Commit: info.Commit, Dirty: info.Dirty, Device: host, Created: time.Now().UTC()}
	job.Started = job.Created
	res := r.Run(ctx, runner.Job{Lease: api.Lease{Job: job, LeaseGen: 1, Toolbox: tb, Secrets: secrets}, Snapshot: f, Logs: logOut})
	job.Finished = time.Now().UTC()
	job.State, job.ExitCode, job.Error = res.State, res.ExitCode, res.Error
	if res.Outputs != "" {
		if of, err := os.Open(res.Outputs); err == nil {
			if err := extractOutputs(of, p.Root, spec, a.Err); err != nil {
				fmt.Fprintf(a.Err, "pcn: could not write outputs: %v\n", err)
			}
			of.Close()
		}
		os.Remove(res.Outputs)
	}
	if err := a.spool(spoolEntry{Report: api.LocalReport{Spec: spec, Commit: info.Commit, Dirty: info.Dirty, State: job.State,
		ExitCode: job.ExitCode, Started: job.Started, Finished: job.Finished}, CancelRemote: remoteID}); err != nil {
		fmt.Fprintf(a.Err, "pcn: could not remember the local run for the hub: %v\n", err)
	}
	if ctx.Err() != nil {
		return job, exitCode(ExitCanceled)
	}
	return job, a.finish(job, o)
}

// localToolbox picks a toolbox image that exists on this machine: the locally built one if there
// is one, otherwise the newest loaded version.
func localToolbox(ctx context.Context, rt runtime.Runtime, name string) (api.ToolboxRef, error) {
	refs, err := rt.ToolboxImages(ctx)
	if err != nil {
		return api.ToolboxRef{}, err
	}
	prefix := "pcn-toolbox/" + name + ":"
	var versions []string
	for _, r := range refs {
		if v, ok := strings.CutPrefix(r, prefix); ok {
			if v == api.LocalVersion {
				return api.ToolboxRef{Name: name, Version: v, Arch: goruntime.GOARCH}, nil
			}
			versions = append(versions, v)
		}
	}
	if len(versions) == 0 {
		return api.ToolboxRef{}, fmt.Errorf("toolbox %q is not available on this machine; build it with images/build.sh or run once through the hub", name)
	}
	sort.Slice(versions, func(i, j int) bool { return versionLess(versions[i], versions[j]) })
	return api.ToolboxRef{Name: name, Version: versions[len(versions)-1], Arch: goruntime.GOARCH}, nil
}

// versionLess compares dotted versions numerically where it can ("10" after "9").
func versionLess(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		na, ea := strconv.Atoi(pa[i])
		nb, eb := strconv.Atoi(pb[i])
		switch {
		case ea == nil && eb == nil && na != nb:
			return na < nb
		case (ea != nil || eb != nil) && pa[i] != pb[i]:
			return pa[i] < pb[i]
		}
	}
	return len(pa) < len(pb)
}
