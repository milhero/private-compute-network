package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/testhub"
)

const hookYML = `version: 1
project: demo
jobs:
  web:
    run: npm test
    replaces:
      - cd web && npx vitest run
      - npm test
`

func hookRepo(t *testing.T) string {
	t.Helper()
	repo := gitRepo(t)
	os.WriteFile(filepath.Join(repo, ".pcn.yml"), []byte(hookYML), 0o644)
	os.Mkdir(filepath.Join(repo, "web"), 0o755)
	return repo
}

func bash(event, dir, command string, took time.Duration) hookInput {
	in := hookInput{Event: event, Tool: "Bash", Dir: dir, DurationMS: took.Milliseconds()}
	in.Input.Command = command
	return in
}

func TestHookMatchesOnlyTheListedCommands(t *testing.T) {
	repo := hookRepo(t)
	app := newApp(t, repo)
	for command, want := range map[string]bool{
		"npm test": true,
		"git add -A && npm run test 2>&1 | tail -3": true,
		"cd web && npx vitest run":                  true,
		"cd web; limit 4G -- pnpm exec vitest run":  true,
		"cd web && npx vitest run src/a.test.ts":    false,
		"cd web && npx vitest run Modal":            false,
		"cd web && npx vitest run -t name":          false,
		"npx vitest run":                            false, // another folder
		"DB_NAME=x npm test":                        false,
		"PCN_DISABLE=1 npm test":                    false,
		"npm run build":                             false,
		"grep -rn 'npm test' .":                     false,
		"cat > x.sh <<'EOF'\nnpm test\nEOF":         false,
		"cd /nowhere && npm test":                   false,
		"npm test \"$X\"":                           false,
		"./deploy.sh":                               false,
	} {
		if _, job, ok := app.replaced(bash("PreToolUse", repo, command, 0)); ok != want || ok && job != "web" {
			t.Errorf("%s: %q %t, want %t", command, job, ok, want)
		}
	}
}

func TestWorthwhileNeedsAFasterDeviceSoon(t *testing.T) {
	min := func(n float64) api.Duration { return api.Duration(n * float64(time.Minute)) }
	runs := api.NewReason(api.ReasonCodeRunsHere, "runs", "3")
	server := api.DeviceEstimate{Device: "vps", Reason: "avoided", ReasonCode: api.NewReason(api.ReasonCodeAvoided), Run: min(10), BasisCode: runs}
	pc := api.DeviceEstimate{Device: "pc", Eligible: true, Run: min(6), Finish: min(6), BasisCode: runs}
	for name, c := range map[string]struct {
		change func(pc, server *api.DeviceEstimate)
		noWake bool
		want   bool
	}{
		"free and faster":      {func(pc, _ *api.DeviceEstimate) {}, false, true},
		"a little slower":      {func(pc, _ *api.DeviceEstimate) { pc.Finish = min(12) }, false, true},
		"much slower":          {func(pc, _ *api.DeviceEstimate) { pc.Finish = min(13) }, false, false},
		"long queue":           {func(pc, _ *api.DeviceEstimate) { pc.Wait, pc.Finish = min(3), min(9) }, false, false},
		"asleep, saves enough": {func(pc, _ *api.DeviceEstimate) { pc.Wake, pc.Finish = min(1), min(7) }, false, true},
		"asleep, saves little": {func(pc, _ *api.DeviceEstimate) { pc.Wake, pc.Finish = min(1), min(8.5) }, false, false},
		"asleep, long boot":    {func(pc, _ *api.DeviceEstimate) { pc.Wake, pc.Finish = min(1.9), min(8) }, false, true},
		"short here":           {func(pc, s *api.DeviceEstimate) { s.Run, pc.Finish = min(0.9), min(0.2) }, false, false},
		"slows others":         {func(pc, _ *api.DeviceEstimate) { pc.Slows = min(7) }, false, false},
		"asleep by night":      {func(pc, _ *api.DeviceEstimate) { pc.Wake, pc.Finish = min(1), min(7) }, true, false},
		"cannot take it":       {func(pc, _ *api.DeviceEstimate) { pc.Eligible = false }, false, false},
		"never ran":            {func(pc, _ *api.DeviceEstimate) { pc.BasisCode = api.NewReason(api.ReasonCodeNoHistory) }, false, false},
		"unknown on this side": {func(_, s *api.DeviceEstimate) { s.Run = 0 }, false, false},
	} {
		p, s := pc, server
		c.change(&p, &s)
		if _, _, ok := worthwhile(api.Estimate{Devices: []api.DeviceEstimate{p, s}}, "", c.noWake); ok != c.want {
			t.Errorf("%s: %t, want %t", name, ok, c.want)
		}
	}
}

