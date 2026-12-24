package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/prompt"
)

func (a *App) assignCmd() *cobra.Command {
	var force, first, auto, asJSON bool
	cmd := &cobra.Command{
		Use:   "assign <job> [device]",
		Short: "Decide where and when a waiting job runs, against the forecast",
		Long: `The hub gives a waiting job to the device that finishes it first. Here you decide yourself:

  pcn assign j-1a2b mac            only on mac, as soon as it takes jobs and has room
  pcn assign j-1a2b mac --force    on mac now, even while it is paused, in use, on battery or full
  pcn assign j-1a2b --first        before every other waiting job; where it runs stays as it is
  pcn assign j-1a2b --auto         leave it to the hub, also where it was sent to one device

With --force the job gets no more than the device gives to jobs. What cannot work stays out of the
question: a device that is off and cannot be woken, another processor architecture, missing isolation,
too little memory.`,
		Args: upTo(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			p := api.Placement{Force: force, First: first}
			if len(args) > 1 {
				p.Device = args[1]
			}
			if auto && (p.Set() || len(args) > 1) {
				return errors.New("--auto leaves everything to the hub and goes with nothing else")
			}
			c, err := a.client()
			if err != nil {
				return err
			}
			j, picked, err := a.pickJob(cmd, c, args, "Decide about which job?", true)
			if err != nil {
				return err
			}
			if !auto && !p.Set() {
				if !picked && a.Prompt == nil {
					return errors.New("name a device, or use --first or --auto")
				}
				if p, err = a.askPlacement(cmd.Context(), c, j.ID); err != nil {
					return err
				}
			}
			if p.Force && p.Device == "" {
				return errors.New("--force needs a device")
			}
			if p, err = keepDevice(cmd.Context(), c, j.ID, p); err != nil {
				return err
			}
			j, err = c.Place(cmd.Context(), j.ID, p)
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(a.Out, j)
			}
			fmt.Fprintf(a.Out, "%s: %s\n", j.ID, placementText(j))
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "start it there although the hub would not now")
	cmd.Flags().BoolVar(&first, "first", false, "before every other waiting job")
	cmd.Flags().BoolVar(&auto, "auto", false, "leave the job to the hub again")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

// keepDevice lets a job that is only put first stay on the device that was decided before.
func keepDevice(ctx context.Context, c *client.Client, id string, p api.Placement) (api.Placement, error) {
	if !p.First || p.Device != "" {
		return p, nil
	}
	j, err := c.Job(ctx, id)
	if err == nil && j.Placement != nil {
		p.Device, p.Force = j.Placement.Device, j.Placement.Force
	}
	return p, err
}

// askPlacement offers what can be done with a waiting job: each device with its forecast or what speaks
// against it, best first.
func (a *App) askPlacement(ctx context.Context, c *client.Client, id string) (api.Placement, error) {
	j, err := c.Job(ctx, id)
	if err != nil {
		return api.Placement{}, err
	}
	choices := map[string]api.Placement{"first": {First: true}, "auto": {}}
	var opts []prompt.Option
	for _, e := range j.Estimates {
		switch {
		case e.Eligible && !e.Busy:
			choices[e.Device] = api.Placement{Device: e.Device}
			opts = append(opts, prompt.Option{Value: e.Device, Label: "Run on " + e.Device, Detail: "done in about " + short(e.Finish.D())})
		case e.CanForce:
			why := e.Reason
			if e.Busy {
				why = "busy"
			}
			choices[e.Device] = api.Placement{Device: e.Device, Force: true}
			opts = append(opts, prompt.Option{Value: e.Device, Label: "Start on " + e.Device + " anyway", Detail: why})
		}
	}
	opts = append(opts, prompt.Option{Value: "first", Label: "Put it first", Detail: "before every other waiting job"})
	if j.Placement != nil {
		opts = append(opts, prompt.Option{Value: "auto", Label: "Leave it to the hub", Detail: "now " + placementText(j)})
	}
	v, err := a.Prompt.Choose(ctx, "What about "+j.Spec.Project+"/"+j.Spec.Label()+"?", opts)
	return choices[v], err
}

// placementText says what was decided about a job by hand.
func placementText(j api.Job) string {
	p := j.Placement
	switch {
	case p == nil || !p.Set():
		return "left to the hub"
	case p.Force:
		return "starts on " + p.Device + " now"
	case p.Device != "" && p.First:
		return "first on " + p.Device
	case p.Device != "":
		return "only on " + p.Device
	}
	return "first in the queue"
}
