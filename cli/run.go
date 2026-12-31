package main

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/attest"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/fsutil"
	"github.com/milhero/private-compute-network/internal/pki"
	"github.com/milhero/private-compute-network/internal/prompt"
	"github.com/milhero/private-compute-network/internal/snapshot"
)

// errHubLost means the hub stayed unreachable longer than HubGrace while waiting.
var errHubLost = errors.New("hub unreachable")

// errNotStarted means no device started the job within the queue timeout.
var errNotStarted = errors.New("job not started")

// couldTake is a quick look at whether a device can take a job soon; the hub decides for real. A
// device that is off counts when the hub may wake it; why it took no work before that is past.
func couldTake(d api.Device, spec api.JobSpec) bool {
	asleep := !d.Online && d.MayWake(spec, time.Now())
	switch {
	case !slices.Contains(d.Roles, api.RoleAgent), d.Paused != api.PauseOff:
		return false
	case !asleep && (!d.Online || d.Blocked != ""):
		return false
	case slices.ContainsFunc(d.Tags, func(t string) bool { return slices.Contains(spec.AvoidTags, t) }):
		return false
	case spec.Network == api.NetworkInternet && !d.Isolated:
		return false
	case len(spec.Arch) > 0 && !slices.Contains(spec.Arch, d.Arch):
		return false
	}
	return true
}

// offloadQueue is how long --offload waits for a device to start the job.
const offloadQueue = 2 * time.Minute

// offloadWait says whether any device could take an offloaded job and how long to wait for one to
// start it: longer when the hub may have to wake the device first.
func offloadWait(devices []api.Device, spec api.JobSpec) (time.Duration, bool) {
	ok, boot := false, time.Duration(0)
	for _, d := range devices {
		if !couldTake(d, spec) {
			continue
		}
		ok = true
		if !d.Online {
			boot = max(boot, 2*d.Wake.BootTime.D())
		}
	}
	if !ok {
		return 0, false
	}
	return offloadQueue + boot, true
}

type runOptions struct {
	Job        string
	Wait       bool
	JSON       bool
	Local      bool
	NoFallback bool
	Device     string
	// Offload runs the job only on another device than a server tagged vps, and gives up with
	// exit 125 when none can take it now or none started it within QueueTimeout.
	Offload      bool
	QueueTimeout time.Duration
	// NoWake keeps the hub from waking a device for the job.
	NoWake bool
	// WakeExtended makes an exception for devices that may compute for longer, see api.JobSpec.
	WakeExtended bool
	// Shards overrides the number of parts from the project file; Shard runs only that part.
	Shards, Shard int
	// Failed runs only the parts whose last run did not succeed.
	Failed bool
	// Fresh runs the job even if .pcn.yml lets it reuse an earlier result.
	Fresh bool
	// Attach holds NAME=PATH pairs of files that travel with the snapshot as .pcn/attach/NAME.
	Attach []string
}

