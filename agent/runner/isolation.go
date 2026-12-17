package runner

import (
	"bytes"
	"context"
	"fmt"
	"net"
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
	if len(reachable) == 0 {
		return false, "no probe target is reachable from this device, so isolation cannot be verified", nil
	}
	if !r.RT.HasImage(ctx, c.Image) {
		if err := r.RT.PullImage(ctx, c.Image); err != nil {
			return false, "", fmt.Errorf("pull probe image: %w", err)
		}
	}
	id := fmt.Sprintf("probe-%d", time.Now().UnixNano())
	defer func() {
		cctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = r.RT.RemoveJob(cctx, id)
	}()
	netw, err := r.RT.CreateNetwork(ctx, id, false)
	if err != nil {
		return false, "", err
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
		return true, "job containers cannot reach " + strings.Join(reachable, ", "), nil
	case strings.Contains(out.String(), "reached"):
		return false, "job containers can reach: " + strings.TrimSpace(strings.ReplaceAll(out.String(), "reached ", "")), nil
	default:
		return false, "", fmt.Errorf("probe exited with %d: %s", code, strings.TrimSpace(out.String()))
	}
}
