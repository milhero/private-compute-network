package daemon

import (
	"context"
	"crypto/tls"
	"sync"
	"testing"

	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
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
