package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/agent/cache"
	"github.com/milhero/private-compute-network/agent/runner"
	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/attest"
	"github.com/milhero/private-compute-network/internal/snapshot"
)

// runLocal runs the job, or its parts side by side, on this machine with the same runner the
// agent uses, and reports the outcome. remote names what was sent to the hub before it became
// unreachable, one per part or none; those jobs are cancelled once the hub is back.
func (a *App) runLocal(ctx context.Context, p *project, specs []api.JobSpec, snapPath string, info snapshot.Info, o runOptions, logOut io.Writer, remote []remoteJob) ([]api.Job, error) {
	jobs, err := a.runLocalParts(ctx, p, specs, snapPath, info, logOut, remote)
	if err != nil {
		return jobs, err
	}
	if ctx.Err() != nil {
		return jobs, exitCode(ExitCanceled)
	}
	return jobs, a.finishAll(jobs, o)
}

// runLocalParts runs the parts at the same time and returns their final state.
func (a *App) runLocalParts(ctx context.Context, p *project, specs []api.JobSpec, snapPath string, info snapshot.Info, logOut io.Writer, remote []remoteJob) ([]api.Job, error) {
	cfg := a.agentConfig()
	tmp := filepath.Join(a.Paths.Data, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return nil, err
	}
	rt, err := a.NewRuntime(cfg, tmp)
	if err != nil {
		return nil, err
	}
	if err := rt.Ready(ctx); err != nil {
		return nil, fmt.Errorf("cannot run locally, %s is not ready: %w", rt.Name(), err)
	}
	var tb api.ToolboxRef
	if specs[0].Image == "" {
		if tb, err = localToolbox(ctx, rt, specs[0].Toolbox); err != nil {
			return nil, err
		}
	}
	secrets := map[string]string{}
	for _, name := range specs[0].Secrets {
		v, ok := os.LookupEnv(name)
		if !ok {
			return nil, fmt.Errorf("job needs secret %s; without the hub it must be set in the environment", name)
		}
		secrets[name] = v
	}
	ch, err := cache.Open(filepath.Join(a.Paths.Data, "cache"), int64(cfg.CacheLimit))
	if err != nil {
		return nil, err
	}
	user := ""
	if goruntime.GOOS == "linux" {
		user = strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid())
	}
	r := &runner.Runner{RT: rt, Cache: ch, JobsDir: filepath.Join(a.Paths.Data, "local-jobs"), User: user, DNS: cfg.DNS, Registries: cfg.Registries,
		ImageLog: runner.ImageLogIn(a.Paths.Data)}
	// This is the user's own machine running the user's own code, as it would without pcn.
	r.SetIsolated(true)
	if err := os.MkdirAll(r.JobsDir, 0o700); err != nil {
		return nil, err
	}

	jobs := make([]api.Job, len(specs))
	var wg sync.WaitGroup
	var logMu, outMu sync.Mutex
	for i, spec := range specs {
		var rj remoteJob
		if i < len(remote) {
			rj = remote[i]
		}
		out := partOutput(logOut, &logMu, spec, len(specs))
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer out.Flush()
			jobs[i] = a.runLocalPart(ctx, r, tb, secrets, p, spec, snapPath, info, out, rj, &outMu)
		}()
	}
	wg.Wait()
	return jobs, nil
}

func (a *App) runLocalPart(ctx context.Context, r *runner.Runner, tb api.ToolboxRef, secrets map[string]string, p *project, spec api.JobSpec,
	snapPath string, info snapshot.Info, logOut io.Writer, remote remoteJob, outMu *sync.Mutex) api.Job {
	b := make([]byte, 5)
	rand.Read(b)
	host, _ := os.Hostname()
	job := api.Job{ID: "local-" + hex.EncodeToString(b), Spec: spec, Attempt: 1, Local: true, Commit: info.Commit, Dirty: info.Dirty, Device: host, Created: time.Now().UTC()}
	job.Started = job.Created
	f, err := os.Open(snapPath)
	if err != nil {
		job.State, job.Error, job.Finished = api.JobFailed, err.Error(), time.Now().UTC()
		return job
	}
	defer f.Close()
	res := r.Run(ctx, runner.Job{Lease: api.Lease{Job: job, LeaseGen: 1, Toolbox: tb, Secrets: secrets}, Snapshot: f, Logs: logOut})
	job.Finished = time.Now().UTC()
	job.State, job.ExitCode, job.Error = res.State, res.ExitCode, res.Error
	if res.Outputs != "" {
		// Parts write into the same project; one at a time keeps a shared directory consistent.
		outMu.Lock()
		of, err := os.Open(res.Outputs)
		if err == nil {
			err = extractOutputs(of, p.Root, spec, a.Err)
			of.Close()
		}
		outMu.Unlock()
		if err != nil {
			fmt.Fprintf(a.Err, "pcn: could not write outputs: %v\n", err)
			// The project still holds the files of an earlier run; they must not pass for this one.
			if job.State == api.JobSucceeded {
				job.State, job.Error = api.JobFailed, "writing outputs: "+err.Error()
			}
		}
		os.Remove(res.Outputs)
	}
	if job.State == api.JobSucceeded && len(spec.Outputs.Artifacts) > 0 {
		if err := a.recordLocal(p, job, cmp.Or(res.ImageDigest, api.LocalVersion)); err != nil {
			fmt.Fprintf(a.Err, "pcn: could not record the local result for pcn verify: %v\n", err)
		}
	}
	if err := a.spool(spoolEntry{Report: api.LocalReport{Spec: spec, Commit: info.Commit, Dirty: info.Dirty, Tree: info.Tree, State: job.State,
		ExitCode: job.ExitCode, Started: job.Started, Finished: job.Finished, Replaces: remote.Key}, CancelRemote: remote.ID}); err != nil {
		fmt.Fprintf(a.Err, "pcn: could not remember the local run for the hub: %v\n", err)
	}
	return job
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
		// The runner falls back to the released toolbox.
		return api.ToolboxRef{Name: name, Arch: goruntime.GOARCH}, nil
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

// recordLocal keeps an unsigned statement of a result built on this device, so pcn verify
// --allow-local can still check that nothing changed since.
func (a *App) recordLocal(p *project, job api.Job, version string) error {
	files, err := attest.TreeFiles(p.Root, job.Spec.Outputs.Artifacts)
	if err != nil {
		return err
	}
	st := api.Statement{
		Version: api.StatementVersion, Job: job.ID, Project: p.Name, Name: job.Spec.Name, Shard: job.Spec.Shard, Shards: job.Spec.Shards,
		Commit: job.Commit, Dirty: job.Dirty, Device: job.Device, Toolbox: job.Spec.Toolbox, Image: job.Spec.Image, ToolboxVersion: version,
		State: job.State, ExitCode: job.ExitCode, Artifacts: job.Spec.Outputs.Artifacts, Files: files, Signed: job.Finished,
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	path := strings.TrimSuffix(attestationPath(a.Paths.Data, p.Name, job.Spec), ".json") + ".local"
	return writeRecord(path, b)
}
