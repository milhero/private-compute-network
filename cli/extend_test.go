package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/internal/testhub"
)

func TestParseUntil(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}
	evening := time.Date(2026, 12, 24, 23, 30, 0, 0, berlin)
	for in, want := range map[string]string{
		"02:00":                     "2026-12-25T02:00:00+01:00",
		"2:00":                      "2026-12-25T02:00:00+01:00",
		"23:45":                     "2026-12-24T23:45:00+01:00",
		"90m":                       "2026-12-25T01:00:00+01:00",
		"2026-12-25T01:00:00Z":      "2026-12-25T01:00:00Z",
		"off":                       "0001-01-01T00:00:00Z",
		"23:30":                     "2026-12-25T23:30:00+01:00",
		"yesterday":                 "",
		"25:00":                     "",
		"-1h":                       "",
		"30h":                       "",
		"2026-12-24T01:00:00+01:00": "",
	} {
		got, err := parseUntil(in, evening)
		if want == "" {
			if err == nil {
				t.Errorf("%q: accepted as %v", in, got)
			}
			continue
		}
		if err != nil || got.Format(time.RFC3339) != want {
			t.Errorf("%q: %v %v, want %s", in, got.Format(time.RFC3339), err, want)
		}
	}
	// The night the clocks go back has 25 hours, and 2:30 still comes after midnight.
	if got, err := parseUntil("04:00", time.Date(2026, 10, 24, 23, 0, 0, 0, berlin)); err != nil || got.Sub(time.Date(2026, 10, 24, 23, 0, 0, 0, berlin)) != 6*time.Hour {
		t.Errorf("%v %v", got, err)
	}
}

func TestExtendCommand(t *testing.T) {
	h := testhub.New(t)
	app := newApp(t, gitRepo(t))
	app.enroll(t, h, h.URL)
	st := h.Server.Store
	st.Enroll("mac", store.Grant{Roles: []api.Role{api.RoleAgent}})
	st.Enroll("server", store.Grant{Roles: []api.Role{api.RoleAgent}, Tags: []string{api.TagVPS}})
	run := func(args ...string) string {
		t.Helper()
		app.out.Reset()
		if code := app.Execute(context.Background(), args); code != 0 {
			t.Fatalf("%v: %s", args, app.err)
		}
		return app.out.String()
	}
	if out := run("extend", "2h"); !strings.Contains(out, "mac: offline, computes until ") || strings.Contains(out, "server") {
		t.Fatalf("%s", out)
	}
	st.SetPause("mac", api.PauseAfterJob)
	if out := run("devices"); !strings.Contains(out, "then paused") {
		t.Fatalf("%s", out)
	}
	run("extend", "off")
	if d, _ := st.Device("mac"); d.Extension != nil || d.Paused != api.PauseAfterJob {
		t.Fatalf("%+v", d)
	}
	if code := app.Execute(context.Background(), []string{"extend", "off"}); code == 0 {
		t.Fatal("nothing to end")
	}
	run("extend", "1h", "server")
	if d, _ := st.Device("server"); d.Extension == nil || d.Extension.By != "laptop" {
		t.Fatalf("%+v", d.Extension)
	}
	// One that fails keeps nobody from the others, and says so.
	app.err.Reset()
	if code := app.Execute(context.Background(), []string{"extend", "1h", "nobody", "mac"}); code == 0 || !strings.Contains(app.err.String(), "done for mac") {
		t.Fatalf("%d: %s", code, app.err)
	}
	if d, _ := st.Device("mac"); d.Extension == nil {
		t.Fatal("mac was left out")
	}
}

func TestAssignCommand(t *testing.T) {
	h := testhub.New(t)
	app := newApp(t, gitRepo(t))
	app.enroll(t, h, h.URL)
	st := h.Server.Store
	st.Enroll("mac", store.Grant{Roles: []api.Role{api.RoleAgent}})
	st.SetPause("mac", api.PauseAfterJob)
	st.ApplyHeartbeat("mac", api.Heartbeat{Arch: "arm64", Isolated: true, Limits: api.Limits{MaxJobs: 1, CPUs: 4, Memory: 8 * api.GiB}, Features: api.AgentFeatures()})
	spec := api.JobSpec{Project: "demo", Name: "web", Run: "true"}
	spec.ApplyDefaults()
	j, err := st.CreateJob(api.SubmitRequest{Spec: spec}, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--first"}, "first in the queue"},
		{[]string{"mac"}, "only on mac"},
		{[]string{"--first"}, "first on mac"}, // the order changes, not the device
		{[]string{"mac", "--first"}, "first on mac"},
		{[]string{"--auto"}, "left to the hub"},
		{[]string{"mac", "--force"}, "starts on mac now"},
	} {
		app.out.Reset()
		if code := app.Execute(context.Background(), append([]string{"assign", j.ID}, c.args...)); code != 0 || !strings.Contains(app.out.String(), c.want) {
			t.Fatalf("%v: %d %s%s", c.args, code, app.out, app.err)
		}
	}
	for _, args := range [][]string{{}, {"--force"}, {"mac", "--auto"}, {"nobody"}} {
		if code := app.Execute(context.Background(), append([]string{"assign", j.ID}, args...)); code == 0 {
			t.Errorf("%v accepted", args)
		}
	}
}

// At night a device is left asleep, unless its owner lets it compute for longer.
func TestAgentsMayWakeAnExtendedDeviceAtNight(t *testing.T) {
	h := hookNetwork(t, 3*time.Minute, 4*time.Minute)
	app := newApp(t, hookRepo(t))
	app.enroll(t, h, h.URL)
	st := h.Server.Store
	real := st.Now
	defer func() { st.Now = real }()
	mac, auto := "aa:bb:cc:dd:ee:ff", true
	st.SetWake("pc", api.WakeSettings{MAC: &mac, Auto: &auto})
	st.SetPause("vps", api.PauseAfterJob)
	later := time.Now().Add(time.Hour)
	st.Now = func() time.Time { return later }
	night := time.Date(later.Year(), later.Month(), later.Day(), 23, 30, 0, 0, time.Local)
	err := app.startable(context.Background(), app.Dir, "web", "pc", true, night)
	if err == nil || !strings.Contains(err.Error(), "not woken at this hour") {
		t.Fatalf("%v", err)
	}
	st.SetExtension("pc", night.Add(24*time.Hour), "laptop")
	if err := app.startable(context.Background(), app.Dir, "web", "pc", true, night); err != nil {
		t.Fatalf("with an exception: %v", err)
	}
}
