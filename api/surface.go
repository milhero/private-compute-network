package api

import "time"

// SurfaceReport is the hub's latest check of what can be reached from the internet: open TCP
// ports per address, compared with the ports that are meant to be open, plus the enrolled devices.
type SurfaceReport struct {
	Checked time.Time       `json:"checked,omitzero"`
	Next    time.Time       `json:"next,omitzero"`
	Running bool            `json:"running,omitempty"`
	Targets []SurfaceTarget `json:"targets"`
	Devices []string        `json:"devices"`
	// Changes since the previous check, in words; empty when nothing changed.
	Changes []string `json:"changes,omitempty"`
	// Unexpected counts open ports that are not meant to be open, over all addresses.
	Unexpected int `json:"unexpected"`
}

// SurfaceTarget is one configured place, checked from the hub or from a device outside.
type SurfaceTarget struct {
	Name      string           `json:"name"`
	From      string           `json:"from"`
	Expect    []int            `json:"expect"`
	Addresses []SurfaceAddress `json:"addresses"`
	Error     string           `json:"error,omitempty"`
	// Skipped lists addresses the name resolved to that are not reachable from the internet;
	// they are left alone instead of scanning a private network.
	Skipped []string `json:"skipped,omitempty"`
}

// SurfaceAddress is one address of a target.
type SurfaceAddress struct {
	IP         string `json:"ip"`
	Open       []int  `json:"open"`
	Unexpected []int  `json:"unexpected,omitempty"`
	Missing    []int  `json:"missing,omitempty"`
	// Error says why the address was not checked, e.g. no IPv6 route from the checking side.
	Error string `json:"error,omitempty"`
}

// ProbeRequest asks an agent to check ports of public addresses from where it stands. It travels
// in the heartbeat response; the agent answers with a ProbeResult.
type ProbeRequest struct {
	ID        string   `json:"id"`
	Addresses []string `json:"addresses"`
	Ports     string   `json:"ports"`
	Timeout   Duration `json:"timeout"`
	Parallel  int      `json:"parallel"`
}

// ProbeResult is an agent's answer: open ports per address, or why it did not check.
type ProbeResult struct {
	Open map[string][]int `json:"open"`
	// NoRoute lists addresses the agent has no route to; they were not checked.
	NoRoute []string `json:"no_route,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// MaxProbeAddresses bounds the addresses of one probe.
const MaxProbeAddresses = 16

// EventSurface is pushed after every check.
const EventSurface = "surface.updated"
