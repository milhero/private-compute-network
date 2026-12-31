package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/pki"
)

func TestAgentRoundTrip(t *testing.T) {
	dir := t.TempDir()
	a := AgentDefaults()
	a.Hub = "https://10.86.0.1:7443"
	a.Name = "vps"
	a.Tags = []string{api.TagVPS}
	a.CacheLimit = 15 * api.GiB
	if err := SaveAgent(dir, a); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "agent.yml"))
	if !strings.Contains(string(b), "cache_limit: 15G") || !strings.Contains(string(b), "heartbeat: 10s") {
		t.Fatalf("not human readable:\n%s", b)
	}
	got, err := LoadAgent(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.CacheLimit != a.CacheLimit || got.Name != "vps" || got.Limits != a.Limits {
		t.Fatalf("%+v", got)
	}
}

func TestSuggestMemoryFollowsTheMachine(t *testing.T) {
	gib := func(n float64) api.Bytes { return api.Bytes(n * float64(api.GiB)) }
	for total, want := range map[api.Bytes]api.Bytes{
		0:         4 * api.GiB, // unknown
		gib(3.8):  1 * api.GiB,
		gib(7.6):  4 * api.GiB,
		gib(16):   8 * api.GiB,
		gib(31.3): 16 * api.GiB,
		gib(62.7): 31 * api.GiB,
	} {
		if got := SuggestMemory(total, false); got != want {
			t.Errorf("%s: %s, want %s", total.Human(), got, want)
		}
	}
	for total, want := range map[api.Bytes]api.Bytes{gib(3.8): api.GiB, gib(7.7): 5 * api.GiB, gib(15.6): 13 * api.GiB} {
		if got := SuggestMemory(total, true); got != want {
			t.Errorf("WSL with %s: %s, want %s", total.Human(), got, want)
		}
	}
}

func TestAgentValidation(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "agent.yml"), []byte("hub: http://x\nname: a\nnetwork_pool: 8.8.0.0/16\n"), 0o600)
	if _, err := LoadAgent(dir); err == nil || !strings.Contains(err.Error(), "https") || !strings.Contains(err.Error(), "network_pool") {
		t.Fatalf("err %v", err)
	}
	os.WriteFile(filepath.Join(dir, "agent.yml"), []byte("hub: https://x:7443\nnam: typo\n"), 0o600)
	if _, err := LoadAgent(dir); err == nil {
		t.Fatal("unknown key accepted")
	}
}

func TestClientIdentityMissing(t *testing.T) {
	if _, err := ClientIdentity(t.TempDir()); err == nil || !strings.Contains(err.Error(), "pcn setup") {
		t.Fatalf("err %v", err)
	}
}

