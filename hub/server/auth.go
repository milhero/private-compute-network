package server

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/pki"
)

// Identity is the authenticated caller.
type Identity struct {
	Name   string
	Roles  []api.Role
	Serial string
}

// Has reports whether the caller holds a role.
func (id Identity) Has(r api.Role) bool { return slices.Contains(id.Roles, r) }

type ctxKey struct{}

func identity(r *http.Request) Identity {
	id, _ := r.Context().Value(ctxKey{}).(Identity)
	return id
}

// auth requires a verified, non-revoked client certificate with one of the allowed roles.
func (s *Server) auth(allowed []api.Role, h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.PeerCertificates) == 0 {
			writeError(w, http.StatusUnauthorized, api.ErrCodeUnauthorized, "client certificate required")
			return
		}
		cert := r.TLS.PeerCertificates[0]
		serial := pki.SerialString(cert.SerialNumber)
		if s.Store.CertRevoked(serial) {
			writeError(w, http.StatusUnauthorized, api.ErrCodeUnauthorized, "certificate revoked or unknown")
			return
		}
		id := Identity{Name: cert.Subject.CommonName, Roles: pki.RolesFromCert(cert), Serial: serial}
		ok := false
		for _, role := range allowed {
			if id.Has(role) {
				ok = true
				break
			}
		}
		if !ok {
			writeError(w, http.StatusForbidden, api.ErrCodeForbidden, "role not permitted")
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, id)))
	})
}

// rateLimiter is a fixed-window limiter for the unauthenticated enrollment route.
type rateLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	start  time.Time
	count  int
}

func newRateLimiter(max int, window time.Duration) *rateLimiter {
	return &rateLimiter{max: max, window: window}
}

func (l *rateLimiter) allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if now.Sub(l.start) > l.window {
		l.start, l.count = now, 0
	}
	l.count++
	return l.count <= l.max
}
