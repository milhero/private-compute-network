package main

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/snapshot"
)

// errHubLost means the hub stayed unreachable longer than HubGrace while waiting.
var errHubLost = errors.New("hub unreachable")

// errNotStarted means no device started the job within the queue timeout.
var errNotStarted = errors.New("job not started")

// couldTake is a quick look at whether a device can take a job soon; the hub decides for real.
func couldTake(d api.Device, spec api.JobSpec) bool {
	switch {
	case !slices.Contains(d.Roles, api.RoleAgent), !d.Online, d.Paused != api.PauseOff, d.Blocked != "":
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
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			o.Job = args[0]
			_, err := a.run(cmd.Context(), o)
			return err
		},
	}
	cmd.Flags().BoolVarP(&o.Wait, "wait", "w", false, "wait for the result and stream the log")
	cmd.Flags().BoolVar(&o.JSON, "json", false, "print the job as JSON on stdout (logs go to stderr)")
	cmd.Flags().BoolVar(&o.Local, "local", false, "run on this machine without the hub")
	cmd.Flags().StringVar(&o.Device, "device", "", "run on this device only")
	cmd.Flags().BoolVar(&o.Offload, "offload", false, "only run it on a device other than the server (tag vps); exit 125 if none can take it now (implies --no-fallback)")
	cmd.Flags().DurationVar(&o.QueueTimeout, "queue-timeout", 0, "give up with exit 125 if no device started the job within this time (default 2m with --offload)")
	cmd.Flags().BoolVar(&o.NoFallback, "no-fallback", false, "never run on this machine; exit 125 when the hub is unreachable (for scripts with their own fallback)")
	return cmd
}

// run executes `pcn run` and returns the final job (or the queued job without --wait).
func (a *App) run(ctx context.Context, o runOptions) (api.Job, error) {
	p, err := loadProject(a.Dir)
	if err != nil {
		return api.Job{}, err
	}
	spec, err := p.File.Job(o.Job)
	if err != nil {
		return api.Job{}, err
	}
	logOut := a.Out
	if o.JSON {
		logOut = a.Err
	}
	if err := os.MkdirAll(a.Paths.Data, 0o700); err != nil {
		return api.Job{}, err
	}
	f, err := os.CreateTemp(a.Paths.Data, "snapshot-*.tar.zst")
	if err != nil {
		return api.Job{}, err
	}
	snapPath := f.Name()
	defer os.Remove(snapPath)
	info, err := snapshot.Create(p.Root, f, snapshot.DefaultMaxBytes)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return api.Job{}, fmt.Errorf("snapshot: %w", err)
	}

	if o.Local {
		return a.runLocal(ctx, p, spec, snapPath, info, o, logOut, "")
	}
	c, err := a.client()
	if err != nil {
		return api.Job{}, err
	}
	if o.Offload {
		o.NoFallback = true
		if o.QueueTimeout == 0 {
			o.QueueTimeout = 2 * time.Minute
		}
		spec.AvoidTags = []string{api.TagVPS}
		devices, err := c.Devices(ctx)
		if err != nil {
			return api.Job{}, &exitError{code: ExitPCNError, err: fmt.Errorf("hub unreachable: %v", err)}
		}
		if !slices.ContainsFunc(devices, func(d api.Device) bool { return couldTake(d, spec) }) {
			return api.Job{}, &exitError{code: ExitPCNError, err: errors.New("no device other than the server can take the job right now")}
		}
	}
	submit := func() (api.Job, error) {
		sha, _, err := c.PutFile(ctx, snapPath)
		if err != nil {
			return api.Job{}, err
		}
		return c.Submit(ctx, api.SubmitRequest{Spec: spec, SnapshotBlob: sha, Commit: info.Commit, Dirty: info.Dirty, Device: o.Device})
	}
	job, err := submit()
	if err != nil {
		if client.IsUnreachable(err) && ctx.Err() == nil {
			if o.NoFallback {
				return api.Job{}, &exitError{code: ExitPCNError, err: fmt.Errorf("hub unreachable: %v", err)}
			}
			if !o.Wait {
				return api.Job{}, &exitError{code: ExitPCNError, err: fmt.Errorf("hub unreachable (%v); with --wait the job runs on this machine instead", err)}
			}
			fmt.Fprintln(a.Err, "pcn: hub unreachable, running locally")
			return a.runLocal(ctx, p, spec, snapPath, info, o, logOut, "")
		}
		return api.Job{}, err
	}
	a.flushSpool(ctx, c)
	fmt.Fprintf(a.Err, "pcn: %s queued (%s/%s, %s, %d files)\n", job.ID, spec.Project, spec.Name, api.Bytes(info.Bytes), info.Files)
	if !o.Wait {
		if o.JSON {
			return job, printJSON(a.Out, job)
		}
		fmt.Fprintln(a.Out, job.ID)
		return job, nil
	}

	final, err := a.follow(ctx, c, job.ID, logOut, o.QueueTimeout)
	switch {
	case errors.Is(err, errNotStarted):
		cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		c.Cancel(cctx, job.ID)
		cancel()
		return job, &exitError{code: ExitPCNError, err: fmt.Errorf("no device started %s within %s", job.ID, o.QueueTimeout)}
	case errors.Is(err, errHubLost) && o.NoFallback:
		return job, &exitError{code: ExitPCNError, err: fmt.Errorf("lost the hub while waiting for %s", job.ID)}
	case errors.Is(err, errHubLost):
		fmt.Fprintln(a.Err, "pcn: hub unreachable, running locally")
		return a.runLocal(ctx, p, spec, snapPath, info, o, logOut, job.ID)
	case ctx.Err() != nil:
		fmt.Fprintf(a.Err, "\npcn: cancelling %s\n", job.ID)
		cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		c.Cancel(cctx, job.ID)
		cancel()
		return job, exitCode(ExitCanceled)
	case err != nil:
		return job, err
	}
	if final.ResultBlob != "" {
		if err := a.fetchOutputs(ctx, c, final.ResultBlob, p.Root, spec); err != nil {
			fmt.Fprintf(a.Err, "pcn: could not fetch outputs: %v\n", err)
		}
	}
	return final, a.finish(final, o)
}

