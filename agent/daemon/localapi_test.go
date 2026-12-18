package daemon

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/milhero/private-compute-network/agent/cache"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/config"
)

func TestLocalAPIAuth(t *testing.T) {
	ch, _ := cache.Open(filepath.Join(t.TempDir(), "c"), 5<<30)
	a := &Agent{Cfg: config.Agent{Name: "mac"}, Cache: ch, Version: "v1"}
	a.init()
	h := a.localHandler("tok")

	req := func(host, auth string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://"+host+"/v1/local/status", nil)
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := req("127.0.0.1:7444", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", w.Code)
	}
	if w := req("127.0.0.1:7444", "Bearer wrong"); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", w.Code)
	}
	if w := req("evil.example:7444", "Bearer tok"); w.Code != http.StatusForbidden {
		t.Fatalf("rebinding host: %d", w.Code)
	}
	w := req("localhost:7444", "Bearer tok")
	var st api.LocalStatus
	if w.Code != 200 || json.NewDecoder(w.Body).Decode(&st) != nil || st.Device != "mac" || st.CacheLimit != 5*api.GiB || st.HubReachable {
		t.Fatalf("%d %+v", w.Code, st)
	}
}

func TestLocalAPIRefusesEncodedPaths(t *testing.T) {
	ch, _ := cache.Open(filepath.Join(t.TempDir(), "c"), 5<<30)
	a := &Agent{Cfg: config.Agent{Name: "mac"}, Cache: ch, Version: "v1"}
	a.init()
	h := a.localHandler("tok")
	r := httptest.NewRequest("GET", "http://127.0.0.1:7444/v1/jobs/..%2Faudit%3F/logs", nil)
	r.Header.Set("Authorization", "Bearer tok")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest && w.Code != http.StatusNotFound {
		t.Fatalf("encoded path forwarded: %d", w.Code)
	}
}

func TestAppSeesOnlyOwnJobs(t *testing.T) {
	for _, c := range []struct {
		roles  []api.Role
		hasApp bool
		want   bool
	}{
		{[]api.Role{api.RoleAgent}, true, true},
		{[]api.Role{api.RoleAgent, api.RoleObserver}, true, false},
		{[]api.Role{api.RoleAgent, api.RoleClient}, true, false},
		{[]api.Role{api.RoleAgent, api.RoleOperator}, true, false},
		{[]api.Role{api.RoleAgent}, false, false},
	} {
		if got := appSeesOnlyOwnJobs(c.roles, c.hasApp); got != c.want {
			t.Errorf("%v app=%v: got %v", c.roles, c.hasApp, got)
		}
	}
}