// A computer that once only sent jobs and came back to run them, too, has both files.
func TestExpiredIdentityGivesWay(t *testing.T) {
	dir := t.TempDir()
	ca, err := pki.NewCA("test", pki.CAValidity)
	if err != nil {
		t.Fatal(err)
	}
	save := func(role string, ttl time.Duration, roles ...api.Role) {
		t.Helper()
		key, csr, err := pki.NewKeyAndCSR("air")
		if err != nil {
			t.Fatal(err)
		}
		cert, _, _, err := ca.Issue(csr, "air", roles, ttl)
		if err != nil {
			t.Fatal(err)
		}
		id := Identity{Dir: dir, Role: role, Hub: "https://hub:7443", Name: "air"}
		if err := id.SaveEnrollment(key, api.EnrollResponse{CertPEM: string(cert), CAPEM: string(ca.CertPEM)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := SaveClient(Identity{Dir: dir, Hub: "https://hub:7443", Name: "air"}); err != nil {
		t.Fatal(err)
	}
	cfg := AgentDefaults()
	cfg.Hub, cfg.Name = "https://hub:7443", "air"
	if err := SaveAgent(dir, cfg); err != nil {
		t.Fatal(err)
	}
	uses := func(role string, expired bool) {
		t.Helper()
		id, err := ClientIdentity(dir)
		if err != nil || id.Role != role || (id.Expired() != nil) != expired || id.Joined() == expired {
			t.Errorf("%+v %v, expired: %v", id, err, id.Expired())
		}
	}
	save("client", time.Hour, api.RoleClient)
	uses("client", false)
	save("client", -time.Second, api.RoleClient)
	uses("client", true)
	save("agent", time.Hour, api.RoleAgent) // it may not send jobs
	uses("client", true)
	save("agent", time.Hour, api.RoleAgent, api.RoleClient)
	uses("agent", false)
}

func TestAgentRuntimeAndDNS(t *testing.T) {
	a := AgentDefaults()
	a.Hub = "https://hub:7443"
	a.Runtime = "apple"
	if err := a.Validate(); err != nil {
		t.Fatal(err)
	}
	a.Runtime = "podman"
	if err := a.Validate(); err == nil {
		t.Fatal("unknown runtime accepted")
	}
	a.Runtime = "docker"
	a.DNS = []string{"192.168.178.1"}
	if err := a.Validate(); err == nil {
		t.Fatal("private resolver accepted; jobs could not reach it anyway")
	}
	a.DNS = []string{"9.9.9.9", "2620:fe::fe"}
	if err := a.Validate(); err != nil {
		t.Fatal(err)
	}
	a.Runtime = "apple"
	a.NetworkPoolV6 = "2001:db8::/48"
	if err := a.Validate(); err == nil {
		t.Fatal("public IPv6 pool accepted")
	}
}

func TestWhileActiveValues(t *testing.T) {
	dir := t.TempDir()
	if a := AgentDefaults(); a.Presence.WhileActive != WhileActiveFull || a.Presence.ActiveIdle != api.Duration(2*time.Minute) {
		t.Fatalf("defaults %q %s", a.Presence.WhileActive, a.Presence.ActiveIdle)
	}
	os.WriteFile(filepath.Join(dir, "agent.yml"), []byte("hub: https://x:7443\nname: a\npresence:\n  while_active: turbo\n"), 0o600)
	_, err := LoadAgent(dir)
	if err == nil || !strings.Contains(err.Error(), "full, gentle or away") {
		t.Fatalf("err %v", err)
	}
	os.WriteFile(filepath.Join(dir, "agent.yml"), []byte("hub: https://x:7443\nname: a\npresence:\n  while_active: gentle\n"), 0o600)
	if a, err := LoadAgent(dir); err != nil || a.Presence.WhileActive != WhileActiveGentle {
		t.Fatalf("%q %v", a.Presence.WhileActive, err)
	}
}

func TestLocalFileOverlaysAgentYML(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "agent.yml"), []byte("hub: https://x:7443\nname: a\nlimits:\n  max_jobs: 2\n  cpus: 4\n"), 0o600)
	os.WriteFile(filepath.Join(dir, LocalFile), []byte("limits:\n  cpus: 3\nhub: https://evil:7443\n"), 0o600)
	a, err := LoadAgent(dir)
	if err != nil {
		t.Fatal(err)
	}
	if a.Limits.CPUs != 3 || a.Limits.MaxJobs != 2 || a.Hub != "https://x:7443" {
		t.Fatalf("cpus %v max_jobs %d hub %s", a.Limits.CPUs, a.Limits.MaxJobs, a.Hub)
	}
	plain, err := LoadAgentFile(dir)
	if err != nil || plain.Limits.CPUs != 4 {
		t.Fatalf("agent.yml alone: %v %v", plain.Limits.CPUs, err)
	}
	mode, cache := WhileActiveAway, 7*api.GiB
	if err := SaveLocal(dir, Local{WhileActive: &mode, CacheLimit: &cache}); err != nil {
		t.Fatal(err)
	}
	l, err := LoadLocal(dir)
	if err != nil || l.WhileActive == nil || *l.WhileActive != mode || l.Limits != nil || *l.CacheLimit != cache {
		t.Fatalf("%+v %v", l, err)
	}
	if l, err := LoadLocal(t.TempDir()); err != nil || l.WhileActive != nil {
		t.Fatalf("missing file: %+v %v", l, err)
	}
}
