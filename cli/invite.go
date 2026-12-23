package main

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/invite"
)

func (a *App) desk(ctx context.Context) (invite.Desk, error) {
	c, err := a.adminClient(ctx)
	if err != nil {
		return invite.Desk{}, err
	}
	return invite.Desk{Host: c, Out: a.Out, Prompt: a.Prompt, Hub: c.URL(), Command: "pcn"}, nil
}

func (a *App) inviteCmd() *cobra.Command {
	var u invite.Purpose
	cmd := &cobra.Command{
		Use:   "invite",
		Short: "Add a device: shows a code for it and lets it in",
		Long: `Shows a code to type on the new device. The new device then shows a number; type it here to let it in.
Without a terminal, let it in with pcn confirm.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// Before the questions: whoever may not invite should not have to answer them.
			d, err := a.desk(cmd.Context())
			if err != nil {
				return err
			}
			if err := u.Ask(cmd.Context(), a.Prompt); err != nil {
				return err
			}
			req, err := u.Request()
			if err != nil {
				return err
			}
			var in api.Invitation
			d.Joined = func(inv api.Invitation) { in = inv }
			if err := d.Invite(cmd.Context(), req); err != nil {
				return err
			}
			return a.offerHello(cmd.Context(), in)
		},
	}
	u.Flags(cmd)
	return cmd
}

func (a *App) confirmCmd() *cobra.Command {
	var device string
	cmd := &cobra.Command{
		Use:   "confirm <number>",
		Short: "Let a new device in that shows this number",
		Args:  upTo(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, err := a.desk(cmd.Context())
			if err != nil {
				return err
			}
			var in api.Invitation
			d.Joined = func(inv api.Invitation) { in = inv }
			if err := d.Confirm(cmd.Context(), first(args), device); err != nil {
				return err
			}
			return a.offerHello(cmd.Context(), in)
		},
	}
	cmd.Flags().StringVar(&device, "device", "", "which device, when several wait")
	return cmd
}

func first(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

func (a *App) joinCmd() *cobra.Command {
	var j invite.Joining
	cmd := &cobra.Command{
		Use:   "join <code>",
		Short: "Join a network with a code from pcn invite",
		Args:  upTo(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if id, err := a.identity(); err == nil {
				return fmt.Errorf("this computer is already in a network, as %q", id.Name)
			}
			j.Code = first(args)
			done, err := j.Join(cmd.Context(), a.Out, a.Prompt)
			if err != nil {
				return err
			}
			id := config.Identity{Dir: a.Paths.Config, Role: "client", Hub: done.Hub, Name: done.Name}
			if err := id.SaveEnrollment(done.KeyPEM, done.Response); err != nil {
				return err
			}
			if err := config.SaveClient(id); err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "%s is in. See your devices with pcn devices, and try them with pcn hello.\n", done.Name)
			return nil
		},
	}
	j.Flags(cmd)
	return cmd
}

func (a *App) removeCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "remove <device>",
		Short: "Remove a device from the network",
		Long:  "Removes a device. Its certificates stop working at once, and jobs that run on it start again elsewhere.\nIt needs a new invitation to come back.",
		Args:  upTo(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.adminClient(cmd.Context())
			if err != nil {
				return err
			}
			name := first(args)
			if name == "" {
				if name, err = a.pickMember(cmd, c); err != nil {
					return err
				}
			}
			if err := c.RemoveDevice(cmd.Context(), name); err != nil {
				if client.IsCode(err, api.ErrCodeNotFound) {
					return fmt.Errorf("no device %q", name)
				}
				return err
			}
			fmt.Fprintf(a.Out, "%s is removed.\n", name)
			return nil
		},
	}
}
