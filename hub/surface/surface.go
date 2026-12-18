// Package surface checks from the outside which TCP ports of the home connection and the server
// can be reached, compares them with the ports that are meant to be open and reports changes.
// The hub checks targets it can reach as an outsider (the server, from home); for the home
// connection it asks an agent outside (the server) to check, if that agent allows it.
package surface

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/portscan"
)

// Config is the surface section of hub.yml.
type Config struct {
	// Every is the time between checks; 0 turns the checks off.
	Every    api.Duration `yaml:"every"`
	Ports    string       `yaml:"ports"`
	Timeout  api.Duration `yaml:"timeout"`
	Parallel int          `yaml:"parallel"`
	Targets  []Target     `yaml:"targets"`
}

// Target is a place to check.
type Target struct {
	Name string `yaml:"name"`
	// Hosts are names or addresses; names resolve to all their IPv4 and IPv6 addresses at each check.
	Hosts []string `yaml:"hosts"`
	// From names the device whose agent checks; empty means the hub itself.
	From string `yaml:"from"`
	// Expect lists the ports that are meant to be open.
	Expect []int `yaml:"expect"`
}

// Defaults fills in what hub.yml leaves out.
func (c *Config) Defaults() {
	if c.Every == 0 && len(c.Targets) > 0 {
		c.Every = api.Duration(6 * time.Hour)
	}
	if c.Ports == "" {
		c.Ports = portscan.DefaultPorts
	}
	if c.Timeout == 0 {
		c.Timeout = api.Duration(portscan.DefaultTimeout)
	}
	if c.Parallel == 0 {
		c.Parallel = portscan.DefaultParallel
	}
}

// Validate checks the section.
func (c Config) Validate() error {
	if _, err := portscan.ParsePorts(c.Ports); err != nil {
		return fmt.Errorf("surface.ports: %w", err)
	}
	if c.Every != 0 && c.Every.D() < 10*time.Minute {
		return errors.New("surface.every must be at least 10m")
	}
	if c.Timeout.D() < 100*time.Millisecond || c.Timeout.D() > 10*time.Second {
		return errors.New("surface.timeout must be between 100ms and 10s")
	}
	if c.Parallel < 1 || c.Parallel > portscan.MaxParallel {
		return fmt.Errorf("surface.parallel must be between 1 and %d", portscan.MaxParallel)
	}
	seen := map[string]bool{}
	for _, t := range c.Targets {
		switch {
		case !api.ValidName(t.Name):
			return fmt.Errorf("surface target %q: invalid name", t.Name)
		case seen[t.Name]:
			return fmt.Errorf("surface target %q twice", t.Name)
		case len(t.Hosts) == 0:
			return fmt.Errorf("surface target %q: no hosts", t.Name)
		case t.From != "" && !api.ValidName(t.From):
			return fmt.Errorf("surface target %q: invalid device %q", t.Name, t.From)
		}
		for _, p := range t.Expect {
			if p < 1 || p > 65535 {
				return fmt.Errorf("surface target %q: port %d outside 1-65535", t.Name, p)
			}
		}
		seen[t.Name] = true
	}
	return nil
}

// FirstCheck is how long after the start the first check runs.
const FirstCheck = 2 * time.Minute

// Monitor runs the checks and hands probes to agents.
type Monitor struct {
	Cfg Config
	// Devices lists the enrolled devices; Online tells whether one is reachable now.
	Devices func() ([]api.Device, error)
	// Save keeps a finished report; Notify passes it on (events, audit).
	Save    func(api.SurfaceReport) error
	Notify  func(api.SurfaceReport)
	Resolve func(ctx context.Context, host string) ([]netip.Addr, error)
	Dial    portscan.Dial
	// Route tells whether the hub can reach an address at all; tests replace it.
	Route func(netip.Addr) bool
	// Public tells whether an address may be scanned: only addresses reachable from the
	// internet are, so a name that resolves into a private network is not scanned there.
	Public func(netip.Addr) bool
	Log    *slog.Logger
	Now    func() time.Time

	mu      sync.Mutex
	report  api.SurfaceReport
	running bool
	probes  map[string]*pending
	// busy holds a device while a check runs through it; targets checked from the same device
	// take turns, since a device has one check request at a time.
	busy    map[string]chan struct{}
	trigger chan struct{}
}

// TriggerGap is how soon after a check another one may be asked for; scheduled checks are not
// held back by it.
var TriggerGap = time.Minute

type pending struct {
	req    api.ProbeRequest
	result chan api.ProbeResult
}

// New prepares a monitor starting from the last stored report.
func New(cfg Config, last api.SurfaceReport, log *slog.Logger) *Monitor {
	return &Monitor{
		Cfg: cfg, Log: log, Now: time.Now, report: last, Route: portscan.HasRoute, Public: portscan.Public,
		Resolve: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
		probes: map[string]*pending{}, trigger: make(chan struct{}, 1),
	}
}

