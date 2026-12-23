package main

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/prompt"
)

type answers struct {
	t    *testing.T
	list []string
}

func (a *answers) next() string {
	if len(a.list) == 0 {
		a.t.Fatal("asked once too often")
	}
	v := a.list[0]
	a.list = a.list[1:]
	return v
}

func (a *answers) Choose(_ context.Context, _ string, _ []prompt.Option) (string, error) {
	return a.next(), nil
}

func (a *answers) Ask(_ context.Context, q prompt.Question) (string, error) {
	v := a.next()
	if v != "" && q.Check != nil {
		if err := q.Check(v); err != nil {
			a.t.Fatal(err)
		}
	}
	return v, nil
}

func command(use string) *cobra.Command {
	root := &cobra.Command{Use: "pcn-hub"}
	cmd := &cobra.Command{Use: use, Run: func(*cobra.Command, []string) {}}
	cmd.Flags().String("roles", "agent", "")
	root.AddCommand(cmd)
	cmd.SetContext(context.Background())
	return cmd
}

func TestMissingArguments(t *testing.T) {
	devices := []api.Device{{Name: "mac", Roles: []api.Role{api.RoleAgent}}, {Name: "pc"}}
	revoke := command("revoke <device>")
	if _, err := pickEnrolled(revoke, nil, nil, devices, ""); err == nil || !strings.Contains(err.Error(), "the device is missing: pcn-hub revoke <device>\navailable: mac, pc") {
		t.Fatalf("%v", err)
	}
	if n, err := pickEnrolled(revoke, nil, []string{"pc"}, nil, ""); n != "pc" || err != nil {
		t.Fatal(n, err)
	}
	if n, err := pickEnrolled(revoke, &answers{t, []string{"mac"}}, nil, devices, ""); n != "mac" || err != nil {
		t.Fatal(n, err)
	}
	// Only roles the device lacks are offered.
	if _, err := pickRole(command("grant <device> <role>"), nil, []string{"mac"}, []api.Role{api.RoleAgent}); err == nil || !strings.HasSuffix(err.Error(), "available: client, operator, observer, submit, admin") {
		t.Fatalf("%v", err)
	}
}

func TestCodeAsksWhatTheDeviceIsFor(t *testing.T) {
	r := codeRequest{Roles: "agent"}
	if err := r.complete(command("code"), nil); err == nil || !strings.Contains(err.Error(), "--name is missing") {
		t.Fatalf("%v", err)
	}
	if err := r.complete(command("code"), &answers{t, []string{"server", "agent", "vps, away"}}); err != nil {
		t.Fatal(err)
	}
	if r.Name != "server" || r.Roles != "agent" || strings.Join(r.Tags, "+") != "vps+away" {
		t.Fatalf("%+v", r)
	}
	r = codeRequest{Roles: "agent"}
	if err := r.complete(command("code"), &answers{t, []string{"ci", "submit", "web-shop"}}); err != nil || len(r.Projects) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	// With a name, everything else has its default as before.
	r = codeRequest{Name: "pc", Roles: "agent"}
	if err := r.complete(command("code"), &answers{t: t}); err != nil {
		t.Fatal(err)
	}
}