// follow streams the log until the job ends. It returns errHubLost when the hub stays unreachable
// for longer than HubGrace.
func (a *App) follow(ctx context.Context, c *client.Client, id string, out io.Writer, queueTimeout time.Duration) (api.Job, error) {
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
	// With a queue timeout, wait for a device to start the job before following its log, which
	// would otherwise block until the job ends.
	for queueTimeout > 0 {
		j, err := c.Job(ctx, id)
		if err == nil {
			lostSince = time.Time{}
			if j.State != api.JobQueued && j.State != api.JobAssigned {
				break
			}
			if time.Since(since) > queueTimeout {
				return j, errNotStarted
			}
		} else if lerr := lost(err); lerr != nil {
			return api.Job{}, lerr
		}
		select {
		case <-ctx.Done():
			return api.Job{}, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	for {
		if ctx.Err() != nil {
			return api.Job{}, ctx.Err()
		}
		rc, err := c.Logs(ctx, id, offset, true)
		if err == nil {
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

func (a *App) fetchOutputs(ctx context.Context, c *client.Client, sha, root string, spec api.JobSpec) error {
	rc, err := c.Blob(ctx, sha)
	if err != nil {
		return err
	}
	defer rc.Close()
	return extractOutputs(rc, root, spec, a.Err)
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
	where := j.Device
	if j.Local {
		where = "this machine"
	}
	took := ""
	if !j.Started.IsZero() && !j.Finished.IsZero() {
		took = " in " + j.Finished.Sub(j.Started).Round(time.Second).String()
	}
	fmt.Fprintf(a.Err, "pcn: %s %s on %s%s\n", j.ID, j.State, where, took)
	if j.Error != "" {
		fmt.Fprintf(a.Err, "pcn: %s\n", j.Error)
	}
	if o.JSON {
		if err := printJSON(a.Out, j); err != nil {
			return err
		}
	}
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
