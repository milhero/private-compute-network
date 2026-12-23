package daemon

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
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
	waitFor(t, 5*time.Second, func() bool {
		agent.mu.Lock()
		defer agent.mu.Unlock()
		return !agent.lastHub.IsZero()
	})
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
	i := slices.IndexFunc(devs, func(d api.Device) bool { return d.Name == "desk" })
	if i < 0 || devs[i].Color != "green" {
		t.Fatalf("devices %+v", devs)
	}
}

// A body over the limit is refused, not cut off and passed on as broken JSON.
func TestForwardRefusesLargeBody(t *testing.T) {
	_, _, call := localAgent(t)
	big := `{"color":"green","x":"` + strings.Repeat("a", 70<<10) + `"}`
	if code, body := call("PUT", "/v1/devices/desk/appearance", big); code != 413 {
		t.Fatalf("large body: %d %s", code, body)
	}
}

// A load figure outside 0 to 100 percent is an app bug and is refused.
func TestPresenceRefusesImpossibleLoad(t *testing.T) {
	_, _, call := localAgent(t)
	for _, v := range []string{"250", "-5"} {
		if code, _ := call("POST", "/v1/local/presence", `{"fullscreen":false,"idle":"1s","host_cpu_percent":`+v+`}`); code != 400 {
			t.Errorf("host_cpu_percent %s: %d", v, code)
		}
	}
	if code, _ := call("POST", "/v1/local/presence", `{"fullscreen":false,"idle":"1s","host_cpu_percent":42.5}`); code != 204 {
		t.Fatalf("valid report: %d", code)
	}
}

func TestForwardsStatsAndLoad(t *testing.T) {
	_, _, call := localAgent(t)
	for _, p := range []string{"/v1/stats?group=project&bucket=hour", "/v1/load?minutes=5", "/v1/devices/desk/measurements?hours=24&values=cpu_percent"} {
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
