package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/agent/daemon"
	"github.com/milhero/private-compute-network/agent/runner"
	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/paths"
)

// publicResolvers look names up for jobs that cannot reach the device's own resolver.
var publicResolvers = []string{"9.9.9.9", "1.1.1.1"}

var errRoot = errors.New("refusing to run as root; run pcn-agent as its own unprivileged user")

func isRoot() bool { return goruntime.GOOS == "linux" && os.Geteuid() == 0 }

// prepare finds out whether this device can run jobs, before it uses up a code.
func (d *device) prepare(ctx context.Context, out io.Writer, p paths.Paths) error {
	if isRoot() {
		return errRoot
	}
	if err := writable(p.Config); err != nil {
		return err
	}
	cfg, err := d.settings(p.Config, "https://hub", "device")
	if err != nil {
		return err
	}
	rt, err := runtime.New(cfg, filepath.Join(p.Data, "tmp"))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	fmt.Fprintln(out, "Checking whether this device can run jobs.")
	return d.try(ctx, out, &runner.Runner{RT: rt}, cfg)
}

// try runs small containers the way jobs run. Only a missing container runtime is an error: the
// agent repeats the isolation check, and jobs without network need neither isolation nor names.
func (d *device) try(ctx context.Context, out io.Writer, r *runner.Runner, cfg config.Agent) error {
	if err := r.RT.Ready(ctx); err != nil {
		return fmt.Errorf("jobs run in containers, but %s does not answer: %w", r.RT.Name(), err)
	}
	fmt.Fprintln(out, "runtime:  ", r.RT.Name(), "ok")
	checkIsolation(ctx, out, r, runner.IsolationCheck{Image: cfg.ProbeImage})
	ok, err := r.CheckNames(ctx, cfg.ProbeImage, cfg.DNS)
	if !ok && err == nil && len(cfg.DNS) == 0 {
		if ok, err = r.CheckNames(ctx, cfg.ProbeImage, publicResolvers); ok {
			d.dns = publicResolvers
			fmt.Fprintf(out, "names:     ok with %s, because jobs cannot reach this device's own resolver\n", strings.Join(d.dns, " and "))
			return ctx.Err()
		}
	}
	printNames(out, ok, err)
	return ctx.Err()
}

func checkIsolation(ctx context.Context, out io.Writer, r *runner.Runner, c runner.IsolationCheck) bool {
	ok, why, err := r.CheckIsolation(ctx, c)
	switch {
	case err != nil:
		fmt.Fprintln(out, "isolation: FAIL", err)
	case !ok:
		fmt.Fprintln(out, "isolation: NOT VERIFIED,", why)
		fmt.Fprintln(out, "           only jobs with network: none will run here")
	default:
		fmt.Fprintln(out, "isolation: ok,", why)
	}
	return ok && err == nil
}

func printNames(out io.Writer, ok bool, err error) {
	switch {
	case err != nil:
		fmt.Fprintln(out, "names:     FAIL", err)
	case !ok:
		fmt.Fprintln(out, "names:     FAIL, jobs cannot look up names on the internet; see dns in agent.yml")
	default:
		fmt.Fprintln(out, "names:     ok")
	}
}

// awaitNetwork returns once this device is in a network, so that the service can run before that.
func awaitNetwork(ctx context.Context, out io.Writer, dir string, every time.Duration) error {
	id := config.Identity{Dir: dir, Role: "agent"}
	if id.Joined() {
		return nil
	}
	if err := id.Expired(); err != nil {
		fmt.Fprintln(out, err)
	} else {
		fmt.Fprintln(out, "this device is in no network yet; waiting for: pcn setup")
	}
	for !id.Joined() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(every):
		}
	}
	return nil
}

// sayStarted tells whether the service has picked up the new identity and reaches the hub, or how to start
// the agent. person is whether somebody is there to answer a question of the system.
func sayStarted(ctx context.Context, out io.Writer, dir, localAPI string, person bool) {
	if !serviceInstalled() || !answers(ctx, localAPI, 20*time.Second) {
		fmt.Fprintln(out, "start it with:", startCommand())
		return
	}
	reached := reachesHub(ctx, dir, 15*time.Second)
	if !reached && goruntime.GOOS == "darwin" {
		// The commands in a terminal may use the local network, the service only when its user allows it.
		fmt.Fprintln(out, "macOS asks whether pcn-agent may find devices on your local network. Allow it, or it does not reach the hub.")
		if person {
			reached = reachesHub(ctx, dir, 2*time.Minute)
		}
		if !reached {
			fmt.Fprintln(out, "It does not reach the hub yet. Look for pcn-agent in System Settings, Privacy & Security, Local Network.")
			return
		}
	}
	if !reached {
		fmt.Fprintln(out, "the agent runs, but it does not reach the hub yet; it keeps trying")
		return
	}
	fmt.Fprintln(out, "the agent is running and takes jobs")
}

// reachesHub asks the agent that runs with the settings in dir whether it is in touch with the hub.
func reachesHub(ctx context.Context, dir string, wait time.Duration) bool {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	ask := func() bool {
		var info daemon.LocalAPIInfo
		b, err := os.ReadFile(filepath.Join(dir, daemon.LocalAPIFile))
		if err != nil || json.Unmarshal(b, &info) != nil {
			return false
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.URL+"/v1/local/status", nil)
		if err != nil {
			return false
		}
		req.Header.Set("Authorization", "Bearer "+info.Token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		var st api.LocalStatus
		return json.NewDecoder(resp.Body).Decode(&st) == nil && st.HubReachable
	}
	for !ask() {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(500 * time.Millisecond):
		}
	}
	return true
}

func answers(ctx context.Context, addr string, wait time.Duration) bool {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	var d net.Dialer
	for {
		if c, err := d.DialContext(ctx, "tcp", addr); err == nil {
			c.Close()
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(250 * time.Millisecond):
		}
	}
}
