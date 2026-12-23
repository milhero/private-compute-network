package daemon

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/agent/presence"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/pki"
)

// LocalAPIFile holds the address and token desktop apps use.
const LocalAPIFile = "local-api.json"

// localNamePath answers without a token, for the command line of a user who cannot read LocalAPIFile.
const localNamePath = "/v1/local/name"

// LocalAPICopyEnv names a second file the agent writes LocalAPIInfo to.
const LocalAPICopyEnv = "PCN_LOCAL_API_COPY"

// LocalAPIInfo is the content of LocalAPIFile.
type LocalAPIInfo struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

// serveLocal offers a small API on the loopback interface so desktop apps can show status and
// pause the device without holding a certificate. Every request but the one for the device's name
// needs the token from LocalAPIFile.
func (a *Agent) serveLocal(ctx context.Context) {
	host, _, err := net.SplitHostPort(a.Cfg.LocalAPI)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		a.Log.Error("local_api must be a loopback address such as 127.0.0.1:7444", "value", a.Cfg.LocalAPI)
		return
	}
	ln, err := net.Listen("tcp", a.Cfg.LocalAPI)
	if err != nil {
		a.Log.Error("local API", "err", err)
		return
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		a.Log.Error("local API token", "err", err)
		ln.Close()
		return
	}
	token := hex.EncodeToString(b)
	info, _ := json.Marshal(LocalAPIInfo{URL: "http://" + ln.Addr().String(), Token: token})
	path := filepath.Join(a.ConfigDir, LocalAPIFile)
	if err := pki.WriteFileAtomic(path, info, 0o600); err != nil {
		a.Log.Error("write local API file", "err", err)
		ln.Close()
		return
	}
	defer os.Remove(path)
	if roles, err := a.ID.Roles(); err == nil && appSeesOnlyOwnJobs(roles, runtime.GOOS == "darwin" || os.Getenv(LocalAPICopyEnv) != "") {
		a.Log.Warn("the desktop app on this device sees only its own jobs and cannot pause or wake; on the hub run pcn-hub grant " + a.Cfg.Name + " operator")
	}
	// Under WSL2 the Windows app cannot read the service's own folder; the setup script names a
	// file in the Windows user's folder that gets a copy.
	if cp := os.Getenv(LocalAPICopyEnv); cp != "" {
		if err := os.MkdirAll(filepath.Dir(cp), 0o700); err != nil {
			a.Log.Warn("local API copy", "err", err)
		} else if err := pki.WriteFileAtomic(cp, info, 0o600); err != nil {
			a.Log.Warn("local API copy", "err", err)
		} else {
			defer os.Remove(cp)
		}
	}

	srv := &http.Server{Handler: a.localHandler(token), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		a.Log.Error("local API", "err", err)
	}
}

