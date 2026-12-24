package daemon

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/milhero/private-compute-network/agent/presence"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/pki"
	"github.com/milhero/private-compute-network/internal/relay"
)

// LocalAPIFile holds the address and token desktop apps use. It stays when the agent ends: without it
// the apps take the device for one that is not set up.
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
	mux.HandleFunc("POST /v1/local/runtime/start", a.localStartRuntime)
	relay.Add(mux, a.Client)
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !relay.FromHere(r) {
			relay.Error(w, http.StatusForbidden, api.ErrCodeForbidden, "bad host")
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == localNamePath {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(api.LocalName{Device: a.Cfg.Name})
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			relay.Error(w, http.StatusUnauthorized, api.ErrCodeUnauthorized, "token required")
			return
		}
		mux.ServeHTTP(w, r)
	})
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
	if a.Presence != nil {
		st.Power = "ac"
		if a.onBattery {
			st.Power = "battery"
		}
	}
	a.mu.Unlock()
	st.Running = a.RunningJobs()
	st.CacheUsed = api.Bytes(a.Cache.Usage())
	st.CacheLimit = api.Bytes(a.Cache.Limit())
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(st)
}

// localStartRuntime starts the engine because the person at the device asked, paused or not.
func (a *Agent) localStartRuntime(w http.ResponseWriter, r *http.Request) {
	a.runtimeMu.Lock()
	err := a.Runner.RT.Ready(r.Context())
	if err != nil {
		// The start goes on when the app stops waiting for the answer.
		err = a.startRuntime(context.WithoutCancel(r.Context()))
	}
	a.setRuntimeState(err)
	a.runtimeMu.Unlock()
	if err != nil {
		a.Log.Warn("start container runtime", "err", err)
		relay.Error(w, http.StatusInternalServerError, api.ErrCodeInternal, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
	go a.checkIsolation(context.WithoutCancel(r.Context()))
}

// localPresence takes the desktop app's report about the signed-in user's session.
func (a *Agent) localPresence(w http.ResponseWriter, r *http.Request) {
	var rep presence.Report
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&rep); err != nil {
		relay.Error(w, http.StatusBadRequest, api.ErrCodeBadRequest, "invalid report")
		return
	}
	if c := rep.HostCPU; c != nil && (*c < 0 || *c > 100) {
		relay.Error(w, http.StatusBadRequest, api.ErrCodeBadRequest, "host_cpu_percent must be from 0 to 100")
		return
	}
	if rep.HostMemFree < 0 || rep.HostMemFree > rep.HostMemTotal {
		relay.Error(w, http.StatusBadRequest, api.ErrCodeBadRequest, "host_mem_free must be from 0 to host_mem_total")
		return
	}
	a.SetPresenceReport(rep)
	w.WriteHeader(http.StatusNoContent)
}

// appSeesOnlyOwnJobs reports whether a desktop app on this device would miss most of the network:
// the app sees what the agent's certificate may see, and the agent role alone covers only the
// device's own jobs. hasApp is false on servers, which have no app.
func appSeesOnlyOwnJobs(roles []api.Role, hasApp bool) bool {
	return hasApp && !slices.ContainsFunc(roles, func(r api.Role) bool {
		return r == api.RoleObserver || r == api.RoleOperator || r == api.RoleClient
	})
}
