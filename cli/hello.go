package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/prompt"
)

// helloFile is a project that runs on every device: a small public image, and no network, which a device
// allows only once its isolation is proven.
const helloFile = `version: 1
project: pcn
jobs:
  hello:
    image: debian:stable-slim
    run: echo "Hello from a container on $(uname -m) with $PCN_CPUS CPUs"
    network: none
    timeout: 10m
    resources:
      cpus: 1
      memory: 256M
`

// helloQueue leaves time for a device that starts its agent just now.
const helloQueue = 5 * time.Minute

func (a *App) helloCmd() *cobra.Command {
	var local bool
	cmd := &cobra.Command{
		Use:   "hello [device]",
		Short: "Run a small job to see that everything works",
		Long: `Sends a job that only says hello: to the device you name, or wherever the hub sends it. It takes the
same way as every job, so when it comes back your own jobs can run there too.`,
		Args: upTo(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if local && len(args) > 0 {
				return errors.New("--local is this machine; leave out the device")
			}
			return a.hello(cmd.Context(), first(args), local)
		},
	}
	cmd.Flags().BoolVar(&local, "local", false, "run it on this machine without the hub")
	return cmd
}

func (a *App) hello(ctx context.Context, device string, local bool) error {
	if !local {
		if err := a.canGreet(ctx, device); err != nil {
			return err
		}
	}
	if err := hasGit(); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "pcn-hello-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, api.ProjectFileName), []byte(helloFile), 0o644); err != nil {
		return err
	}
	if out, err := exec.CommandContext(ctx, "git", "init", "--quiet", dir).CombinedOutput(); err != nil {
		return fmt.Errorf("git init: %w: %s", err, out)
	}
	there := *a
	there.Dir = dir
	jobs, err := there.run(ctx, runOptions{Job: "hello", Wait: true, NoFallback: true, Device: device, Local: local, QueueTimeout: helloQueue})
	if err != nil {
		return err
	}
	where := "This machine"
	if !local {
		where = jobs[0].Device
	}
	fmt.Fprintf(a.Out, "%s works. In a project of yours, go on with: pcn init\n", where)
	return nil
}

// canGreet says at once what would otherwise come out after minutes in the queue.
func (a *App) canGreet(ctx context.Context, device string) error {
	c, err := a.client()
	if err != nil {
		return err
	}
	devices, err := c.Devices(ctx)
	if err != nil {
		return err
	}
	runs := func(d api.Device) bool { return slices.Contains(d.Roles, api.RoleAgent) }
	if device == "" {
		if !slices.ContainsFunc(devices, runs) {
			return errors.New("no device in your network runs jobs yet; pcn invite adds one")
		}
		if !slices.ContainsFunc(devices, func(d api.Device) bool { return couldTake(d, api.JobSpec{Network: api.NetworkNone}) }) {
			return errors.New("no device can take a job right now; pcn devices shows why")
		}
		return nil
	}
	i := slices.IndexFunc(devices, func(d api.Device) bool { return d.Name == device })
	switch {
	case i < 0:
		return fmt.Errorf("no device %q; pcn devices lists them", device)
	case !runs(devices[i]):
		return fmt.Errorf("%s only sends jobs and does not run any", device)
	case devices[i].Paused != api.PauseOff:
		return fmt.Errorf("%s is paused; pcn pause %s --resume lets it take jobs again", device, device)
	}
	return nil
}

// offerHello asks for a first job on a device that was just let in.
func (a *App) offerHello(ctx context.Context, in api.Invitation) error {
	if a.Prompt == nil || !slices.Contains(in.Roles, api.RoleAgent) {
		return nil
	}
	v, err := a.Prompt.Choose(ctx, "Run a small job on "+in.Device+" to see that everything works?", []prompt.Option{
		{Value: "yes", Label: "Yes", Detail: "waits until pcn-agent runs there"},
		{Value: "no", Label: "Not now", Detail: "later with pcn hello " + in.Device},
	})
	if err != nil || v != "yes" {
		return err
	}
	return a.hello(ctx, in.Device, false)
}
