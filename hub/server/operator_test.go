package server

import (
	"slices"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/internal/pki"
)

func TestOperatorSeesEverythingButCannotSubmit(t *testing.T) {
	e := newEnv(t)
	laptop := e.enroll(t, "laptop", api.RoleClient)
	desk := e.enroll(t, "desk", api.RoleAgent, api.RoleOperator)
	ha := e.enroll(t, "ha", api.RoleObserver)
	sha := uploadSnapshot(t, e, laptop)
	var job api.Job
	do(t, laptop, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: spec(), SnapshotBlob: sha}, &job)

	var got api.Job
	if st := do(t, desk, "GET", e.ts.URL+"/v1/jobs/"+job.ID, nil, &got); st != 200 || got.Spec.Run == "" {
		t.Fatalf("operator job view: %d, run %q", st, got.Spec.Run)
	}
	var list []api.Job
	do(t, desk, "GET", e.ts.URL+"/v1/jobs", nil, &list)
	if len(list) != 1 {
		t.Fatalf("operator list: %d jobs", len(list))
	}
	if st := do(t, desk, "GET", e.ts.URL+"/v1/jobs/"+job.ID+"/logs", nil, nil); st != 200 {
		t.Fatalf("operator logs: %d", st)
	}
	if st := do(t, ha, "GET", e.ts.URL+"/v1/jobs/"+job.ID+"/logs", nil, nil); st != 403 {
		t.Fatalf("observer logs: %d", st)
	}
	if st := do(t, desk, "POST", e.ts.URL+"/v1/jobs/"+job.ID+"/cancel", nil, nil); st != 200 {
		t.Fatalf("operator cancel: %d", st)
	}
	if st := do(t, desk, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: spec(), SnapshotBlob: sha}, nil); st != 403 {
		t.Fatalf("operator submit: %d", st)
	}
	if st := do(t, desk, "PUT", e.ts.URL+"/v1/secrets/p/x", map[string]string{"value": "v"}, nil); st != 403 {
		t.Fatalf("operator secret: %d", st)
	}
	if st := do(t, desk, "GET", e.ts.URL+"/v1/audit", nil, nil); st != 403 {
		t.Fatalf("operator audit: %d", st)
	}
	if st := do(t, desk, "POST", e.ts.URL+"/v1/devices/desk/pause", map[string]string{"mode": "now"}, nil); st != 200 {
		t.Fatalf("operator pause: %d", st)
	}
}

func TestGrantedRoleArrivesWithRenewal(t *testing.T) {
	e := newEnv(t)
	code, err := e.srv.Store.CreateCode("pc", store.Grant{Roles: []api.Role{api.RoleAgent, api.RoleObserver}}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM, csr, _ := pki.NewKeyAndCSR("pc")
	var enrolled api.EnrollResponse
	do(t, e.client(t, nil, nil), "POST", e.ts.URL+"/v1/enroll", api.EnrollRequest{Code: code, Name: "pc", CSRPEM: string(csr)}, &enrolled)
	pc := e.client(t, []byte(enrolled.CertPEM), keyPEM)

	var hb api.HeartbeatResponse
	do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{Arch: "amd64"}, &hb)
	if hb.Renew {
		t.Fatal("renewal asked without a new role")
	}
	if err := e.srv.Store.GrantRole("pc", api.RoleOperator); err != nil {
		t.Fatal(err)
	}
	do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{Arch: "amd64"}, &hb)
	if !hb.Renew {
		t.Fatal("no renewal asked after a grant")
	}
	key2, csr2, _ := pki.NewKeyAndCSR("pc")
	var renewed api.EnrollResponse
	if st := do(t, pc, "POST", e.ts.URL+"/v1/renew", api.RenewRequest{CSRPEM: string(csr2)}, &renewed); st != 200 {
		t.Fatalf("renew: %d", st)
	}
	want := []api.Role{api.RoleAgent, api.RoleObserver, api.RoleOperator}
	if !slices.Equal(renewed.Roles, want) {
		t.Fatalf("renewed roles %v", renewed.Roles)
	}
	pc2 := e.client(t, []byte(renewed.CertPEM), key2)
	var after api.HeartbeatResponse
	do(t, pc2, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{Arch: "amd64"}, &after)
	if after.Renew {
		t.Fatal("renewal still asked with the new certificate")
	}
}

func TestJobsBadQuery(t *testing.T) {
	e := newEnv(t)
	laptop := e.enroll(t, "laptop", api.RoleClient)
	for _, q := range []string{"before=nope", "since=yesterday", "until=12"} {
		if st := do(t, laptop, "GET", e.ts.URL+"/v1/jobs?"+q, nil, nil); st != 400 {
			t.Errorf("%s: %d", q, st)
		}
	}
	if st := do(t, laptop, "GET", e.ts.URL+"/v1/jobs?since=2026-12-18T10:00:00Z&until=2026-12-18T11:00:00%2B01:00", nil, nil); st != 200 {
		t.Fatalf("valid times: %d", st)
	}
}

