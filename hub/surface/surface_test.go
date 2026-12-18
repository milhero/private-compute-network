package surface

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/portscan"
)

// fakeDial accepts connections to the listed address:port pairs and refuses the rest.
func fakeDial(open ...string) func(context.Context, string, string) (net.Conn, error) {
	return func(_ context.Context, _, addr string) (net.Conn, error) {
		if slices.Contains(open, addr) {
			c, s := net.Pipe()
			s.Close()
			return c, nil
		}
		return nil, errors.New("refused")
	}
}

func monitor(cfg Config) *Monitor {
	cfg.Defaults()
	m := New(cfg, api.SurfaceReport{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	m.Route = func(netip.Addr) bool { return true }
	// The tests use documentation addresses, which are not public.
	m.Public = func(netip.Addr) bool { return true }
	m.Resolve = func(_ context.Context, host string) ([]netip.Addr, error) {
		if host == "server.example" {
			return []netip.Addr{netip.MustParseAddr("198.51.100.7"), netip.MustParseAddr("2001:db8::7")}, nil
		}
		return nil, errors.New("no such host")
	}
	return m
}

func TestCheckComparesWithExpectedPorts(t *testing.T) {
	m := monitor(Config{Ports: "20-25,80,443,3001", Targets: []Target{{Name: "vps", Hosts: []string{"server.example"}, Expect: []int{22, 443}}}})
	m.Dial = fakeDial("198.51.100.7:22", "198.51.100.7:443", "[2001:db8::7]:22")
	var notified []api.SurfaceReport
	m.Notify = func(r api.SurfaceReport) { notified = append(notified, r) }
	m.Devices = func() ([]api.Device, error) { return []api.Device{{Name: "vps", Online: true}, {Name: "mac"}}, nil }

	r := m.Check(context.Background())
	if r.Unexpected != 0 || len(r.Changes) != 0 || len(notified) != 1 {
		t.Fatalf("first check: %+v", r)
	}
	v6 := r.Targets[0].Addresses[1]
	if v6.IP != "2001:db8::7" || !slices.Equal(v6.Missing, []int{443}) {
		t.Fatalf("v6: %+v", v6)
	}
	if !slices.Equal(r.Devices, []string{"mac", "vps"}) {
		t.Fatalf("devices %v", r.Devices)
	}

	// Someone opens a test port on the server; the hub notices and says so in words.
	m.Dial = fakeDial("198.51.100.7:22", "198.51.100.7:443", "198.51.100.7:3001", "[2001:db8::7]:22")
	m.Devices = func() ([]api.Device, error) { return []api.Device{{Name: "vps"}, {Name: "mac"}, {Name: "laptop"}}, nil }
	r = m.Check(context.Background())
	if r.Unexpected != 1 || !slices.Contains(r.Changes, "vps IPv4: port 3001 now open (not expected)") || !slices.Contains(r.Changes, "device laptop enrolled") {
		t.Fatalf("changes %q", r.Changes)
	}
	m.Dial = fakeDial("198.51.100.7:22", "[2001:db8::7]:22")
	r = m.Check(context.Background())
	if !slices.Contains(r.Changes, "vps IPv4: port 443 now closed (expected open)") || !slices.Contains(r.Changes, "vps IPv4: port 3001 now closed") {
		t.Fatalf("closing: %q", r.Changes)
	}
}

func TestFirstCheckReportsUnexpectedPorts(t *testing.T) {
	m := monitor(Config{Ports: "22,8123", Targets: []Target{{Name: "home", Hosts: []string{"192.0.2.10"}}}})
	m.Dial = fakeDial("192.0.2.10:8123")
	r := m.Check(context.Background())
	if !slices.Equal(r.Changes, []string{"home IPv4: port 8123 open, not expected"}) {
		t.Fatalf("%q", r.Changes)
	}
}

func TestProbeThroughAgent(t *testing.T) {
	m := monitor(Config{Ports: "1-1024", Targets: []Target{{Name: "home", Hosts: []string{"192.0.2.10"}, From: "vps"}}})
	m.Devices = func() ([]api.Device, error) { return []api.Device{{Name: "vps", Online: true}}, nil }
	if m.Probe("vps") != nil {
		t.Fatal("probe before a check")
	}
	done := make(chan api.SurfaceReport)
	go func() { done <- m.Check(context.Background()) }()
	var req *api.ProbeRequest
	for range 200 {
		if req = m.Probe("vps"); req != nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if req == nil || !slices.Equal(req.Addresses, []string{"192.0.2.10"}) || m.Probe("mac") != nil {
		t.Fatalf("request %+v", req)
	}
	if err := m.Deliver("mac", req.ID, api.ProbeResult{}); err == nil {
		t.Fatal("answer from another device accepted")
	}
	// Ports for addresses that were not asked about are dropped.
	if err := m.Deliver("vps", req.ID, api.ProbeResult{Open: map[string][]int{"192.0.2.10": {443, 443}, "192.0.2.99": {22}}}); err != nil {
		t.Fatal(err)
	}
	r := <-done
	a := r.Targets[0].Addresses
	if len(a) != 1 || !slices.Equal(a[0].Open, []int{443}) || r.Unexpected != 1 || m.Probe("vps") != nil {
		t.Fatalf("report %+v", r.Targets)
	}
}

func TestTwoTargetsFromOneDevice(t *testing.T) {
	m := monitor(Config{Ports: "22", Targets: []Target{
		{Name: "home", Hosts: []string{"192.0.2.10"}, From: "vps"},
		{Name: "office", Hosts: []string{"192.0.2.20"}, From: "vps"},
	}})
	m.Devices = func() ([]api.Device, error) { return []api.Device{{Name: "vps", Online: true}}, nil }
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan api.SurfaceReport)
	go func() { done <- m.Check(ctx) }()
	// The agent answers each request it gets, one after the other.
	answered := 0
	for answered < 2 && ctx.Err() == nil {
		if req := m.Probe("vps"); req != nil && m.Deliver("vps", req.ID, api.ProbeResult{Open: map[string][]int{req.Addresses[0]: {22}}}) == nil {
			answered++
		}
		time.Sleep(5 * time.Millisecond)
	}
	r := <-done
	for _, tg := range r.Targets {
		if tg.Error != "" || len(tg.Addresses) != 1 || !slices.Equal(tg.Addresses[0].Open, []int{22}) {
			t.Fatalf("%s: %+v", tg.Name, tg)
		}
	}
}

func TestOnlyPublicAddressesAreChecked(t *testing.T) {
	m := monitor(Config{Ports: "22", Targets: []Target{{Name: "split", Hosts: []string{"10.0.0.5", "9.9.9.9", "fd00::5"}}}})
	m.Public = portscan.Public
	var dialed []string
	m.Dial = func(_ context.Context, _, addr string) (net.Conn, error) {
		dialed = append(dialed, addr)
		return nil, errors.New("refused")
	}
	r := m.Check(context.Background())
	tg := r.Targets[0]
	if tg.Error != "" || len(tg.Addresses) != 1 || tg.Addresses[0].IP != "9.9.9.9" || !slices.Equal(tg.Skipped, []string{"10.0.0.5", "fd00::5"}) {
		t.Fatalf("%+v", tg)
	}
	if !slices.Equal(dialed, []string{"9.9.9.9:22"}) {
		t.Fatalf("dialed %v", dialed)
	}
}

func TestTriggerWaitsAfterACheck(t *testing.T) {
	m := monitor(Config{Ports: "22", Targets: []Target{{Name: "x", Hosts: []string{"192.0.2.1"}}}})
	m.Dial = fakeDial()
	now := time.Now()
	m.Now = func() time.Time { return now }
	m.Check(context.Background())
	if m.Trigger() {
		t.Fatal("check asked for right after one")
	}
	now = now.Add(TriggerGap + time.Second)
	if !m.Trigger() {
		t.Fatal("check refused after the gap")
	}
}

func TestProbeDeviceOffline(t *testing.T) {
	m := monitor(Config{Ports: "22", Targets: []Target{{Name: "home", Hosts: []string{"192.0.2.10", "nowhere.example"}, From: "vps"}}})
	m.Devices = func() ([]api.Device, error) { return []api.Device{{Name: "vps"}}, nil }
	r := m.Check(context.Background())
	if e := r.Targets[0].Error; !strings.Contains(e, "cannot resolve nowhere.example") || !strings.Contains(e, "vps is offline") {
		t.Fatalf("error %q", e)
	}
}

func TestValidate(t *testing.T) {
	good := Config{Targets: []Target{{Name: "vps", Hosts: []string{"x"}}}}
	good.Defaults()
	if err := good.Validate(); err != nil || good.Every.D() != 6*time.Hour {
		t.Fatal(err)
	}
	for _, bad := range []Config{
		{Ports: "0-10"},
		{Every: api.Duration(time.Minute)},
		{Targets: []Target{{Name: "Bad Name", Hosts: []string{"x"}}}},
		{Targets: []Target{{Name: "a", Hosts: []string{"x"}}, {Name: "a", Hosts: []string{"y"}}}},
		{Targets: []Target{{Name: "a"}}},
		{Targets: []Target{{Name: "a", Hosts: []string{"x"}, Expect: []int{70000}}}},
	} {
		bad.Defaults()
		if bad.Validate() == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

func TestNoRouteIsNotClosed(t *testing.T) {
	m := monitor(Config{Ports: "22,443", Targets: []Target{{Name: "vps", Hosts: []string{"server.example"}, Expect: []int{22, 443}}}})
	m.Dial = fakeDial("198.51.100.7:22", "198.51.100.7:443", "[2001:db8::7]:22", "[2001:db8::7]:443")
	first := m.Check(context.Background())
	if first.Targets[0].Error != "" {
		t.Fatal(first.Targets[0].Error)
	}
	// The hub loses its IPv6 route: the IPv6 ports are not "now closed", the check says why.
	m.Route = func(a netip.Addr) bool { return a.Is4() }
	r := m.Check(context.Background())
	tg := r.Targets[0]
	if tg.Error != "IPv6: no route from hub" || tg.Addresses[1].Error == "" || len(tg.Addresses[1].Missing) != 0 {
		t.Fatalf("target %+v", tg)
	}
	if !slices.Equal(r.Changes, []string{"vps: check failed: IPv6: no route from hub"}) {
		t.Fatalf("changes %q", r.Changes)
	}
}
