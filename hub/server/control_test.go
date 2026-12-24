package server

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
)

func beat(isolated bool, limits api.Limits) api.Heartbeat {
	return api.Heartbeat{OS: "darwin", Arch: "arm64", Isolated: isolated, Limits: limits, Features: api.AgentFeatures()}
}

func TestExtensionRoutes(t *testing.T) {
	e := newEnv(t)
	mac := e.enroll(t, "mac", api.RoleAgent)
	home := e.enroll(t, "home", api.RoleObserver)
	pc := e.enroll(t, "pc", api.RoleClient)
	ci := e.enrollGrant(t, "ci", store.Grant{Roles: []api.Role{api.RoleSubmit}, Projects: []string{"p"}})
	limits := api.Limits{MaxJobs: 1, CPUs: 4, Memory: 8 * api.GiB}
	do(t, mac, "POST", e.ts.URL+"/v1/agent/heartbeat", beat(true, limits), nil)
	path := e.ts.URL + "/v1/devices/mac/extension"
	until := time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second)

	var d api.Device
	if st := do(t, pc, "PUT", path, api.ExtensionRequest{Until: until}, &d); st != 200 || d.Extension == nil || !d.Extension.Until.Equal(until) || d.Extension.By != "pc" {
		t.Fatalf("%d %+v", st, d.Extension)
	}
	// The automation at home pauses the device as every evening; it goes on, for every reader.
	do(t, home, "POST", e.ts.URL+"/v1/devices/mac/pause", api.PauseRequest{Mode: api.PauseAfterJob}, nil)
	var hb api.HeartbeatResponse
	do(t, mac, "POST", e.ts.URL+"/v1/agent/heartbeat", beat(true, limits), &hb)
	if hb.Paused != api.PauseOff {
		t.Fatalf("agent told to pause: %q", hb.Paused)
	}
	var end api.Device
	if st := do(t, home, "DELETE", path, nil, &end); st != 200 || end.Extension != nil || end.Paused != api.PauseAfterJob {
		t.Fatalf("%d %q %+v", st, end.Paused, end.Extension)
	}
	for name, c := range map[string]struct {
		until time.Time
		url   string
		want  int
	}{
		"past":        {time.Now().Add(-time.Minute), path, 400},
		"too far":     {time.Now().Add(25 * time.Hour), path, 400},
		"no such":     {until, e.ts.URL + "/v1/devices/nobody/extension", 404},
		"not a agent": {until, e.ts.URL + "/v1/devices/home/extension", 400},
	} {
		if st := do(t, pc, "PUT", c.url, api.ExtensionRequest{Until: c.until}, nil); st != c.want {
			t.Errorf("%s: %d, want %d", name, st, c.want)
		}
	}
	if st := do(t, ci, "PUT", path, api.ExtensionRequest{Until: until}, nil); st != 403 {
		t.Errorf("a submitter may not: %d", st)
	}
}

