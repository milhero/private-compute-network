package api

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestReasonText(t *testing.T) {
	cases := []struct {
		r    *Reason
		code string
		text string
	}{
		{ReasonGaming(), "gaming", "gaming"},
		{ReasonProcess("blender.exe"), "process", "blender.exe running"},
		{ReasonGPUBusy(93), "gpu_busy", "GPU busy (93 %)"},
		{ReasonDiskLow(GiB, 5*GiB), "disk_low", "disk almost full (1.0 GiB free, needs 5.0 GiB)"},
		{ReasonRuntimeDown("docker"), "runtime_down", "docker is not running"},
		{ReasonInUse(), "in_use", "in use"},
		{ReasonOther("cooling down"), "other", "cooling down"},
	}
	for _, c := range cases {
		if c.r.Code != c.code {
			t.Errorf("code %q, want %q", c.r.Code, c.code)
		}
		if got := c.r.Text(); got != c.text {
			t.Errorf("%s: text %q, want %q", c.code, got, c.text)
		}
		b, err := json.Marshal(c.r)
		if err != nil {
			t.Fatal(err)
		}
		var back Reason
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(&back, c.r) {
			t.Errorf("%s: round trip %+v, want %+v", c.code, back, *c.r)
		}
	}
}

func TestNilReasonText(t *testing.T) {
	var r *Reason
	if r.Text() != "" {
		t.Fatal("a nil reason has no text")
	}
}

func TestWaitingReasonTexts(t *testing.T) {
	want := map[string]string{
		ReasonCodePinnedElsewhere: "pinned elsewhere",
		ReasonCodeWrongProject:    "not for this project",
		ReasonCodeAvoided:         "avoided",
		ReasonCodeOffline:         "offline",
		ReasonCodePaused:          "paused",
		ReasonCodeShuttingDown:    "shutting down",
		ReasonCodeArch:            "architecture",
		ReasonCodeVPSOnly:         "vps-only",
		ReasonCodeAwayFromHome:    "away from home",
		ReasonCodeNotIsolated:     "isolation not verified",
		ReasonCodeNoGPU:           "no GPU",
		ReasonCodeBusy:            "busy",
		ReasonCodeTooFewCPUs:      "too few CPUs",
		ReasonCodeTooLittleMemory: "too little memory",
		ReasonCodeAgentOutdated:   "pcn-agent needs an update",
		ReasonCodeNoDevice:        "no device runs jobs yet",
	}
	for code, text := range want {
		if got := NewReason(code).Text(); got != text {
			t.Errorf("%s: %q, want %q", code, got, text)
		}
	}
}

func TestBasisTexts(t *testing.T) {
	cases := map[string]*Reason{
		"1 run here":                               NewReason(ReasonCodeRunsHere, "runs", "1"),
		"3 runs here":                              NewReason(ReasonCodeRunsHere, "runs", "3"),
		"1 run elsewhere, scaled by benchmark":     NewReason(ReasonCodeRunsElsewhere, "runs", "1"),
		"2 runs elsewhere, scaled by benchmark":    NewReason(ReasonCodeRunsElsewhere, "runs", "2"),
		"no history, default for test":             NewReason(ReasonCodeNoHistory, "kind", "test"),
		"3 runs here, 80 % busy":                   NewReason(ReasonCodeRunsHere, "runs", "3", "busy_percent", "80"),
		"no history, default for build, 60 % busy": NewReason(ReasonCodeNoHistory, "kind", "build", "busy_percent", "60"),
	}
	for text, r := range cases {
		if got := r.Text(); got != text {
			t.Errorf("%+v: %q, want %q", r, got, text)
		}
	}
}