// Report returns the latest report.
func (m *Monitor) Report() api.SurfaceReport {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.report
	r.Running = m.running
	if r.Targets == nil {
		r.Targets = []api.SurfaceTarget{}
	}
	if r.Devices == nil {
		r.Devices = []string{}
	}
	return r
}

// Trigger asks for a check now; it returns false when one is already running or none is set up.
func (m *Monitor) Trigger() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.running || len(m.Cfg.Targets) == 0 {
		return false
	}
	if !m.report.Checked.IsZero() && m.Now().Sub(m.report.Checked) < TriggerGap {
		return false
	}
	select {
	case m.trigger <- struct{}{}:
	default:
	}
	return true
}

// Run checks at start (after FirstCheck), every Cfg.Every and on Trigger, until ctx ends.
func (m *Monitor) Run(ctx context.Context) {
	if len(m.Cfg.Targets) == 0 {
		return
	}
	wait := FirstCheck
	if !m.report.Checked.IsZero() && m.Cfg.Every > 0 {
		wait = max(FirstCheck, time.Until(m.report.Checked.Add(m.Cfg.Every.D())))
	}
	if m.Cfg.Every == 0 {
		wait = 365 * 24 * time.Hour
	}
	m.setNext(m.Now().Add(wait))
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-m.trigger:
			timer.Stop()
		}
		m.Check(ctx)
		next := 365 * 24 * time.Hour
		if m.Cfg.Every > 0 {
			next = m.Cfg.Every.D()
		}
		m.setNext(m.Now().Add(next))
		timer.Reset(next)
	}
}

func (m *Monitor) setNext(t time.Time) {
	m.mu.Lock()
	if m.Cfg.Every > 0 {
		m.report.Next = t.UTC()
	}
	m.mu.Unlock()
}

// Check runs one check of all targets side by side and returns the new report.
func (m *Monitor) Check(ctx context.Context) api.SurfaceReport {
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return m.Report()
	}
	m.running = true
	prev := m.report
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.running = false
		m.mu.Unlock()
	}()

	ports, _ := portscan.ParsePorts(m.Cfg.Ports)
	rep := api.SurfaceReport{Targets: make([]api.SurfaceTarget, len(m.Cfg.Targets)), Next: prev.Next}
	var wg sync.WaitGroup
	for i, t := range m.Cfg.Targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rep.Targets[i] = m.checkTarget(ctx, t, ports)
		}()
	}
	wg.Wait()
	rep.Checked = m.Now().UTC().Truncate(time.Second)
	if m.Devices != nil {
		if ds, err := m.Devices(); err == nil {
			rep.Devices = []string{}
			for _, d := range ds {
				rep.Devices = append(rep.Devices, d.Name)
			}
			slices.Sort(rep.Devices)
		}
	}
	for _, t := range rep.Targets {
		for _, a := range t.Addresses {
			rep.Unexpected += len(a.Unexpected)
		}
	}
	rep.Changes = Diff(prev, rep)
	if ctx.Err() != nil {
		return rep
	}
	m.mu.Lock()
	m.report = rep
	m.mu.Unlock()
	if m.Save != nil {
		if err := m.Save(rep); err != nil {
			m.Log.Error("save surface report", "err", err)
		}
	}
	if m.Notify != nil {
		m.Notify(rep)
	}
	return rep
}

