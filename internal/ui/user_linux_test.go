package ui

import (
	"net"
	"net/netip"
	"os"
	"strings"
	"syscall"
	"testing"
)

func TestOwnerOfAConnection(t *testing.T) {
	const table = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 1 1 0 100 0 0 10 0
   1: 0100007F:1F90 0100007F:C350 01 00000000:00000000 00:00000000 00000000  1000        0 2 1 0 20 4 30 10 -1
   2: 0100007F:C350 0100007F:1F90 01 00000000:00000000 00:00000000 00000000  1001        0 3 1 0 20 4 30 10 -1
   3: 0000000000000000FFFF00000100007F:C351 0000000000000000FFFF00000100007F:1F90 01 00000000:00000000 00:00000000 00000000  1002        0 4 1 0 20 4 30 10 -1
   4: 0100007F:C352 0100007F:1F90 06 00000000:00000000 03:00000000 00000000     0        0 0 3 0
`
	server := netip.MustParseAddrPort("127.0.0.1:8080")
	for client, want := range map[string]int{"127.0.0.1:50000": 1001, "127.0.0.1:50001": 1002, "127.0.0.1:50002": nobody, "127.0.0.1:50003": 0} {
		uid, ok := find(strings.NewReader(table), netip.MustParseAddrPort(client), server)
		if uid != want || ok != (client != "127.0.0.1:50003") {
			t.Errorf("%s: %d, want %d", client, uid, want)
		}
	}
}

func TestOwnConnection(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	server := l.Addr().(*net.TCPAddr).AddrPort()

	check := func(t *testing.T) {
		c, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		client := c.RemoteAddr().(*net.TCPAddr).AddrPort()
		if uid, ok := owner(client, server); !ok || uid != os.Getuid() {
			t.Fatal(client, uid, ok)
		}
		if otherUser(client, server) {
			t.Fatal("took this user for another one")
		}
	}
	t.Run("IPv4", func(t *testing.T) {
		c, err := net.Dial("tcp", server.String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		check(t)
	})
	t.Run("IPv6 socket", func(t *testing.T) {
		s, err := syscall.Socket(syscall.AF_INET6, syscall.SOCK_STREAM, 0)
		if err != nil {
			t.Skip(err)
		}
		defer syscall.Close(s)
		to := &syscall.SockaddrInet6{Port: int(server.Port()), Addr: netip.MustParseAddr("::ffff:127.0.0.1").As16()}
		if err := syscall.Connect(s, to); err != nil {
			t.Skip(err)
		}
		check(t)
	})
	if !inWindows() && !otherUser(netip.MustParseAddrPort("127.0.0.1:1"), server) {
		t.Fatal("let in a client nobody knows")
	}
}
