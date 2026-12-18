// Package portscan finds open TCP ports with plain connects: a port counts as open when a
// connection is accepted. Nothing is sent; the connection is closed right away.
package portscan

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Defaults for a check.
const (
	DefaultPorts    = "1-65535"
	DefaultTimeout  = 1500 * time.Millisecond
	DefaultParallel = 200
	MaxParallel     = 1000
)

// ParsePorts reads a list such as "22,80,443,8000-8100" into sorted, unique port numbers.
func ParsePorts(spec string) ([]int, error) {
	var out []int
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		lo, hi, isRange := strings.Cut(part, "-")
		a, err := strconv.Atoi(strings.TrimSpace(lo))
		if err != nil {
			return nil, fmt.Errorf("port %q: not a number", part)
		}
		b := a
		if isRange {
			if b, err = strconv.Atoi(strings.TrimSpace(hi)); err != nil {
				return nil, fmt.Errorf("port range %q: not a number", part)
			}
		}
		if a < 1 || b > 65535 || a > b {
			return nil, fmt.Errorf("port range %q outside 1-65535", part)
		}
		for p := a; p <= b; p++ {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no ports")
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// Dial opens a connection; tests replace it.
type Dial func(ctx context.Context, network, address string) (net.Conn, error)

// Scan connects to every port of every address, at most parallel at a time, and returns the open
// ports per address. It stops early when ctx ends and then returns what it found so far.
func Scan(ctx context.Context, addrs []netip.Addr, ports []int, timeout time.Duration, parallel int, dial Dial) map[netip.Addr][]int {
	if dial == nil {
		d := &net.Dialer{}
		dial = d.DialContext
	}
	parallel = min(max(parallel, 1), MaxParallel)
	type probe struct {
		addr netip.Addr
		port int
	}
	work := make(chan probe)
	var mu sync.Mutex
	open := map[netip.Addr][]int{}
	var wg sync.WaitGroup
	for range parallel {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range work {
				cctx, cancel := context.WithTimeout(ctx, timeout)
				c, err := dial(cctx, "tcp", netip.AddrPortFrom(p.addr, uint16(p.port)).String())
				cancel()
				if err != nil {
					continue
				}
				c.Close()
				mu.Lock()
				open[p.addr] = append(open[p.addr], p.port)
				mu.Unlock()
			}
		}()
	}
feed:
	for _, a := range addrs {
		for _, p := range ports {
			select {
			case work <- probe{a, p}:
			case <-ctx.Done():
				break feed
			}
		}
	}
	close(work)
	wg.Wait()
	for a := range open {
		slices.Sort(open[a])
	}
	return open
}

// Public reports whether an address is reachable from the internet at all: global unicast and
// not in a private, shared (CGNAT) or documentation range.
func Public(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, p := range nonPublic {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	// Ranges that carry an IPv4 address inside an IPv6 one (NAT64, 6to4, Teredo): the IPv4
	// address may be a private one.
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001:db8::/32"),
}

// HasRoute reports whether this machine has a route to a; a host without IPv6 has none to IPv6
// addresses. It sends nothing: connecting a UDP socket only looks up the route.
func HasRoute(a netip.Addr) bool {
	c, err := net.Dial("udp", netip.AddrPortFrom(a, 9).String())
	if err != nil {
		return false
	}
	c.Close()
	return true
}
