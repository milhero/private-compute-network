package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/agent/daemon"
	"github.com/milhero/private-compute-network/agent/runner"
	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/pki"
)

// atHome is a device whose resolver is the router. Jobs reach only the resolvers in reachable.
func atHome(reachable ...string) *runner.Runner {
	fake := runtime.NewFake()
	fake.RunFunc = func(_ context.Context, s runtime.RunSpec, _ io.Writer) (int, error) {
		if s.Command[0] == "nslookup" && !slices.ContainsFunc(s.DNS, func(ip string) bool { return slices.Contains(reachable, ip) }) {
			return 1, nil
		}
		return 0, nil
	}
	return &runner.Runner{RT: fake}
}

func TestJobsGetResolversTheyCanReach(t *testing.T) {
	for _, tc := range []struct {
		name      string
		reachable []string
		set       []string
		want      []string
		says      string
	}{
		{"router", []string{"9.9.9.9"}, nil, publicResolvers, "ok with 9.9.9.9 and 1.1.1.1"},
		{"chosen", []string{"9.9.9.9", "8.8.8.8"}, []string{"8.8.8.8"}, nil, "names:     ok\n"},
		{"chosen and wrong", []string{"9.9.9.9"}, []string{"192.168.1.1"}, nil, "names:     FAIL"},
		{"no internet", nil, nil, nil, "names:     FAIL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var d device
			var out bytes.Buffer
			cfg := config.AgentDefaults()
			cfg.DNS = tc.set
			if err := d.try(context.Background(), &out, atHome(tc.reachable...), cfg); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(d.dns, tc.want) || !strings.Contains(out.String(), tc.says) {
				t.Fatalf("dns %v, said:\n%s", d.dns, out.String())
			}
		})
	}
}

func TestAgentWaitsForItsNetwork(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	joined := make(chan error, 1)
	go func() { joined <- awaitNetwork(ctx, io.Discard, dir, 5*time.Millisecond) }()
	select {
	case err := <-joined:
		t.Fatalf("did not wait: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	id := config.Identity{Dir: dir, Role: "agent"}
	if err := id.SaveEnrollment([]byte("key"), api.EnrollResponse{CertPEM: "cert", CAPEM: "ca"}); err != nil {
		t.Fatal(err)
	}
	if err := <-joined; err != nil {
		t.Fatal(err)
	}

	// A certificate that ran out lets nobody in, so the agent waits for the next one.
	ca, err := pki.NewCA("test", pki.CAValidity)
	if err != nil {
		t.Fatal(err)
	}
	issue := func(ttl time.Duration) {
		t.Helper()
		key, csr, err := pki.NewKeyAndCSR("pc")
		if err != nil {
			t.Fatal(err)
		}
		cert, _, _, err := ca.Issue(csr, "pc", []api.Role{api.RoleAgent}, ttl)
		if err != nil {
			t.Fatal(err)
		}
		if err := id.SaveEnrollment(key, api.EnrollResponse{CertPEM: string(cert), CAPEM: string(ca.CertPEM)}); err != nil {
			t.Fatal(err)
		}
	}
	issue(-time.Second)
	var said strings.Builder
	go func() { joined <- awaitNetwork(ctx, &said, dir, 5*time.Millisecond) }()
	select {
	case err := <-joined:
		t.Fatalf("did not wait for a new certificate: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	issue(time.Hour)
	if err := <-joined; err != nil || !strings.Contains(said.String(), "pcn setup CODE") {
		t.Fatalf("%v %q", err, said.String())
	}

	stopped, stop := context.WithCancel(context.Background())
	stop()
	if err := awaitNetwork(stopped, io.Discard, t.TempDir(), time.Hour); err == nil {
		t.Fatal("waits on after it was told to stop")
	}
}

func TestReachesHub(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			http.Error(w, "token required", http.StatusUnauthorized)
			return
		}
		asked++
		json.NewEncoder(w).Encode(api.LocalStatus{HubReachable: asked > 1})
	}))
	defer srv.Close()
	dir := t.TempDir()
	if reachesHub(t.Context(), dir, 100*time.Millisecond) {
		t.Error("an agent that does not run reaches the hub")
	}
	b, _ := json.Marshal(daemon.LocalAPIInfo{URL: srv.URL, Token: "secret"})
	if err := os.WriteFile(filepath.Join(dir, daemon.LocalAPIFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if reachesHub(t.Context(), dir, 100*time.Millisecond) {
		t.Error("the first answer said no")
	}
	if !reachesHub(t.Context(), dir, 5*time.Second) {
		t.Error("the agent reaches the hub now")
	}
}
