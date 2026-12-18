package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
)

func TestPrintSurface(t *testing.T) {
	now := time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)
	r := api.SurfaceReport{
		Checked: now.Add(-2 * time.Hour), Next: now.Add(4 * time.Hour), Unexpected: 1,
		Targets: []api.SurfaceTarget{
			{Name: "vps", From: "hub", Expect: []int{22, 443}, Addresses: []api.SurfaceAddress{
				{IP: "198.51.100.7", Open: []int{22, 443, 3001}, Unexpected: []int{3001}},
			}},
			{Name: "home", From: "vps", Error: "device vps is offline", Addresses: []api.SurfaceAddress{}},
		},
		Devices: []string{"mac", "pc", "vps"},
		Changes: []string{"vps IPv4: port 3001 now open (not expected)"},
	}
	var b bytes.Buffer
	printSurface(&b, r, now)
	out := b.String()
	for _, want := range []string{"(2h00m ago), next in 4h00m", "vps (from hub), meant to be open: 22, 443", "NOT EXPECTED 3001",
		"check failed: device vps is offline", "enrolled devices: mac, pc, vps", "port 3001 now open"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
	}
	if s := surfaceStatus(&r, now); !strings.Contains(s, "1 unexpected open port") {
		t.Fatalf("status %q", s)
	}
	r.Unexpected = 0
	if s := surfaceStatus(&r, now); !strings.Contains(s, "check incomplete") {
		t.Fatalf("status %q", s)
	}
	if surfaceStatus(&api.SurfaceReport{}, now) != "" {
		t.Fatal("status without any setup")
	}
}

func TestPrintSurfaceBeforeFirstCheck(t *testing.T) {
	now := time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		r    api.SurfaceReport
		want string
	}{
		{api.SurfaceReport{}, "set surface targets in hub.yml"},
		{api.SurfaceReport{Next: now.Add(90 * time.Second)}, "the first check starts in 1m30s"},
		{api.SurfaceReport{Running: true}, "the first check is running"},
	} {
		var b bytes.Buffer
		printSurface(&b, c.r, now)
		if !strings.Contains(b.String(), c.want) {
			t.Fatalf("want %q, got %q", c.want, b.String())
		}
	}
}
