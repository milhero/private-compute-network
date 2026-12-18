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