func (a *App) runCmd() *cobra.Command {
	var o runOptions
	cmd := &cobra.Command{
		Use:   "run <job>",
		Short: "Run a job from .pcn.yml on the network",
		Long: `Packs the working tree (tracked files and uncommitted changes, without ignored files),
sends it to the hub and queues the job. With --wait the log streams here, declared outputs are
written back into the project and pcn exits with the job's exit code.

If the hub cannot be reached, a --wait run happens on this machine instead.`,
		Args: upTo(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var picked bool
			var err error
			if o.Job, picked, err = a.pickProjectJob(cmd, args, "Run which job?"); err != nil {
				return err
			}
			if picked && !o.Wait && !o.JSON {
				how, err := a.Prompt.Choose(cmd.Context(), "How?", []prompt.Option{
					{Value: "wait", Label: "Run it and follow the log", Detail: "outputs come back into the project"},
					{Value: "queue", Label: "Only queue it", Detail: "see it later with pcn top or pcn jobs"},
					{Value: "estimate", Label: "Only show where it would run", Detail: "and how long that takes"},
				})
				if err != nil {
					return err
				}
				if how == "estimate" {
					est, err := a.estimate(cmd.Context(), a.Dir, o.Job, o.Offload)
					if err == nil {
						printEstimate(a.Out, est)
					}
					return err
				}
				o.Wait = how == "wait"
			}
			_, err = a.run(cmd.Context(), o)
			return err
		},
	}
	cmd.Flags().BoolVarP(&o.Wait, "wait", "w", false, "wait for the result and stream the log")
	cmd.Flags().BoolVar(&o.JSON, "json", false, "print the job as JSON on stdout (logs go to stderr)")
	cmd.Flags().BoolVar(&o.Local, "local", false, "run on this machine without the hub")
	cmd.Flags().StringVar(&o.Device, "device", "", "run on this device only")
	cmd.Flags().BoolVar(&o.Offload, "offload", false, "only run it on a device other than the server (tag vps); exit 125 if none can take it now (implies --no-fallback)")
	cmd.Flags().DurationVar(&o.QueueTimeout, "queue-timeout", 0, "give up with exit 125 if no device started the job within this time (default with --offload: 2m, more when a device has to be woken)")
	cmd.Flags().BoolVar(&o.NoWake, "no-wake", false, "do not wake a sleeping device for this job")
	cmd.Flags().StringArrayVar(&o.Attach, "attach", nil, "send a file from outside the project along, as NAME=PATH; the job finds it at .pcn/attach/NAME (repeatable)")
	cmd.Flags().IntVar(&o.Shards, "shards", 0, "split the job into this many parts (overrides shards in .pcn.yml; 1 runs it whole)")
	cmd.Flags().IntVar(&o.Shard, "shard", 0, "run only this part of a split job, e.g. to repeat a failed one")
	cmd.Flags().BoolVar(&o.Failed, "failed", false, "run only the parts of a split job whose last run did not succeed")
	cmd.Flags().BoolVar(&o.Fresh, "fresh", false, "run the job even if .pcn.yml lets it reuse an earlier result")
	cmd.Flags().BoolVar(&o.NoFallback, "no-fallback", false, "never run on this machine; exit 125 when the hub is unreachable (for scripts with their own fallback)")
	return cmd
}

