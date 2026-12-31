package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/blobs"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/hub/surface"
	"github.com/milhero/private-compute-network/internal/pki"
	"github.com/milhero/private-compute-network/internal/snapshot"
)

type env struct {
	srv *Server
	ts  *httptest.Server
	ca  *pki.CA
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "hub.db"), bytes.Repeat([]byte{3}, 32))
	if err != nil {
		t.Fatal(err)
	}
	bl, _ := blobs.New(filepath.Join(dir, "blobs"), 1<<30)
	ca, _ := pki.NewCA("test", pki.CAValidity)
	srv := New(st, bl, ca, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv.LeasePoll = 2 * time.Second
	certPEM, keyPEM, _ := ca.IssueServer([]string{"127.0.0.1"}, pki.ServerValidity)
	tlsCfg, err := pki.ServerTLS(certPEM, keyPEM, ca.CertPEM)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(srv.Handler())
	ts.TLS = tlsCfg
	ts.StartTLS()
	ctx, cancel := context.WithCancel(context.Background())
	go srv.Sched.Run(ctx)
	t.Cleanup(func() { cancel(); ts.Close(); st.Close() })
	return &env{srv: srv, ts: ts, ca: ca}
}

// enroll joins a device and returns an HTTP client using its certificate.
func (e *env) enroll(t *testing.T, name string, roles ...api.Role) *http.Client {
	t.Helper()
	return e.enrollGrant(t, name, store.Grant{Roles: roles})
}

// enrollGrant joins a device with projects or tags fixed by the hub.
func (e *env) enrollGrant(t *testing.T, name string, g store.Grant) *http.Client {
	t.Helper()
	code, err := e.srv.Store.CreateCode(name, g, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM, csr, _ := pki.NewKeyAndCSR(name)
	anon := e.client(t, nil, nil)
	var resp api.EnrollResponse
	if st := do(t, anon, "POST", e.ts.URL+"/v1/enroll", api.EnrollRequest{Code: code, Name: name, CSRPEM: string(csr)}, &resp); st != 200 {
		t.Fatalf("enroll %s: %d", name, st)
	}
	return e.client(t, []byte(resp.CertPEM), keyPEM)
}

func (e *env) client(t *testing.T, certPEM, keyPEM []byte) *http.Client {
	cfg, err := pki.ClientTLS(certPEM, keyPEM, e.ca.CertPEM)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}, Timeout: 10 * time.Second}
}

func do(t *testing.T, c *http.Client, method, url string, body, out any) int {
	t.Helper()
	var rd io.Reader
	if b, ok := body.([]byte); ok {
		rd = bytes.NewReader(b)
	} else if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, url, rd)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	if out != nil && resp.StatusCode < 300 {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("decode: %v", err)
		}
	}
	return resp.StatusCode
}

func uploadSnapshot(t *testing.T, e *env, c *http.Client) string {
	return upload(t, e, c, []byte("snapshot"))
}

func upload(t *testing.T, e *env, c *http.Client, data []byte) string {
	t.Helper()
	h := sha256.Sum256(data)
	sha := hex.EncodeToString(h[:])
	if st := do(t, c, "PUT", e.ts.URL+"/v1/blobs/"+sha, data, nil); st != 201 {
		t.Fatalf("upload: %d", st)
	}
	return sha
}

func spec() api.JobSpec {
	s := api.JobSpec{Project: "p", Name: "tests", Run: "true", Network: api.NetworkNone}
	s.ApplyDefaults()
	return s
}