func TestWorthwhileOnAPersonalDeviceComparesWithItself(t *testing.T) {
	runs := api.NewReason(api.ReasonCodeRunsHere, "runs", "3")
	est := api.Estimate{Devices: []api.DeviceEstimate{
		{Device: "mac", Eligible: true, Run: api.Duration(5 * time.Minute), Finish: api.Duration(5 * time.Minute), BasisCode: runs},
		{Device: "pc", Eligible: true, Run: api.Duration(6 * time.Minute), Finish: api.Duration(6 * time.Minute), BasisCode: runs},
		{Device: "vps", ReasonCode: api.NewReason(api.ReasonCodeAvoided), Run: api.Duration(20 * time.Minute), BasisCode: runs},
	}}
	if best, here, ok := worthwhile(est, "mac", false); !ok || best.Device != "pc" || here != 5*time.Minute {
		t.Fatalf("%s %s %t", best.Device, here, ok)
	}
}

func TestShortWorkDoesNotWakeADevice(t *testing.T) {
	runs := api.NewReason(api.ReasonCodeRunsHere, "runs", "3")
	at := func(name string, run, wake time.Duration) api.DeviceEstimate {
		return api.DeviceEstimate{Device: name, Eligible: true, Run: api.Duration(run), Wake: api.Duration(wake), Finish: api.Duration(run + wake), BasisCode: runs}
	}
	here := func(run time.Duration) api.DeviceEstimate {
		return api.DeviceEstimate{Device: "vps", ReasonCode: api.NewReason(api.ReasonCodeAvoided), Run: api.Duration(run), BasisCode: runs}
	}
	for name, c := range map[string]struct {
		devices []api.DeviceEstimate
		stay    bool
	}{
		"short job, only a sleeping device":  {[]api.DeviceEstimate{at("pc", 30*time.Second, time.Minute), here(90 * time.Second)}, true},
		"long job, only a sleeping device":   {[]api.DeviceEstimate{at("pc", 4*time.Minute, time.Minute), here(12 * time.Minute)}, false},
		"saves less than the boot takes":     {[]api.DeviceEstimate{at("pc", 2*time.Minute, 5*time.Minute), here(11 * time.Minute)}, true},
		"short job, another device is up":    {[]api.DeviceEstimate{at("pc", 30*time.Second, time.Minute), at("mac", time.Minute, 0), here(90 * time.Second)}, false},
		"no earlier run to go by":            {[]api.DeviceEstimate{at("pc", 30*time.Second, time.Minute), here(0)}, false},
		"nothing can take it, others decide": {[]api.DeviceEstimate{here(90 * time.Second)}, false},
	} {
		if why := notWorthWaking(api.Estimate{Devices: c.devices}, ""); (why != "") != c.stay {
			t.Errorf("%s: %q", name, why)
		}
	}
}