// run executes `pcn run` and returns the jobs it ran: one, or one per part of a split job. Without
// --wait these are the queued jobs.
func (a *App) run(ctx context.Context, o runOptions) ([]api.Job, error) {
	p, err := loadProject(a.Dir)
	if err != nil {
		return nil, err
	}
	spec, err := p.File.Job(o.Job)
	if err != nil {
		return nil, err
	}
	if spec.TimeZone == "" {
		spec.TimeZone = localTimeZone()
	}
	spec.NoWake, spec.WakeExtended = o.NoWake, o.WakeExtended
	specs, err := partSpecs(spec, o.Shards, o.Shard)
	if err != nil {
		return nil, err
	}
	switch {
	case o.Failed && o.Local:
		return nil, errors.New("--failed asks the hub for the last run and does not go with --local")
	case o.Failed && o.Shard > 0:
		return nil, errors.New("--failed picks the parts itself and does not go with --shard")
	}
	logOut := a.Out
	if o.JSON {
		logOut = a.Err
	}
	if err := os.MkdirAll(a.Paths.Data, 0o700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(a.Paths.Data, "snapshot-*.tar.zst")
	if err != nil {
		return nil, err
	}
	snapPath := f.Name()
	defer os.Remove(snapPath)
	var attach []snapshot.Attachment
	for _, a := range o.Attach {
		name, path, ok := strings.Cut(a, "=")
		if !ok || name == "" || path == "" {
			f.Close()
			return nil, fmt.Errorf("--attach %q: use NAME=PATH", a)
		}
		attach = append(attach, snapshot.Attachment{Name: name, Path: path})
	}
	info, err := snapshot.CreateWith(p.Root, f, snapshot.DefaultMaxBytes, attach)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, fmt.Errorf("snapshot: %w", err)
	}
	if len(info.Nested) > 0 {
		fmt.Fprintf(a.Err, "pcn: the job does not get %s: only the files of this repository are packed, not those of one inside it\n", strings.Join(info.Nested, ", "))
	}

	if o.Local {
		return a.runLocal(ctx, p, specs, snapPath, info, o, logOut, nil)
	}
	c, err := a.client()
	if errors.As(err, new(*config.ExpiredError)) {
		if !o.Wait || o.NoFallback || o.Offload {
			return nil, &exitError{code: ExitPCNError, err: err}
		}
		fmt.Fprintf(a.Err, "pcn: %v\npcn: running locally\n", err)
		return a.runLocal(ctx, p, specs, snapPath, info, o, logOut, nil)
	}
	if err != nil {
		return nil, err
	}
	if o.Offload {
		o.NoFallback = true
		for i := range specs {
			specs[i].AvoidTags = []string{api.TagVPS}
		}
		devices, err := c.Devices(ctx)
		if err != nil {
			return nil, &exitError{code: ExitPCNError, err: fmt.Errorf("hub unreachable: %v", err)}
		}
		wait, ok := offloadWait(devices, specs[0])
		if !ok {
			return nil, &exitError{code: ExitPCNError, err: errors.New("no device other than the server can take the job right now")}
		}
		// The hub cannot weigh this: it sees only the devices the job may go to, not the machine that
		// runs it instead. A device asked for by name is woken without counting.
		if self, known := a.thisDevice(ctx); known && o.Device == "" {
			if est, err := c.Estimate(ctx, api.EstimateRequest{Spec: specs[0]}); err == nil {
				if why := notWorthWaking(est, self); why != "" {
					return nil, &exitError{code: ExitPCNError, err: errors.New(why)}
				}
			}
		}
		if o.QueueTimeout == 0 {
			o.QueueTimeout = wait
		}
	}
	all := specs
	var passed []api.Job
	if o.Failed {
		a.flushSpool(ctx, c) // a part that ran here while the hub was away counts too
		switch run, ok, err := a.notPassed(ctx, c, specs); {
		case err == nil:
			specs, passed = run, ok
		case !client.IsUnreachable(err):
			return nil, err
		default:
			fmt.Fprintln(a.Err, "pcn: the hub cannot say what failed last time, so everything runs")
		}
	}
	var jobs []api.Job
	// A submit whose answer is lost may still have created the job; its key lets the hub find
	// and cancel it when the part runs locally instead.
	keys := make([]string, len(specs))
	for i := range keys {
		keys[i] = newSubmitKey()
	}
	err = func() error {
		sha, _, err := c.PutFile(ctx, snapPath)
		if err != nil {
			return err
		}
		for i, sp := range specs {
			j, err := c.Submit(ctx, api.SubmitRequest{Spec: sp, SnapshotBlob: sha, Commit: info.Commit, Dirty: info.Dirty, Tree: info.Tree, Fresh: o.Fresh, Device: o.Device, Key: keys[i]})
			if err != nil {
				return err
			}
			jobs = append(jobs, j)
		}
		return nil
	}()
	if err != nil {
		// Parts already queued would run next to the fallback: take them back.
		a.cancelAll(c, jobs)
		// A hub that is out of space cannot take the job either; treat it like one that is away.
		full := client.IsCode(err, api.ErrCodeQuota)
		if (client.IsUnreachable(err) || full) && ctx.Err() == nil {
			why := "hub unreachable"
			if full {
				why = "hub out of space"
			}
			if o.NoFallback {
				return nil, &exitError{code: ExitPCNError, err: fmt.Errorf("%s: %v", why, err)}
			}
			if !o.Wait {
				return nil, &exitError{code: ExitPCNError, err: fmt.Errorf("%s (%v); with --wait the job runs on this machine instead", why, err)}
			}
			fmt.Fprintf(a.Err, "pcn: %s, running locally\n", why)
			remote := make([]remoteJob, len(specs))
			for i := range remote {
				if i < len(jobs) {
					remote[i].ID = jobs[i].ID
				} else {
					remote[i].Key = keys[i]
				}
			}
			return a.runLocal(ctx, p, specs, snapPath, info, o, logOut, remote)
		}
		return nil, err
	}
	a.flushSpool(ctx, c)
	for _, j := range jobs {
		if j.Reused != "" {
			continue
		}
		fmt.Fprintf(a.Err, "pcn: %s queued (%s/%s, %s, %d files)\n", j.ID, j.Spec.Project, j.Spec.Label(), api.Bytes(info.Bytes).Human(), info.Files)
	}
	a.sayPassed(jobs)
	if !o.Wait {
		if len(passed) > 0 {
			a.leftOut(all, passed, info.Tree)
		}
		switch {
		case o.JSON && len(jobs) == 1:
			return jobs, printJSON(a.Out, jobs[0])
		case o.JSON:
			return jobs, printJSON(a.Out, jobs)
		}
		for _, j := range jobs {
			fmt.Fprintln(a.Out, j.ID)
		}
		return jobs, nil
	}

	finals := make([]api.Job, len(jobs))
	errs := make([]error, len(jobs))
	fctx, stop := context.WithCancel(ctx)
	defer stop()
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i, j := range jobs {
		out := partOutput(logOut, &mu, j.Spec, len(jobs))
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer out.Flush()
			finals[i], errs[i] = a.follow(fctx, c, j.ID, out, &mu, o.QueueTimeout)
			if errors.Is(errs[i], errNotStarted) {
				stop() // one part that cannot start sinks the whole run
			}
		}()
	}
	wg.Wait()

	var lost []int
	for i, err := range errs {
		switch {
		case errors.Is(err, errNotStarted):
			a.cancelAll(c, jobs)
			return jobs, &exitError{code: ExitPCNError, err: fmt.Errorf("no device started %s within %s", jobs[i].ID, o.QueueTimeout)}
		case errors.Is(err, errHubLost):
			lost = append(lost, i)
		}
	}
	switch {
	case len(lost) > 0 && o.NoFallback:
		return jobs, &exitError{code: ExitPCNError, err: fmt.Errorf("lost the hub while waiting for %s", jobs[lost[0]].ID)}
	case ctx.Err() != nil:
		for _, j := range jobs {
			fmt.Fprintf(a.Err, "\npcn: cancelling %s\n", j.ID)
		}
		a.cancelAll(c, jobs)
		return jobs, exitCode(ExitCanceled)
	}
	var rejected error
	for i, err := range errs {
		if err != nil && !errors.Is(err, errHubLost) {
			return jobs, err
		}
		declared := len(specs[i].Outputs.Reports)+len(specs[i].Outputs.Artifacts) > 0
		if finals[i].State == api.JobSucceeded && finals[i].ResultBlob == "" && declared && rejected == nil {
			// An agent that could not deliver the outputs; the files in the project are old ones.
			fmt.Fprintf(a.Err, "pcn: outputs of %s did not arrive\n", finals[i].ID)
			rejected = &exitError{code: ExitPCNError, err: fmt.Errorf("outputs of %s did not arrive", finals[i].ID)}
		}
		if finals[i].ResultBlob != "" {
			if err := a.fetchOutputs(ctx, c, finals[i], p.Root, p.Name); err != nil {
				fmt.Fprintf(a.Err, "pcn: outputs of %s not written: %v\n", finals[i].ID, err)
				// Artifacts that did not arrive must not look like a good build to a deploy script.
				if finals[i].State == api.JobSucceeded && len(specs[i].Outputs.Artifacts) > 0 && rejected == nil {
					rejected = &exitError{code: ExitPCNError, err: fmt.Errorf("artifacts of %s not accepted: %w", finals[i].ID, err)}
				}
			}
		}
	}
	if len(lost) > 0 {
		fmt.Fprintln(a.Err, "pcn: hub unreachable, running locally")
		var lspecs []api.JobSpec
		var remote []remoteJob
		for _, i := range lost {
			lspecs, remote = append(lspecs, specs[i]), append(remote, remoteJob{ID: jobs[i].ID})
		}
		ran, err := a.runLocalParts(ctx, p, lspecs, snapPath, info, logOut, remote)
		if err != nil {
			return jobs, err
		}
		for k, i := range lost {
			finals[i] = ran[k]
		}
		if ctx.Err() != nil {
			return finals, exitCode(ExitCanceled)
		}
	}
	err = a.finishAll(finals, o)
	if spec.Reuse > 0 {
		if out := snapshot.NotIgnored(p.Root, append(slices.Clone(spec.Outputs.Reports), spec.Outputs.Artifacts...)); len(out) > 0 {
			fmt.Fprintf(a.Err, "pcn: %s is not in .gitignore, so the next run gets other files and cannot reuse this result\n", strings.Join(out, ", "))
		}
	}
	if len(passed) > 0 {
		a.leftOut(all, passed, info.Tree)
	}
	if err != nil || rejected == nil {
		return finals, err
	}
	return finals, rejected
}

