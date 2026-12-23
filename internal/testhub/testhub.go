// Package testhub starts a real hub in-process for tests of the agent and the CLI.
package testhub

import (
	"bytes"
	"context"
	"io"
	"log"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/blobs"
	"github.com/milhero/private-compute-network/hub/server"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/pki"
)

// Hub is a running test hub.
type Hub struct {
	Server *server.Server
	TS     *httptest.Server
	URL    string
	// Fingerprint pins the hub CA during enrollment.
	Fingerprint string
	// Offset moves the hub clock forward.
	Offset atomic.Int64
}

// New starts a hub that stops when the test ends.
func New(t testing.TB) *Hub {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "hub.db"), bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	h := &Hub{}
	st.Now = func() time.Time { return time.Now().Add(time.Duration(h.Offset.Load())) }
	bl, err := blobs.New(filepath.Join(dir, "blobs"), 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := pki.NewCA("test", pki.CAValidity)
	if err != nil {
		t.Fatal(err)
	}
	h.Server = server.New(st, bl, ca, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.Server.LeasePoll = time.Second
	h.Server.Recheck = 100 * time.Millisecond
	certPEM, keyPEM, err := ca.IssueServer([]string{"127.0.0.1"}, pki.ServerValidity)
	if err != nil {
		t.Fatal(err)
	}
	tlsCfg, err := pki.ServerTLS(certPEM, keyPEM, ca.CertPEM)
	if err != nil {
		t.Fatal(err)
	}
	h.TS = httptest.NewUnstartedServer(h.Server.Handler())
	h.TS.Config.ErrorLog = log.New(io.Discard, "", 0)
	h.TS.TLS = tlsCfg
	h.TS.EnableHTTP2 = true // as the real hub, which serves HTTP/2 through ListenAndServeTLS
	h.TS.StartTLS()
	ctx, cancel := context.WithCancel(context.Background())
	go h.Server.Sched.Run(ctx)
	t.Cleanup(func() { cancel(); h.TS.Close(); st.Close() })
	h.URL = h.TS.URL
	h.Fingerprint, _ = pki.Fingerprint(ca.CertPEM)
	return h
}

// Enroll joins a device through the real enrollment path and stores its identity in dir. The
// identity uses hubURL, which may point at a proxy in front of the hub.
func (h *Hub) Enroll(t testing.TB, dir, name, hubURL string, roles ...api.Role) config.Identity {
	t.Helper()
	return h.EnrollGrant(t, dir, name, hubURL, store.Grant{Roles: roles})
}

// EnrollGrant is Enroll for a device that is limited to projects or has tags.
func (h *Hub) EnrollGrant(t testing.TB, dir, name, hubURL string, g store.Grant) config.Identity {
	t.Helper()
	code, err := h.Server.Store.CreateCode(name, g, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM, csr, err := pki.NewKeyAndCSR(name)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Enroll(context.Background(), h.URL, h.Fingerprint, api.EnrollRequest{Code: code, Name: name, CSRPEM: string(csr)})
	if err != nil {
		t.Fatal(err)
	}
	role := "client"
	if g.Roles[0] == api.RoleAgent {
		role = "agent"
	}
	id := config.Identity{Dir: dir, Role: role, Hub: hubURL, Name: name}
	if err := id.SaveEnrollment(keyPEM, resp); err != nil {
		t.Fatal(err)
	}
	return id
}