func TestEnrollAndAuthorization(t *testing.T) {
	e := newEnv(t)
	client := e.enroll(t, "vps", api.RoleClient, api.RoleAgent)
	var devs []api.Device
	if st := do(t, client, "GET", e.ts.URL+"/v1/devices", nil, &devs); st != 200 || len(devs) != 1 {
		t.Fatalf("devices: %d %v", st, devs)
	}
	if st := do(t, e.client(t, nil, nil), "GET", e.ts.URL+"/v1/devices", nil, nil); st != 401 {
		t.Fatalf("no cert: %d", st)
	}

	code, _ := e.srv.Store.CreateCode("pc", store.Grant{Roles: []api.Role{api.RoleAgent}}, time.Minute)
	_, csr, _ := pki.NewKeyAndCSR("pc")
	req := api.EnrollRequest{Code: code, Name: "pc", CSRPEM: string(csr)}
	do(t, e.client(t, nil, nil), "POST", e.ts.URL+"/v1/enroll", req, nil)
	if st := do(t, e.client(t, nil, nil), "POST", e.ts.URL+"/v1/enroll", req, nil); st != 403 {
		t.Fatalf("reused code: %d", st)
	}
	// A request that cannot succeed leaves the code for the next try.
	code, _ = e.srv.Store.CreateCode("pc3", store.Grant{Roles: []api.Role{api.RoleAgent}}, time.Minute)
	_, wrongName, _ := pki.NewKeyAndCSR("other")
	if st := do(t, e.client(t, nil, nil), "POST", e.ts.URL+"/v1/enroll", api.EnrollRequest{Code: code, Name: "pc3", CSRPEM: string(wrongName)}, nil); st != 400 {
		t.Fatalf("bad CSR: %d", st)
	}
	_, csr, _ = pki.NewKeyAndCSR("pc3")
	if st := do(t, e.client(t, nil, nil), "POST", e.ts.URL+"/v1/enroll", api.EnrollRequest{Code: code, Name: "pc3", CSRPEM: string(csr)}, nil); st != 200 {
		t.Fatalf("code used up by a bad request: %d", st)
	}

	observer := e.enroll(t, "ha", api.RoleObserver)
	sha := uploadSnapshot(t, e, client)
	if st := do(t, observer, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: spec(), SnapshotBlob: sha}, nil); st != 403 {
		t.Fatalf("observer submit: %d", st)
	}
	if st := do(t, observer, "POST", e.ts.URL+"/v1/devices/vps/pause", api.PauseRequest{Mode: api.PauseAfterJob}, nil); st != 200 {
		t.Fatalf("observer pause: %d", st)
	}
	var est api.Estimate
	if st := do(t, observer, "POST", e.ts.URL+"/v1/estimate", api.EstimateRequest{Spec: spec()}, &est); st != 200 || len(est.Devices) != 3 || est.Best != "" {
		t.Fatalf("observer estimate: %d %+v", st, est)
	}
	agentOnly := e.enroll(t, "pc2", api.RoleAgent)
	if st := do(t, agentOnly, "POST", e.ts.URL+"/v1/estimate", api.EstimateRequest{Spec: spec()}, nil); st != 403 {
		t.Fatalf("agent estimate: %d", st)
	}

	if _, err := e.srv.Store.Revoke("vps"); err != nil {
		t.Fatal(err)
	}
	if st := do(t, client, "GET", e.ts.URL+"/v1/devices", nil, nil); st != 401 {
		t.Fatalf("revoked: %d", st)
	}
}

func TestJobInAnImage(t *testing.T) {
	e := newEnv(t)
	vps := e.enroll(t, "vps", api.RoleClient)
	pc := e.enroll(t, "pc", api.RoleAgent)
	do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{OS: "linux", Arch: "amd64", Isolated: true, Features: api.AgentFeatures(),
		Limits: api.Limits{MaxJobs: 1, CPUs: 8, Memory: 16 * api.GiB}}, nil)
	var devs []api.Device
	do(t, vps, "GET", e.ts.URL+"/v1/devices", nil, &devs)
	if i := slices.IndexFunc(devs, func(d api.Device) bool { return d.Name == "pc" }); i < 0 || !slices.Equal(devs[i].Features, api.AgentFeatures()) {
		t.Fatalf("devices %+v", devs)
	}

	sha := uploadSnapshot(t, e, vps)
	s := spec()
	s.Toolbox, s.Image = "", "node:22"
	s.Outputs.Artifacts = []string{"app.js"}
	if st := do(t, vps, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: s, SnapshotBlob: sha}, nil); st != 201 {
		t.Fatalf("submit: %d", st)
	}
	var lease api.Lease
	if st := do(t, pc, "POST", e.ts.URL+"/v1/agent/lease", nil, &lease); st != 200 || lease.Job.Spec.Image != "node:22" || lease.Toolbox != (api.ToolboxRef{}) {
		t.Fatalf("lease: %d %+v", st, lease)
	}
	do(t, pc, "POST", e.ts.URL+"/v1/jobs/"+lease.Job.ID+"/start", leaseRef{LeaseGen: lease.LeaseGen}, nil)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "app.js"), []byte("built"), 0o644)
	var result bytes.Buffer
	if _, err := snapshot.Pack(dir, []string{"app.js"}, &result, 1<<20); err != nil {
		t.Fatal(err)
	}
	zero := 0
	digest := "sha256:" + strings.Repeat("a", 64)
	rep := api.FinishReport{LeaseGen: lease.LeaseGen, State: api.JobSucceeded, ExitCode: &zero, ResultBlob: upload(t, e, pc, result.Bytes()), ImageDigest: digest}
	if st := do(t, pc, "POST", e.ts.URL+"/v1/jobs/"+lease.Job.ID+"/finish", rep, nil); st != 204 {
		t.Fatalf("finish: %d", st)
	}
	var a api.Attestation
	var signed api.Statement
	if st := do(t, vps, "GET", e.ts.URL+"/v1/jobs/"+lease.Job.ID+"/attestation", nil, &a); st != 200 || json.Unmarshal(a.Statement, &signed) != nil {
		t.Fatalf("attestation: %d", st)
	}
	if signed.Image != "node:22" || signed.ToolboxVersion != digest || signed.Toolbox != "" {
		t.Errorf("signed %+v", signed)
	}
}

