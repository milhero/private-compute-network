package store

import (
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// loads sends one heartbeat every ten seconds and returns after which of them the device was busy.
func loads(o *overload, now *time.Time, limit float64, running map[string]int64, cpu ...float64) string {
	out := ""
	for _, c := range cpu {
		*now = now.Add(10 * time.Second)
		hb := api.Heartbeat{Running: running, Load: api.Load{CPUPercent: c, Cores: 8}}
		if o.check("vps", *now, limit, hb) != nil {
			out += "x"
		} else {
			out += "."
		}
	}
	return out
}

func TestOverloadNeedsHalfAMinuteAndCalmsDown(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	o := &overload{}
	for _, c := range []struct {
		name string
		cpu  []float64
		want string
	}{
		{"short bursts", []float64{95, 95, 95, 20, 95, 95, 40}, "......."},
		{"stays high", []float64{90, 92, 95, 94, 93}, "...xx"},
		{"swings around the limit", []float64{80, 90, 74, 88, 71}, "xxxxx"},
		{"a dip is not calm yet", []float64{20, 20, 20, 20, 90, 20}, "xxxxxx"},
		{"calm for a minute", []float64{20, 20, 20, 20, 20, 20, 20}, "xxxxx.."},
	} {
		if got := loads(o, &now, 85, nil, c.cpu...); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// "processor busy (21 %)" would make no sense while the device calms down.
func TestOverloadKeepsTheLoadThatMadeItBusy(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	o := &overload{}
	var last *api.Reason
	for _, cpu := range []float64{90, 95, 97, 96, 21, 20} {
		now = now.Add(10 * time.Second)
		last = o.check("vps", now, 85, api.Heartbeat{Load: api.Load{CPUPercent: cpu}})
	}
	if last == nil || last.Args["percent"] != "96" {
		t.Fatalf("reason %+v", last)
	}
}

func TestOverloadCountsOnlyOtherPrograms(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	o := &overload{}
	full := []float64{99, 99, 99, 99, 99, 99}
	if got := loads(o, &now, 85, map[string]int64{"j-1": 1}, full...); got != "......" {
		t.Errorf("beside a pcn job: %s", got)
	}
	if got := loads(o, &now, 0, nil, full...); got != "......" {
		t.Errorf("turned off: %s", got)
	}
	if got := loads(o, &now, 85, nil, full...); got != "...xxx" {
		t.Errorf("after the job: %s", got)
	}
	// Away for longer than a device counts as online: what was before says nothing.
	now = now.Add(time.Minute)
	if got := loads(o, &now, 85, nil, 99); got != "." {
		t.Errorf("after a gap: %s", got)
	}
}

func TestOverloadedDeviceSaysSo(t *testing.T) {
	s, _ := openTest(t)
	if err := s.RegisterDevice("vps", []api.Role{api.RoleAgent}); err != nil {
		t.Fatal(err)
	}
	s.BusyPercent = DefaultBusyPercent
	now := time.Now()
	s.Now = func() time.Time { return now }
	beat := func(own *api.Reason) api.Device {
		now = now.Add(10 * time.Second)
		if err := s.ApplyHeartbeat("vps", api.Heartbeat{BlockedReason: own, Load: api.Load{CPUPercent: 93.4, Cores: 8}}); err != nil {
			t.Fatal(err)
		}
		d, err := s.Device("vps")
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	var d api.Device
	for range 4 {
		d = beat(nil)
	}
	if d.BlockedReason == nil || d.BlockedReason.Code != api.ReasonCodeCPUBusy || d.Blocked != "processor busy (93 %)" {
		t.Fatalf("%+v %q", d.BlockedReason, d.Blocked)
	}
	// What the device reports itself goes first, and the load is still known after it.
	if d = beat(api.ReasonGaming()); d.BlockedReason.Code != api.ReasonCodeGaming {
		t.Fatalf("%+v", d.BlockedReason)
	}
	if d = beat(nil); d.BlockedReason == nil || d.BlockedReason.Code != api.ReasonCodeCPUBusy {
		t.Fatalf("%+v", d.BlockedReason)
	}
}
