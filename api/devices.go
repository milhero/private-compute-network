package api

import (
	"slices"
	"time"
)

// DeviceColors is the palette for devices, in the order new devices get them.
var DeviceColors = []string{"blue", "purple", "teal", "green", "orange", "pink", "indigo", "yellow"}

// ValidColor reports whether c is in the device palette.
func ValidColor(c string) bool { return slices.Contains(DeviceColors, c) }

// Appearance changes how the apps show a device.
type Appearance struct {
	Color string `json:"color"`
}

// LoadPoint is the mean load of a device over one minute that starts at At.
type LoadPoint struct {
	At         time.Time `json:"at"`
	CPUPercent float64   `json:"cpu_percent"`
	// BusiestPercent is the mean of the busier part at each moment, see Load.Busiest.
	BusiestPercent float64 `json:"busiest_percent"`
}

// LoadHistory is the recent load per device; a minute without heartbeats has no point.
type LoadHistory struct {
	Minutes int                    `json:"minutes"`
	Devices map[string][]LoadPoint `json:"devices"`
}