func TestJobFlowAndLeaseOwnership(t *testing.T) {
	e := newEnv(t)
	vps := e.enroll(t, "vps", api.RoleClient)
	pc := e.enroll(t, "pc", api.RoleAgent)
	other := e.enroll(t, "other", api.RoleAgent)
	hb := api.Heartbeat{OS: "linux", Arch: "amd64", Limits: api.Limits{MaxJobs: 1, CPUs: 8, Memory: 16 * api.GiB}}
	do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", hb, nil)

	sha := uploadSnapshot(t, e, vps)
	var job api.Job
	if st := do(t, vps, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: spec(), SnapshotBlob: sha, Device: "pc"}, &job); st != 201 {
		t.Fatalf("submit: %d", st)
	}
	var lease api.Lease
	if st := do(t, pc, "POST", e.ts.URL+"/v1/agent/lease", nil, &lease); st != 200 || lease.Job.ID != job.ID {
		t.Fatalf("lease: %d %+v", st, lease.Job.ID)
	}
	if st := do(t, other, "GET", e.ts.URL+"/v1/blobs/"+sha, nil, nil); st != 403 {
		t.Fatalf("foreign agent read snapshot: %d", st)
	}
	if st := do(t, pc, "GET", e.ts.URL+"/v1/blobs/"+sha, nil, nil); st != 200 {
		t.Fatalf("own snapshot: %d", st)
	}
	gen := leaseRef{LeaseGen: lease.LeaseGen}
	if st := do(t, pc, "POST", e.ts.URL+"/v1/jobs/"+job.ID+"/start", gen, nil); st != 204 {
		t.Fatalf("start: %d", st)
	}
	logURL := e.ts.URL + "/v1/jobs/" + job.ID + "/logs?seq=1&lease_gen=" + itoa(lease.LeaseGen)
	if st := do(t, pc, "POST", logURL, []byte("line one\n"), nil); st != 204 {
		t.Fatalf("log: %d", st)
	}
	zero := 0
	rep := api.FinishReport{LeaseGen: lease.LeaseGen, State: api.JobSucceeded, ExitCode: &zero}
	if st := do(t, other, "POST", e.ts.URL+"/v1/jobs/"+job.ID+"/finish", rep, nil); st != 409 {
		t.Fatalf("foreign finish: %d", st)
	}
	if st := do(t, pc, "POST", e.ts.URL+"/v1/jobs/"+job.ID+"/finish", rep, nil); st != 204 {
		t.Fatalf("finish: %d", st)
	}
	var done api.Job
	do(t, vps, "GET", e.ts.URL+"/v1/jobs/"+job.ID, nil, &done)
	if done.State != api.JobSucceeded || *done.ExitCode != 0 {
		t.Fatalf("job %+v", done)
	}
	resp, _ := vps.Get(e.ts.URL + "/v1/jobs/" + job.ID + "/logs?follow=1")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "line one\n" {
		t.Fatalf("logs %q", body)
	}
}

func TestLeaseOfASmallDevice(t *testing.T) {
	e := newEnv(t)
	laptop := e.enroll(t, "laptop", api.RoleClient)
	box := e.enroll(t, "box", api.RoleAgent)
	do(t, box, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{OS: "linux", Arch: "amd64",
		Limits: api.Limits{MaxJobs: 1, CPUs: 2, Memory: api.GiB}}, nil)
	var job api.Job
	if st := do(t, laptop, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: spec(), SnapshotBlob: uploadSnapshot(t, e, laptop)}, &job); st != 201 {
		t.Fatalf("submit: %d", st)
	}
	e.srv.Sched.Pass()
	var lease api.Lease
	if st := do(t, box, "POST", e.ts.URL+"/v1/agent/lease", nil, &lease); st != 200 || lease.Job.Spec.Resources.Memory != api.GiB {
		t.Fatalf("lease: %d %+v", st, lease.Job.Spec.Resources)
	}
}

