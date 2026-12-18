package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/testhub"
)

func TestValidateSettings(t *testing.T) {
	hw := api.LocalHardware{CPUs: 12, Memory: 24 * api.GiB}
	modes := []string{config.WhileActiveFull, config.WhileActiveGentle, config.WhileActiveAway}
	f, b, s := func(v float64) *float64 { return &v }, func(v api.Bytes) *api.Bytes { return &v }, func(v string) *string { return &v }
	yes := true
	limits := func(cpus *float64, mem *api.Bytes, gpu *bool) *api.LocalLimitsUpdate {
		return &api.LocalLimitsUpdate{CPUs: cpus, Memory: mem, GPU: gpu}
	}
	for _, c := range []struct {
		u     api.LocalSettingsUpdate
		field string
	}{
		{api.LocalSettingsUpdate{Limits: limits(f(0), nil, nil)}, "limits.cpus"},
		{api.LocalSettingsUpdate{Limits: limits(f(13), nil, nil)}, "limits.cpus"},
		{api.LocalSettingsUpdate{Limits: limits(nil, b(23*api.GiB), nil)}, "limits.memory"},
		{api.LocalSettingsUpdate{Limits: limits(nil, b(512*api.MiB), nil)}, "limits.memory"},
		{api.LocalSettingsUpdate{CacheLimit: b(api.GiB)}, "cache_limit"},
		{api.LocalSettingsUpdate{Limits: limits(nil, nil, &yes)}, "limits.gpu"},
		{api.LocalSettingsUpdate{WhileActive: s("turbo")}, "while_active"},
	} {
		errs := validateSettings(c.u, hw, modes)
		if len(errs) != 1 || errs[c.field] == "" {
			t.Errorf("%s: %v", c.field, errs)
		}
	}
	if errs := validateSettings(api.LocalSettingsUpdate{Limits: limits(f(12), b(22*api.GiB), nil)}, hw, modes); len(errs) != 0 {
		t.Fatalf("valid limits refused: %v", errs)
	}
	if errs := validateSettings(api.LocalSettingsUpdate{WhileActive: s("gentle")}, hw, []string{config.WhileActiveFull, config.WhileActiveAway}); errs["while_active"] == "" {
		t.Fatal("gentle accepted without throttling")
	}
}