func TestAgentsDoNotQueueWhatNothingCanTake(t *testing.T) {
	h := testhub.New(t)
	app := newApp(t, hookRepo(t))
	app.enroll(t, h, h.URL)
	if err := app.startable(context.Background(), app.Dir, "web", "", false, time.Now()); err != nil {
		t.Fatalf("queued without waiting: %v", err)
	}
	err := app.startable(context.Background(), app.Dir, "web", "", true, time.Now())
	if err == nil || !strings.Contains(err.Error(), "no device can take web now") {
		t.Fatalf("%v", err)
	}
	away := newApp(t, app.Dir)
	away.enroll(t, h, closedPort(t))
	if err := away.startable(context.Background(), app.Dir, "web", "", true, time.Now()); err != nil {
		t.Fatalf("hub away: %v", err)
	}
}

// hookNetwork is a hub with a PC and a server tagged vps that both ran the job of hookRepo.
func hookNetwork(t *testing.T, pc, server time.Duration) *testhub.Hub {
	t.Helper()
	h := testhub.New(t)
	st := h.Server.Store
	spec := api.JobSpec{Project: "demo", Name: "web", Run: "npm test"}
	spec.ApplyDefaults()
	for name, took := range map[string]time.Duration{"pc": pc, "vps": server} {
		g := store.Grant{Roles: []api.Role{api.RoleAgent}}
		if name == "vps" {
			g.Tags = []string{api.TagVPS}
		}
		st.Enroll(name, g)
		st.ApplyHeartbeat(name, api.Heartbeat{Arch: "amd64", Isolated: true, Limits: api.Limits{MaxJobs: 1, CPUs: 8, Memory: 16 * api.GiB}})
		st.SetPause(name, api.PauseAfterJob) // the running scheduler must not hand out what is recorded here
		for range 3 {
			j, err := st.CreateJob(api.SubmitRequest{Spec: spec}, "test")
			if err != nil {
				t.Fatal(err)
			}
			l, err := st.Assign(j.ID, name, 0, 0, nil)
			if err != nil {
				t.Fatal(err)
			}
			st.Start(j.ID, name, l.LeaseGen)
			if _, err := st.Finish(j.ID, name, api.FinishReport{State: api.JobSucceeded, LeaseGen: l.LeaseGen, Timings: api.Timings{Run: api.Duration(took)}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	st.SetPause("pc", api.PauseOff)
	st.SetPause("vps", api.PauseOff)
	return h
}

// The server's command line has a certificate of its own that may only submit.
func TestHookMovesASuiteOffTheServer(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("a server runs Linux")
	}
	h := hookNetwork(t, 4*time.Minute, 12*time.Minute)
	app := newApp(t, hookRepo(t))
	if err := config.SaveClient(h.EnrollGrant(t, app.Paths.Config, "vps-cli", h.URL, store.Grant{Roles: []api.Role{api.RoleSubmit}, Projects: []string{"demo"}})); err != nil {
		t.Fatal(err)
	}
	why := app.redirect(context.Background(), bash("PreToolUse", app.Dir, "npm test", 0), time.Now())
	if !strings.Contains(why, "pc finishes that in about 4m") || !strings.Contains(why, "this machine alone: about 12m") {
		t.Fatalf("%q", why)
	}
}

// On a desktop the agent runs under a service account and the command line has a client certificate
// of its own; the agent tells which device this is.
func TestHookKnowsItsOwnDevice(t *testing.T) {
	h := hookNetwork(t, 4*time.Minute, 12*time.Minute)
	app := newApp(t, hookRepo(t))
	app.enroll(t, h, h.URL)
	suite := bash("PreToolUse", app.Dir, "npm test", 0)
	if why := app.redirect(context.Background(), suite, time.Now()); why != "" {
		t.Fatalf("took the server's run time for its own: %s", why)
	}
	device := "pc"
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/local/name" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		json.NewEncoder(w).Encode(api.LocalName{Device: device})
	}))
	defer agent.Close()
	app.AgentAddr = strings.TrimPrefix(agent.URL, "http://")
	if why := app.redirect(context.Background(), suite, time.Now()); why != "" {
		t.Fatalf("sent the suite to the device it runs on: %s", why)
	}
	device = "vps"
	if why := app.redirect(context.Background(), suite, time.Now()); !strings.Contains(why, "pc finishes that in about 4m") {
		t.Fatalf("%q", why)
	}
}