// partSpecs splits a job into the parts to submit. shards overrides the count from the project
// file (1 runs the job whole); only, if set, keeps a single part, to repeat it.
func partSpecs(spec api.JobSpec, shards, only int) ([]api.JobSpec, error) {
	if shards > 0 {
		spec.Shards = shards
		spec.ApplyDefaults()
		if err := spec.Validate(); err != nil {
			return nil, err
		}
	}
	if spec.Shards <= 1 {
		if only > 0 {
			return nil, fmt.Errorf("job %s is not split into parts", spec.Name)
		}
		return []api.JobSpec{spec}, nil
	}
	if only < 0 || only > spec.Shards {
		return nil, fmt.Errorf("job %s has parts 1 to %d", spec.Name, spec.Shards)
	}
	var out []api.JobSpec
	for i := 1; i <= spec.Shards; i++ {
		if only == 0 || only == i {
			s := spec
			s.Shard = i
			out = append(out, s)
		}
	}
	return out, nil
}

// cancelAll takes queued or running jobs back, as far as the hub can be reached.
func (a *App) cancelAll(c *client.Client, jobs []api.Job) {
	for _, j := range jobs {
		cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		c.Cancel(cctx, j.ID)
		cancel()
	}
}

// follow streams the log until the job ends. It returns errHubLost when the hub stays unreachable
// for longer than HubGrace.
func (a *App) follow(ctx context.Context, c *client.Client, id string, out io.Writer, errMu *sync.Mutex, queueTimeout time.Duration) (api.Job, error) {
	var offset int64
	since := time.Now()
	var lostSince time.Time
	lost := func(err error) error {
		if !client.IsUnreachable(err) || ctx.Err() != nil {
			return err
		}
		if lostSince.IsZero() {
			lostSince = time.Now()
		}
		if time.Since(lostSince) > a.HubGrace {
			return errHubLost
		}
		return nil
	}
	// Wait for a device to start the job before following its log, which would otherwise stay
	// silent until then. Say why the job waits, and give up after queueTimeout when one is set.
	shown := ""
	for {
		j, err := c.Job(ctx, id)
		if err == nil {
			lostSince = time.Time{}
			if j.State != api.JobQueued && j.State != api.JobAssigned {
				break
			}
			if j.Waiting != "" && j.Waiting != shown {
				errMu.Lock() // the parts of a run follow their jobs side by side
				fmt.Fprintf(a.Err, "pcn: %s waiting for a device: %s\n", j.ID, waitingText(j))
				errMu.Unlock()
				shown = j.Waiting
			}
			if queueTimeout > 0 && time.Since(since) > queueTimeout {
				return j, errNotStarted
			}
		} else if lerr := lost(err); lerr != nil {
			return api.Job{}, lerr
		}
		select {
		case <-ctx.Done():
			return api.Job{}, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
	for {
		if ctx.Err() != nil {
			return api.Job{}, ctx.Err()
		}
		rc, err := c.Logs(ctx, id, offset, true)
		if err == nil {
			// The hub answered: an outage before this one is over, so the next one counts afresh.
			lostSince = time.Time{}
			n, _ := io.Copy(out, rc)
			rc.Close()
			offset += n
		} else if lerr := lost(err); lerr != nil {
			return api.Job{}, lerr
		}
		j, err := c.Job(ctx, id)
		if err == nil {
			lostSince = time.Time{}
			if j.State.Terminal() {
				if rc, err := c.Logs(ctx, id, offset, false); err == nil {
					io.Copy(out, rc)
					rc.Close()
				}
				return j, nil
			}
		} else if lerr := lost(err); lerr != nil {
			return api.Job{}, lerr
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

// fetchOutputs brings a job's outputs into the project. The hub's signature is checked first and
// the archive must be exactly the one it signed; otherwise nothing is written. The signed
// statement is kept for pcn verify.
func (a *App) fetchOutputs(ctx context.Context, c *client.Client, j api.Job, root, project string) error {
	caPEM, err := a.caPEM()
	if err != nil {
		return err
	}
	att, err := c.Attestation(ctx, j.ID)
	if err != nil {
		return fmt.Errorf("no signature from the hub: %w", err)
	}
	st, err := attest.Verify(att, caPEM)
	if err != nil {
		return err
	}
	if st.Job != j.ID || st.Result != j.ResultBlob {
		return errors.New("the signature belongs to another result")
	}
	tmp, err := os.CreateTemp("", "pcn-result-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	rc, err := c.Blob(ctx, j.ResultBlob)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(tmp, h), rc)
	rc.Close()
	if err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != st.Result {
		return errors.New("the result archive does not match its signature")
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if st.State == api.JobSucceeded {
		// A good build replaces its artifacts as a whole, so no file of an older build stays.
		if err := clearArtifacts(root, j.Spec.Outputs.Artifacts); err != nil {
			return err
		}
	}
	if err := extractOutputs(tmp, root, j.Spec, a.Err); err != nil {
		return err
	}
	b, err := json.MarshalIndent(att, "", "  ")
	if err != nil {
		return err
	}
	return writeRecord(attestationPath(a.Paths.Data, project, j.Spec), b)
}

// writeRecord stores a signed statement (.json) or a local one (.local) and removes the other
// kind, so pcn verify always sees the last result.
func writeRecord(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := pki.WriteFileAtomic(path, b, 0o600); err != nil {
		return err
	}
	other := strings.TrimSuffix(path, ".json") + ".local"
	if strings.HasSuffix(path, ".local") {
		other = strings.TrimSuffix(path, ".local") + ".json"
	}
	if err := os.Remove(other); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// attestationPath is where the signed statement of a job's last fetched result is kept: outside
// the working tree, so it never shows up in git or in the next snapshot.
func attestationPath(dataDir, project string, spec api.JobSpec) string {
	name := spec.Name
	if spec.Shards > 1 && spec.Shard > 0 {
		name = fmt.Sprintf("%s-%d", name, spec.Shard)
	}
	return filepath.Join(dataDir, "attest", project, name+".json")
}

// clearArtifacts removes the declared artifact paths below root. The whole project (".") and
// anything in .git are never removed.
func clearArtifacts(root string, artifacts []string) error {
	for _, a := range artifacts {
		c := path.Clean(a)
		if c == "." || c == ".git" || strings.HasPrefix(c, ".git/") || api.ValidateRelPath(c) != nil {
			continue
		}
		p := filepath.Join(root, filepath.FromSlash(c))
		info, err := os.Lstat(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := ensureInside(root, filepath.Dir(p)); err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			err = os.Remove(p)
		} else {
			err = fsutil.RemoveAll(p)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// ensureInside refuses a directory that resolves outside root through a symlink.
func ensureInside(root, dir string) error {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(realRoot, realDir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s is outside the project", dir)
	}
	return nil
}

// caPEM is the hub CA this device trusts.
func (a *App) caPEM() ([]byte, error) {
	id, err := a.identity()
	if err != nil {
		return nil, err
	}
	return os.ReadFile(id.CAPath())
}

// extractOutputs writes a result archive into the project. Only the declared output paths are
// accepted and no symlinks, so a result can never touch anything else in the working tree.
func extractOutputs(r io.Reader, root string, spec api.JobSpec, msg io.Writer) error {
	declared := append(append([]string{}, spec.Outputs.Reports...), spec.Outputs.Artifacts...)
	allow := func(name string, typ byte) bool {
		if typ == tar.TypeSymlink {
			return false
		}
		for _, d := range declared {
			d = strings.TrimSuffix(path.Clean(d), "/")
			if name == d || strings.HasPrefix(name, d+"/") {
				return true
			}
		}
		return false
	}
	if err := snapshot.ExtractFiltered(r, root, snapshot.DefaultMaxBytes, allow); err != nil {
		return err
	}
	fmt.Fprintf(msg, "pcn: outputs written to %s\n", root)
	return nil
}

// finish prints the outcome and turns it into the exit code.
func (a *App) finish(j api.Job, o runOptions) error {
	a.report(j)
	if o.JSON {
		if err := printJSON(a.Out, j); err != nil {
			return err
		}
	}
	return jobExit(j)
}

// finishAll is finish for the parts of a split job: it reports each and exits with the code of
// the first part that did not succeed.
func (a *App) finishAll(jobs []api.Job, o runOptions) error {
	if len(jobs) == 1 {
		return a.finish(jobs[0], o)
	}
	var failed []api.Job
	for _, j := range jobs {
		a.report(j)
		if j.State != api.JobSucceeded {
			failed = append(failed, j)
		}
	}
	if len(failed) > 0 {
		labels := make([]string, len(failed))
		for i, j := range failed {
			labels[i] = j.Spec.Label()
		}
		fmt.Fprintf(a.Err, "pcn: %d of %d parts failed: %s\n", len(failed), len(jobs), strings.Join(labels, ", "))
		if len(failed) < len(jobs) && !failed[0].Local {
			split := ""
			if o.Shards > 0 {
				split = fmt.Sprintf(" --shards %d", o.Shards)
			}
			fmt.Fprintf(a.Err, "pcn: pcn run %s%s --failed repeats only those\n", failed[0].Spec.Name, split)
		}
	}
	if o.JSON {
		if err := printJSON(a.Out, jobs); err != nil {
			return err
		}
	}
	if len(failed) == 0 {
		return nil
	}
	return jobExit(failed[0])
}

func (a *App) report(j api.Job) {
	where := j.Device
	if j.Local {
		where = "this machine"
	}
	took := ""
	if !j.Started.IsZero() && !j.Finished.IsZero() {
		took = " in " + j.Finished.Sub(j.Started).Round(time.Second).String()
	}
	label := ""
	if j.Spec.Shards > 1 {
		label = " (" + j.Spec.Label() + ")"
	}
	if j.Reused != "" {
		fmt.Fprintf(a.Err, "pcn: %s%s %s without running, with the result of %s (--fresh runs it)\n", j.ID, label, j.State, j.Reused)
		return
	}
	fmt.Fprintf(a.Err, "pcn: %s%s %s on %s%s\n", j.ID, label, j.State, where, took)
	if j.Error != "" {
		fmt.Fprintf(a.Err, "pcn: %s\n", j.Error)
	}
}

func jobExit(j api.Job) error {
	switch j.State {
	case api.JobSucceeded:
		return nil
	case api.JobFailed:
		if j.ExitCode != nil && *j.ExitCode != 0 {
			return exitCode(*j.ExitCode)
		}
		return exitCode(ExitPCNError)
	case api.JobTimedOut:
		return exitCode(ExitTimeout)
	case api.JobCancelled:
		return exitCode(ExitCanceled)
	default:
		return exitCode(ExitPCNError)
	}
}

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func newSubmitKey() string {
	b := make([]byte, 12)
	rand.Read(b)
	return hex.EncodeToString(b)
}