func TestStatsRoute(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct {
		name  string
		roles []api.Role
		want  int
	}{
		{"ha", []api.Role{api.RoleObserver}, 200},
		{"desk", []api.Role{api.RoleAgent, api.RoleOperator}, 200},
		{"laptop", []api.Role{api.RoleClient}, 200},
		{"ci", []api.Role{api.RoleSubmit}, 403},
	} {
		g := store.Grant{Roles: c.roles}
		if c.roles[0] == api.RoleSubmit {
			g.Projects = []string{"p"}
		}
		cl := e.enrollGrant(t, c.name, g)
		var s api.Stats
		if st := do(t, cl, "GET", e.ts.URL+"/v1/stats?group=project", nil, &s); st != c.want {
			t.Errorf("%s: %d", c.name, st)
		}
	}
	laptop := e.enroll(t, "laptop2", api.RoleClient)
	if st := do(t, laptop, "GET", e.ts.URL+"/v1/stats?tz=Mars/Base", nil, nil); st != 400 {
		t.Fatalf("bad zone: %d", st)
	}
}

func TestLoadRoute(t *testing.T) {
	e := newEnv(t)
	pc := e.enroll(t, "pc", api.RoleAgent)
	ha := e.enroll(t, "ha", api.RoleObserver)
	for _, cpu := range []float64{10, 20, 30} {
		do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{Arch: "amd64", Load: api.Load{CPUPercent: cpu}}, nil)
	}
	var h api.LoadHistory
	if st := do(t, ha, "GET", e.ts.URL+"/v1/load", nil, &h); st != 200 || h.Minutes != 60 {
		t.Fatalf("load: %d %+v", st, h)
	}
	if p := h.Devices["pc"]; len(p) < 1 || len(p) > 2 {
		t.Fatalf("points %+v", p)
	}
	for _, m := range []string{"0", "61", "x"} {
		if st := do(t, ha, "GET", e.ts.URL+"/v1/load?minutes="+m, nil, nil); st != 400 {
			t.Errorf("minutes=%s: %d", m, st)
		}
	}
}

func TestMeasurementsNameTheValuesWanted(t *testing.T) {
	e := newEnv(t)
	pc := e.enroll(t, "pc", api.RoleAgent)
	desk := e.enroll(t, "desk", api.RoleAgent, api.RoleOperator)
	do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{Arch: "amd64", Load: api.Load{
		CPUPercent: 20, Sensors: map[string]float64{api.SensorGPU: 90, api.SensorSwapUsed: 5}}}, nil)
	url := e.ts.URL + "/v1/devices/pc/measurements?hours=1"
	var all, some api.DeviceMeasurements
	if st := do(t, desk, "GET", url, nil, &all); st != 200 || len(all.Points) != 1 {
		t.Fatalf("all: %d %+v", st, all)
	}
	if _, ok := all.Points[0].Values[api.SensorSwapUsed]; !ok {
		t.Fatalf("without a choice every value comes: %+v", all.Points[0].Values)
	}
	if st := do(t, desk, "GET", url+"&values=cpu_percent,gpu_percent,no_such", nil, &some); st != 200 || len(some.Points) != 1 {
		t.Fatalf("some: %d %+v", st, some)
	}
	if v := some.Points[0].Values; len(v) != 2 || v[api.SensorCPU].Mean != 20 || v[api.SensorGPU].Mean != 90 {
		t.Fatalf("values %+v", v)
	}
	if some.Now[api.SensorSwapUsed] != 5 {
		t.Fatalf("the last report stays whole: %+v", some.Now)
	}
}

func TestLoadCurvesOutliveTheHub(t *testing.T) {
	e := newEnv(t)
	pc := e.enroll(t, "pc", api.RoleAgent)
	do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{Arch: "amd64", Load: api.Load{
		CPUPercent: 20, Sensors: map[string]float64{api.SensorGPU: 90}}}, nil)
	again := New(e.srv.Store, e.srv.Blobs, e.srv.CA, e.srv.Log)
	p := again.Load.Points(60, time.Now())["pc"]
	if len(p) != 1 || p[0].CPUPercent != 20 || p[0].BusiestPercent != 90 {
		t.Fatalf("points after a restart: %+v", p)
	}
}

func TestSetAppearance(t *testing.T) {
	e := newEnv(t)
	e.enroll(t, "pc", api.RoleAgent)
	desk := e.enroll(t, "desk", api.RoleAgent, api.RoleOperator)
	ci := e.enrollGrant(t, "ci", store.Grant{Roles: []api.Role{api.RoleSubmit}, Projects: []string{"p"}})
	events, stop := e.srv.Events.Subscribe()
	defer stop()
	var d api.Device
	if st := do(t, desk, "PUT", e.ts.URL+"/v1/devices/pc/appearance", api.Appearance{Color: "teal"}, &d); st != 200 || d.Color != "teal" {
		t.Fatalf("set: %d %q", st, d.Color)
	}
	deadline := time.After(2 * time.Second)
	for got := false; !got; {
		select {
		case ev := <-events:
			got = ev.Type == api.EventDevice && ev.Device != nil && ev.Device.Name == "pc" && ev.Device.Color == "teal"
		case <-deadline:
			t.Fatal("no device.updated with the color")
		}
	}
	if st := do(t, desk, "PUT", e.ts.URL+"/v1/devices/pc/appearance", api.Appearance{Color: "magenta"}, nil); st != 400 {
		t.Fatalf("magenta: %d", st)
	}
	if st := do(t, desk, "PUT", e.ts.URL+"/v1/devices/ghost/appearance", api.Appearance{Color: "teal"}, nil); st != 404 {
		t.Fatalf("ghost: %d", st)
	}
	if st := do(t, ci, "PUT", e.ts.URL+"/v1/devices/pc/appearance", api.Appearance{Color: "teal"}, nil); st != 403 {
		t.Fatalf("submit: %d", st)
	}
}
