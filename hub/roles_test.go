package main

import (
	"slices"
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
	} {
		if _, err := parseRoles(c.roles, c.projects); err == nil {
			t.Errorf("%s with projects %v accepted", c.roles, c.projects)
		}
	}
	if _, err := parseRoles("agent,submit", []string{"wp"}); err != nil {
		t.Fatalf("submit with projects refused: %v", err)
	}
}
