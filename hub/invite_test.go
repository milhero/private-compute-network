package main

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/internal/join"
)

func inviteHere(t *testing.T, path string, args ...string) error {
	t.Helper()
	cmd := inviteCmd(&path, nil)
	cmd.SetArgs(args)
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	return cmd.ExecuteContext(context.Background())
}

func TestFirstComputerManagesDevices(t *testing.T) {
	path, _, c := newHub(t, setupOptions{Discovery: true})
	st, err := openStore(c)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// open returns the roles of the only invitation and takes it back.
	open := func() []api.Role {
		t.Helper()
		list, err := st.Invitations()
		if err != nil || len(list) != 1 {
			t.Fatalf("%+v %v", list, err)
		}
		if err := st.WithdrawInvitation(list[0].ID); err != nil {
			t.Fatal(err)
		}
		return list[0].Roles
	}
	for _, step := range []struct {
		args string
		want []api.Role
	}{
		// A server or a computer limited to a project is nobody's own computer.
		{"--for run", []api.Role{api.RoleAgent}},
		{"--for run --app", []api.Role{api.RoleAgent, api.RoleOperator}},
		{"--for send --projects web", []api.Role{api.RoleSubmit}},
		{"--for both", []api.Role{api.RoleAgent, api.RoleClient, api.RoleAdmin}},
	} {
		if err := inviteHere(t, path, strings.Fields(step.args)...); err != nil {
			t.Fatal(err)
		}
		if got := open(); !slices.Equal(got, step.want) {
			t.Errorf("%s: %v, want %v", step.args, got, step.want)
		}
	}
	if err := st.Enroll("mac", store.Grant{Roles: []api.Role{api.RoleAgent, api.RoleClient}}); err != nil {
		t.Fatal(err)
	}
	if err := inviteHere(t, path, "--for", "send"); err != nil {
		t.Fatal(err)
	}
	if got := open(); !slices.Equal(got, []api.Role{api.RoleClient}) {
		t.Errorf("the second computer: %v", got)
	}
	if err := inviteHere(t, path); err == nil || !strings.Contains(err.Error(), "--for is missing") {
		t.Error(err)
	}
	if err := inviteHere(t, path, "--for", "run", "--projects", "web", "--admin"); err == nil || !strings.Contains(err.Error(), "admin") {
		t.Errorf("a device limited to a project may manage others: %v", err)
	}
}

func TestHubConfirms(t *testing.T) {
	path, _, c := newHub(t, setupOptions{Discovery: true})
	d, st, err := hubDesk(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if !strings.HasSuffix(d.Hub, ".local") || !c.Discovery {
		t.Fatalf("invites to %s", d.Hub)
	}
	ctx := context.Background()
	inv, err := d.Host.Invite(ctx, api.InvitationRequest{Roles: []api.Role{api.RoleClient}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := join.Parse(inv.Code); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AnswerInvitation(inv.ID, api.JoinRequest{Name: "air", CSRPEM: "csr"}, "nonce"); err != nil {
		t.Fatal(err)
	}
	if err := d.Confirm(ctx, "123456", ""); err == nil || !strings.Contains(err.Error(), "no device waits") {
		t.Fatalf("confirmed before the device had a number: %v", err)
	}
	if _, err := st.ShowNumber(inv.ID, "123456"); err != nil {
		t.Fatal(err)
	}
	if err := d.Confirm(ctx, "654321", ""); err == nil || !strings.Contains(err.Error(), "2 tries left") {
		t.Fatal(err)
	}
	if err := d.Confirm(ctx, "123 456", "air"); err != nil {
		t.Fatal(err)
	}
	if roles, err := st.DeviceRoles("air"); err != nil || !slices.Equal(roles, []api.Role{api.RoleClient}) {
		t.Fatal(roles, err)
	}
	if err := takeRole(st, "air", api.RoleAdmin); err == nil {
		t.Fatal("took a role the device does not have")
	}
	if err := takeRole(st, "air", api.RoleClient); err == nil {
		t.Fatal("took the last role")
	}
	if err := st.GrantRole("air", api.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err := takeRole(st, "air", api.RoleClient); err == nil || !strings.Contains(err.Error(), "admin away first") {
		t.Fatalf("left an admin without client: %v", err)
	}
	if err := takeRole(st, "air", api.RoleAdmin); err != nil {
		t.Fatal(err)
	}
}

func TestGrantSeveralRolesAtOnce(t *testing.T) {
	_, _, c := newHub(t, setupOptions{Discovery: true})
	st, err := openStore(c)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Enroll("pc", store.Grant{Roles: []api.Role{api.RoleAgent, api.RoleOperator}}); err != nil {
		t.Fatal(err)
	}
	if err := giveRoles(st, "pc", "admin"); err == nil || !strings.Contains(err.Error(), "pcn-hub grant pc client,admin") {
		t.Fatalf("does not say how: %v", err)
	}
	if err := giveRoles(st, "pc", "client,nonsense"); err == nil {
		t.Fatal("granted a role that does not exist")
	}
	if have, _ := st.DeviceRoles("pc"); slices.Contains(have, api.RoleClient) {
		t.Fatalf("a refused grant left something behind: %v", have)
	}
	if err := giveRoles(st, "pc", "client, admin"); err != nil {
		t.Fatal(err)
	}
	have, err := st.DeviceRoles("pc")
	if err != nil || !slices.Contains(have, api.RoleClient) || !slices.Contains(have, api.RoleAdmin) {
		t.Fatalf("%v %v", have, err)
	}
}
