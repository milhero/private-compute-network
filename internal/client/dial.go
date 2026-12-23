package client

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"time"

	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/lan"
)

// lookupTimeout is how long a hub on the local network may take to answer to its name.
func lookupTimeout() time.Duration {
	if config.IsWSL() {
		return 10 * time.Second // a program of Windows has to start and ask
	}
	return 1500 * time.Millisecond
}

var errNoAnswer = errors.New("no hub answered on this network")

// lookup is lan.Lookup; tests replace it.
var lookup = lan.Lookup

// HubIP is where a hub with a name on the local network last showed its certificate; invalid before that.
func (c *Client) HubIP() netip.Addr {
	if ip := c.hubIP.Load(); ip != nil {
		return *ip
	}
	return netip.Addr{}
}

type attempt struct {
	ip   netip.Addr // invalid when the system resolved the name
	conn *tls.Conn
	err  error
}

// dial connects to the hub at addr.
func (c *Client) dial(ctx context.Context, addr string) (net.Conn, error) {
	host := c.base.Hostname()
	if lan.IsHubName(host) {
		return c.dialByName(ctx, host, addr)
	}
	conn, err := c.handshake(ctx, host, addr)
	if err != nil {
		return nil, err // not conn, which would be a nil *tls.Conn in an interface
	}
	return conn, nil
}

// dialByName connects to a hub that has a name instead of a fixed address, because its address changes
// with the network. Every candidate is tried at once: where the hub was last, this machine, and
// whoever answers to the name. The first that shows the hub's certificate wins, so a wrong answer
// costs nothing.
func (c *Client) dialByName(ctx context.Context, host, addr string) (net.Conn, error) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan attempt)
	try := func(ip netip.Addr, addr string) {
		conn, err := c.handshake(ctx, host, addr)
		select {
		case results <- attempt{ip, conn, err}:
		case <-ctx.Done():
			if conn != nil {
				conn.Close()
			}
		}
	}

	found := make(chan netip.Addr)
	go func() {
		defer close(found)
		lctx, stop := context.WithTimeout(ctx, lookupTimeout())
		defer stop()
		_ = lookup(lctx, host, func(ip netip.Addr) {
			select {
			case found <- ip:
			case <-ctx.Done():
			}
		})
	}()

	tried := map[netip.Addr]bool{}
	pending := 0
	start := func(ip netip.Addr) {
		if ip.IsValid() && !tried[ip] {
			tried[ip] = true
			pending++
			go try(ip, net.JoinHostPort(ip.String(), port))
		}
	}
	start(c.HubIP())
	start(netip.AddrFrom4([4]byte{127, 0, 0, 1}))
	answers, last := (<-chan netip.Addr)(found), errNoAnswer
	bySystem := false
	for {
		if answers == nil && pending == 0 {
			if bySystem {
				return nil, fmt.Errorf("%s: %w", host, last)
			}
			// The system may know the name where multicast does not get through, from its hosts file for example.
			bySystem = true
			pending++
			go try(netip.Addr{}, addr)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case ip, ok := <-answers:
			if !ok {
				answers = nil
				continue
			}
			last = fmt.Errorf("%s answered, but could not be reached as the hub", ip)
			start(ip)
		case r := <-results:
			pending--
			if r.err != nil {
				continue
			}
			ip := r.ip
			if !ip.IsValid() {
				ip, _ = netip.ParseAddr(hostOf(r.conn.RemoteAddr()))
			}
			c.hubIP.Store(&ip)
			return r.conn, nil
		}
	}
}

func hostOf(a net.Addr) string {
	host, _, _ := net.SplitHostPort(a.String())
	return host
}

// handshake connects to addr and makes sure that it is the hub. A hub without a fixed address has only
// its own name in its certificate, so an address that somebody typed is not in there; then that name
// counts. The certificate has to come from the network's CA either way.
func (c *Client) handshake(ctx context.Context, host, addr string) (*tls.Conn, error) {
	conn, err := c.handshakeAs(ctx, host, addr)
	var other x509.HostnameError
	if errors.As(err, &other) {
		if i := slices.IndexFunc(other.Certificate.DNSNames, lan.IsHubName); i >= 0 {
			return c.handshakeAs(ctx, other.Certificate.DNSNames[i], addr)
		}
	}
	return conn, err
}

func (c *Client) handshakeAs(ctx context.Context, host, addr string) (*tls.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, ConnectTimeout)
	defer cancel()
	raw, err := (&net.Dialer{KeepAlive: 30 * time.Second}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	cfg := c.tls.Clone()
	cfg.ServerName = host
	cfg.NextProtos = []string{"h2", "http/1.1"}
	conn := tls.Client(raw, cfg)
	if err := conn.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, err
	}
	return conn, nil
}
