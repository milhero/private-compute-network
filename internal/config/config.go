// Package config reads and writes device settings and identities (key, certificate, hub CA).
package config

import (
	"bytes"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/pki"
)

// Identity is one enrolled certificate of a device. Role is the file prefix: "agent" or "client".
type Identity struct {
	Dir  string `yaml:"-"`
	Role string `yaml:"-"`
	Hub  string `yaml:"hub"`
	Name string `yaml:"name"`
}

func (i Identity) CertPath() string { return filepath.Join(i.Dir, i.Role+".crt") }
func (i Identity) KeyPath() string  { return filepath.Join(i.Dir, i.Role+".key") }
func (i Identity) CAPath() string   { return filepath.Join(i.Dir, "ca.crt") }

// Exists reports whether the identity has a certificate.
func (i Identity) Exists() bool {
	_, err := os.Stat(i.CertPath())
	return err == nil
}

// Roles reads the roles from the certificate.
func (i Identity) Roles() ([]api.Role, error) {
	b, err := os.ReadFile(i.CertPath())
	if err != nil {
		return nil, err
	}
	c, err := pki.ParseCert(b)
	if err != nil {
		return nil, err
	}
	return pki.RolesFromCert(c), nil
}

// SaveEnrollment writes the key, certificate and CA of a new identity.
func (i Identity) SaveEnrollment(keyPEM []byte, resp api.EnrollResponse) error {
	if err := os.MkdirAll(i.Dir, 0o700); err != nil {
		return err
	}
	if err := pki.WriteFileAtomic(i.KeyPath(), keyPEM, 0o600); err != nil {
		return err
	}
	if err := pki.WriteFileAtomic(i.CertPath(), []byte(resp.CertPEM), 0o644); err != nil {
		return err
	}
	return pki.WriteFileAtomic(i.CAPath(), []byte(resp.CAPEM), 0o644)
}

// ClientIdentity finds the identity the CLI uses: client.crt, or on a personal device the agent's
// certificate when it also carries the client role.
func ClientIdentity(dir string) (Identity, error) {
	c := Identity{Dir: dir, Role: "client"}
	if c.Exists() {
		return c, loadYAML(filepath.Join(dir, "client.yml"), &c)
	}
	a := Identity{Dir: dir, Role: "agent"}
	if a.Exists() {
		roles, err := a.Roles()
		if err == nil && slices.Contains(roles, api.RoleClient) {
			var ac Agent
			if err := loadYAML(filepath.Join(dir, "agent.yml"), &ac); err != nil {
				return Identity{}, err
			}
			a.Hub, a.Name = ac.Hub, ac.Name
			return a, nil
		}
	}
	return Identity{}, errors.New("this device is not enrolled; run: pcn enroll --hub URL --name NAME --code CODE --ca FINGERPRINT")
}

// SaveClient writes client.yml.
func SaveClient(i Identity) error {
	return saveYAML(filepath.Join(i.Dir, "client.yml"), struct {
		Hub  string `yaml:"hub"`
		Name string `yaml:"name"`
	}{i.Hub, i.Name})
}

// Agent is agent.yml.
type Agent struct {
	Hub  string   `yaml:"hub"`
	Name string   `yaml:"name"`
	Tags []string `yaml:"tags,omitempty"`
	// Limits caps what this device takes on at once.
	Limits api.Limits `yaml:"limits"`
	// CacheLimit bounds the dependency caches.
	CacheLimit api.Bytes `yaml:"cache_limit"`
	// DataDir overrides where job folders and caches live.
	DataDir string `yaml:"data_dir,omitempty"`
	// Runtime is the container engine: "docker" (Linux, WSL2) or "apple" (Apple container on macOS).
	Runtime string `yaml:"runtime"`
	// NetworkPool is the IPv4 range job networks are cut from; the firewall rules use the same range.
	NetworkPool string `yaml:"network_pool"`
	// NetworkPoolV6 is the IPv6 range for Apple container networks; the pf anchor blocks all of it.
	NetworkPoolV6 string `yaml:"network_pool_v6,omitempty"`
	// FirewallState is the file the Mac isolation daemon lists covered job networks in.
	FirewallState string `yaml:"firewall_state,omitempty"`
	// DNS replaces the resolvers inside job containers. Needed where the device's own resolver sits
	// on a private network that the isolation rules block (a router, a Pi-hole, the Mac itself).
	DNS []string `yaml:"dns,omitempty"`
	// Registries are the hosts service images may be pulled from.
	Registries []string `yaml:"registries,omitempty"`
	// ProbeImage and ProbeTargets drive the isolation check. The hub address is always probed.
	ProbeImage   string   `yaml:"probe_image"`
	ProbeTargets []string `yaml:"probe_targets,omitempty"`
	// LocalAPI is the loopback address for desktop apps; "off" disables it.
	LocalAPI string `yaml:"local_api"`
	// Heartbeat is sent this often.
	Heartbeat api.Duration `yaml:"heartbeat"`
}

