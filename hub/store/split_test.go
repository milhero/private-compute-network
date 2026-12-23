package store

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// letIn confirms an invitation for a computer that gets two identities.
func letIn(t *testing.T, s *Store, id, name string) Invitation {
	t.Helper()
	g := Grant{Roles: []api.Role{api.RoleAgent, api.RoleClient, api.RoleAdmin}, Projects: []string{"site"}}
	if _, err := s.Invite(id, []byte("key"), g, "mac", time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AnswerInvitation(id, api.JoinRequest{Name: name, System: "Linux", CSRPEM: "csr", Commitment: "c", Split: true}, "nonce"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ShowNumber(id, "123456"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmInvitation(id, "123456"); err != nil {
		t.Fatal(err)
	}
	inv, err := s.Invitation(id)
	if err != nil {
		t.Fatal(err)
	}
	return inv
}

// The desktop app of such a computer works through its agent, which therefore may do everything.
func TestSplitDeviceWithADesktopApp(t *testing.T) {
	s, _ := openTest(t)
	all := []api.Role{api.RoleAgent, api.RoleClient}
	if _, err := s.Invite("a", []byte("key"), Grant{Roles: all}, "mac", time.Hour); err != nil {
		t.Fatal(err)
	}
	r := api.JoinRequest{Name: "pc", System: "Windows", CSRPEM: "csr", Commitment: "c", Split: true, Desktop: true}
	inv, err := s.AnswerInvitation("a", r, "nonce")
	if err != nil {
		t.Fatal(err)
	}
	names, grants := inv.identities()
	if !slices.Equal(names, []string{"pc", "pc-cli"}) || !slices.Equal(grants[0].Roles, all) || !slices.Equal(grants[1].Roles, []api.Role{api.RoleClient}) {
		t.Errorf("%v %+v", names, grants)
	}
	r.Desktop = false
	if _, err := s.AnswerInvitation("a", r, "nonce"); !errors.Is(err, ErrAlreadyAnswered) {
		t.Errorf("another answer: %v", err)
	}
}

func TestSplitDevice(t *testing.T) {
	s, _ := openTest(t)
	inv := letIn(t, s, "a", "pc")
	if name, roles := inv.Sender(); name != "pc-cli" || !slices.Equal(roles, []api.Role{api.RoleClient, api.RoleAdmin}) {
		t.Errorf("sends as %s with %v", name, roles)
	}

	// An answer that got lost is asked for again; only the last code is good, and only for the agent.
	first, err := s.AgentCode(inv)
	if err != nil {
		t.Fatal(err)
	}
	code, err := s.AgentCode(inv)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemCode(first, "pc"); !errors.Is(err, ErrCodeInvalid) {
		t.Errorf("the first code still works: %v", err)
	}
	if _, err := s.RedeemCode(code, "pc-cli"); !errors.Is(err, ErrCodeInvalid) {
		t.Errorf("the agent's code works for the other name: %v", err)
	}
	g, err := s.RedeemCode(code, "pc")
	if err != nil || !slices.Equal(g.Roles, []api.Role{api.RoleAgent}) || !slices.Equal(g.Projects, []string{"site"}) {
		t.Fatalf("%+v %v", g, err)
	}
	if err := s.Enroll("pc", g); err != nil {
		t.Fatal(err)
	}
	// A new certificate for the agent, from a plain code, does not part the two.
	if err := s.RegisterDevice("pc", g.Roles); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"pc", "pc-cli"} {
		if names, err := s.Identities(name); err != nil || len(names) != 2 || names[0] != name {
			t.Errorf("%s: %v %v", name, names, err)
		}
	}
	if names, err := s.Revoke("pc-cli"); err != nil || !slices.Equal(names, []string{"pc-cli", "pc"}) {
		t.Fatalf("%v %v", names, err)
	}
	if _, err := s.DeviceRoles("pc"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the agent is still in: %v", err)
	}

	// The next computer of that name is told apart from the removed one, by either name.
	if err := s.RegisterDevice("pc", []api.Role{api.RoleAgent}); err != nil {
		t.Fatal(err)
	}
	if names, err := s.Revoke("pc"); err != nil || len(names) != 1 {
		t.Errorf("a new device is tied to an old one: %v %v", names, err)
	}
	if inv := letIn(t, s, "b", "pc"); inv.Replaces {
		t.Error("says it replaces a device after it is in")
	}
}

func TestReplacesLooksAtBothNames(t *testing.T) {
	s, _ := openTest(t)
	if err := s.RegisterDevice("pc-cli", []api.Role{api.RoleClient}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Revoke("pc-cli"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Invite("a", []byte("key"), Grant{Roles: []api.Role{api.RoleAgent, api.RoleClient}}, "mac", time.Hour); err != nil {
		t.Fatal(err)
	}
	inv, err := s.AnswerInvitation("a", api.JoinRequest{Name: "pc", System: "Linux", CSRPEM: "csr", Commitment: "c", Split: true}, "nonce")
	if err != nil || !inv.Replaces {
		t.Errorf("%+v %v", inv, err)
	}
}

func TestRevokeEndsOpenCodes(t *testing.T) {
	s, _ := openTest(t)
	if err := s.RegisterDevice("pc", []api.Role{api.RoleAgent}); err != nil {
		t.Fatal(err)
	}
	code, err := s.CreateCode("pc", Grant{Roles: []api.Role{api.RoleAgent}}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Revoke("pc"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemCode(code, "pc"); !errors.Is(err, ErrCodeInvalid) {
		t.Errorf("a removed device comes back with an old code: %v", err)
	}
}
