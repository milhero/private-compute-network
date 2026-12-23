// Package ui serves the pages of pcn ui: the devices and jobs of a network, in the browser of the
// person at this machine. The pages are static files; what they show comes from the hub, asked with the
// certificate of the command line.
package ui

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"path"
	"strings"
	"sync"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/relay"
)

//go:generate go run ./gen

//go:embed web
var files embed.FS

// Info is what the pages need to know besides what the hub tells them.
type Info struct {
	// Device is the name this machine has in the network.
	Device string `json:"device"`
	Hub    string `json:"hub"`
	// HubForNew is the address a new device has to be told; empty when it finds the hub alone.
	HubForNew string `json:"hub_for_new,omitempty"`
	Version   string `json:"version"`
	// Demo is set for a network that is made up.
	Demo bool `json:"demo,omitempty"`
}

// Server answers the browser. The files are open to anybody on this machine, since they say nothing
// about the network. Everything else needs a token, which a page gets once for the key in its address.
// The page keeps it for its own address, port included; a cookie would also go to every other web
// server on this machine.
type Server struct {
	handler http.Handler
	token   string
	// other reports a client that belongs to another user of this machine.
	other func(client, server netip.AddrPort) bool

	mu  sync.Mutex
	key string
}

// New serves the network that hub belongs to. beforeManaging, if there is one, runs before a request
// that adds or removes devices.
func New(hub *client.Client, info Info, beforeManaging func(context.Context)) *Server {
	s := &Server{token: secret(), other: otherUser}
	web, err := fs.Sub(files, "web")
	if err != nil {
		panic(err)
	}
	private := http.NewServeMux()
	relay.Add(private, hub)
	private.HandleFunc("GET /info", func(w http.ResponseWriter, r *http.Request) { answer(w, info) })

	mux := http.NewServeMux()
	mux.Handle("/", typed(http.FileServerFS(web)))
	mux.HandleFunc("POST /session", s.session)
	mux.Handle("/info", s.protected(private))
	mux.Handle("/v1/", s.protected(private))
	if beforeManaging != nil {
		managing := s.protected(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			beforeManaging(r.Context())
			private.ServeHTTP(w, r)
		}))
		mux.Handle("POST /v1/invitations", managing)
		mux.Handle("DELETE /v1/devices/{name}", managing)
	}
	s.handler = headers(mux)
	return s
}

// types of the files. Go asks Windows for them, where some programs leave text/plain for scripts, and a
// browser does not run a script of that type.
var types = map[string]string{
	"":     "text/html; charset=utf-8",
	".css": "text/css; charset=utf-8",
	".js":  "text/javascript; charset=utf-8",
	".svg": "image/svg+xml",
}

func typed(files http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if t, ok := types[path.Ext(r.URL.Path)]; ok {
			w.Header().Set("Content-Type", t)
		}
		files.ServeHTTP(w, r)
	})
}

func secret() string {
	b := make([]byte, 32)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

// errCodeSession tells a page without a token from a device the hub does not know.
const errCodeSession = "session"

// Address is where to open the pages of a server that listens on host. Its key works once and only for
// this user: others on this machine can read the command line of the browser that is started with it.
// The part after # stays in the browser. A new address makes the one before it void.
func (s *Server) Address(host string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.key = secret()
	return "http://" + host + "/#" + s.key
}

// session gives the token for the key.
func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	if server, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok {
		if client, err := netip.ParseAddrPort(r.RemoteAddr); err != nil || s.other(client, server.AddrPort()) {
			relay.Error(w, http.StatusForbidden, api.ErrCodeForbidden, "another user")
			return
		}
	}
	var req struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
		relay.Error(w, http.StatusBadRequest, api.ErrCodeBadRequest, "invalid request")
		return
	}
	s.mu.Lock()
	ok := s.key != "" && same(req.Key, s.key)
	if ok {
		s.key = ""
	}
	s.mu.Unlock()
	if !ok {
		relay.Error(w, http.StatusUnauthorized, errCodeSession, "this address was used already")
		return
	}
	answer(w, map[string]string{"token": s.token})
}

func same(a, b string) bool {
	x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(x[:], y[:]) == 1
}

func (s *Server) protected(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || !same(token, s.token) {
			relay.Error(w, http.StatusUnauthorized, errCodeSession, "token required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func answer(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// policy lets the pages load their own files and talk to this server, and nothing else. Text of jobs
// and logs cannot become markup: the browser refuses every way to turn a string into elements.
const policy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'; require-trusted-types-for 'script'; trusted-types 'none'"

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !relay.FromHere(r) {
			relay.Error(w, http.StatusForbidden, api.ErrCodeForbidden, "bad host")
			return
		}
		// Pages of other addresses, also of other ports of this machine, have no business here.
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			relay.Error(w, http.StatusForbidden, api.ErrCodeForbidden, "bad origin")
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", policy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
	})
}
