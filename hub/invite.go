package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/server"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/invite"
	"github.com/milhero/private-compute-network/internal/lan"
	"github.com/milhero/private-compute-network/internal/pki"
	"github.com/milhero/private-compute-network/internal/prompt"
)

// ownStore lets the hub itself make invitations, for the first device and when no other is at hand.
type ownStore struct{ *store.Store }

const hubAdmin = "hub-admin"

func (o ownStore) Invite(_ context.Context, req api.InvitationRequest) (api.Invitation, error) {
	return server.Invite(o.Store, hubAdmin, req)
}

func (o ownStore) Invitations(context.Context) ([]api.Invitation, error) {
	return o.Store.Invitations()
}

func (o ownStore) Invitation(_ context.Context, id string) (api.Invitation, error) {
	inv, err := o.Store.Invitation(id)
	return inv.Invitation, err
}

func (o ownStore) ConfirmInvitation(_ context.Context, id, number string) (api.Invitation, error) {
	inv, err := server.Confirm(o.Store, hubAdmin, id, number)
	if errors.Is(err, store.ErrWrongNumber) {
		err = &client.Error{Status: http.StatusConflict, APIError: api.APIError{Code: api.ErrCodeWrongNumber, Message: err.Error()}}
	}
	return inv, err
}

func (o ownStore) WithdrawInvitation(_ context.Context, id string) error {
	return o.Store.WithdrawInvitation(id)
}

func hubDesk(configPath string, p prompt.Prompter) (invite.Desk, *store.Store, error) {
	c, err := loadConfig(configPath)
	if err != nil {
		return invite.Desk{}, nil, err
	}
	caPEM, err := os.ReadFile(filepath.Join(c.path("ca"), "ca.crt"))
	if err != nil {
		return invite.Desk{}, nil, err
	}
	fp, err := pki.Fingerprint(caPEM)
	if err != nil {
		return invite.Desk{}, nil, err
	}
	hub := c.url(fp)
	if c.Discovery {
		hub = "https://" + lan.HubName(fp)
	}
	st, err := openStore(c)
	return invite.Desk{Host: ownStore{st}, Out: os.Stdout, Prompt: p, Hub: hub, Command: "pcn-hub"}, st, err
}

// running reports whether a hub answers on this one's port here.
func running(configPath string) bool {
	c, err := loadConfig(configPath)
	if err != nil {
		return false
	}
	host, port, err := net.SplitHostPort(c.Listen)
	if err != nil {
		return false
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", net.JoinHostPort(host, port), pki.FirstContactTLS())
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// firstComputer is true until somebody's own computer is in the network.
func firstComputer(devices []api.Device) bool {
	return !slices.ContainsFunc(devices, func(d api.Device) bool {
		return slices.Contains(d.Roles, api.RoleClient) || slices.Contains(d.Roles, api.RoleAdmin)
	})
}

func inviteCmd(configPath *string, p prompt.Prompter) *cobra.Command {
	var u invite.Purpose
	cmd := &cobra.Command{
		Use:   "invite",
		Short: "Add a device: shows a code for it and lets it in",
		Long: `Shows a code to type on the new device. The new device then shows a number; type it here to let it in.

The first computer that sends jobs may also add and remove devices, with pcn invite and pcn remove.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			d, st, err := hubDesk(*configPath, p)
			if err != nil {
				return err
			}
			defer st.Close()
			devices, err := st.Devices()
			if err != nil {
				return err
			}
			asked := u.Admin
			first := firstComputer(devices) && len(u.Projects) == 0
			u.Admin = asked || first
			if err := u.Ask(cmd.Context(), p); err != nil {
				return err
			}
			if u.For == invite.Run {
				u.Admin = asked
			}
			req, err := u.Request()
			if err != nil {
				return err
			}
			if err := server.CheckGrant(req.Roles, req.Projects, req.Tags); err != nil {
				return err
			}
			if !running(*configPath) {
				fmt.Fprintln(os.Stderr, "note: the hub is not running, so nobody can join yet; start it with pcn-hub service install or pcn-hub serve")
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			return d.Invite(ctx, req)
		},
	}
	u.Flags(cmd)
	return cmd
}

func confirmCmd(configPath *string, p prompt.Prompter) *cobra.Command {
	var device string
	cmd := &cobra.Command{
		Use:   "confirm <number>",
		Short: "Let a new device in that shows this number",
		Args:  upTo(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, st, err := hubDesk(*configPath, p)
			if err != nil {
				return err
			}
			defer st.Close()
			number := ""
			if len(args) > 0 {
				number = args[0]
			}
			return d.Confirm(cmd.Context(), number, device)
		},
	}
	cmd.Flags().StringVar(&device, "device", "", "which device, when several wait")
	return cmd
}

// giveRoles is pcn-hub grant. list is one role or several with commas between them, for those that
// only go together.
func giveRoles(st *store.Store, name, list string) error {
	d, err := st.Device(name)
	if err != nil {
		return err
	}
	have, err := st.DeviceRoles(name)
	if err != nil {
		return err
	}
	all, more := slices.Clone(have), []api.Role{}
	for r := range strings.SplitSeq(list, ",") {
		if role := api.Role(strings.TrimSpace(r)); !slices.Contains(all, role) {
			all, more = append(all, role), append(more, role)
		}
	}
	if slices.Contains(more, api.RoleAdmin) && !slices.Contains(all, api.RoleClient) && len(d.Projects) == 0 {
		return fmt.Errorf("the admin role needs the client role: pcn-hub grant %s client,admin", name)
	}
	if _, err := parseRoles(joinRoles(all), d.Projects); err != nil {
		return err
	}
	for _, role := range more {
		if err := st.GrantRole(name, role); err != nil {
			return err
		}
		_ = st.Audit(hubAdmin, "grant", name, string(role))
	}
	fmt.Println(grantMessage(strings.ReplaceAll(list, ",", " and "), d))
	return nil
}

// takeRole is pcn-hub grant --remove.
func takeRole(st *store.Store, name string, role api.Role) error {
	have, err := st.DeviceRoles(name)
	if err != nil {
		return err
	}
	if !slices.Contains(have, role) {
		return fmt.Errorf("%s does not have the role %s", name, role)
	}
	if left := slices.DeleteFunc(slices.Clone(have), func(r api.Role) bool { return r == role }); role == api.RoleClient && slices.Contains(left, api.RoleAdmin) {
		return errors.New("the admin role needs the client role; take admin away first")
	}
	if err := st.RemoveRole(name, role); err != nil {
		return err
	}
	_ = st.Audit(hubAdmin, "ungrant", name, string(role))
	fmt.Printf("took %s from %s\n", role, name)
	return nil
}
