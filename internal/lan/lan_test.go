package lan

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const testCA = "sha256:1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809"

func TestHubName(t *testing.T) {
	if got := HubName(testCA); got != "pcn-1a2b3c4d.local" {
		t.Fatal(got)
	}
	for host, want := range map[string]bool{
		"pcn-1a2b3c4d.local":  true,
		"PCN-1A2B3C4D.local.": true,
		"pcn-1a2b3c4.local":   false,
		"pcn-1a2b3c4g.local":  false,
		"pcn-1a2b3c4d.home":   false,
		"hub.local":           false,
		"10.86.0.1":           false,
	} {
		if IsHubName(host) != want {
			t.Errorf("%s: want %v", host, want)
		}
	}
}

func announcer() *Announcer {
	return &Announcer{Name: HubName(testCA), Port: 7443, CA: testCA, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func packet(t *testing.T, qs ...dnsmessage.Question) []byte {
	t.Helper()
	b, err := (&dnsmessage.Message{Header: dnsmessage.Header{ID: 7}, Questions: qs}).Pack()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAnnouncerAnswersOnlyForItsHub(t *testing.T) {
	a := announcer()
	in := dnsmessage.Class(dnsmessage.ClassINET)
	host := dnsmessage.Question{Name: name("PCN-1a2b3c4d.local."), Type: dnsmessage.TypeA, Class: in}
	for _, q := range []dnsmessage.Question{
		{Name: name("printer.local."), Type: dnsmessage.TypeA, Class: in},
		{Name: name("pcn-1a2b3c4d.local."), Type: dnsmessage.TypeAAAA, Class: in},
		{Name: name("_ipp._tcp.local."), Type: dnsmessage.TypePTR, Class: in},
		{Name: host.Name, Type: host.Type, Class: dnsmessage.ClassCHAOS},
	} {
		if _, ok := a.read(packet(t, q)); ok {
			t.Errorf("answers %v", q)
		}
	}
	if _, ok := a.read([]byte("not DNS")); ok {
		t.Error("answers garbage")
	}
	q, ok := a.read(packet(t, host, dnsmessage.Question{Name: name("printer.local."), Type: dnsmessage.TypeA, Class: in}))
	if !ok || len(q.asked) != 1 {
		t.Fatalf("%v %+v", ok, q)
	}
	local := netip.MustParseAddr("192.168.1.20")
	for _, c := range []struct {
		port    uint16
		direct  bool
		toGroup bool
		id      uint16
		ttl     uint32
	}{
		{port: 50000, id: 7, ttl: directTTL},
		{port: 5353, toGroup: true, ttl: answerTTL},
		{port: 5353, direct: true, ttl: answerTTL},
	} {
		q.direct = c.direct
		b, toGroup, err := a.reply(q, c.port, local)
		var m dnsmessage.Message
		if err != nil || m.Unpack(b) != nil || len(m.Answers) != 1 {
			t.Fatalf("%v %+v", err, m)
		}
		if toGroup != c.toGroup || m.ID != c.id || m.Answers[0].Header.TTL != c.ttl || address(m, "pcn-1a2b3c4d.local.") != local {
			t.Errorf("%+v: to the group %v, %+v", c, toGroup, m)
		}
	}
}

// serve runs the announcer on a loopback port in place of the multicast group.
func serve(t *testing.T) {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	old := group
	group = c.LocalAddr().(*net.UDPAddr)
	c.Close()
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { announcer().Run(ctx); close(stopped) }()
	t.Cleanup(func() { cancel(); <-stopped; group = old })
}

func TestLookupAndBrowse(t *testing.T) {
	serve(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got := make(chan netip.Addr, maxAnswers)
	go Lookup(ctx, "pcn-1a2b3c4d.local", func(a netip.Addr) { got <- a })
	if a := <-got; a != netip.MustParseAddr("127.0.0.1") {
		t.Fatal(a)
	}
	cancel()
	short, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	found, err := Browse(short)
	if err != nil || len(found) != 1 || found[0] != (Found{Name: "pcn-1a2b3c4d.local", CA: testCA, Addr: netip.MustParseAddrPort("127.0.0.1:7443")}) {
		t.Fatalf("%+v %v", found, err)
	}
	short, cancel = context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := Lookup(short, "pcn-00000000.local", func(a netip.Addr) { t.Errorf("found a hub that is not there: %v", a) }); err != nil {
		t.Fatal(err)
	}
}
