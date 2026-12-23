package ui

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

// otherUser reports whether the program at client belongs to somebody else who is logged in here. Other
// users see the command line of the browser, and with it the key, for as long as it takes to start.
//
// Root may ask, since it can read everything anyway. So may a client that Linux does not know inside of
// Windows, where the browser is that of Windows; anywhere else it is turned away.
func otherUser(client, server netip.AddrPort) bool {
	uid, ok := owner(client, server)
	if !ok {
		return !inWindows()
	}
	return uid != 0 && uid != os.Getuid()
}

func inWindows() bool {
	b, err := os.ReadFile("/proc/sys/kernel/osrelease")
	return err == nil && strings.Contains(strings.ToLower(string(b)), "microsoft")
}

// nobody stands for the user of a connection that is known but no longer says whose it is.
const nobody = -1

// owner finds the user of a connection's client. An IPv6 socket can reach an IPv4 address too, and is
// then in the other table.
func owner(client, server netip.AddrPort) (uid int, ok bool) {
	for _, table := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		f, err := os.Open(table)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nobody, true
		}
		uid, ok = find(f, client, server)
		f.Close()
		if ok {
			return uid, true
		}
	}
	return 0, false
}

func find(table io.Reader, client, server netip.AddrPort) (uid int, ok bool) {
	const open = "01"
	for lines := bufio.NewScanner(table); lines.Scan(); {
		f := strings.Fields(lines.Text())
		if len(f) > 7 && isAddr(f[1], client) && isAddr(f[2], server) {
			// Linux writes root for a connection that is closed on both sides.
			if uid, err := strconv.Atoi(f[7]); err == nil && f[3] == open {
				return uid, true
			}
			return nobody, true
		}
	}
	return 0, false
}

// isAddr compares with the way the tables write an address: words in the order of this machine, one for
// IPv4 and four for IPv6.
func isAddr(field string, a netip.AddrPort) bool {
	ip := a.Addr().As16()
	var words string
	for i := 0; i < len(ip); i += 4 {
		words += fmt.Sprintf("%08X", binary.NativeEndian.Uint32(ip[i:]))
	}
	port := fmt.Sprintf(":%04X", a.Port())
	return field == words+port || a.Addr().Unmap().Is4() && field == words[24:]+port
}