func TestPlacementRoutes(t *testing.T) {
	e := newEnv(t)
	mac := e.enrollGrant(t, "mac", store.Grant{Roles: []api.Role{api.RoleAgent}, Tags: []string{api.TagVPS}})
	pc := e.enroll(t, "pc", api.RoleClient)
	home := e.enroll(t, "home", api.RoleObserver)
	limits := api.Limits{MaxJobs: 1, CPUs: 4, Memory: 8 * api.GiB}
	do(t, pc, "POST", e.ts.URL+"/v1/devices/mac/pause", api.PauseRequest{Mode: api.PauseAfterJob}, nil)
	do(t, mac, "POST", e.ts.URL+"/v1/agent/heartbeat", beat(true, limits), nil)

	big := spec()
	big.Resources, big.AvoidTags = api.Resources{CPUs: 12, Memory: 6 * api.GiB}, []string{api.TagVPS}
	var j api.Job
	if st := do(t, pc, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: big, SnapshotBlob: uploadSnapshot(t, e, pc)}, &j); st != 201 {
		t.Fatal(st)
	}
	path := e.ts.URL + "/v1/jobs/" + j.ID + "/placement"
	do(t, pc, "GET", e.ts.URL+"/v1/jobs/"+j.ID, nil, &j)
	if len(j.Estimates) != 1 || j.Estimates[0].Eligible || !j.Estimates[0].CanForce {
		t.Fatalf("estimates: %+v", j.Estimates)
	}
	var refused api.APIError
	req, _ := http.NewRequest("PUT", path, strings.NewReader(`{"device": "mac"}`))
	resp, err := pc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	json.NewDecoder(resp.Body).Decode(&refused)
	if st := resp.StatusCode; st != 409 || refused.Code != api.ErrCodeNotPossible || refused.Reason == nil || refused.Reason.Code != api.ReasonCodeAvoided {
		t.Fatalf("%d %+v", st, refused)
	}
	for name, c := range map[string]struct {
		p    api.Placement
		want int
	}{"force without a device": {api.Placement{Force: true}, 400}, "no such device": {api.Placement{Device: "nobody"}, 404}, "runs no jobs": {api.Placement{Device: "home"}, 409}} {
		if st := do(t, pc, "PUT", path, c.p, nil); st != c.want {
			t.Errorf("%s: %d, want %d", name, st, c.want)
		}
	}
	if st := do(t, home, "PUT", path, api.Placement{First: true}, nil); st != 403 {
		t.Errorf("an observer may not: %d", st)
	}

	var placed api.Job
	if st := do(t, pc, "PUT", path, api.Placement{Device: "mac", Force: true}, &placed); st != 200 || placed.Placement == nil || placed.Placement.By != "pc" {
		t.Fatalf("%d %+v", st, placed.Placement)
	}
	var hb api.HeartbeatResponse
	for i := 0; i < 50 && !hb.Forced; i++ {
		time.Sleep(20 * time.Millisecond)
		do(t, mac, "POST", e.ts.URL+"/v1/agent/heartbeat", beat(true, limits), &hb)
	}
	if !hb.Forced || hb.Paused != api.PauseAfterJob {
		t.Fatalf("%+v", hb)
	}
	var l api.Lease
	if st := do(t, mac, "POST", e.ts.URL+"/v1/agent/lease", nil, &l); st != 200 || l.Job.ID != j.ID {
		t.Fatalf("%d %+v", st, l)
	}
	if r := l.Job.Spec.Resources; r.CPUs != 4 || r.Memory != 6*api.GiB {
		t.Fatalf("the device gives what it has: %+v", r)
	}
	if st := do(t, pc, "PUT", path, api.Placement{First: true}, nil); st != 409 {
		t.Errorf("a job on its way stays there: %d", st)
	}
	// Pausing the device at once is the later decision; the job must not start there again.
	do(t, mac, "POST", e.ts.URL+"/v1/jobs/"+j.ID+"/start", leaseRef{LeaseGen: l.LeaseGen}, nil)
	do(t, pc, "POST", e.ts.URL+"/v1/devices/mac/pause", api.PauseRequest{Mode: api.PauseNow}, nil)
	var back api.Job
	do(t, pc, "GET", e.ts.URL+"/v1/jobs/"+j.ID, nil, &back)
	if back.State != api.JobQueued || back.Placement != nil {
		t.Fatalf("%s %+v", back.State, back.Placement)
	}
}

// What a job was submitted for outlives what somebody decided about it later.
func TestPauseNowTakesBackAForcedStart(t *testing.T) {
	e := newEnv(t)
	mac := e.enroll(t, "mac", api.RoleAgent)
	pc := e.enroll(t, "pc", api.RoleClient)
	limits := api.Limits{MaxJobs: 1, CPUs: 4, Memory: 8 * api.GiB}
	do(t, mac, "POST", e.ts.URL+"/v1/agent/heartbeat", beat(true, limits), nil)
	do(t, pc, "POST", e.ts.URL+"/v1/devices/mac/pause", api.PauseRequest{Mode: api.PauseAfterJob}, nil)
	blob := uploadSnapshot(t, e, pc)
	for name, c := range map[string]struct {
		asked string
		first bool
		want  *api.Placement
	}{
		"for any device":           {"", false, nil},
		"for any device and first": {"", true, &api.Placement{First: true, By: "pc"}},
		"for this device":          {"mac", false, &api.Placement{Device: "mac"}},
	} {
		t.Run(name, func(t *testing.T) {
			j, err := e.srv.Store.CreateJob(api.SubmitRequest{Spec: spec(), SnapshotBlob: blob, Device: c.asked}, "pc")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.srv.Store.Place(j.ID, api.Placement{Device: "mac", Force: true, First: c.first, By: "pc"}); err != nil {
				t.Fatal(err)
			}
			if st := do(t, pc, "POST", e.ts.URL+"/v1/devices/mac/pause", api.PauseRequest{Mode: api.PauseNow}, nil); st != 200 {
				t.Fatal(st)
			}
			back, err := e.srv.Store.Job(j.ID)
			if err != nil {
				t.Fatal(err)
			}
			if back.State != api.JobQueued || !reflect.DeepEqual(back.Placement, c.want) {
				t.Fatalf("%s %+v, want %+v", back.State, back.Placement, c.want)
			}
		})
	}
}
