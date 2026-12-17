//go:build !linux

package daemon

import "github.com/milhero/private-compute-network/api"

// LoadProbe is not implemented on this system yet; the hub then schedules by limits alone.
type LoadProbe struct {
	Dir string
}

// Read returns an empty load.
func (p *LoadProbe) Read() api.Load { return api.Load{} }
