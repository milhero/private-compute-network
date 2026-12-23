package daemon

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/testhub"
)

// A renewal the hub asked for and one due by date may run at the same time; the key and the
// certificate on disk must still belong together, or the agent cannot start again.
func TestConcurrentRenewalsKeepKeyAndCertTogether(t *testing.T) {
	h := testhub.New(t)
	id := h.Enroll(t, t.TempDir(), "pc", h.URL, api.RoleAgent)
	var agent *Agent
	startAgent(t, id, runtime.NewFake(), func(a *Agent) { agent = a })
	for round := range 5 {
		var wg sync.WaitGroup
		for range 12 {
			wg.Go(func() { agent.renewCert(context.Background(), true) })
		}
		wg.Wait()
		if _, err := tls.LoadX509KeyPair(id.CertPath(), id.KeyPath()); err != nil {
			t.Fatalf("round %d: key and certificate do not match: %v", round, err)
		}
	}
}

// A role the hub grants works for the next request: connections opened with the old certificate
// are not used again after a renewal, also those that were busy at the time.
func TestRenewedRoleWorksAtOnce(t *testing.T) {
	h := testhub.New(t)
	laptop, err := client.New(h.Enroll(t, t.TempDir(), "laptop", h.URL, api.RoleClient))
	if err != nil {
		t.Fatal(err)
	}
	h.Server.Store.RegisterDevice("elsewhere", []api.Role{api.RoleAgent})
	s := api.JobSpec{Project: "demo", Name: "test", Run: "true", Network: api.NetworkNone}
	s.ApplyDefaults()
	foreign, err := laptop.Submit(context.Background(), api.SubmitRequest{Spec: s, SnapshotBlob: snapshotBlob(t, laptop), Device: "elsewhere"})
	if err != nil {
		t.Fatal(err)
	}
	id := h.Enroll(t, t.TempDir(), "pc", h.URL, api.RoleAgent)
	var agent *Agent
	startAgent(t, id, runtime.NewFake(), func(a *Agent) { agent = a })
	logs := func() int {
		resp, err := agent.Client.Do(context.Background(), "GET", "/v1/jobs/"+foreign.ID+"/logs", nil)
		if err != nil {
			var he *client.Error
			if errors.As(err, &he) {
				return he.Status
			}
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := logs(); code != 403 {
		t.Fatalf("agent alone reads a foreign log: %d", code)
	}
	// A stream keeps one connection busy through the renewal, as the lease poll does.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream, err := agent.Client.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if err := h.Server.Store.GrantRole("pc", api.RoleOperator); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 10*time.Second, func() bool {
		roles, err := id.Roles()
		return err == nil && slices.Contains(roles, api.RoleOperator)
	})
	agent.renewMu.Lock() // held until the renewal has swapped the saved certificate in
	agent.renewMu.Unlock()
	for i := range 5 {
		if code := logs(); code != 200 {
			t.Fatalf("request %d after the renewal: %d", i, code)
		}
	}
}
