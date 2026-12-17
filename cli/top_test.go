package main

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/milhero/private-compute-network/api"
)

type fakeTop struct {
	data      topData
	paused    map[string]api.PauseMode
	cancelled []string
	woken     []string
}

func (f *fakeTop) Wake(_ context.Context, d string) error {
	f.woken = append(f.woken, d)
	return nil
}

func (f *fakeTop) Load(context.Context) topData { return f.data }
func (f *fakeTop) Pause(_ context.Context, d string, m api.PauseMode) error {
	f.paused[d] = m
	return nil
}
func (f *fakeTop) Cancel(_ context.Context, id string) error {
	f.cancelled = append(f.cancelled, id)
	return nil
}
func (f *fakeTop) LogTail(context.Context, string, int) (string, error) {
	return "line one\nline two", nil
}

func press(t *testing.T, m topModel, keys ...string) topModel {
	t.Helper()
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab}
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		default:
			msg = tea.KeyPressMsg{Code: rune(k[0]), Text: k}
		}
		next, cmd := m.Update(msg)
		m = next.(topModel)
		// run the command once, as the program would, and feed its message back
		if cmd != nil {
			if out := cmd(); out != nil {
				if _, isBatch := out.(tea.BatchMsg); !isBatch {
					next, _ = m.Update(out)
					m = next.(topModel)
				}
			}
		}
	}
	return m
}

func TestTopShowsDevicesAndJobsAndActs(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	src := &fakeTop{paused: map[string]api.PauseMode{}, data: topData{
		At:     now,
		Health: &api.Health{Version: "1.0", Running: 1, Queued: 1},
		Devices: []api.Device{
			{Name: "pc", Roles: []api.Role{api.RoleAgent}, Online: true, Isolated: true, Running: []string{"j-run"}},
			{Name: "mac", Roles: []api.Role{api.RoleAgent}, Online: false, Wake: &api.Wake{BootTime: api.Duration(90 * time.Second)}},
			{Name: "ha", Roles: []api.Role{api.RoleObserver}, Online: true},
		},
		Jobs: []api.Job{
			{ID: "j-run", State: api.JobRunning, Device: "pc", Spec: api.JobSpec{Project: "wp", Name: "test"},
				Started: now.Add(-2 * time.Minute), Forecast: api.Duration(5 * time.Minute)},
			{ID: "j-old", State: api.JobSucceeded, Spec: api.JobSpec{Project: "wp", Name: "build"}, Finished: now.Add(-time.Hour)},
		},
	}}
	m := newTopModel(src)
	m.now = func() time.Time { return now }
	next, _ := m.Update(dataMsg(src.data))
	m = next.(topModel)

	out := m.render()
	for _, want := range []string{"1/2 devices online", "pc", "mac", "offline", "j-run", "~3m00s left"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "ha ") {
		t.Fatal("observer listed as a device")
	}

	m = press(t, m, "p")
	if src.paused["pc"] != api.PauseAfterJob {
		t.Fatalf("pause: %v", src.paused)
	}
	m = press(t, m, "down", "P")
	if src.paused["mac"] != api.PauseNow {
		t.Fatalf("pause now: %v", src.paused)
	}
	m = press(t, m, "w")
	if len(src.woken) != 1 || src.woken[0] != "mac" {
		t.Fatalf("woken %v", src.woken)
	}
	m = press(t, m, "up", "w")
	if len(src.woken) != 1 || !strings.Contains(m.render(), "pc is awake") {
		t.Fatalf("woke an online device: %v", src.woken)
	}

	// Cancel needs a y; anything else keeps the job.
	m = press(t, m, "tab", "c", "n")
	if len(src.cancelled) != 0 {
		t.Fatal("cancelled without confirmation")
	}
	m = press(t, m, "c")
	if !strings.Contains(m.render(), "cancel j-run?") {
		t.Fatal("no confirmation prompt")
	}
	m = press(t, m, "y")
	if len(src.cancelled) != 1 || src.cancelled[0] != "j-run" {
		t.Fatalf("cancelled %v", src.cancelled)
	}

	m = press(t, m, "enter")
	if !strings.Contains(m.render(), "line two") {
		t.Fatalf("log not shown:\n%s", m.render())
	}
}

func TestTopShowsUnreachableHub(t *testing.T) {
	m := newTopModel(&fakeTop{})
	next, _ := m.Update(dataMsg(topData{Err: context.DeadlineExceeded}))
	if out := next.(topModel).render(); !strings.Contains(out, "hub unreachable") {
		t.Fatal(out)
	}
}