func (m *Monitor) checkTarget(ctx context.Context, t Target, ports []int) api.SurfaceTarget {
	out := api.SurfaceTarget{Name: t.Name, From: t.From, Expect: slices.Sorted(slices.Values(t.Expect)), Addresses: []api.SurfaceAddress{}}
	if out.From == "" {
		out.From = "hub"
	}
	var addrs []netip.Addr
	var failed []string
	for _, h := range t.Hosts {
		if a, err := netip.ParseAddr(h); err == nil {
			addrs = append(addrs, a.Unmap())
			continue
		}
		rctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		found, err := m.Resolve(rctx, h)
		cancel()
		if err != nil {
			failed = append(failed, h)
			continue
		}
		for _, a := range found {
			addrs = append(addrs, a.Unmap())
		}
	}
	slices.SortFunc(addrs, func(a, b netip.Addr) int { return a.Compare(b) })
	addrs = slices.Compact(addrs)
	addrs = slices.DeleteFunc(addrs, func(a netip.Addr) bool {
		if m.Public(a) {
			return false
		}
		out.Skipped = append(out.Skipped, a.String())
		return true
	})
	if len(failed) > 0 {
		out.Error = "cannot resolve " + strings.Join(failed, ", ")
	}
	if len(addrs) == 0 {
		return out
	}
	var open map[netip.Addr][]int
	noRoute := map[netip.Addr]bool{}
	if t.From == "" {
		var reachable []netip.Addr
		for _, a := range addrs {
			if m.Route(a) {
				reachable = append(reachable, a)
			} else {
				noRoute[a] = true
			}
		}
		open = portscan.Scan(ctx, reachable, ports, m.Cfg.Timeout.D(), m.Cfg.Parallel, m.Dial)
	} else {
		var err error
		if open, noRoute, err = m.probe(ctx, t.From, addrs, len(ports)); err != nil {
			out.Error = joinErr(out.Error, err.Error())
			return out
		}
	}
	for _, fam := range []string{"IPv4", "IPv6"} {
		for a := range noRoute {
			if family(a.String()) == fam {
				out.Error = joinErr(out.Error, fmt.Sprintf("%s: no route from %s", fam, out.From))
				break
			}
		}
	}
	for _, a := range addrs {
		if noRoute[a] {
			out.Addresses = append(out.Addresses, api.SurfaceAddress{IP: a.String(), Open: []int{}, Error: "no route from " + out.From})
			continue
		}
		o := open[a]
		if o == nil {
			o = []int{}
		}
		sa := api.SurfaceAddress{IP: a.String(), Open: o}
		for _, p := range o {
			if !slices.Contains(t.Expect, p) {
				sa.Unexpected = append(sa.Unexpected, p)
			}
		}
		for _, p := range out.Expect {
			if !slices.Contains(o, p) {
				sa.Missing = append(sa.Missing, p)
			}
		}
		out.Addresses = append(out.Addresses, sa)
	}
	return out
}

// probe hands the check to the agent of device and waits for its answer. It gives up when the
// device is not online or does not answer in time.
func (m *Monitor) probe(ctx context.Context, device string, addrs []netip.Addr, nports int) (map[netip.Addr][]int, map[netip.Addr]bool, error) {
	if len(addrs) > api.MaxProbeAddresses {
		return nil, nil, fmt.Errorf("more than %d addresses", api.MaxProbeAddresses)
	}
	if m.Devices != nil {
		ds, err := m.Devices()
		if err != nil {
			return nil, nil, err
		}
		i := slices.IndexFunc(ds, func(d api.Device) bool { return d.Name == device })
		if i < 0 {
			return nil, nil, fmt.Errorf("device %s is not enrolled", device)
		}
		if !ds[i].Online {
			return nil, nil, fmt.Errorf("device %s is offline", device)
		}
	}
	b := make([]byte, 8)
	rand.Read(b)
	req := api.ProbeRequest{ID: hex.EncodeToString(b), Ports: m.Cfg.Ports, Timeout: m.Cfg.Timeout, Parallel: m.Cfg.Parallel}
	for _, a := range addrs {
		req.Addresses = append(req.Addresses, a.String())
	}
	release, err := m.hold(ctx, device)
	if err != nil {
		return nil, nil, err
	}
	defer release()
	p := &pending{req: req, result: make(chan api.ProbeResult, 1)}
	m.mu.Lock()
	m.probes[device] = p
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		if m.probes[device] == p {
			delete(m.probes, device)
		}
		m.mu.Unlock()
	}()
	// Every filtered port costs the full timeout; leave twice the worst case plus room for the
	// heartbeat that carries the request.
	worst := time.Duration(len(addrs)*nports/max(m.Cfg.Parallel, 1)+1) * m.Cfg.Timeout.D()
	timer := time.NewTimer(2*worst + 3*time.Minute)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-timer.C:
		return nil, nil, fmt.Errorf("device %s did not answer in time", device)
	case r := <-p.result:
		if r.Error != "" {
			return nil, nil, fmt.Errorf("%s: %s", device, r.Error)
		}
		noRoute := map[netip.Addr]bool{}
		for _, s := range r.NoRoute {
			if a, err := netip.ParseAddr(s); err == nil && slices.Contains(addrs, a) {
				noRoute[a] = true
			}
		}
		open := map[netip.Addr][]int{}
		for s, ports := range r.Open {
			a, err := netip.ParseAddr(s)
			if err != nil || !slices.Contains(addrs, a) {
				continue
			}
			for _, port := range ports {
				if port >= 1 && port <= 65535 {
					open[a] = append(open[a], port)
				}
			}
			slices.Sort(open[a])
			open[a] = slices.Compact(open[a])
		}
		return open, noRoute, nil
	}
}

