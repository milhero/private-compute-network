package server

import (
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// A job that ran out of memory where the hub gave it less than it asks for runs again where it gets all;
// any other failure is a result.
func TestRunsAgainWhereItGetsAllItsMemory(t *testing.T) {
	killed, failed := 137, 1
	for name, c := range map[string]struct {
		exit   int
		peak   api.Bytes
		placed *api.Placement
		again  bool
	}{
		"killed":                  {killed, api.GiB, nil, true},
		"memory was used up":      {failed, 3800 * api.MiB, nil, true},
		"tests failed":            {failed, api.GiB, nil, false},
		"a person put it there":   {killed, api.GiB, &api.Placement{Device: "small", Force: true}, false},
		"a person named a device": {killed, api.GiB, &api.Placement{Device: "small"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			laptop := e.enroll(t, "laptop", api.RoleClient)
			box, small := e.enroll(t, "box", api.RoleAgent), e.enroll(t, "small", api.RoleAgent)
			s := spec()
			s.Resources = api.Resources{CPUs: 1, Memory: 8 * api.GiB}
			run := func(device string, p *api.Placement, limits api.Limits, peak api.Bytes, exit int) (j api.Job) {
				t.Helper()
				agent := box
				if device == "small" {
					agent = small
				}
				heartbeat := func(load api.Load, running map[string]int64) {
					do(t, agent, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{OS: "linux", Arch: "amd64", Isolated: true, Limits: limits,
						Load: load, Running: running, Features: api.AgentFeatures()}, nil)
				}
				if p != nil { // not before it is placed
					do(t, laptop, "POST", e.ts.URL+"/v1/devices/"+device+"/pause", api.PauseRequest{Mode: api.PauseAfterJob}, nil)
					heartbeat(api.Load{}, nil)
				}
				if st := do(t, laptop, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: s, SnapshotBlob: uploadSnapshot(t, e, laptop)}, &j); st != 201 {
					t.Fatal(st)
				}
				if p != nil {
					if st := do(t, laptop, "PUT", e.ts.URL+"/v1/jobs/"+j.ID+"/placement", p, nil); st != 200 {
						t.Fatalf("placement: %d", st)
					}
					do(t, laptop, "POST", e.ts.URL+"/v1/devices/"+device+"/pause", api.PauseRequest{}, nil)
				}
				var l api.Lease
				for i := 0; i < 50 && l.Job.ID == ""; i++ {
					heartbeat(api.Load{}, nil)
					e.srv.Sched.Pass()
					if st := do(t, agent, "POST", e.ts.URL+"/v1/agent/lease", nil, &l); st != 200 {
						time.Sleep(20 * time.Millisecond)
					}
				}
				if l.Job.ID != j.ID {
					t.Fatalf("%s does not get the job", device)
				}
				do(t, agent, "POST", e.ts.URL+"/v1/jobs/"+j.ID+"/start", leaseRef{LeaseGen: l.LeaseGen}, nil)
				heartbeat(api.Load{Jobs: map[string]api.JobUsage{j.ID: {CPUs: 1, Memory: peak}}}, map[string]int64{j.ID: l.LeaseGen})
				state := api.JobSucceeded
				if exit != 0 {
					state = api.JobFailed
				}
				if st := do(t, agent, "POST", e.ts.URL+"/v1/jobs/"+j.ID+"/finish", api.FinishReport{LeaseGen: l.LeaseGen, State: state, ExitCode: &exit,
					Timings: api.Timings{Run: api.Duration(time.Minute)}}, nil); st != 204 {
					t.Fatalf("finish: %d", st)
				}
				do(t, laptop, "GET", e.ts.URL+"/v1/jobs/"+j.ID, nil, &j)
				return j
			}
			if j := run("box", nil, api.Limits{MaxJobs: 1, CPUs: 4, Memory: 16 * api.GiB}, api.GiB, 0); j.State != api.JobSucceeded {
				t.Fatalf("first run: %s", j.State)
			}
			do(t, laptop, "POST", e.ts.URL+"/v1/devices/box/pause", api.PauseRequest{Mode: api.PauseAfterJob}, nil)
			j := run("small", c.placed, api.Limits{MaxJobs: 1, CPUs: 4, Memory: 4 * api.GiB}, c.peak, c.exit)
			if again := j.State == api.JobQueued; again != c.again {
				t.Fatalf("%s: %q", j.State, j.Error)
			}
			if !c.again {
				return
			}
			if j.WaitingReason == nil || j.WaitingReason.Code != api.ReasonCodePaused || j.WaitingDevice != "box" {
				t.Fatalf("waits because of %+v on %q", j.WaitingReason, j.WaitingDevice)
			}
		})
	}
}