func TestRepeatedSubmitAndLocalReplacement(t *testing.T) {
	e := newEnv(t)
	vps := e.enroll(t, "vps", api.RoleClient)
	laptop := e.enroll(t, "laptop", api.RoleClient)
	sha := uploadSnapshot(t, e, vps)
	req := api.SubmitRequest{Spec: spec(), SnapshotBlob: sha, Key: "k1"}
	var first, again api.Job
	do(t, vps, "POST", e.ts.URL+"/v1/jobs", req, &first)
	// The answer to the first submit was lost and the client sends it again.
	do(t, vps, "POST", e.ts.URL+"/v1/jobs", req, &again)
	if first.ID == "" || again.ID != first.ID {
		t.Fatalf("second job for the same submit: %s %s", first.ID, again.ID)
	}
	// Another submitter's key is its own.
	var foreign api.Job
	do(t, laptop, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: spec(), SnapshotBlob: uploadSnapshot(t, e, laptop), Key: "k1"}, &foreign)
	if foreign.ID == first.ID {
		t.Fatal("key shared between submitters")
	}
	// The client gave up and ran the job itself: the hub's copy ends, the other one does not.
	rep := api.LocalReport{Spec: spec(), State: api.JobSucceeded, Started: time.Now(), Finished: time.Now(), Replaces: "k1"}
	if st := do(t, vps, "POST", e.ts.URL+"/v1/jobs/report-local", rep, nil); st != 201 {
		t.Fatalf("local report: %d", st)
	}
	var got api.Job
	do(t, vps, "GET", e.ts.URL+"/v1/jobs/"+first.ID, nil, &got)
	if got.State != api.JobCancelled {
		t.Fatalf("replaced job %s", got.State)
	}
	do(t, laptop, "GET", e.ts.URL+"/v1/jobs/"+foreign.ID, nil, &got)
	if got.State == api.JobCancelled {
		t.Fatal("another submitter's job cancelled")
	}
}

func TestEventsStream(t *testing.T) {
	e := newEnv(t)
	vps := e.enroll(t, "vps", api.RoleClient)
	req, _ := http.NewRequest("GET", e.ts.URL+"/v1/events", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := vps.Do(req.WithContext(ctx))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	sha := uploadSnapshot(t, e, vps)
	do(t, vps, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: spec(), SnapshotBlob: sha}, nil)
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "event: "+api.EventJob) {
			return
		}
	}
	t.Fatal("no job event received")
}