func TestHookLetsCommandsRunWhenTheHubIsAway(t *testing.T) {
	app := newApp(t, hookRepo(t))
	b, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Bash", "cwd": app.Dir, "tool_input": map[string]string{"command": "npm test"}})
	for _, in := range []string{string(b), "", "not json", `{"tool_name":"Bash"}`} {
		app.In = strings.NewReader(in)
		if code := app.Execute(context.Background(), []string{"mcp", "hook"}); code != 0 || app.out.Len() != 0 {
			t.Fatalf("%q: code %d, %s", in, code, app.out)
		}
	}
}

func TestHintComesOnceForALongRunWithoutProjectFile(t *testing.T) {
	repo := gitRepo(t)
	app := newApp(t, repo)
	long := bash("PostToolUse", repo, "npm test", 5*time.Minute)
	if h := app.hint(long, time.Now()); h != "" {
		t.Fatalf("hint with a project file: %s", h)
	}
	os.Remove(filepath.Join(repo, ".pcn.yml"))
	if h := app.hint(bash("PostToolUse", repo, "npm test", time.Minute), time.Now()); h != "" {
		t.Fatalf("hint for a short run: %s", h)
	}
	if h := app.hint(bash("PostToolUse", repo, "sleep 300", 5*time.Minute), time.Now()); h != "" {
		t.Fatalf("hint for something else: %s", h)
	}
	if h := app.hint(long, time.Now()); !strings.Contains(h, "no .pcn.yml") {
		t.Fatalf("no hint: %q", h)
	}
	if h := app.hint(long, time.Now().Add(time.Hour)); h != "" {
		t.Fatalf("hint twice: %s", h)
	}
	if h := app.hint(long, time.Now().Add(8*24*time.Hour)); h == "" {
		t.Fatal("no hint a week later")
	}
}

func TestWakeHours(t *testing.T) {
	at := func(h int) time.Time { return time.Date(2026, 12, 22, h, 30, 0, 0, time.Local) }
	for env, want := range map[string][3]bool{"": {false, true, false}, "bad": {false, true, false}, "0-24": {true, true, true}, "0-0": {false, false, false}, "20-6": {true, false, true}} {
		t.Setenv("PCN_WAKE_HOURS", env)
		h := wakeHours()
		if got := [3]bool{h.contains(at(3)), h.contains(at(12)), h.contains(at(23))}; got != want {
			t.Errorf("%q: %v, want %v", env, got, want)
		}
	}
}

func TestInstallKeepsOtherSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	before := `{"z": 1, "hooks": {"Stop": [], "PreToolUse": [{"matcher": "Edit", "hooks": [{"type": "command", "command": "mine <a> & b"}]}]}, "a": {"y": 1, "b": 2}}`
	os.WriteFile(path, []byte(before), 0o644)
	for range 2 {
		if err := writeClaudeHook(path, "/usr/local/bin/pcn"); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(path)
	s := string(b)
	if strings.Count(s, "mcp hook") != 2 || !strings.Contains(s, "mine ") || !json.Valid(b) {
		t.Fatalf("settings:\n%s", s)
	}
	if z, h, a := strings.Index(s, `"z"`), strings.Index(s, `"hooks"`), strings.Index(s, `"a"`); !(z < h && h < a) || strings.Index(s, `"y"`) > strings.Index(s, `"b"`) {
		t.Fatalf("order changed:\n%s", s)
	}
	if err := removeClaudeHook(path); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	if s := string(b); strings.Contains(s, "mcp hook") || strings.Contains(s, "PostToolUse") || !strings.Contains(s, "mine ") || !strings.Contains(s, "Stop") {
		t.Fatalf("settings after removing the hook:\n%s", s)
	}
	os.WriteFile(path, []byte("{ // comment\n}"), 0o644)
	if err := writeClaudeHook(path, "/usr/local/bin/pcn"); err == nil {
		t.Fatal("rewrote a file it cannot read")
	}
}
