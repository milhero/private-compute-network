package lan

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/internal/config"
)

// askWindows is for WSL2, where multicast ends at Windows. It hands got the address of Windows itself,
// because the hub may run there, and then those that Windows finds for host.
func askWindows(ctx context.Context, host string, got func(netip.Addr)) {
	table, _ := os.ReadFile("/proc/net/route")
	if a := gateway(string(table)); a.IsValid() {
		got(a)
	}
	if !IsHubName(host) {
		return // it becomes part of a command
	}
	c := exec.CommandContext(ctx, config.WindowsPowerShell, "-NoProfile", "-NonInteractive", "-Command",
		"(Resolve-DnsName -Name "+host+" -Type A -ErrorAction SilentlyContinue).IPAddress")
	c.WaitDelay = time.Second
	out, _ := c.Output()
	for _, f := range strings.Fields(string(out)) {
		if a, err := netip.ParseAddr(f); err == nil {
			got(a)
		}
	}
}

// gateway is the default gateway in the text of /proc/net/route.
func gateway(table string) netip.Addr {
	for line := range strings.Lines(table) {
		f := strings.Fields(line)
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		if b, err := hex.DecodeString(f[2]); err == nil && len(b) == 4 {
			var a [4]byte
			binary.LittleEndian.PutUint32(a[:], binary.BigEndian.Uint32(b))
			return netip.AddrFrom4(a)
		}
	}
	return netip.Addr{}
}
