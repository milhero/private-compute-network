package wol

import (
	"bytes"
	"net"
	"testing"
	"time"
)

func TestPacket(t *testing.T) {
	p, err := Packet("aa-bb-cc-dd-ee-ff")
	if err != nil || len(p) != 102 || !bytes.Equal(p[:6], bytes.Repeat([]byte{0xff}, 6)) || !bytes.Equal(p[96:], []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}) {
		t.Fatalf("%x %v", p, err)
	}
	for _, bad := range []string{"", "aa:bb:cc", "00:00:5e:10:00:00:00:01", "zz:bb:cc:dd:ee:ff"} {
		if _, err := Packet(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if CheckBroadcast("192.168.1.255") != nil || CheckBroadcast("10.0.0.255:7") != nil || CheckBroadcast("fe80::1") == nil || CheckBroadcast("pc.lan") == nil {
		t.Fatal("broadcast check")
	}
}

func TestSendReachesListener(t *testing.T) {
	ln, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Skip(err)
	}
	defer ln.Close()
	if err := Send("01:02:03:04:05:06", ln.LocalAddr().String()); err != nil {
		t.Fatal(err)
	}
	ln.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 200)
	n, _, err := ln.ReadFromUDP(buf)
	if err != nil || n != 102 || buf[6] != 1 {
		t.Fatalf("%d %v", n, err)
	}
}