// hold waits until no other target is being checked through device and takes it.
func (m *Monitor) hold(ctx context.Context, device string) (func(), error) {
	for {
		m.mu.Lock()
		ch, taken := m.busy[device]
		if !taken {
			if m.busy == nil {
				m.busy = map[string]chan struct{}{}
			}
			ch = make(chan struct{})
			m.busy[device] = ch
			m.mu.Unlock()
			return func() {
				m.mu.Lock()
				delete(m.busy, device)
				m.mu.Unlock()
				close(ch)
			}, nil
		}
		m.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func joinErr(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}

// Probe returns the check waiting for device, if any. It is handed out with every heartbeat
// until the answer arrives; the agent ignores a request it is already working on.
func (m *Monitor) Probe(device string) *api.ProbeRequest {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if p := m.probes[device]; p != nil {
		r := p.req
		return &r
	}
	return nil
}

// ErrUnknownProbe is returned for an answer nobody waits for.
var ErrUnknownProbe = errors.New("no such probe for this device")

// Deliver takes an agent's answer.
func (m *Monitor) Deliver(device, id string, r api.ProbeResult) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.probes[device]
	if p == nil || p.req.ID != id {
		return ErrUnknownProbe
	}
	select {
	case p.result <- r:
	default:
	}
	return nil
}

// Diff describes in words what changed between two checks: ports that opened or closed per
// target and address family, checks that started or stopped failing, devices that joined or
// left. For the first check it lists the open ports that are not expected.
func Diff(prev, cur api.SurfaceReport) []string {
	var out []string
	if prev.Checked.IsZero() {
		for _, t := range cur.Targets {
			for _, fam := range []string{"IPv4", "IPv6"} {
				for _, p := range familyPorts(t, fam, true) {
					out = append(out, fmt.Sprintf("%s %s: port %d open, not expected", t.Name, fam, p))
				}
			}
		}
		return out
	}
	for _, t := range cur.Targets {
		i := slices.IndexFunc(prev.Targets, func(p api.SurfaceTarget) bool { return p.Name == t.Name })
		if i < 0 {
			for _, fam := range []string{"IPv4", "IPv6"} {
				for _, p := range familyPorts(t, fam, true) {
					out = append(out, fmt.Sprintf("%s %s: port %d open, not expected", t.Name, fam, p))
				}
			}
			continue
		}
		pt := prev.Targets[i]
		switch {
		case t.Error != "" && t.Error != pt.Error:
			out = append(out, fmt.Sprintf("%s: check failed: %s", t.Name, t.Error))
		case t.Error == "" && pt.Error != "":
			out = append(out, fmt.Sprintf("%s: check works again", t.Name))
		}
		if len(t.Addresses) == 0 || len(pt.Addresses) == 0 {
			continue
		}
		for _, fam := range []string{"IPv4", "IPv6"} {
			now, before := familyPorts(t, fam, false), familyPorts(pt, fam, false)
			if !hasFamily(t, fam) || !hasFamily(pt, fam) {
				continue
			}
			for _, p := range now {
				if !slices.Contains(before, p) {
					note := "not expected"
					if slices.Contains(t.Expect, p) {
						note = "expected"
					}
					out = append(out, fmt.Sprintf("%s %s: port %d now open (%s)", t.Name, fam, p, note))
				}
			}
			for _, p := range before {
				if !slices.Contains(now, p) {
					note := ""
					if slices.Contains(t.Expect, p) {
						note = " (expected open)"
					}
					out = append(out, fmt.Sprintf("%s %s: port %d now closed%s", t.Name, fam, p, note))
				}
			}
		}
	}
	if prev.Devices != nil && cur.Devices != nil {
		for _, d := range cur.Devices {
			if !slices.Contains(prev.Devices, d) {
				out = append(out, "device "+d+" enrolled")
			}
		}
		for _, d := range prev.Devices {
			if !slices.Contains(cur.Devices, d) {
				out = append(out, "device "+d+" removed")
			}
		}
	}
	return out
}

// hasFamily reports whether a target had a checked address of the family.
func hasFamily(t api.SurfaceTarget, fam string) bool {
	return slices.ContainsFunc(t.Addresses, func(a api.SurfaceAddress) bool { return a.Error == "" && family(a.IP) == fam })
}

// familyPorts joins the open ports of all addresses of one family, so a changed address (a new
// IPv4 from the provider) is no change by itself.
func familyPorts(t api.SurfaceTarget, fam string, unexpectedOnly bool) []int {
	var out []int
	for _, a := range t.Addresses {
		if a.Error != "" || family(a.IP) != fam {
			continue
		}
		if unexpectedOnly {
			out = append(out, a.Unexpected...)
		} else {
			out = append(out, a.Open...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func family(ip string) string {
	if a, err := netip.ParseAddr(ip); err == nil && a.Is6() && !a.Is4In6() {
		return "IPv6"
	}
	return "IPv4"
}