func TestHeartbeatRequeuesJobsAgentLost(t *testing.T) {
	e := newEnv(t)
	vps := e.enroll(t, "vps", api.RoleClient)
	pc := e.enroll(t, "pc", api.RoleAgent)
	hb := api.Heartbeat{Arch: "amd64", Limits: api.Limits{MaxJobs: 1, CPUs: 8, Memory: 16 * api.GiB}}
	do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", hb, nil)
	sha := uploadSnapshot(t, e, vps)
	var job api.Job
	do(t, vps, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: spec(), SnapshotBlob: sha}, &job)
	var lease api.Lease
	do(t, pc, "POST", e.ts.URL+"/v1/agent/lease", nil, &lease)
	do(t, pc, "POST", e.ts.URL+"/v1/jobs/"+job.ID+"/start", leaseRef{LeaseGen: lease.LeaseGen}, nil)
	time.Sleep(5100 * time.Millisecond)
	// The agent restarted and reports no running jobs.
	do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", hb, nil)
	var got api.Job
	do(t, vps, "GET", e.ts.URL+"/v1/jobs/"+job.ID, nil, &got)
	if got.State != api.JobQueued && got.State != api.JobAssigned {
		t.Fatalf("job not handed on: %s", got.State)
	}
	if got.LeaseGen == lease.LeaseGen {
		t.Fatal("lease generation not advanced")
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestSubmitRoleAndObserverSeeOnlyWhatTheyMay(t *testing.T) {
	e := newEnv(t)
	pc := e.enroll(t, "pc", api.RoleClient, api.RoleAgent)
	vps := e.enrollGrant(t, "vps-cli", store.Grant{Roles: []api.Role{api.RoleSubmit}, Projects: []string{"wp"}})
	ha := e.enroll(t, "ha", api.RoleObserver)

	own := uploadSnapshot(t, e, vps)
	wp := spec()
	wp.Project = "wp"
	var mine api.Job
	if st := do(t, vps, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: wp, SnapshotBlob: own}, &mine); st != 201 {
		t.Fatalf("submit own project: %d", st)
	}
	if st := do(t, vps, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: spec(), SnapshotBlob: own}, nil); st != 403 {
		t.Fatalf("submit other project: %d", st)
	}
	for project, want := range map[string]int{"wp": 200, spec().Project: 403} {
		sp := spec()
		sp.Project = project
		if st := do(t, vps, "POST", e.ts.URL+"/v1/estimate", api.EstimateRequest{Spec: sp}, nil); st != want {
			t.Errorf("submitter asks how long jobs of %s take: %d", project, st)
		}
	}
	other := spec()
	other.Env = map[string]string{"MODE": "x"}
	var theirs api.Job
	if st := do(t, pc, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: other, SnapshotBlob: own}, &theirs); st != 201 {
		t.Fatalf("client submit: %d", st)
	}

	var list []api.Job
	if do(t, vps, "GET", e.ts.URL+"/v1/jobs", nil, &list); len(list) != 1 || list[0].ID != mine.ID {
		t.Fatalf("submitter sees %v", list)
	}
	for _, path := range []string{"/v1/jobs/" + theirs.ID, "/v1/jobs/" + theirs.ID + "/logs"} {
		if st := do(t, vps, "GET", e.ts.URL+path, nil, nil); st != 403 {
			t.Fatalf("submitter reads %s: %d", path, st)
		}
	}
	if st := do(t, vps, "POST", e.ts.URL+"/v1/jobs/"+theirs.ID+"/cancel", nil, nil); st != 403 {
		t.Fatalf("submitter cancels another job: %d", st)
	}
	if st := do(t, vps, "PUT", e.ts.URL+"/v1/secrets/wp/TOKEN", []byte("x"), nil); st != 403 {
		t.Fatalf("submitter writes a secret: %d", st)
	}
	if st := do(t, vps, "GET", e.ts.URL+"/v1/blobs/"+own, nil, nil); st != 200 {
		t.Fatalf("submitter reads own snapshot: %d", st)
	}

	var seen api.Job
	if st := do(t, ha, "GET", e.ts.URL+"/v1/jobs/"+theirs.ID, nil, &seen); st != 200 || seen.Spec.Run != "" || seen.Spec.Env != nil || seen.State == "" {
		t.Fatalf("observer view: %d %+v", st, seen.Spec)
	}
	if st := do(t, ha, "GET", e.ts.URL+"/v1/jobs/"+theirs.ID+"/logs", nil, nil); st != 403 {
		t.Fatalf("observer reads logs: %d", st)
	}
}

