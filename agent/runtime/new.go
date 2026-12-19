package runtime

import (
	"fmt"
	"net/netip"

	"github.com/milhero/private-compute-network/internal/config"
)

// New returns the engine named in the agent settings. tempDir must be private to the agent.
func New(cfg config.Agent, tempDir string) (Runtime, error) {
	pool, err := netip.ParsePrefix(cfg.NetworkPool)
	if err != nil {
		return nil, fmt.Errorf("network_pool: %w", err)
	}
	switch cfg.Runtime {
	case "docker", "":
		return NewDocker(pool), nil
	case "apple":
		pool6, err := netip.ParsePrefix(cfg.NetworkPoolV6)
		if err != nil {
			return nil, fmt.Errorf("network_pool_v6: %w", err)
		}
		a := NewApple(pool, pool6, tempDir)
		a.FirewallState = cfg.FirewallState
		a.GateImage = cfg.ProbeImage
		return a, nil
	}
	return nil, fmt.Errorf("unknown runtime %q", cfg.Runtime)
}
