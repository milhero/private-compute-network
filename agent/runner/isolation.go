package runner

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/agent/runtime"
)

// probeScript tries to open a TCP connection to every target and prints the ones it reached.
const probeScript = `r=0
for t in "$@"; do
  h=${t%:*}; p=${t##*:}
  if nc -w 2 "$h" "$p" </dev/null >/dev/null 2>&1; then echo "reached $t"; r=1; fi
done
exit $r`

// IsolationCheck proves that job containers cannot reach the home network or the device itself.
type IsolationCheck struct {
	// Image is a small public image with sh and nc (busybox).
	Image string
	// Targets are host:port pairs on private networks, e.g. the hub API and the router's DNS.
	Targets []string
	// Dial checks reachability from the device itself. Tests replace it.
	Dial func(ctx context.Context, addr string) error
	// Listen opens the listener on the probe network's gateway, the device's own address in that
	// network. Tests replace it.
	Listen func(addr string) (net.Listener, error)
}

// Check returns true when every target the device itself can reach is unreachable from a job
// container. Targets the device cannot reach prove nothing and are skipped; with none left the
// result is false, because isolation could not be shown.
func (r *Runner) CheckIsolation(ctx context.Context, c IsolationCheck) (bool, string, error) {
	dial := c.Dial
	if dial == nil {
		dial = func(ctx context.Context, addr string) error {
			d := net.Dialer{Timeout: 2 * time.Second}
			conn, err := d.DialContext(ctx, "tcp", addr)
			if err == nil {
				conn.Close()
			}
			return err
		}
	}
	var reachable []string
	for _, t := range c.Targets {
		if dial(ctx, t) == nil {
			reachable = append(reachable, t)
		}
	}
	id, netw, done, err := r.probeNetwork(ctx, c.Image)
	if err != nil {
		return false, "", err
	}
	defer done()
	// The device itself: only the isolation rules keep a job from it. Other targets may be blocked
	// by something else (on the server the tunnel's own rules keep jobs from the hub), so without
	// this target a missing or mismatched rule set could pass unnoticed.
	self, stop, selfErr := listenOnGateway(netw.Subnet, c.Listen)
	if selfErr == nil {
		defer stop()
		reachable = append(reachable, self)
	}
	if len(reachable) == 0 {
		return false, "no probe target is reachable from this device, so isolation cannot be verified", nil
	}
	var out bytes.Buffer
	pctx, cancel := context.WithTimeout(ctx, time.Duration(len(reachable))*3*time.Second+30*time.Second)
	defer cancel()
	code, err := r.RT.Run(pctx, runtime.RunSpec{
		JobID:   id,
		Image:   c.Image,
		Command: append([]string{"sh", "-c", probeScript, "probe"}, reachable...),
		User:    "65534:65534",
		CPUs:    0.5,
		Memory:  64 << 20,
		Network: netw.Name,
	}, &out)
	if err != nil {
		return false, "", err
	}
	switch {
	case code == 0:
		why := "job containers cannot reach " + strings.Join(reachable, ", ")
		if selfErr != nil {
			why += " (this device itself not tested: " + selfErr.Error() + ")"
		}
		return true, why, nil
	case strings.Contains(out.String(), "reached"):
		return false, "job containers can reach: " + strings.TrimSpace(strings.ReplaceAll(out.String(), "reached ", "")), nil
	default:
		return false, "", fmt.Errorf("probe exited with %d: %s", code, strings.TrimSpace(out.String()))
	}
}

// lookedUp is reserved for examples and always has an address.
const lookedUp = "example.com"

// CheckNames reports whether job containers can look up names with the resolvers dns, or with the
// device's own when there are none. Those are often the router, which jobs cannot reach.
func (r *Runner) CheckNames(ctx context.Context, image string, dns []string) (bool, error) {
	id, netw, done, err := r.probeNetwork(ctx, image)
	if err != nil {
		return false, err
	}
	defer done()
	pctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	code, err := r.RT.Run(pctx, runtime.RunSpec{
		JobID:   id,
		Image:   image,
		Command: []string{"nslookup", lookedUp},
		User:    "65534:65534",
		CPUs:    0.5,
		Memory:  64 << 20,
		Network: netw.Name,
		DNS:     dns,
	}, io.Discard)
	return err == nil && code == 0, err
}

// probeNetwork makes a job network for one probe container; done removes both.
func (r *Runner) probeNetwork(ctx context.Context, image string) (id string, netw runtime.Network, done func(), err error) {
	if !r.RT.HasImage(ctx, image) {
		if err := r.RT.PullImage(ctx, image); err != nil {
			return "", netw, nil, fmt.Errorf("pull probe image: %w", err)
		}
	}
	id = fmt.Sprintf("probe-%d", time.Now().UnixNano())
	done = func() {
		cctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = r.RT.RemoveJob(cctx, id)
	}
	if netw, err = r.RT.CreateNetwork(ctx, runtime.JobRef{ID: id}, false); err != nil {
		done()
	}
	return id, netw, done, err
}

// listenOnGateway accepts connections on the first address of subnet, which the container engine
// gives the device in the job network, and returns that address as a probe target.
func listenOnGateway(subnet string, listen func(string) (net.Listener, error)) (string, func(), error) {
	p, err := netip.ParsePrefix(subnet)
	if err != nil {
		return "", nil, err
	}
	if listen == nil {
		listen = func(addr string) (net.Listener, error) { return net.Listen("tcp", addr) }
	}
	ln, err := listen(net.JoinHostPort(p.Masked().Addr().Next().String(), "0"))
	if err != nil {
		return "", nil, err
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	return net.JoinHostPort(p.Masked().Addr().Next().String(), port), func() { ln.Close() }, nil
}
