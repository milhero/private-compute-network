//go:build !linux && !darwin

package daemon

import (
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/fsutil"
)

// LoadProbe measures only free disk space on this system; the hub schedules by limits alone.
type LoadProbe struct {
	Dir string
}

// Read returns the free disk space.
func (p *LoadProbe) Read() api.Load {
	var l api.Load
	if free, ok := fsutil.DiskFree(p.Dir); ok {
		l.DiskFree = api.Bytes(free)
	}
	return l
}