func TestWakeSettingsAndSignal(t *testing.T) {
	e := newEnv(t)
	admin := e.enroll(t, "mac", api.RoleClient)
	pc := e.enroll(t, "pc", api.RoleAgent)
	ha := e.enroll(t, "ha", api.RoleObserver)
	var sent []string
	e.srv.Waker.Send = func(mac, broadcast string) error {
		sent = append(sent, mac+" "+broadcast)
		return nil
	}
	url := e.ts.URL + "/v1/devices/pc/wake"
	if st := do(t, ha, "POST", url, nil, nil); st != 409 {
		t.Fatalf("wake without MAC: %d", st)
	}
	mac, bc, auto := "AA-BB-CC-DD-EE-FF", "192.168.1.255", true
	if st := do(t, ha, "PUT", url, api.WakeSettings{MAC: &mac}, nil); st != 403 {
		t.Fatalf("observer sets MAC: %d", st)
	}
	bad := "nope"
	if st := do(t, admin, "PUT", url, api.WakeSettings{MAC: &bad}, nil); st != 400 {
		t.Fatalf("bad MAC: %d", st)
	}
	var d api.Device
	if st := do(t, admin, "PUT", url, api.WakeSettings{MAC: &mac, Broadcast: &bc}, &d); st != 200 || d.Wake == nil || d.Wake.Auto {
		t.Fatalf("set MAC: %d %+v", st, d.Wake)
	}
	if st := do(t, ha, "PUT", url, api.WakeSettings{Auto: &auto}, &d); st != 200 || !d.Wake.Auto {
		t.Fatalf("observer switches auto: %d %+v", st, d.Wake)
	}
	pause, none, long := api.Duration(3*time.Hour), api.Duration(0), api.Duration(1000*time.Hour)
	if st := do(t, ha, "PUT", url, api.WakeSettings{PauseFor: &pause}, &d); st != 200 || !d.Wake.Auto || time.Until(d.Wake.PausedUntil) < 2*time.Hour {
		t.Fatalf("observer pauses waking: %d %+v", st, d.Wake)
	}
	if st := do(t, ha, "PUT", url, api.WakeSettings{PauseFor: &long}, nil); st != 400 {
		t.Fatalf("pause without end: %d", st)
	}
	d = api.Device{}
	if st := do(t, ha, "PUT", url, api.WakeSettings{PauseFor: &none}, &d); st != 200 || !d.Wake.PausedUntil.IsZero() {
		t.Fatalf("observer ends the pause: %d %+v", st, d.Wake)
	}
	if st := do(t, ha, "POST", url, nil, &d); st != 200 || len(sent) != 1 || sent[0] != mac+" "+bc || !d.Wake.ByHub {
		t.Fatalf("wake: %d %v %+v", st, sent, d.Wake)
	}
	if st := do(t, pc, "POST", url, nil, nil); st != 403 {
		t.Fatalf("agent wakes: %d", st)
	}
	// Once the PC is up, pressing wake again sends nothing.
	do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{Arch: "amd64"}, nil)
	if st := do(t, admin, "POST", url, nil, nil); st != 200 || len(sent) != 1 {
		t.Fatalf("woke an online device: %d %v", st, sent)
	}
	// Taking the MAC away turns waking off.
	empty := ""
	var off api.Device
	if st := do(t, admin, "PUT", url, api.WakeSettings{MAC: &empty}, &off); st != 200 || off.Wake != nil {
		t.Fatalf("turn off: %d %+v", st, off.Wake)
	}
}

func TestHeartbeatCarriesShutdown(t *testing.T) {
	e := newEnv(t)
	admin := e.enroll(t, "mac", api.RoleClient)
	pc := e.enroll(t, "pc", api.RoleAgent)
	e.srv.Waker.Send = func(string, string) error { return nil }
	mac := "aa:bb:cc:dd:ee:ff"
	do(t, admin, "PUT", e.ts.URL+"/v1/devices/pc/wake", api.WakeSettings{MAC: &mac}, nil)
	do(t, admin, "POST", e.ts.URL+"/v1/devices/pc/wake", nil, nil)
	if err := e.srv.Store.AskShutdown("pc"); err != nil {
		t.Fatal(err)
	}
	var resp api.HeartbeatResponse
	if st := do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{Arch: "amd64"}, &resp); st != 200 || !resp.Shutdown {
		t.Fatalf("heartbeat: %d %+v", st, resp)
	}
	// Someone logs in: the hub no longer shuts the PC down.
	do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{Arch: "amd64", InUse: true}, nil)
	var later api.HeartbeatResponse
	if do(t, pc, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{Arch: "amd64"}, &later); later.Shutdown {
		t.Fatal("shutdown after the user took over")
	}
}

func TestSurfaceRoutes(t *testing.T) {
	e := newEnv(t)
	admin := e.enroll(t, "mac", api.RoleClient)
	ha := e.enroll(t, "ha", api.RoleObserver)
	pc := e.enroll(t, "pc", api.RoleAgent)
	var r api.SurfaceReport
	if st := do(t, ha, "GET", e.ts.URL+"/v1/surface", nil, &r); st != 200 || r.Targets == nil {
		t.Fatalf("observer reads: %d %+v", st, r)
	}
	if st := do(t, pc, "GET", e.ts.URL+"/v1/surface", nil, nil); st != 403 {
		t.Fatalf("agent reads: %d", st)
	}
	if st := do(t, admin, "POST", e.ts.URL+"/v1/surface/check", nil, nil); st != 409 {
		t.Fatalf("check without targets: %d", st)
	}
	e.srv.Surface.Cfg.Targets = []surface.Target{{Name: "vps", Hosts: []string{"192.0.2.1"}}}
	if st := do(t, ha, "POST", e.ts.URL+"/v1/surface/check", nil, nil); st != 202 {
		t.Fatalf("observer starts a check: %d", st)
	}
	if st := do(t, pc, "POST", e.ts.URL+"/v1/surface/probes/nope", api.ProbeResult{}, nil); st != 404 {
		t.Fatalf("unknown probe: %d", st)
	}
	if st := do(t, admin, "POST", e.ts.URL+"/v1/surface/probes/nope", api.ProbeResult{}, nil); st != 403 {
		t.Fatalf("client answers a probe: %d", st)
	}
}

