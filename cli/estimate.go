package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/snapshot"
)

func (a *App) estimateCmd() *cobra.Command {
	var asJSON, offload bool
	cmd := &cobra.Command{
		Use:   "estimate <job>",
		Short: "Show where a job of this project would finish first, without running it",
		Args:  upTo(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			job, _, err := a.pickProjectJob(cmd, args, "Estimate which job?")
			if err != nil {
				return err
			}
			est, err := a.estimate(cmd.Context(), a.Dir, job, offload)
			if err != nil {
				return err
			}
			if asJSON {
				enc := json.NewEncoder(a.Out)
				enc.SetIndent("", "  ")
				return enc.Encode(est)
			}
			printEstimate(a.Out, est)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the estimate as JSON")
	cmd.Flags().BoolVar(&offload, "offload", false, "as with run --offload: leave out the server")
	return cmd
}

// estimate sizes the snapshot the job would send and asks the hub.
func (a *App) estimate(ctx context.Context, dir, job string, offload bool) (api.Estimate, error) {
	p, err := loadProject(dir)
	if err != nil {
		return api.Estimate{}, err
	}
	spec, err := p.File.Job(job)
	if err != nil {
		return api.Estimate{}, err
	}
	if offload {
		spec.AvoidTags = []string{api.TagVPS}
	}
	var n countingWriter
	if _, err := snapshot.Create(p.Root, &n, snapshot.DefaultMaxBytes); err != nil {
		return api.Estimate{}, fmt.Errorf("snapshot: %w", err)
	}
	c, err := a.client()
	if err != nil {
		return api.Estimate{}, err
	}
	return c.Estimate(ctx, api.EstimateRequest{Spec: spec, SnapshotBytes: api.Bytes(n)})
}

type countingWriter int64

func (c *countingWriter) Write(p []byte) (int, error) {
	*c += countingWriter(len(p))
	return len(p), nil
}

func printEstimate(w io.Writer, e api.Estimate) {
	fmt.Fprintf(w, "%s/%s", e.Project, e.Job)
	if e.Shards > 1 {
		fmt.Fprintf(w, "  (one of %d parts)", e.Shards)
	}
	if e.Accuracy != nil {
		fmt.Fprintf(w, "  (past forecasts off by %.0f %% in the middle, %d runs)", e.Accuracy.MedianError*100, e.Accuracy.Runs)
	}
	fmt.Fprintln(w)
	if len(e.Devices) == 0 {
		fmt.Fprintln(w, "  "+api.NewReason(api.ReasonCodeNoDevice).Text())
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, d := range e.Devices {
		if !d.Eligible {
			fmt.Fprintf(tw, "  %s\t-\t\t\t%s\n", d.Device, d.Reason)
			continue
		}
		mark := ""
		if d.Device == e.Best {
			mark = "  <- best"
		}
		note := d.Basis
		if d.Busy {
			note = "busy, waits about " + short(d.Wait.D()) + "; " + note
		}
		for _, more := range []string{runText(d), getsText(d)} {
			if more != "" {
				note += ", " + more
			}
		}
		if d.Slows >= api.Duration(time.Second) {
			note += ", slows what runs there by " + short(d.Slows.D())
		}
		if d.Wake > 0 {
			note = "asleep, wakes in about " + short(d.Wake.D()) + "; " + note
		}
		fmt.Fprintf(tw, "  %s\t~%s\t%s to %s\t%s\t%s%s\n", d.Device, short(d.Finish.D()), short(d.Low.D()), short(d.High.D()),
			d.Confidence, note, mark)
	}
	tw.Flush()
	if likely := usesLikely(e.Uses); likely != "" {
		fmt.Fprintln(w, "  needs "+likely)
	}
}
