// Package wol wakes devices with Wake-on-LAN magic packets.
package wol

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/milhero/private-compute-network/hub/store"
)

// ErrNotWakeable means no MAC address is set for the device.
var ErrNotWakeable = errors.New("no Wake-on-LAN address set for this device")

// DefaultBroadcast is used when a device has no broadcast address set.
const DefaultBroadcast = "255.255.255.255"

// Packet builds the magic packet for a MAC address: six 0xFF bytes, then the address 16 times.
func Packet(mac string) ([]byte, error) {
	hw, err := ParseMAC(mac)
	if err != nil {
		return nil, err
	}
	p := make([]byte, 0, 102)
	for range 6 {
		p = append(p, 0xff)
	}
	for range 16 {
		p = append(p, hw...)
	}
	return p, nil
}

// ParseMAC accepts a 48-bit MAC address in the usual notations.
func ParseMAC(mac string) (net.HardwareAddr, error) {
	hw, err := net.ParseMAC(strings.TrimSpace(mac))
	if err != nil || len(hw) != 6 {
		return nil, fmt.Errorf("invalid MAC address %q", mac)
	}
	return hw, nil
}

// CheckBroadcast accepts an IPv4 address with an optional port.
func CheckBroadcast(addr string) error {
	host := addr
	if h, _, err := net.SplitHostPort(addr); err == nil {
		host = h
	}
	if ip := net.ParseIP(host); ip == nil || ip.To4() == nil {
		return fmt.Errorf("broadcast must be an IPv4 address, e.g. 192.168.1.255")
	}
	return nil
}

// Send sends the magic packet to the broadcast address (port 9 unless given).
func Send(mac, broadcast string) error {
	p, err := Packet(mac)
	if err != nil {
		return err
	}
	if broadcast == "" {
		broadcast = DefaultBroadcast
	}
	if _, _, err := net.SplitHostPort(broadcast); err != nil {
		broadcast = net.JoinHostPort(broadcast, "9")
	}
	to, err := net.ResolveUDPAddr("udp4", broadcast)
	if err != nil {
		return err
	}
	// Sending to a broadcast address needs SO_BROADCAST on the socket.
	lc := net.ListenConfig{Control: allowBroadcast}
	conn, err := lc.ListenPacket(context.Background(), "udp4", ":0")
	if err != nil {
		return err
	}
	defer conn.Close()
	_, err = conn.WriteTo(p, to)
	return err
}

// Waker wakes devices registered in the store.
type Waker struct {
	Store *store.Store
	// Send transmits the packet; tests replace it.
	Send func(mac, broadcast string) error
}

// Wake sends the wake signal and records that the hub woke the device.
func (w *Waker) Wake(name string) error {
	t, ok, err := w.Store.WakeTarget(name)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotWakeable
	}
	send := w.Send
	if send == nil {
		send = Send
	}
	if err := send(t.MAC, t.Broadcast); err != nil {
		return fmt.Errorf("send wake signal: %w", err)
	}
	return w.Store.MarkWoken(name)
}
