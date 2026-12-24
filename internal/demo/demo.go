// Package demo runs a network that is made up: a real hub on this machine, with devices that only
// pretend to work. It shows what pcn does before there is a second computer. Nothing leaves the machine
// and nothing of it stays.
package demo

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/blobs"
	"github.com/milhero/private-compute-network/hub/server"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/pki"
)

// machine is a device that pretends.
type machine struct {
	name  string
	roles []api.Role
	tags  []string
	os    string
	arch  string
	cores int
	mem   api.Bytes
	slots int
	gpu   bool
	// slow is how much longer a job takes than on the fastest.
	slow float64
	// idle is its load without a job, in percent.
	idle float64
	// off means it was last seen some time ago.
	off time.Duration
}

var machines = []machine{
	{name: "laptop", roles: []api.Role{api.RoleAgent, api.RoleClient, api.RoleAdmin}, os: "darwin", arch: "arm64", cores: 10, mem: 16 * api.GiB, slots: 1, slow: 1.4, idle: 14},
	{name: "desktop", roles: []api.Role{api.RoleAgent}, os: "linux", arch: "amd64", cores: 16, mem: 32 * api.GiB, slots: 2, gpu: true, slow: 1, idle: 4},
	{name: "mini", roles: []api.Role{api.RoleAgent}, os: "linux", arch: "amd64", cores: 4, mem: 16 * api.GiB, slots: 1, slow: 2.3, idle: 2},
	{name: "old-laptop", roles: []api.Role{api.RoleAgent}, os: "linux", arch: "amd64", cores: 4, mem: 8 * api.GiB, slots: 1, slow: 3, idle: 6, off: 26 * time.Hour},
}

// Network is a demo that runs.
type Network struct {
	// Client asks the hub as the first of the devices, whose name is Device.
	Client *client.Client
	Device string

	dir      string
	store    *store.Store
	server   *server.Server
	http     *http.Server
	snapshot string // the files every job runs on: none
	begun    []begun
	stop     context.CancelFunc
	running  sync.WaitGroup
}

// Start sets the network up, with a month behind it.
func Start(ctx context.Context) (_ *Network, err error) {
	dir, err := os.MkdirTemp("", "pcn-demo-")
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(ctx)
	n := &Network{Device: machines[0].name, dir: dir, stop: stop}
	defer func() {
		if err != nil {
			n.Close()
		}
	}()
	key := make([]byte, 32)
	rand.Read(key)
	if n.store, err = store.Open(filepath.Join(dir, "hub.db"), key); err != nil {
		return nil, err
	}
	files, err := blobs.New(filepath.Join(dir, "blobs"), 100<<20)
	if err != nil {
		return nil, err
	}
	if n.snapshot, _, err = files.Put(bytes.NewReader(nil), "", 0); err != nil {
		return nil, err
	}
	ca, err := pki.NewCA("demo", pki.CAValidity)
	if err != nil {
		return nil, err
	}
	n.server = server.New(n.store, files, ca, slog.New(slog.DiscardHandler))
	n.server.PublicDigest = func(context.Context, string) (string, error) { return "", errors.New("the demo asks no registry") }
	url, err := n.listen(ca)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	clients := map[string]*client.Client{}
	for _, m := range machines {
		if clients[m.name], err = n.join(ctx, ca, url, m); err != nil {
			return nil, err
		}
	}
	n.Client = clients[n.Device]
	if err := n.remember(now); err != nil {
		return nil, err
	}

	n.start(func() { n.server.Sched.Run(ctx) })
	for _, m := range machines {
		if m.off == 0 {
			w := &worker{machine: m, hub: clients[m.name], running: map[string]*run{}}
			for _, b := range n.begun {
				if b.device == m.name {
					w.take(ctx, b)
				}
			}
			n.start(func() { w.beat(ctx) })
			n.start(func() { w.lease(ctx) })
		}
	}
	n.start(func() { n.submit(ctx) })
	return n, nil
}

func (n *Network) start(f func()) {
	n.running.Add(1)
	go func() {
		defer n.running.Done()
		f()
	}()
}

