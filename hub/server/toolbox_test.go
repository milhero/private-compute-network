package server

import (
	"testing"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
)

// A device without the job's toolbox hands the job on, and gets no more jobs with it until there is one.
func TestAJobWithoutItsToolboxRunsElsewhere(t *testing.T) {
	e := newEnv(t)
	laptop, mac := e.enroll(t, "laptop", api.RoleClient), e.enroll(t, "mac", api.RoleAgent)
	limits := api.Limits{MaxJobs: 1, CPUs: 4, Memory: 8 * api.GiB}
	fails := func() (j api.Job) {
		t.Helper()
		do(t, mac, "POST", e.ts.URL+"/v1/agent/heartbeat", beat(true, limits), nil)
		if st := do(t, laptop, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: spec(), SnapshotBlob: uploadSnapshot(t, e, laptop)}, &j); st != 201 {
			t.Fatal(st)
		}
		e.srv.Sched.Pass()
		var l api.Lease
		if st := do(t, mac, "POST", e.ts.URL+"/v1/agent/lease", nil, &l); st != 200 {
			t.Fatalf("lease: %d", st)
		}
		do(t, mac, "POST", e.ts.URL+"/v1/jobs/"+j.ID+"/start", leaseRef{LeaseGen: l.LeaseGen}, nil)
		if st := do(t, mac, "POST", e.ts.URL+"/v1/jobs/"+j.ID+"/finish", api.FinishReport{LeaseGen: l.LeaseGen, State: api.JobFailed,
			Error: "toolbox base is not published for arm64", NoToolbox: true}, nil); st != 204 {
			t.Fatalf("finish: %d", st)
		}
		do(t, laptop, "GET", e.ts.URL+"/v1/jobs/"+j.ID, nil, &j)
		return j
	}
	if j := fails(); j.State != api.JobFailed || j.Error == "" {
		t.Fatalf("no other device could run it, so it failed: %s", j.State)
	}
	if err := e.srv.Store.PutToolbox(api.ToolboxRef{Name: spec().Toolbox, Version: "1", Arch: "arm64", Blob: "x"}); err != nil {
		t.Fatal(err)
	}
	pc := e.enrollGrant(t, "pc", store.Grant{Roles: []api.Role{api.RoleAgent}})
	do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", beat(true, limits), nil)
	do(t, laptop, "POST", e.ts.URL+"/v1/devices/pc/pause", api.PauseRequest{Mode: api.PauseAfterJob}, nil)
	j := fails()
	if j.State != api.JobQueued || j.WaitingDevice != "pc" || j.WaitingReason == nil || j.WaitingReason.Code != api.ReasonCodePaused {
		t.Fatalf("%s, waits because of %+v on %q: %s", j.State, j.WaitingReason, j.WaitingDevice, j.Error)
	}
	for _, est := range j.Estimates {
		if est.Device == "mac" && (est.Eligible || est.ReasonCode.Code != api.ReasonCodeNoToolbox || est.CanForce) {
			t.Fatalf("mac: %+v", est)
		}
	}
}
