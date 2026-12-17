package daemon

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/portscan"
)

// probeState remembers the probe in progress and the last ones answered, because the hub hands
// a request out with every heartbeat until its answer arrives.
type probeState struct {
	running string
	done    []string
}

// probe answers the hub's request to check open ports from here. It runs only where agent.yml
// allows it, only against public addresses, and one at a time.
func (a *Agent) probe(ctx context.Context, req api.ProbeRequest) {
	a.mu.Lock()
	if a.probes.running == req.ID || containsID(a.probes.done, req.ID) {
		a.mu.Unlock()
		return
	}
	if a.probes.running != "" {
		a.mu.Unlock()
		return
	}
	a.probes.running = req.ID
	a.mu.Unlock()

	go func() {
		res := a.runProbe(ctx, req)
		rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := a.Client.ProbeResult(rctx, req.ID, res)
		cancel()
		if err != nil && ctx.Err() == nil {
			a.Log.Warn("send probe result", "err", err)
		}
		a.mu.Lock()
		a.probes.running = ""
		a.probes.done = append(a.probes.done, req.ID)
		if len(a.probes.done) > 8 {
			a.probes.done = a.probes.done[1:]
		}
		a.mu.Unlock()
	}()
}

func (a *Agent) runProbe(ctx context.Context, req api.ProbeRequest) api.ProbeResult {
	if !a.Cfg.Probes {
		return api.ProbeResult{Error: "port checks are off on this device (probes: true in agent.yml turns them on)"}
	}
	addrs, ports, err := checkProbe(req)
	if err != nil {
		return api.ProbeResult{Error: err.Error()}
	}
	timeout := min(max(req.Timeout.D(), 100*time.Millisecond), 10*time.Second)
	parallel := min(max(req.Parallel, 1), portscan.MaxParallel)
	a.Log.Info("checking open ports for the hub", "addresses", len(addrs), "ports", len(ports))
	route := a.ProbeRoute
	if route == nil {
		route = portscan.HasRoute
	}
	res := api.ProbeResult{Open: map[string][]int{}}
	var reachable []netip.Addr
	for _, ad := range addrs {
		if route(ad) {
			reachable = append(reachable, ad)
		} else {
			res.NoRoute = append(res.NoRoute, ad.String())
		}
	}
	open := portscan.Scan(ctx, reachable, ports, timeout, parallel, a.ProbeDial)
	for _, ad := range reachable {
		res.Open[ad.String()] = append([]int{}, open[ad]...)
	}
	if ctx.Err() != nil {
		return api.ProbeResult{Error: "agent stopped during the check"}
	}
	return res
}

// checkProbe accepts only public addresses, so the hub cannot use this device to look around
// the network it stands in.
func checkProbe(req api.ProbeRequest) ([]netip.Addr, []int, error) {
	if len(req.Addresses) == 0 || len(req.Addresses) > api.MaxProbeAddresses {
		return nil, nil, fmt.Errorf("between 1 and %d addresses per check", api.MaxProbeAddresses)
	}
	var addrs []netip.Addr
	for _, s := range req.Addresses {
		ad, err := netip.ParseAddr(s)
		if err != nil {
			return nil, nil, fmt.Errorf("address %q: %w", s, err)
		}
		if !portscan.Public(ad) {
			return nil, nil, errors.New("only public addresses are checked, not " + s)
		}
		addrs = append(addrs, ad.Unmap())
	}
	ports, err := portscan.ParsePorts(req.Ports)
	return addrs, ports, err
}

func containsID(ids []string, id string) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}
