package lan

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/ipv4"
)

const (
	// answerTTL is how long others may remember an answer.
	answerTTL = 120
	// directTTL is for askers that are no mDNS responders themselves (RFC 6762, 6.7).
	directTTL = 10
)

// rejoinEvery is how often the hub looks for networks it joined or changed.
var rejoinEvery = 15 * time.Second

// Announcer answers questions for the hub on every network this machine is on.
type Announcer struct {
	Name string // see HubName
	Port uint16
	CA   string // fingerprint
	Log  *slog.Logger
}

// Run answers until ctx ends. Without a network it waits for one.
func (a *Announcer) Run(ctx context.Context) {
	last := ""
	for {
		err := a.serve(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil && err.Error() != last {
			last = err.Error()
			a.Log.Warn("devices cannot find this hub by name for now", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(rejoinEvery):
		}
	}
}

func (a *Announcer) serve(ctx context.Context) error {
	conn, err := listen()
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	defer conn.Close()
	pc := ipv4.NewPacketConn(conn)
	if group.IP.IsMulticast() {
		// Go turns this off. Then a program on the hub's own machine gets no answer on Windows.
		_ = pc.SetMulticastLoopback(true)
		done := make(chan struct{})
		defer close(done)
		go joinAll(pc, done)
	}
	a.Log.Info("devices on this network find the hub by name", "name", a.Name)
	buf := make([]byte, 9000)
	for {
		n, src, err := conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			return err
		}
		q, ok := a.read(buf[:n])
		if !ok {
			continue
		}
		src = netip.AddrPortFrom(src.Addr().Unmap(), src.Port())
		ifi, local, ok := onLink(src.Addr())
		if !ok {
			continue
		}
		reply, toGroup, err := a.reply(q, src.Port(), local)
		if err != nil {
			a.Log.Warn("answer a name question", "err", err)
			continue
		}
		if toGroup {
			if pc.SetMulticastInterface(&ifi) == nil {
				_, _ = conn.WriteToUDP(reply, group)
			}
			continue
		}
		_, _ = conn.WriteToUDPAddrPort(reply, src)
	}
}

func listen() (*net.UDPConn, error) {
	if !group.IP.IsMulticast() {
		return net.ListenUDP("udp4", group)
	}
	return net.ListenMulticastUDP("udp4", nil, group)
}

// joinAll listens on every network, also on those that appear later: a laptop changes them all the time.
func joinAll(pc *ipv4.PacketConn, done <-chan struct{}) {
	joined := map[int]string{}
	t := time.NewTicker(rejoinEvery)
	defer t.Stop()
	for {
		seen := map[int]string{}
		for _, i := range interfaces() {
			addrs := fmt.Sprint(addresses(i))
			seen[i.Index] = addrs
			if joined[i.Index] == addrs {
				continue
			}
			_ = pc.LeaveGroup(&i, group)
			_ = pc.JoinGroup(&i, group)
		}
		joined = seen
		select {
		case <-done:
			return
		case <-t.C:
		}
	}
}

// question is what an asker wants to know about this hub.
type question struct {
	id     uint16
	asked  []dnsmessage.Question
	direct bool // every question asks for a direct answer
}

// read returns the questions in packet that are about this hub.
func (a *Announcer) read(packet []byte) (question, bool) {
	var p dnsmessage.Parser
	h, err := p.Start(packet)
	if err != nil || h.Response || h.OpCode != 0 {
		return question{}, false
	}
	all, err := p.AllQuestions()
	if err != nil {
		return question{}, false
	}
	q := question{id: h.ID, direct: true}
	for _, one := range all {
		if class := one.Class &^ unicastBit; class != dnsmessage.ClassINET && class != dnsmessage.ClassANY {
			continue
		}
		if len(a.records(one, netip.IPv4Unspecified(), 0, 0)) == 0 {
			continue
		}
		q.asked = append(q.asked, one)
		q.direct = q.direct && one.Class&unicastBit != 0
	}
	return q, len(q.asked) > 0
}

// reply builds the answer for an asker on the network where this machine has the address local. An
// asker on another port than 5353 is no mDNS responder and gets a plain DNS answer.
func (a *Announcer) reply(q question, port uint16, local netip.Addr) (packet []byte, toGroup bool, err error) {
	plain := int(port) != 5353
	m := dnsmessage.Message{Header: dnsmessage.Header{Response: true, Authoritative: true}}
	ttl, unique := uint32(answerTTL), dnsmessage.Class(unicastBit)
	if plain {
		m.ID, m.Questions = q.id, q.asked
		ttl, unique = directTTL, 0
	}
	for _, one := range q.asked {
		m.Answers = append(m.Answers, a.records(one, local, ttl, unique)...)
		if one.Type == dnsmessage.TypePTR {
			for _, t := range []dnsmessage.Type{dnsmessage.TypeSRV, dnsmessage.TypeTXT} {
				m.Additionals = append(m.Additionals, a.records(dnsmessage.Question{Name: name(a.instance()), Type: t}, local, ttl, unique)...)
			}
		}
		if one.Type == dnsmessage.TypePTR || one.Type == dnsmessage.TypeSRV {
			m.Additionals = append(m.Additionals, a.records(dnsmessage.Question{Name: name(a.Name + "."), Type: dnsmessage.TypeA}, local, ttl, unique)...)
		}
	}
	packet, err = m.Pack()
	return packet, !plain && !q.direct, err
}

func (a *Announcer) instance() string { return strings.TrimSuffix(a.Name, suffix) + "." + service }

// records answers one question; nil when it is not about this hub.
func (a *Announcer) records(q dnsmessage.Question, local netip.Addr, ttl uint32, unique dnsmessage.Class) []dnsmessage.Resource {
	is := func(s string, t dnsmessage.Type) bool {
		return strings.EqualFold(q.Name.String(), s) && (q.Type == t || q.Type == dnsmessage.TypeALL)
	}
	one := func(t dnsmessage.Type, class dnsmessage.Class, body dnsmessage.ResourceBody) dnsmessage.Resource {
		return dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: q.Name, Type: t, Class: class, TTL: ttl}, Body: body}
	}
	var out []dnsmessage.Resource
	if is(a.Name+".", dnsmessage.TypeA) {
		out = append(out, one(dnsmessage.TypeA, dnsmessage.ClassINET|unique, &dnsmessage.AResource{A: local.As4()}))
	}
	if is(service, dnsmessage.TypePTR) {
		out = append(out, one(dnsmessage.TypePTR, dnsmessage.ClassINET, &dnsmessage.PTRResource{PTR: name(a.instance())}))
	}
	if is(a.instance(), dnsmessage.TypeSRV) {
		out = append(out, one(dnsmessage.TypeSRV, dnsmessage.ClassINET|unique, &dnsmessage.SRVResource{Port: a.Port, Target: name(a.Name + ".")}))
	}
	if is(a.instance(), dnsmessage.TypeTXT) {
		out = append(out, one(dnsmessage.TypeTXT, dnsmessage.ClassINET|unique, &dnsmessage.TXTResource{TXT: []string{"ca=" + a.CA}}))
	}
	return out
}
