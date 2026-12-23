// Package lan lets devices find the hub on the local network with multicast DNS (RFC 6762), so a hub
// on a laptop or desktop needs neither a fixed address nor a server. The hub's name comes from its
// certificate authority: it stays the same when the address changes, and a device accepts whoever
// answers to it only with a certificate of that authority.
package lan

import (
	"net"
	"net/netip"
	"net/url"
	"strings"

	"golang.org/x/net/dns/dnsmessage"
)

const (
	service = "_pcn._tcp.local."
	suffix  = ".local"
	prefix  = "pcn-"
	idLen   = 8
	// unicastBit asks for a direct answer in a question and marks a record as the only one of its
	// name and type in an answer.
	unicastBit = 1 << 15
)

// group is where mDNS questions and answers go; tests replace it.
var group = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

// HubName is the name of the hub whose certificate authority has that fingerprint (sha256:...).
func HubName(fingerprint string) string {
	id := strings.TrimPrefix(strings.ToLower(fingerprint), "sha256:")
	return prefix + id[:min(idLen, len(id))] + suffix
}

// IsHubURL reports whether a hub address has such a name, so that devices on its network find it alone.
func IsHubURL(hub string) bool {
	u, err := url.Parse(hub)
	return err == nil && IsHubName(u.Hostname())
}

// IsHubName reports whether host is a name made by HubName.
func IsHubName(host string) bool {
	id, ok := strings.CutSuffix(strings.TrimSuffix(strings.ToLower(host), "."), suffix)
	if !ok {
		return false
	}
	id, ok = strings.CutPrefix(id, prefix)
	return ok && len(id) == idLen && strings.Trim(id, "0123456789abcdef") == ""
}

// interfaces are the networks to use: up, able to multicast, with an IPv4 address.
func interfaces() []net.Interface {
	all, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []net.Interface
	for _, i := range all {
		if i.Flags&net.FlagUp != 0 && i.Flags&net.FlagMulticast != 0 && i.Flags&net.FlagLoopback == 0 && len(addresses(i)) > 0 {
			out = append(out, i)
		}
	}
	return out
}

func addresses(i net.Interface) []netip.Prefix {
	addrs, err := i.Addrs()
	if err != nil {
		return nil
	}
	var out []netip.Prefix
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() {
			out = append(out, p)
		}
	}
	return out
}

// onLink finds the network src is on and this machine's address there. Questions from anywhere else
// are not answered.
func onLink(src netip.Addr) (net.Interface, netip.Addr, bool) {
	all, err := net.Interfaces()
	if err != nil {
		return net.Interface{}, netip.Addr{}, false
	}
	for _, i := range all {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		for _, p := range addresses(i) {
			if p.Contains(src) {
				return i, p.Addr(), true
			}
		}
	}
	return net.Interface{}, netip.Addr{}, false
}

func name(s string) dnsmessage.Name { return dnsmessage.MustNewName(s) }