// settingsAgent runs an agent against a test hub and returns its local API handler.
func settingsAgent(t *testing.T, fake *runtime.Fake) (*client.Client, *Agent, func(method, path, body string) (int, []byte)) {
	t.Helper()
	h := testhub.New(t)
	cli, err := client.New(h.Enroll(t, t.TempDir(), "laptop", h.URL, api.RoleClient))
	if err != nil {
		t.Fatal(err)
	}
	id := h.Enroll(t, t.TempDir(), "pc", h.URL, api.RoleAgent)
	os.WriteFile(filepath.Join(id.Dir, "agent.yml"), []byte("# the person's file\nlimits:\n  cpus: 2\n"), 0o600)
	var agent *Agent
	startAgent(t, id, fake, func(a *Agent) {
		a.Cfg.Limits.CPUs = 2
		a.Load = func() api.Load { return api.Load{MemTotal: 24 * api.GiB, DiskFree: 100 * api.GiB} }
		a.GPUProbe = func(context.Context) bool { return false }
		agent = a
	})
	handler := agent.localHandler("tok")
	call := func(method, path, body string) (int, []byte) {
		r := httptest.NewRequest(method, "http://127.0.0.1:7444"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer tok")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code, w.Body.Bytes()
	}
	return cli, agent, call
}

func hubCPUs(t *testing.T, c *client.Client) float64 {
	for _, d := range mustDevices(t, c) {
		if d.Name == "pc" {
			return d.Limits.CPUs
		}
	}
	return -1
}

func TestSettingsRoundTrip(t *testing.T) {
	if goruntime.NumCPU() < 3 {
		t.Skip("needs three cores")
	}
	cli, a, call := settingsAgent(t, runtime.NewFake())
	yml, _ := os.ReadFile(filepath.Join(a.ConfigDir, "agent.yml"))
	if code, body := call("PUT", "/v1/local/settings", `{"limits":{"cpus":3}}`); code != 200 {
		t.Fatalf("put: %d %s", code, body)
	}
	var s api.LocalSettings
	code, body := call("GET", "/v1/local/settings", "")
	if code != 200 || json.Unmarshal(body, &s) != nil || s.Limits.CPUs != 3 || s.Hardware.Memory != 24*api.GiB || len(s.Modes) != 3 || s.WhileActive != config.WhileActiveFull {
		t.Fatalf("get: %d %s", code, body)
	}
	if l, err := config.LoadLocal(a.ConfigDir); err != nil || l.Limits == nil || *l.Limits.CPUs != 3 {
		t.Fatalf("local file: %+v %v", l, err)
	}
	if now, _ := os.ReadFile(filepath.Join(a.ConfigDir, "agent.yml")); !bytes.Equal(now, yml) {
		t.Fatal("agent.yml changed")
	}
	waitFor(t, 5*time.Second, func() bool { return hubCPUs(t, cli) == 3 })
	if code, body := call("PUT", "/v1/local/settings", `{"cache_limit":"5GB"}`); code != 200 {
		t.Fatalf("put cache: %d %s", code, body)
	}
	_, body = call("GET", "/v1/local/settings", "")
	json.Unmarshal(body, &s)
	if s.Limits.CPUs != 3 || s.CacheLimit != 5*api.GiB || a.Cache.Limit() != int64(5*api.GiB) {
		t.Fatalf("after cache change: %s", body)
	}
}

func TestSettingsAllOrNothing(t *testing.T) {
	_, a, call := settingsAgent(t, runtime.NewFake())
	code, body := call("PUT", "/v1/local/settings", `{"limits":{"cpus":1,"memory":"100GB"}}`)
	var e api.APIError
	if code != 400 || json.Unmarshal(body, &e) != nil || len(e.Fields) != 1 || e.Fields["limits.memory"] == "" {
		t.Fatalf("%d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(a.ConfigDir, config.LocalFile)); !os.IsNotExist(err) {
		t.Fatal("local file written")
	}
	var s api.LocalSettings
	_, body = call("GET", "/v1/local/settings", "")
	if json.Unmarshal(body, &s); s.Limits.CPUs != 2 {
		t.Fatalf("cpus changed: %s", body)
	}
	if code, _ := call("PUT", "/v1/local/settings", `{"limits":{"cores":3}}`); code != 400 {
		t.Fatalf("unknown field: %d", code)
	}
}

func TestCacheClear(t *testing.T) {
	fake := runtime.NewFake()
	release := make(chan struct{})
	fake.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if probeOK(s) {
			return 0, nil
		}
		select {
		case <-release:
		case <-ctx.Done():
		}
		return 0, nil
	}
	cli, a, call := settingsAgent(t, fake)
	path, done, _ := a.Cache.Acquire("npm", "p")
	os.WriteFile(filepath.Join(path, "f"), make([]byte, 4096), 0o644)
	done()
	j := submit(t, cli, snapshotBlob(t, cli))
	waitJob(t, cli, j.ID, 10*time.Second, func(j api.Job) bool { return j.State == api.JobRunning })
	var e api.APIError
	if code, body := call("POST", "/v1/local/cache/clear", ""); code != 409 || json.Unmarshal(body, &e) != nil || e.Code != api.ErrCodeBusy {
		t.Fatalf("while running: %d %s", code, body)
	}
	close(release)
	waitJob(t, cli, j.ID, 10*time.Second, func(j api.Job) bool { return j.State.Terminal() })
	waitFor(t, 5*time.Second, func() bool { return len(a.RunningJobs()) == 0 })
	var freed struct {
		Freed api.Bytes `json:"freed"`
	}
	if code, body := call("POST", "/v1/local/cache/clear", ""); code != 200 || json.Unmarshal(body, &freed) != nil || freed.Freed < 4096 {
		t.Fatalf("clear: %d %s", code, body)
	}
	if a.Cache.Usage() != 0 {
		t.Fatalf("usage %d", a.Cache.Usage())
	}
}

// The GPU switch reaches the jobs: video jobs get the GPU only while it is on.
func TestGPUSettingReachesRunner(t *testing.T) {
	_, a, call := settingsAgent(t, runtime.NewFake())
	a.GPUProbe = func(context.Context) bool { return true }
	video := api.JobSpec{Kind: api.KindVideo}
	for _, on := range []bool{true, false, true} {
		body := `{"limits":{"gpu":` + map[bool]string{true: "true", false: "false"}[on] + `}}`
		if code, out := call("PUT", "/v1/local/settings", body); code != 200 {
			t.Fatalf("put %s: %d %s", body, code, out)
		}
		if got := a.Runner.UsesGPU(video); got != on {
			t.Fatalf("after gpu %v a video job gets the GPU: %v", on, got)
		}
	}
}

// A device that found no GPU looks again later, so a GPU whose driver came up after the agent
// can still be switched on.
func TestGPUFoundLater(t *testing.T) {
	_, a, call := settingsAgent(t, runtime.NewFake())
	var found atomic.Bool
	a.GPUProbe = func(context.Context) bool { return found.Load() }
	now := time.Now()
	a.now = func() time.Time { return now }
	if code, _ := call("PUT", "/v1/local/settings", `{"limits":{"gpu":true}}`); code != 400 {
		t.Fatalf("gpu without one: %d", code)
	}
	found.Store(true)
	now = now.Add(2 * gpuRecheck)
	if code, out := call("PUT", "/v1/local/settings", `{"limits":{"gpu":true}}`); code != 200 {
		t.Fatalf("gpu found later: %d %s", code, out)
	}
}

// An update without fields changes nothing: no file, no log line.
func TestEmptySettingsUpdateWritesNothing(t *testing.T) {
	_, a, call := settingsAgent(t, runtime.NewFake())
	if code, body := call("PUT", "/v1/local/settings", `{}`); code != 200 {
		t.Fatalf("put: %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(a.ConfigDir, config.LocalFile)); !os.IsNotExist(err) {
		t.Fatalf("local file written: %v", err)
	}
}

// The log names each changed setting with its new value.
func TestMergeNamesValues(t *testing.T) {
	cpus, mode, mem := 3.0, "away", api.Bytes(4*api.GiB)
	var l config.Local
	got := merge(&l, api.LocalSettingsUpdate{WhileActive: &mode, Limits: &api.LocalLimitsUpdate{CPUs: &cpus, Memory: &mem}})
	want := []string{"while_active=away", "limits.cpus=3", "limits.memory=4.0 GiB"}
	if !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
}