// Close ends the network and removes everything it wrote.
func (n *Network) Close() {
	n.stop()
	if n.server != nil {
		n.server.Stop()
	}
	n.running.Wait()
	if n.http != nil {
		// Requests that still run have files open, and Windows deletes no open file.
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if n.http.Shutdown(ctx) != nil {
			n.http.Close()
		}
	}
	if n.store != nil {
		n.store.Close()
	}
	// A virus scanner may look at a new file for a moment longer.
	for range 20 {
		if os.RemoveAll(n.dir) == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// listen serves the hub to this machine only.
func (n *Network) listen(ca *pki.CA) (url string, err error) {
	cert, key, err := ca.IssueServer([]string{"127.0.0.1"}, pki.ServerValidity)
	if err != nil {
		return "", err
	}
	tls, err := pki.ServerTLS(cert, key, ca.CertPEM)
	if err != nil {
		return "", err
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	n.http = &http.Server{Handler: n.server.Handler(), TLSConfig: tls, ReadHeaderTimeout: 10 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	go n.http.ServeTLS(l, "", "")
	return "https://" + l.Addr().String(), nil
}

// join lets a device in the way a real one gets in.
func (n *Network) join(ctx context.Context, ca *pki.CA, url string, m machine) (*client.Client, error) {
	code, err := n.store.CreateCode(m.name, store.Grant{Roles: m.roles, Tags: m.tags}, time.Minute)
	if err != nil {
		return nil, err
	}
	key, csr, err := pki.NewKeyAndCSR(m.name)
	if err != nil {
		return nil, err
	}
	fingerprint, err := pki.Fingerprint(ca.CertPEM)
	if err != nil {
		return nil, err
	}
	resp, err := client.Enroll(ctx, url, fingerprint, api.EnrollRequest{Code: code, Name: m.name, CSRPEM: string(csr)})
	if err != nil {
		return nil, err
	}
	id := config.Identity{Dir: filepath.Join(n.dir, m.name), Role: "agent", Hub: url, Name: m.name}
	if err := os.Mkdir(id.Dir, 0o700); err != nil {
		return nil, err
	}
	if err := id.SaveEnrollment(key, resp); err != nil {
		return nil, err
	}
	return client.New(id)
}

func awake() []machine {
	return slices.DeleteFunc(slices.Clone(machines), func(m machine) bool { return m.off > 0 })
}

// load is what a device reports with these jobs on it.
func (m machine) load(jobs map[string]work, noise float64) api.Load {
	l := api.Load{Cores: m.cores, MemTotal: m.mem, MemFree: m.mem * 7 / 10, DiskFree: 240 * api.GiB, CacheUsed: 6 * api.GiB, Jobs: map[string]api.JobUsage{}}
	busy, graphics := m.idle*(0.6+0.8*noise), 2*noise
	for id, w := range jobs {
		cpus := min(w.cpus, float64(m.cores)) * (0.7 + 0.25*noise)
		memory := api.Bytes(float64(w.mem) * (0.55 + 0.1*noise))
		l.Jobs[id] = api.JobUsage{CPUs: cpus, Memory: memory, CPULimit: w.cpus, MemoryLimit: w.mem, Processes: 20}
		busy += cpus / float64(m.cores) * 100
		l.MemFree -= min(memory, l.MemFree/2)
		if w.kind == api.KindVideo {
			graphics = 60 + 25*noise
		}
	}
	l.CPUPercent = min(busy, 100)
	l.Sensors = map[string]float64{api.SensorCPUTemp: 38 + 0.4*l.CPUPercent}
	if m.gpu {
		l.Sensors[api.SensorGPU], l.Sensors[api.SensorGPUTemp], l.Sensors[api.SensorGPUWatts] = graphics, 34+0.4*graphics, 15+1.8*graphics
	}
	return l
}

func (m machine) heartbeat(l api.Load) api.Heartbeat {
	return api.Heartbeat{
		OS: m.os, Arch: m.arch, Runtime: "docker", Isolated: true, Load: l, Features: api.AgentFeatures(),
		Limits: api.Limits{MaxJobs: m.slots, CPUs: float64(m.cores), Memory: m.mem * 3 / 4, GPU: m.gpu},
	}
}
