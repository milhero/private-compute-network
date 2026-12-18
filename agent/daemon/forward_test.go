package daemon

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/testhub"
)

// localAgent runs an agent with the operator role and returns a caller for its local API.
func localAgent(t *testing.T) (*Agent, string, func(method, path, body string) (int, []byte)) {
	t.Helper()
	h := testhub.New(t)
	id := h.Enroll(t, t.TempDir(), "desk", h.URL, api.RoleAgent, api.RoleOperator)
	var agent *Agent
	startAgent(t, id, runtime.NewFake(), func(a *Agent) { agent = a })
	handler := agent.localHandler("tok")
	return agent, h.URL, func(method, path, body string) (int, []byte) {
		r := httptest.NewRequest(method, "http://127.0.0.1:7444"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer tok")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code, w.Body.Bytes()
	}
}

func TestForwardsPutWithBody(t *testing.T) {
	_, _, call := localAgent(t)
	if code, body := call("PUT", "/v1/devices/desk/appearance", `{"color":"green"}`); code != 200 {
		t.Fatalf("put: %d %s", code, body)
	}
	code, body := call("GET", "/v1/devices", "")
	var devs []api.Device
	if code != 200 || json.Unmarshal(body, &devs) != nil {
		t.Fatalf("devices: %d %s", code, body)
	}
	for _, d := range devs {
		if d.Name == "desk" && d.Color != "green" {
			t.Fatalf("color %q", d.Color)
		}
	}
}

func TestForwardsStatsAndLoad(t *testing.T) {
	_, _, call := localAgent(t)
	for _, p := range []string{"/v1/stats?group=project&bucket=hour", "/v1/load?minutes=5"} {
		if code, body := call("GET", p, ""); code != 200 {
			t.Errorf("%s: %d %s", p, code, body)
		}
	}
}

func TestStatusNamesHub(t *testing.T) {
	a, hubURL, call := localAgent(t)
	var st api.LocalStatus
	waitFor(t, 5*time.Second, func() bool {
		_, body := call("GET", "/v1/local/status", "")
		return json.Unmarshal(body, &st) == nil && !st.ConnectedSince.IsZero()
	})
	if st.Hub != hubURL || st.Hub != a.Cfg.Hub || !st.HubReachable {
		t.Fatalf("%+v", st)
	}
}
