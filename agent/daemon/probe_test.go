package daemon

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/surface"
	"github.com/milhero/private-compute-network/internal/testhub"
)

func surfaceFrom(device string) surface.Config {
	// A public address, but the fake connect below never leaves the test.
	cfg := surface.Config{Ports: "22,443", Targets: []surface.Target{{Name: "home", Hosts: []string{"8.8.8.8"}, From: device}}}
	cfg.Defaults()
	return cfg
}

func waitOnline(t *testing.T, h *testhub.Hub, name string) {
	t.Helper()
	for range 100 {
		if d, err := h.Server.Store.Device(name); err == nil && d.Online {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal(name + " never came online")
}

func TestProbeFromOutside(t *testing.T) {
	h := testhub.New(t)
	h.Server.Surface.Cfg = surfaceFrom("vps")
	var mu sync.Mutex
	var dialed []string
	startAgent(t, h.Enroll(t, t.TempDir(), "vps", h.URL, api.RoleAgent), runtime.NewFake(), func(a *Agent) {
		a.Cfg.Probes = true
		a.ProbeRoute = func(netip.Addr) bool { return true }
		a.ProbeDial = func(_ context.Context, _, addr string) (net.Conn, error) {
			mu.Lock()
			dialed = append(dialed, addr)
			mu.Unlock()
			if addr == "8.8.8.8:443" {
				c, s := net.Pipe()
				s.Close()
				return c, nil
			}
			return nil, errors.New("refused")
		}
	})
	waitOnline(t, h, "vps")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	r := h.Server.Surface.Check(ctx)
	if r.Targets[0].Error != "" || len(r.Targets[0].Addresses) != 1 {
		t.Fatalf("report %+v", r.Targets)
	}
	a := r.Targets[0].Addresses[0]
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(a.Open, []int{443}) || !slices.Equal(a.Unexpected, []int{443}) || len(dialed) != 2 {
		t.Fatalf("address %+v, dialed %v", a, dialed)
	}
	if got := h.Server.Surface.Report(); got.Unexpected != 1 {
		t.Fatalf("stored report %+v", got)
	}
}

func TestProbeRefusedWhenOff(t *testing.T) {
	h := testhub.New(t)
	h.Server.Surface.Cfg = surfaceFrom("pc")
	startAgent(t, h.Enroll(t, t.TempDir(), "pc", h.URL, api.RoleAgent), runtime.NewFake())
	waitOnline(t, h, "pc")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	r := h.Server.Surface.Check(ctx)
	if !strings.Contains(r.Targets[0].Error, "probes: true") {
		t.Fatalf("error %q", r.Targets[0].Error)
	}
}

func TestCheckProbeOnlyPublic(t *testing.T) {
	for _, addr := range []string{"192.168.178.1", "10.0.0.1", "127.0.0.1", "fd00::1"} {
		if _, _, err := checkProbe(api.ProbeRequest{Addresses: []string{addr}, Ports: "22"}); err == nil {
			t.Fatalf("%s accepted", addr)
		}
	}
	if _, _, err := checkProbe(api.ProbeRequest{Addresses: []string{"8.8.8.8"}, Ports: "22"}); err != nil {
		t.Fatal(err)
	}
}
