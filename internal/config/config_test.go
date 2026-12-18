package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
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
	if _, err := ClientIdentity(t.TempDir()); err == nil || !strings.Contains(err.Error(), "pcn enroll") {
		t.Fatalf("err %v", err)
	}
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
