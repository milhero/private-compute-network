package portscan

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"
)

func TestParsePorts(t *testing.T) {
	got, err := ParsePorts("443, 22,80-82,22")
	if err != nil || !slices.Equal(got, []int{22, 80, 81, 82, 443}) {
		t.Fatalf("%v %v", got, err)
	}
	for _, bad := range []string{"", "0", "70000", "90-80", "x"} {
		if _, err := ParsePorts(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
	if all, _ := ParsePorts(DefaultPorts); len(all) != 65535 {
		t.Fatal("default range")
	}
}

func TestScanFindsListeningPorts(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	closedPort := closed.Addr().(*net.TCPAddr).Port
	closed.Close()
	a := netip.MustParseAddr("127.0.0.1")
	got := Scan(context.Background(), []netip.Addr{a}, []int{port, closedPort}, time.Second, 4, nil)
	if !slices.Equal(got[a], []int{port}) {
		t.Fatalf("open %v, want [%d]", got, port)
	}
}

func TestScanStopsWithContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	n := 0
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		n++
		if n == 10 {
			cancel()
		}
		return nil, errors.New("refused")
	}
	Scan(ctx, []netip.Addr{netip.MustParseAddr("192.0.2.1")}, make([]int, 1000), time.Second, 1, dial)
	if n > 20 {
		t.Fatalf("kept scanning after cancel: %d", n)
	}
}

func TestPublic(t *testing.T) {
	for s, want := range map[string]bool{
		"8.8.8.8": true, "2a00:1450::1": true,
		"10.1.2.3": false, "192.168.178.1": false, "127.0.0.1": false, "100.64.1.1": false,
		"fe80::1": false, "fd00::1": false, "::1": false, "203.0.113.9": false,
	} {
		if Public(netip.MustParseAddr(s)) != want {
			t.Errorf("%s: want %v", s, want)
		}
	}
}

func TestHasRoute(t *testing.T) {
	if !HasRoute(netip.MustParseAddr("127.0.0.1")) {
		t.Fatal("no route to loopback")
	}
}
