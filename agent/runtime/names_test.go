package runtime

import (
	"strings"
	"testing"
)

func TestContainerName(t *testing.T) {
	ref := JobRef{ID: "j-hyeempm2ta", Project: "web-shop", Name: "test-without-db"}
	for _, c := range []struct {
		ref        JobRef
		part, want string
	}{
		{ref, "", "pcn-web-shop-test-without-db-j-hyeempm2ta"},
		{ref, "svc-db", "pcn-web-shop-test-without-db-j-hyeempm2ta-svc-db"},
		{ref, "gate", "pcn-web-shop-test-without-db-j-hyeempm2ta-gate"},
		{JobRef{ID: "j-1", Project: "Mein Projekt_2", Name: "Bühne / Test!"}, "", "pcn-mein-projekt-2-b-hne-test-j-1"},
		{JobRef{ID: "probe-1"}, "", "pcn-probe-1"},
		{JobRef{ID: "j-1", Project: "a-project-name-that-is-far-too-long", Name: "x"}, "", "pcn-a-project-name-that-is-f-x-j-1"},
	} {
		if got := ContainerName(c.ref, c.part); got != c.want {
			t.Errorf("ContainerName(%+v, %q) = %q, want %q", c.ref, c.part, got, c.want)
		}
	}
}

func TestContainerNameStaysAHostName(t *testing.T) {
	long := JobRef{ID: "j-hyeempm2ta", Project: strings.Repeat("project", 9), Name: strings.Repeat("job", 20)}
	for _, part := range []string{"", "gate", "svc-database", "svc-" + strings.Repeat("s", 30)} {
		got := ContainerName(long, part)
		if len(got) > 63 || !ofJob(got, long.ID) || !strings.HasSuffix(got, part) || strings.Contains(got, "--") {
			t.Errorf("part %q: %q (%d characters)", part, got, len(got))
		}
	}
}

func TestOfJob(t *testing.T) {
	for name, want := range map[string]bool{
		"pcn-web-shop-test-j-abc":        true,
		"pcn-web-shop-test-j-abc-svc-db": true,
		"pcn-j-abc-main":                 true,
		"pcn-j-abc-gate":                 true,
		"pcn-web-shop-test-j-abcd":       false,
		"pcn-web-shop-test-j-xyz":        false,
		"other-j-abc":                    false,
	} {
		if got := ofJob(name, "j-abc"); got != want {
			t.Errorf("ofJob(%q) = %v, want %v", name, got, want)
		}
	}
}