// AgentDefaults are used for every field agent.yml leaves out.
func AgentDefaults() Agent {
	cpus := float64(goruntime.NumCPU()) / 2
	if cpus < 1 {
		cpus = 1
	}
	return Agent{
		Limits:        api.Limits{MaxJobs: 1, CPUs: cpus, Memory: 4 * api.GiB},
		CacheLimit:    20 * api.GiB,
		Runtime:       defaultRuntime(),
		NetworkPool:   "10.213.0.0/16",
		NetworkPoolV6: "fd00:7063:6e00::/48",
		FirewallState: "/var/run/pcn-isolation.state",
		ProbeImage:    "busybox:1.37@sha256:5b0da975d434fb4475a57a353c505122dffbe8b066b7414a3a4391e20bc41028",
		LocalAPI:      "127.0.0.1:7444",
		Heartbeat:     api.Duration(10 * time.Second),
	}
}

func defaultRuntime() string {
	if goruntime.GOOS == "darwin" {
		return "apple"
	}
	return "docker"
}

// LoadAgent reads agent.yml from dir and applies defaults.
func LoadAgent(dir string) (Agent, error) {
	a := AgentDefaults()
	if err := loadYAML(filepath.Join(dir, "agent.yml"), &a); err != nil {
		return a, err
	}
	return a, a.Validate()
}

// SaveAgent writes agent.yml.
func SaveAgent(dir string, a Agent) error {
	return saveYAML(filepath.Join(dir, "agent.yml"), a)
}

// Validate checks agent.yml.
func (a Agent) Validate() error {
	var errs []error
	if u, err := url.Parse(a.Hub); err != nil || u.Scheme != "https" || u.Host == "" {
		errs = append(errs, fmt.Errorf("hub must be an https URL, got %q", a.Hub))
	}
	if a.Limits.MaxJobs < 1 || a.Limits.CPUs <= 0 || a.Limits.Memory < 256*api.MiB {
		errs = append(errs, errors.New("limits need max_jobs >= 1, cpus > 0 and memory >= 256M"))
	}
	if p, err := netip.ParsePrefix(a.NetworkPool); err != nil || !p.Addr().Is4() || p.Bits() > 24 || !p.Addr().IsPrivate() {
		errs = append(errs, fmt.Errorf("network_pool must be a private IPv4 range of /24 or larger, got %q", a.NetworkPool))
	}
	if a.Runtime != "docker" && a.Runtime != "apple" {
		errs = append(errs, fmt.Errorf("runtime must be docker or apple, got %q", a.Runtime))
	}
	if a.Runtime == "apple" && a.Limits.GPU {
		errs = append(errs, errors.New("Apple container cannot pass a GPU to jobs; set limits.gpu to false"))
	}
	if a.Runtime == "apple" {
		if p, err := netip.ParsePrefix(a.NetworkPoolV6); err != nil || !p.Addr().Is6() || p.Bits() > 48 || !p.Addr().IsPrivate() {
			errs = append(errs, fmt.Errorf("network_pool_v6 must be a private IPv6 range of /48 or larger, got %q", a.NetworkPoolV6))
		}
	}
	for _, d := range a.DNS {
		if ip, err := netip.ParseAddr(d); err != nil || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			errs = append(errs, fmt.Errorf("dns entries must be public IP addresses, got %q", d))
		}
	}
	for _, r := range a.Registries {
		if err := api.CheckRegistryHost(r); err != nil || strings.Contains(r, "/") {
			errs = append(errs, fmt.Errorf("registries must be public host names, got %q", r))
		}
	}
	if a.Heartbeat.D() < time.Second {
		errs = append(errs, errors.New("heartbeat must be at least 1s"))
	}
	return errors.Join(errs...)
}

func loadYAML(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func saveYAML(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := yaml.Marshal(v)
	if err != nil {
		return err
	}
	return pki.WriteFileAtomic(path, b, 0o600)
}
