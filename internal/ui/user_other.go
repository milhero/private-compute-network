//go:build !linux

package ui

import "net/netip"

// otherUser is for Linux. On Windows other users do not see command lines, and on a Mac the address is
// not in one.
func otherUser(client, server netip.AddrPort) bool { return false }