func TestStopEndsLongPollsAndStreams(t *testing.T) {
	e := newEnv(t)
	e.srv.LeasePoll = time.Minute
	agent := e.enroll(t, "box", api.RoleAgent)
	laptop := e.enroll(t, "laptop", api.RoleClient)

	leaseDone := make(chan int, 1)
	go func() { leaseDone <- do(t, agent, "POST", e.ts.URL+"/v1/agent/lease", nil, nil) }()
	req, _ := http.NewRequest("GET", e.ts.URL+"/v1/events", nil)
	resp, err := laptop.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	streamDone := make(chan struct{})
	go func() { io.Copy(io.Discard, resp.Body); close(streamDone) }()

	time.Sleep(300 * time.Millisecond)
	e.srv.Stop()
	e.srv.Stop() // a second call is harmless
	select {
	case st := <-leaseDone:
		if st != http.StatusNoContent {
			t.Fatalf("lease answered %d", st)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("lease still waiting after Stop")
	}
	select {
	case <-streamDone:
	case <-time.After(3 * time.Second):
		t.Fatal("event stream still open after Stop")
	}
}

func TestQueuedJobSaysWhyItWaits(t *testing.T) {
	e := newEnv(t)
	laptop := e.enroll(t, "laptop", api.RoleClient)
	box := e.enroll(t, "box", api.RoleAgent)
	do(t, box, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{OS: "linux", Arch: "amd64",
		Limits: api.Limits{MaxJobs: 1, CPUs: 4, Memory: 4 * api.GiB}}, nil)
	big := spec()
	big.Resources.Memory = 6 * api.GiB
	sha := uploadSnapshot(t, e, laptop)
	var job api.Job
	if st := do(t, laptop, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: big, SnapshotBlob: sha}, &job); st != 201 {
		t.Fatalf("submit: %d", st)
	}
	e.srv.Sched.Pass()
	var got api.Job
	do(t, laptop, "GET", e.ts.URL+"/v1/jobs/"+job.ID, nil, &got)
	if got.State != api.JobQueued || got.Waiting != "too little memory" {
		t.Fatalf("state %s, waiting %q", got.State, got.Waiting)
	}
	if got.WaitingReason == nil || got.WaitingReason.Code != api.ReasonCodeTooLittleMemory {
		t.Fatalf("waiting reason %+v", got.WaitingReason)
	}
	var list []api.Job
	do(t, laptop, "GET", e.ts.URL+"/v1/jobs", nil, &list)
	if len(list) != 1 || list[0].Waiting != "too little memory" {
		t.Fatalf("list %+v", list)
	}

	// A job that fits waits only while the device runs another one.
	var first, second api.Job
	do(t, laptop, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: spec(), SnapshotBlob: sha}, &first)
	e.srv.Sched.Pass()
	var lease api.Lease
	if st := do(t, box, "POST", e.ts.URL+"/v1/agent/lease", nil, &lease); st != 200 || lease.Job.ID != first.ID {
		t.Fatalf("lease: %d %s", st, lease.Job.ID)
	}
	do(t, laptop, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: spec(), SnapshotBlob: sha}, &second)
	e.srv.Sched.Pass()
	var waits api.Job
	do(t, laptop, "GET", e.ts.URL+"/v1/jobs/"+second.ID, nil, &waits)
	if waits.State != api.JobQueued || waits.Waiting != "busy" {
		t.Fatalf("second: state %s, waiting %q", waits.State, waits.Waiting)
	}
}

