package store

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
)

func openTest(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hub.db")
	s, err := Open(path, bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

// The hub's service and pcn-hub code open a new database at the same moment.
func TestOpenTogether(t *testing.T) {
	for range 3 {
		path := filepath.Join(t.TempDir(), "hub.db")
		errs := make(chan error)
		for range 4 {
			go func() {
				s, err := Open(path, bytes.Repeat([]byte{7}, 32))
				if err == nil {
					err = s.Close()
				}
				errs <- err
			}()
		}
		for range 4 {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
	}
}

func submit(t *testing.T, s *Store) api.Job {
	t.Helper()
	spec := api.JobSpec{Project: "p", Name: "tests", Run: "true"}
	spec.ApplyDefaults()
	j, err := s.CreateJob(api.SubmitRequest{Spec: spec, SnapshotBlob: "abc"}, "vps")
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func TestRedeemCodeOnce(t *testing.T) {
	s, _ := openTest(t)
	code, err := s.CreateCode("mac", Grant{Roles: []api.Role{api.RoleAgent, api.RoleClient}}, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemCode(code, "pc"); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("code for mac redeemed as pc: %v", err)
	}
	g, err := s.RedeemCode(code, "mac")
	if err != nil || len(g.Roles) != 2 {
		t.Fatalf("redeem: %v %v", g, err)
	}
	if _, err := s.RedeemCode(code, "mac"); !errors.Is(err, ErrCodeInvalid) {
		t.Fatal("code redeemed twice")
	}
}

func TestRedeemExpired(t *testing.T) {
	s, _ := openTest(t)
	code, _ := s.CreateCode("mac", Grant{Roles: []api.Role{api.RoleAgent}}, time.Minute)
	s.Now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	if _, err := s.RedeemCode(code, "mac"); !errors.Is(err, ErrCodeInvalid) {
		t.Fatal("expired code accepted")
	}
}

func TestFinishStaleLease(t *testing.T) {
	s, _ := openTest(t)
	j := submit(t, s)
	a, err := s.Assign(j.ID, "pc", 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Start(j.ID, "pc", a.LeaseGen); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Requeue(j.ID, "heartbeat lost"); err != nil {
		t.Fatal(err)
	}
	b, err := s.Assign(j.ID, "pc", 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	zero := 0
	if _, err := s.Finish(j.ID, "pc", api.FinishReport{LeaseGen: a.LeaseGen, State: api.JobSucceeded, ExitCode: &zero}); !errors.Is(err, ErrStaleLease) {
		t.Fatalf("stale finish accepted: %v", err)
	}
	if got, _ := s.Job(j.ID); got.State != api.JobAssigned {
		t.Fatalf("state changed by stale finish: %s", got.State)
	}
	if _, err := s.Finish(j.ID, "vps", api.FinishReport{LeaseGen: b.LeaseGen, State: api.JobSucceeded}); !errors.Is(err, ErrStaleLease) {
		t.Fatal("finish from another device accepted")
	}
	if _, err := s.Start(j.ID, "pc", b.LeaseGen); err != nil {
		t.Fatal(err)
	}
	done, err := s.Finish(j.ID, "pc", api.FinishReport{LeaseGen: b.LeaseGen, State: api.JobSucceeded, ExitCode: &zero})
	if err != nil || done.State != api.JobSucceeded {
		t.Fatalf("finish: %v %v", done.State, err)
	}
}

func TestRequeueLostAfterThree(t *testing.T) {
	s, _ := openTest(t)
	j := submit(t, s)
	for i := 0; i < MaxAttempts; i++ {
		a, err := s.Assign(j.ID, "pc", 0, 0, nil)
		if err != nil {
			t.Fatalf("attempt %d assign: %v", i, err)
		}
		if _, err := s.Start(j.ID, "pc", a.LeaseGen); err != nil {
			t.Fatal(err)
		}
		r, err := s.Requeue(j.ID, "gone")
		if err != nil {
			t.Fatal(err)
		}
		want := api.JobQueued
		if i == MaxAttempts-1 {
			want = api.JobLost
		}
		if r.State != want {
			t.Fatalf("attempt %d: state %s, want %s", i, r.State, want)
		}
	}
}

func TestUnassignDoesNotCountAttempt(t *testing.T) {
	s, _ := openTest(t)
	j := submit(t, s)
	for i := 0; i < 5; i++ {
		if _, err := s.Assign(j.ID, "pc", 0, 0, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Unassign(j.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := s.Job(j.ID); got.State != api.JobQueued || got.Attempt != 0 {
		t.Fatalf("got %s attempt %d", got.State, got.Attempt)
	}
}

func TestCancelRunningEndsOnRequeue(t *testing.T) {
	s, _ := openTest(t)
	j := submit(t, s)
	a, _ := s.Assign(j.ID, "pc", 0, 0, nil)
	s.Start(j.ID, "pc", a.LeaseGen)
	if _, err := s.Cancel(j.ID); err != nil {
		t.Fatal(err)
	}
	ids, _ := s.CancelRequested("pc")
	if len(ids) != 1 {
		t.Fatalf("cancel not requested: %v", ids)
	}
	r, _ := s.Requeue(j.ID, "gone")
	if r.State != api.JobCancelled {
		t.Fatalf("state %s", r.State)
	}
}

func TestLeaseHandedOutOnce(t *testing.T) {
	s, _ := openTest(t)
	j := submit(t, s)
	a, _ := s.Assign(j.ID, "pc", 0, 0, nil)
	l, err := s.NextLease("pc")
	if err != nil || l.ID != j.ID {
		t.Fatalf("lease %v %v", l.ID, err)
	}
	if err := s.MarkLeased(l.ID, l.LeaseGen); err != nil {
		t.Fatal(err)
	}
	if again, err := s.NextLease("pc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("same job handed out twice: %v %v", again.ID, err)
	}
	// Once the agent never picked it up, the job goes back to the queue and may be leased again.
	s.Unassign(j.ID)
	a2, _ := s.Assign(j.ID, "pc", 0, 0, nil)
	if l, err := s.NextLease("pc"); err != nil || l.LeaseGen != a2.LeaseGen || a2.LeaseGen == a.LeaseGen {
		t.Fatalf("reassigned job not leased: %v", err)
	}
}

func TestCancelAssignedJob(t *testing.T) {
	s, _ := openTest(t)
	// Not handed out yet: it ends at once.
	j := submit(t, s)
	s.Assign(j.ID, "pc", 0, 0, nil)
	if c, _ := s.Cancel(j.ID); c.State != api.JobCancelled {
		t.Fatalf("state %s", c.State)
	}
	// Handed out but never started: it ends when the hub takes it back instead of being queued.
	j = submit(t, s)
	a, _ := s.Assign(j.ID, "pc", 0, 0, nil)
	s.MarkLeased(j.ID, a.LeaseGen)
	if c, _ := s.Cancel(j.ID); c.State != api.JobAssigned {
		t.Fatalf("state %s", c.State)
	}
	if u, _ := s.Unassign(j.ID); u.State != api.JobCancelled {
		t.Fatalf("cancelled job went back to the queue: %s", u.State)
	}
}

func TestAppendLogIdempotent(t *testing.T) {
	s, _ := openTest(t)
	j := submit(t, s)
	a, _ := s.Assign(j.ID, "pc", 0, 0, nil)
	for _, c := range []struct {
		seq  int64
		data string
	}{{1, "hello "}, {1, "hello "}, {2, "world"}} {
		if err := s.AppendLog(j.ID, "pc", a.LeaseGen, c.seq, []byte(c.data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AppendLog(j.ID, "pc", a.LeaseGen, 4, []byte("x")); err == nil {
		t.Fatal("out of order chunk accepted")
	}
	all, _ := s.Logs(j.ID, 0)
	if string(all) != "hello world" {
		t.Fatalf("log %q", all)
	}
	tail, _ := s.Logs(j.ID, 8)
	if string(tail) != "rld" {
		t.Fatalf("tail %q", tail)
	}
	if err := s.AppendLog(j.ID, "pc", a.LeaseGen+1, 3, []byte("x")); !errors.Is(err, ErrStaleLease) {
		t.Fatal("log with wrong lease accepted")
	}
}

func TestLogOfSecondAttemptIsKept(t *testing.T) {
	s, _ := openTest(t)
	j := submit(t, s)
	a, _ := s.Assign(j.ID, "pc", 0, 0, nil)
	s.Start(j.ID, "pc", a.LeaseGen)
	s.AppendLog(j.ID, "pc", a.LeaseGen, 1, []byte("first "))
	s.AppendLog(j.ID, "pc", a.LeaseGen, 2, []byte("attempt\n"))
	s.Requeue(j.ID, "gone")
	b, _ := s.Assign(j.ID, "mac", 0, 0, nil)
	s.Start(j.ID, "mac", b.LeaseGen)
	if err := s.AppendLog(j.ID, "mac", b.LeaseGen, 1, []byte("second")); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendLog(j.ID, "pc", a.LeaseGen, 3, []byte("late")); !errors.Is(err, ErrStaleLease) {
		t.Fatal("late chunk of the first attempt accepted")
	}
	all, _ := s.Logs(j.ID, 0)
	if string(all) != "first attempt\nsecond" {
		t.Fatalf("log %q", all)
	}
}

func TestSecretsEncryptedAtRest(t *testing.T) {
	s, path := openTest(t)
	value := "super-secret-token-value-1234"
	if err := s.PutSecret("p", "TOKEN", []byte(value)); err != nil {
		t.Fatal(err)
	}
	got, err := s.Secrets("p", []string{"TOKEN"})
	if err != nil || got["TOKEN"] != value {
		t.Fatalf("secret: %v %v", got, err)
	}
	if _, err := s.Secrets("p", []string{"MISSING"}); err == nil {
		t.Fatal("missing secret not reported")
	}
	s.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	for _, f := range []string{path, path + "-wal"} {
		raw, _ := os.ReadFile(f)
		if bytes.Contains(raw, []byte(value)) {
			t.Fatalf("plain secret found in %s", f)
		}
	}
}

func TestRevokedSerial(t *testing.T) {
	s, _ := openTest(t)
	s.RegisterDevice("pc", []api.Role{api.RoleAgent})
	s.RecordCert("pc", "01ab", time.Now().Add(time.Hour))
	if certRevoked(s, "01ab") {
		t.Fatal("fresh cert revoked")
	}
	if !certRevoked(s, "ffff") {
		t.Fatal("unknown serial accepted")
	}
	s.Revoke("pc")
	if !certRevoked(s, "01ab") {
		t.Fatal("revoked cert accepted")
	}
}

func TestDevicesOnlineAndRunning(t *testing.T) {
	s, _ := openTest(t)
	s.RegisterDevice("pc", []api.Role{api.RoleAgent})
	s.ApplyHeartbeat("pc", api.Heartbeat{OS: "linux", Arch: "amd64", Isolated: true, Limits: api.Limits{MaxJobs: 2}})
	j := submit(t, s)
	s.Assign(j.ID, "pc", 0, 0, nil)
	d, err := s.Device("pc")
	if err != nil || !d.Online || !d.Isolated || len(d.Running) != 1 || d.Limits.MaxJobs != 2 {
		t.Fatalf("device %+v %v", d, err)
	}
	s.Now = func() time.Time { return time.Now().Add(OnlineAfter + time.Second) }
	d, _ = s.Device("pc")
	if d.Online {
		t.Fatal("device still online without heartbeat")
	}
}

func TestGrantFixesProjectsAndTags(t *testing.T) {
	s, _ := openTest(t)
	code, _ := s.CreateCode("vps", Grant{Roles: []api.Role{api.RoleAgent}, Projects: []string{"wp"}, Tags: []string{"vps"}}, time.Minute)
	g, err := s.RedeemCode(code, "vps")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Enroll("vps", g); err != nil {
		t.Fatal(err)
	}
	s.RecordCert("vps", "old", time.Now().Add(time.Hour))
	// The device reports other tags; the hub's stay.
	s.ApplyHeartbeat("vps", api.Heartbeat{Tags: []string{"fast"}})
	d, _ := s.Device("vps")
	if !slices.Equal(d.Tags, []string{"fast", "vps"}) || !slices.Equal(d.Projects, []string{"wp"}) {
		t.Fatalf("tags %v projects %v", d.Tags, d.Projects)
	}
	s.ApplyHeartbeat("vps", api.Heartbeat{})
	if d, _ = s.Device("vps"); !slices.Equal(d.Tags, []string{"vps"}) {
		t.Fatalf("tags %v", d.Tags)
	}
	// Enrolling the name again ends the earlier certificates.
	if err := s.Enroll("vps", g); err != nil {
		t.Fatal(err)
	}
	if !certRevoked(s, "old") {
		t.Fatal("old certificate still valid after re-enrollment")
	}
}

func TestGrantRole(t *testing.T) {
	s, _ := openTest(t)
	if err := s.GrantRole("ghost", api.RoleOperator); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown device: %v", err)
	}
	if err := s.RegisterDevice("pc", []api.Role{api.RoleAgent, api.RoleObserver}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.GrantRole("pc", api.RoleOperator); err != nil {
			t.Fatal(err)
		}
	}
	roles, err := s.DeviceRoles("pc")
	if err != nil {
		t.Fatal(err)
	}
	if want := []api.Role{api.RoleAgent, api.RoleObserver, api.RoleOperator}; !slices.Equal(roles, want) {
		t.Fatalf("roles %v", roles)
	}
}

func TestJobsPageWithoutGapsOrRepeats(t *testing.T) {
	s, _ := openTest(t)
	base := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	at := []time.Duration{0, time.Second, time.Second, time.Second, 2 * time.Second, 3 * time.Second, 4 * time.Second}
	all := map[string]bool{}
	for _, d := range at {
		now := base.Add(d)
		s.Now = func() time.Time { return now }
		all[submit(t, s).ID] = true
	}
	seen := map[string]bool{}
	var order []api.Job
	before := ""
	for range 10 {
		page, err := s.Jobs(JobFilter{Limit: 2, Before: before})
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		for _, j := range page {
			if seen[j.ID] {
				t.Fatalf("job %s shown twice", j.ID)
			}
			seen[j.ID] = true
			order = append(order, j)
		}
		before = page[len(page)-1].ID
	}
	if len(seen) != len(all) {
		t.Fatalf("saw %d of %d jobs", len(seen), len(all))
	}
	for i := 1; i < len(order); i++ {
		if order[i].Created.After(order[i-1].Created) {
			t.Fatalf("not newest first at %d", i)
		}
	}
}

func TestJobsSinceUntil(t *testing.T) {
	s, _ := openTest(t)
	base := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	var ids []string
	for h := range 3 {
		now := base.Add(time.Duration(h) * time.Hour)
		s.Now = func() time.Time { return now }
		ids = append(ids, submit(t, s).ID)
	}
	got, err := s.Jobs(JobFilter{Since: base.Add(time.Hour), Until: base.Add(2 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != ids[1] {
		t.Fatalf("got %d jobs", len(got))
	}
}

func TestJobsUnknownCursor(t *testing.T) {
	s, _ := openTest(t)
	if _, err := s.Jobs(JobFilter{Before: "nope"}); !errors.Is(err, ErrUnknownCursor) {
		t.Fatalf("err %v", err)
	}
}

func TestColorsInJoinOrder(t *testing.T) {
	s, path := openTest(t)
	base := time.Date(2027, 1, 12, 9, 0, 0, 0, time.UTC)
	names := []string{"pc", "mac", "vps"}
	for i, n := range names {
		now := base.Add(time.Duration(i) * time.Minute)
		s.Now = func() time.Time { return now }
		s.RegisterDevice(n, []api.Role{api.RoleAgent})
	}
	// Devices from before colors existed have none until the store opens again.
	if _, err := s.db.Exec(`UPDATE devices SET color = ''`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err := Open(path, bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	for i, n := range names {
		d, _ := s.Device(n)
		if d.Color != api.DeviceColors[i] {
			t.Fatalf("%s has %q", n, d.Color)
		}
	}
	for i := 3; i < 8; i++ {
		s.RegisterDevice(fmt.Sprintf("d%d", i), []api.Role{api.RoleAgent})
	}
	s.RegisterDevice("ninth", []api.Role{api.RoleAgent})
	s.RegisterDevice("tenth", []api.Role{api.RoleAgent})
	if d, _ := s.Device("ninth"); d.Color != "blue" {
		t.Fatalf("ninth has %q", d.Color)
	}
	if d, _ := s.Device("tenth"); d.Color != "purple" {
		t.Fatalf("tenth has %q", d.Color)
	}
	if err := s.SetColor("pc", "magenta"); err == nil {
		t.Fatal("unknown color accepted")
	}
	if err := s.SetColor("ghost", "teal"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown device: %v", err)
	}
}

func TestComparisonStaysWithTheJob(t *testing.T) {
	s, _ := openTest(t)
	j, err := s.CreateJob(api.SubmitRequest{Spec: api.JobSpec{Project: "p", Name: "n"}}, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	want := []api.DeviceEstimate{{Device: "pc", Eligible: true, Run: api.Duration(time.Minute)}, {Device: "vps", Reason: "avoided by the project"}}
	a, err := s.Assign(j.ID, "pc", time.Minute, 0, want)
	if err != nil || len(a.Comparison) != 2 || a.Comparison[0].Run.D() != time.Minute || a.Comparison[1].Reason != want[1].Reason {
		t.Fatalf("assigned: %v %+v", err, a.Comparison)
	}
	// Back in the queue the old figures say nothing about the next device.
	if q, err := s.Unassign(j.ID); err != nil || q.Comparison != nil {
		t.Fatalf("queued again: %v %+v", err, q.Comparison)
	}
	if a, err := s.Assign(j.ID, "pc", 0, 0, nil); err != nil || a.Comparison != nil {
		t.Fatalf("assigned without figures: %v %+v", err, a.Comparison)
	}
}

func certRevoked(s *Store, serial string) bool {
	_, err := s.CertRoles(serial)
	return errors.Is(err, ErrNotFound)
}

// The scheduler compares devices first and assigns then; a decision that came in between holds.
func TestAssignKeepsToTheDeviceSomebodyChose(t *testing.T) {
	st, _ := openTest(t)
	j := submit(t, st)
	if _, err := st.Place(j.ID, api.Placement{Device: "pc", By: "laptop"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Assign(j.ID, "mac", 0, 0, nil); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("assigned to another device: %v", err)
	}
	if got, err := st.Assign(j.ID, "pc", 0, 0, nil); err != nil || got.Device != "pc" {
		t.Fatalf("%+v %v", got, err)
	}
}

// The clock in WSL loses up to a tenth: 30 minutes there are 33 for everybody else.
func TestASlowClockIsCorrected(t *testing.T) {
	for name, c := range map[string]struct{ took, want time.Duration }{
		"slow":               {33 * time.Minute, 32 * time.Minute},
		"right":              {30*time.Minute + 59*time.Second, 30 * time.Minute},
		"the report is late": {50 * time.Minute, 30 * time.Minute},
	} {
		got := byHubClock(api.Timings{Prepare: api.Duration(56 * time.Second), Run: api.Duration(30 * time.Minute)}, c.took).Run.D()
		if got.Round(time.Minute) != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	s, _ := openTest(t)
	now := time.Now()
	s.Now = func() time.Time { return now }
	s.RegisterDevice("pc", []api.Role{api.RoleAgent})
	j := submit(t, s)
	a, err := s.Assign(j.ID, "pc", 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Start(j.ID, "pc", a.LeaseGen)
	now = now.Add(11 * time.Minute)
	if _, err := s.Finish(j.ID, "pc", api.FinishReport{LeaseGen: a.LeaseGen, State: api.JobSucceeded, Timings: api.Timings{Run: api.Duration(10 * time.Minute)}}); err != nil {
		t.Fatal(err)
	}
	h, err := s.History(j.Spec.Project, j.Spec.Name, 0, 1)
	if err != nil || len(h) != 1 || h[0].Timings.Run.D().Round(time.Second) != 11*time.Minute {
		t.Fatalf("%+v %v", h, err)
	}
}
