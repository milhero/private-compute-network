package lan

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/ipv4"

	"github.com/milhero/private-compute-network/internal/config"
)

// askAgain are the pauses before a question is repeated: Wi-Fi drops multicast packets.
var askAgain = []time.Duration{200 * time.Millisecond, 400 * time.Millisecond, 800 * time.Millisecond}

// Found is a hub that answered.
type Found struct {
	Name string // see HubName
	CA   string // fingerprint, as whoever answered claims it
	Addr netip.AddrPort
}

// maxAnswers bounds how many addresses one name may have, whoever claims them.
const maxAnswers = 8

// Lookup hands each address somebody claims for the hub with that name to got, until ctx ends. Anyone
// on the network can answer: only the hub's certificate shows which address is right.
func Lookup(ctx context.Context, host string, got func(netip.Addr)) error {
	host = strings.TrimSuffix(host, ".")
	var mu sync.Mutex
	seen := map[netip.Addr]bool{}
	add := func(a netip.Addr) (enough bool) {
		mu.Lock()
		defer mu.Unlock()
		if a.IsValid() && !seen[a] && len(seen) < maxAnswers {
			seen[a] = true
			got(a)
		}
		return len(seen) == maxAnswers
	}
	if config.IsWSL() {
		var asked sync.WaitGroup
		asked.Go(func() { askWindows(ctx, host, func(a netip.Addr) { add(a) }) })
		defer asked.Wait()
	}
	return ask(ctx, dnsmessage.Question{Name: name(host + "."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}, func(m dnsmessage.Message) bool {
		return add(address(m, host+"."))
	})
}

// Browse collects the hubs that answer until ctx ends.
func Browse(ctx context.Context) ([]Found, error) {
	var out []Found
	err := ask(ctx, dnsmessage.Question{Name: name(service), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET}, func(m dnsmessage.Message) bool {
		var f Found
		for _, r := range slices.Concat(m.Answers, m.Additionals) {
			switch b := r.Body.(type) {
			case *dnsmessage.SRVResource:
				f.Name = strings.TrimSuffix(b.Target.String(), ".")
				f.Addr = netip.AddrPortFrom(address(m, b.Target.String()), b.Port)
			case *dnsmessage.TXTResource:
				for _, s := range b.TXT {
					if ca, ok := strings.CutPrefix(s, "ca="); ok {
						f.CA = ca
					}
				}
			}
		}
		known := slices.ContainsFunc(out, func(o Found) bool { return o.Name == f.Name })
		if IsHubName(f.Name) && f.Name == HubName(f.CA) && f.Addr.Addr().IsValid() && !known {
			out = append(out, f)
		}
		return false
	})
	return out, err
}

func address(m dnsmessage.Message, host string) netip.Addr {
	for _, r := range slices.Concat(m.Answers, m.Additionals) {
		if a, ok := r.Body.(*dnsmessage.AResource); ok && strings.EqualFold(r.Header.Name.String(), host) {
			return netip.AddrFrom4(a.A)
		}
	}
	return netip.Addr{}
}

// ask sends q to every network and hands each answer to got until that returns true or ctx ends.
func ask(ctx context.Context, q dnsmessage.Question, got func(dnsmessage.Message) bool) error {
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.SetReadDeadline(time.Unix(1, 0)) })
	defer stop()
	packet, err := (&dnsmessage.Message{Header: dnsmessage.Header{ID: 1}, Questions: []dnsmessage.Question{q}}).Pack()
	if err != nil {
		return err
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		for i := 0; ; i++ {
			send(conn, packet)
			if i == len(askAgain) {
				return
			}
			select {
			case <-done:
				return
			case <-time.After(askAgain[i]):
			}
		}
	}()
	buf := make([]byte, 9000)
	for {
		n, _, err := conn.ReadFromUDPAddrPort(buf)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		var m dnsmessage.Message
		if m.Unpack(buf[:n]) == nil && m.Response && got(m) {
			return nil
		}
	}
}

func send(conn *net.UDPConn, packet []byte) {
	if !group.IP.IsMulticast() {
		_, _ = conn.WriteToUDP(packet, group)
		return
	}
	pc := ipv4.NewPacketConn(conn)
	for _, i := range interfaces() {
		if pc.SetMulticastInterface(&i) == nil {
			_, _ = conn.WriteToUDP(packet, group)
		}
	}
}