// A job that has not finished says how long it would take on each device that runs jobs, best
// first, so the CLI and the apps can show it. A running job is not counted against its own device.
func TestOpenJobsCarryEstimates(t *testing.T) {
	e := newEnv(t)
	laptop := e.enroll(t, "laptop", api.RoleClient)
	box := e.enroll(t, "box", api.RoleAgent)
	small := e.enroll(t, "small", api.RoleAgent)
	do(t, box, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{OS: "linux", Arch: "amd64",
		Limits: api.Limits{MaxJobs: 1, CPUs: 8, Memory: 16 * api.GiB}}, nil)
	do(t, small, "POST", e.ts.URL+"/v1/agent/heartbeat", api.Heartbeat{OS: "linux", Arch: "amd64",
		Limits: api.Limits{MaxJobs: 1, CPUs: 1, Memory: api.GiB}}, nil)
	sha := uploadSnapshot(t, e, laptop)
	var job api.Job
	if st := do(t, laptop, "POST", e.ts.URL+"/v1/jobs", api.SubmitRequest{Spec: spec(), SnapshotBlob: sha}, &job); st != 201 {
		t.Fatalf("submit: %d", st)
	}

	check := func(states ...api.JobState) {
		t.Helper()
		state := states[0]
		var got api.Job
		do(t, laptop, "GET", e.ts.URL+"/v1/jobs/"+job.ID, nil, &got)
		var list []api.Job
		do(t, laptop, "GET", e.ts.URL+"/v1/jobs", nil, &list)
		for _, j := range []api.Job{got, list[0]} {
			if !slices.Contains(states, j.State) || len(j.Estimates) != 2 {
				t.Fatalf("%s: %+v", state, j)
			}
			first, second := j.Estimates[0], j.Estimates[1]
			if first.Device != "box" || !first.Eligible || first.Busy || first.Finish <= 0 {
				t.Fatalf("%s: box %+v", state, first)
			}
			if second.Device != "small" || second.Eligible || second.Reason != "too little memory" {
				t.Fatalf("%s: small %+v", state, second)
			}
		}
	}
	check(api.JobQueued, api.JobAssigned) // the scheduler may have run already

	e.srv.Sched.Pass()
	var lease api.Lease
	if st := do(t, box, "POST", e.ts.URL+"/v1/agent/lease", nil, &lease); st != 200 || lease.Job.ID != job.ID {
		t.Fatalf("lease: %d %s", st, lease.Job.ID)
	}
	if st := do(t, box, "POST", e.ts.URL+"/v1/jobs/"+job.ID+"/start", map[string]int64{"lease_gen": lease.LeaseGen}, nil); st >= 300 {
		t.Fatalf("start: %d", st)
	}
	check(api.JobRunning)
	// What the scheduler weighed at assignment stays with the job, finished or not.
	compared := func(j api.Job) {
		t.Helper()
		if len(j.Comparison) != 2 || j.Comparison[0].Device != "box" || !j.Comparison[0].Eligible {
			t.Fatalf("%s: comparison %+v", j.State, j.Comparison)
		}
		if small := j.Comparison[1]; small.Device != "small" || small.Reason != "too little memory" || small.ReasonCode == nil {
			t.Fatalf("%s: left-out device %+v", j.State, small)
		}
	}
	var running api.Job
	do(t, laptop, "GET", e.ts.URL+"/v1/jobs/"+job.ID, nil, &running)
	compared(running)
	if left := running.Ends.Sub(running.Started); left <= 0 || running.EndsLate.Before(running.Ends) {
		t.Fatalf("ends %s, at the latest %s", running.Ends, running.EndsLate)
	}
	var devices []api.Device
	do(t, laptop, "GET", e.ts.URL+"/v1/devices", nil, &devices)
	for _, d := range devices {
		if full := !d.BusyUntil.IsZero(); full != (d.Name == "box") {
			t.Fatalf("%s busy until %s", d.Name, d.BusyUntil)
		}
	}
	// So does the event of each heartbeat, or the apps would forget it a few seconds after their list.
	events, stop := e.srv.Events.Subscribe()
	defer stop()
	hb := api.Heartbeat{Limits: api.Limits{MaxJobs: 1, CPUs: 8, Memory: 16 * api.GiB}, Running: map[string]int64{job.ID: lease.LeaseGen}}
	if st := do(t, box, "POST", e.ts.URL+"/v1/agent/heartbeat", hb, nil); st != 200 {
		t.Fatalf("heartbeat: %d", st)
	}
	for got := false; !got; {
		select {
		case ev := <-events:
			if ev.Type == api.EventDevice && ev.Device.Name == "box" {
				if got = true; ev.Device.BusyUntil.IsZero() {
					t.Fatal("the heartbeat's event does not say when the device has room again")
				}
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no event from the heartbeat")
		}
	}

	one := 0
	do(t, box, "POST", e.ts.URL+"/v1/jobs/"+job.ID+"/finish", api.FinishReport{LeaseGen: lease.LeaseGen, State: api.JobSucceeded, ExitCode: &one}, nil)
	var done api.Job
	do(t, laptop, "GET", e.ts.URL+"/v1/jobs/"+job.ID, nil, &done)
	if done.State != api.JobSucceeded || done.Estimates != nil {
		t.Fatalf("finished job: %+v", done)
	}
	compared(done)
}
