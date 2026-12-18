package server

import (
	"net/http"
	"reflect"
	"slices"
	"testing"

	"github.com/milhero/private-compute-network/api"
)

// device returns one device as the hub lists it.
func (e *env) device(t *testing.T, c *http.Client, name string) api.Device {
	t.Helper()
	var ds []api.Device
	do(t, c, "GET", e.ts.URL+"/v1/devices", nil, &ds)
	i := slices.IndexFunc(ds, func(d api.Device) bool { return d.Name == name })
	if i < 0 {
		t.Fatalf("device %s not listed", name)
	}
	return ds[i]
}

func TestOldAgentBlockedTextGetsCodeOther(t *testing.T) {
	e := newEnv(t)
	pc := e.enroll(t, "pc", api.RoleAgent, api.RoleObserver)
	do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{Arch: "amd64", Blocked: "gaming"}, nil)
	d := e.device(t, pc, "pc")
	if d.Blocked != "gaming" {
		t.Fatalf("blocked %q", d.Blocked)
	}
	if !reflect.DeepEqual(d.BlockedReason, api.ReasonOther("gaming")) {
		t.Fatalf("reason %+v", d.BlockedReason)
	}
}

func TestBlockedReasonReachesHub(t *testing.T) {
	e := newEnv(t)
	pc := e.enroll(t, "pc", api.RoleAgent, api.RoleObserver)
	r := api.ReasonGPUBusy(93)
	do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{Arch: "amd64", Blocked: r.Text(), BlockedReason: r}, nil)
	d := e.device(t, pc, "pc")
	if d.Blocked != "GPU busy (93 %)" || !reflect.DeepEqual(d.BlockedReason, r) {
		t.Fatalf("blocked %q %+v", d.Blocked, d.BlockedReason)
	}
	do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{Arch: "amd64"}, nil)
	d = e.device(t, pc, "pc")
	if d.Blocked != "" || d.BlockedReason != nil {
		t.Fatalf("block not cleared: %q %+v", d.Blocked, d.BlockedReason)
	}
}

// A code without text still gives older readers the text.
func TestBlockedCodeWithoutTextGetsText(t *testing.T) {
	e := newEnv(t)
	pc := e.enroll(t, "pc", api.RoleAgent, api.RoleObserver)
	r := api.ReasonGPUBusy(93)
	do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{Arch: "amd64", BlockedReason: r}, nil)
	if d := e.device(t, pc, "pc"); d.Blocked != r.Text() {
		t.Fatalf("blocked %q", d.Blocked)
	}
}
