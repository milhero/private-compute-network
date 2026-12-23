package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/milhero/private-compute-network/api"
)

func TestParseRoles(t *testing.T) {
	roles, err := parseRoles("agent,operator", nil)
	if err != nil || !slices.Equal(roles, []api.Role{api.RoleAgent, api.RoleOperator}) {
		t.Fatalf("%v %v", roles, err)
	}
	for _, c := range []struct {
		roles    string
		projects []string
	}{
		{"agent,boss", nil},
		{"submit", nil},
		{"client", []string{"wp"}},
		{"agent,operator", []string{"wp"}},
		{"observer", []string{"wp"}},
	} {
		if _, err := parseRoles(c.roles, c.projects); err == nil {
			t.Errorf("%s with projects %v accepted", c.roles, c.projects)
		}
	}
	if _, err := parseRoles("agent,submit", []string{"wp"}); err != nil {
		t.Fatalf("submit with projects refused: %v", err)
	}
}

// Only an agent renews on its own when asked; other devices get the role with their next renewal.
func TestGrantMessage(t *testing.T) {
	agent := grantMessage("operator", api.Device{Name: "pc", Roles: []api.Role{api.RoleAgent}})
	other := grantMessage("operator", api.Device{Name: "ha", Roles: []api.Role{api.RoleObserver}})
	if !strings.Contains(agent, "within a minute") || strings.Contains(other, "within a minute") || !strings.Contains(other, "next") {
		t.Fatalf("agent: %q, other: %q", agent, other)
	}
}