func (a *Agent) localHandler(token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/local/status", a.localStatus)
	mux.HandleFunc("POST /v1/local/presence", a.localPresence)
	mux.HandleFunc("GET /v1/local/settings", a.getSettings)
	mux.HandleFunc("PUT /v1/local/settings", a.putSettings)
	mux.HandleFunc("POST /v1/local/cache/clear", a.clearCache)
	for _, route := range []string{
		"GET /v1/devices",
		"GET /v1/jobs",
		"GET /v1/jobs/{id}",
		"GET /v1/jobs/{id}/logs",
		"GET /v1/events",
		"GET /v1/stats",
		"GET /v1/load",
		"POST /v1/devices/{name}/pause",
		"POST /v1/devices/{name}/wake",
		"PUT /v1/devices/{name}/wake",
		"PUT /v1/devices/{name}/appearance",
		"POST /v1/jobs/{id}/cancel",
		"POST /v1/invitations",
		"GET /v1/invitations",
		"GET /v1/invitations/{id}",
		"POST /v1/invitations/{id}/confirm",
		"DELETE /v1/invitations/{id}",
		"DELETE /v1/devices/{name}",
	} {
		mux.HandleFunc(route, a.forward)
	}
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only loopback Host headers: a web page that rebinds a DNS name to 127.0.0.1 gets nothing.
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host != "localhost" && !(net.ParseIP(host) != nil && net.ParseIP(host).IsLoopback()) {
			localError(w, http.StatusForbidden, api.ErrCodeForbidden, "bad host")
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == localNamePath {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(api.LocalName{Device: a.Cfg.Name})
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			localError(w, http.StatusUnauthorized, api.ErrCodeUnauthorized, "token required")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func localError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(api.APIError{Code: code, Message: msg})
}

func (a *Agent) localStatus(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	st := api.LocalStatus{
		Device:       a.Cfg.Name,
		AgentVersion: a.Version,
		Hub:          a.Cfg.Hub,
		HubReachable: time.Since(a.lastHub) < hubStaleAfter,
		Paused:       a.paused,
	}
	if st.HubReachable {
		st.ConnectedSince = a.hubSince
	}
	if r := a.blockReason(); r != nil {
		st.Blocked, st.BlockedReason = r.Text(), r
	}
	a.mu.Unlock()
	st.Running = a.RunningJobs()
	st.CacheUsed = api.Bytes(a.Cache.Usage())
	st.CacheLimit = api.Bytes(a.Cache.Limit())
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(st)
}

// localPresence takes the desktop app's report about the signed-in user's session.
func (a *Agent) localPresence(w http.ResponseWriter, r *http.Request) {
	var rep presence.Report
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&rep); err != nil {
		localError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "invalid report")
		return
	}
	if c := rep.HostCPU; c != nil && (*c < 0 || *c > 100) {
		localError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "host_cpu_percent must be from 0 to 100")
		return
	}
	if rep.HostMemFree < 0 || rep.HostMemFree > rep.HostMemTotal {
		localError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "host_mem_free must be from 0 to host_mem_total")
		return
	}
	a.SetPresenceReport(rep)
	w.WriteHeader(http.StatusNoContent)
}

// maxForwardBody bounds what the local API passes on; the forwarded routes take small JSON.
const maxForwardBody = 64 << 10

// forward passes a request to the hub with the agent's certificate and streams the answer back.
func (a *Agent) forward(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	// The route patterns matched the decoded path; an encoded slash, dot segment or question mark
	// could make the hub see a different route than the one that was allowed.
	if r.URL.RawPath != "" || strings.Contains(path, "..") || strings.ContainsAny(path, "?#%") {
		localError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "invalid path")
		return
	}
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	var body io.Reader
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxForwardBody))
		if err != nil {
			localError(w, http.StatusRequestEntityTooLarge, api.ErrCodeBadRequest, "request body larger than 64 KiB")
			return
		}
		body = bytes.NewReader(b)
	}
	resp, err := a.Client.Do(r.Context(), r.Method, path, body)
	if err != nil {
		var he *client.Error
		if errors.As(err, &he) {
			localError(w, he.Status, he.Code, he.Message)
			return
		}
		localError(w, http.StatusBadGateway, api.ErrCodeHubUnreachable, "hub unreachable")
		return
	}
	defer resp.Body.Close()
	for _, h := range []string{"Content-Type", "Cache-Control"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	rc := http.NewResponseController(w)
	buf := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			_ = rc.Flush()
		}
		if err != nil {
			return
		}
	}
}

// appSeesOnlyOwnJobs reports whether a desktop app on this device would miss most of the network:
// the app sees what the agent's certificate may see, and the agent role alone covers only the
// device's own jobs. hasApp is false on servers, which have no app.
func appSeesOnlyOwnJobs(roles []api.Role, hasApp bool) bool {
	return hasApp && !slices.ContainsFunc(roles, func(r api.Role) bool {
		return r == api.RoleObserver || r == api.RoleOperator || r == api.RoleClient
	})
}
