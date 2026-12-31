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

// ExpiredError says that a device was away until its certificate ran out. The hub no longer lets it in,
// and only a new invitation brings it back.
type ExpiredError struct {
	Name  string
	Since time.Time
}

func (e *ExpiredError) Error() string {
	return fmt.Sprintf("the certificate of %s ran out on %s. To let it in again, on a computer that manages devices: pcn remove %s, then pcn invite. Then here: pcn setup CODE",
		e.Name, e.Since.Local().Format(time.DateOnly), e.Name)
}

// Expired returns an ExpiredError once the certificate has run out.
func (i Identity) Expired() error {
	b, err := os.ReadFile(i.CertPath())
	if err != nil {
		return nil
	}
	c, err := pki.ParseCert(b)
	if err != nil || time.Now().Before(c.NotAfter) {
		return nil
	}
	return &ExpiredError{Name: c.Subject.CommonName, Since: c.NotAfter}
}

// Joined reports whether this device is in a network, with a certificate that still counts.
func (i Identity) Joined() bool { return i.Exists() && i.Expired() == nil }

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

// SaveEnrollment writes the key, CA and certificate of a new identity. The certificate comes last:
// once it exists, a waiting agent starts.
func (i Identity) SaveEnrollment(keyPEM []byte, resp api.EnrollResponse) error {
	if err := os.MkdirAll(i.Dir, 0o700); err != nil {
		return err
	}
	if err := pki.WriteFileAtomic(i.KeyPath(), keyPEM, 0o600); err != nil {
		return err
	}
	if err := pki.WriteFileAtomic(i.CAPath(), []byte(resp.CAPEM), 0o644); err != nil {
		return err
	}
	return pki.WriteFileAtomic(i.CertPath(), []byte(resp.CertPEM), 0o644)
}

// ClientIdentity finds the identity the CLI uses: client.crt, or on a personal device the agent's
// certificate when it also carries the client role.
func ClientIdentity(dir string) (Identity, error) {
	c := Identity{Dir: dir, Role: "client"}
	load := func() (Identity, error) { return c, loadYAML(filepath.Join(dir, "client.yml"), &c) }
	if c.Joined() {
		return load()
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
	if c.Exists() { // expired, which the caller says better
		return load()
	}
	return Identity{}, errors.New("this device is in no network yet; make a code with pcn invite on one that is, then run pcn setup here")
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
	// MinDiskFree is the free space below which the device takes no new jobs; the cache is
	// trimmed first.
	MinDiskFree api.Bytes `yaml:"min_disk_free"`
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
	// Presence decides when the machine belongs to the person at it.
	Presence Presence `yaml:"presence"`
	// Probes lets the hub ask this agent to check open ports of public addresses from here, for
	// the attack surface report. Only a device outside the home network needs it (the server).
	Probes bool `yaml:"probes"`
}

// Presence holds the rules for a machine that people also use, such as a gaming PC.
type Presence struct {
	// GPUPercent blocks new jobs while the GPU is busier than this, not counting pcn's own GPU
	// jobs. 0 turns the check off. Read with nvidia-smi, on a Mac with ioreg.
	GPUPercent int `yaml:"gpu_percent"`
	// Processes block new jobs while any of them runs: a program name such as "train.py" or
	// "blender.exe", compared without case.
	Processes []string `yaml:"processes,omitempty"`
	// Fullscreen blocks new jobs while a full-screen program is in front, as the desktop app
	// reports it.
	Fullscreen bool `yaml:"fullscreen"`
	// ThrottleCPUs is what a running job keeps while the machine is blocked; 0 leaves it alone.
	ThrottleCPUs float64 `yaml:"throttle_cpus"`
	// Calm is how long the machine must be quiet again before it takes new jobs.
	Calm api.Duration `yaml:"calm"`
	// Shutdown powers the machine off when the hub asks, after it woke the machine and the
	// machine sat idle with nobody logged in. Empty refuses.
	Shutdown []string `yaml:"shutdown,omitempty"`
	// WhileActive is what jobs do while someone works at the machine: full (run as usual),
	// gentle (running jobs are throttled) or away (no new jobs until nobody works there).
	WhileActive string `yaml:"while_active,omitempty"`
	// ActiveIdle is how recent the last input must be for someone to count as working at the
	// machine, as the desktop app reports it. Without the app, being signed in counts.
	ActiveIdle api.Duration `yaml:"active_idle,omitempty"`
	// Battery lets a laptop take jobs on battery, too. Otherwise it takes only those sent to it by name.
	Battery bool `yaml:"battery,omitempty"`
}

// The modes of presence.while_active.
const (
	WhileActiveFull   = "full"
	WhileActiveGentle = "gentle"
	WhileActiveAway   = "away"
)

// defaultGPUPercent is higher on a Mac, where the same GPU draws the screen and is never quite idle.
func defaultGPUPercent() int {
	if goruntime.GOOS == "darwin" {
		return 70
	}
	return 40
}

// AgentDefaults are used for every field agent.yml leaves out.
func AgentDefaults() Agent {
	// A job asks for 2 CPUs unless it says otherwise, so a small machine offers those too.
	cores := float64(goruntime.NumCPU())
	cpus := max(cores/2, min(cores, 2))
	return Agent{
		Limits:        api.Limits{CPUs: cpus, Memory: 4 * api.GiB},
		CacheLimit:    20 * api.GiB,
		MinDiskFree:   5 * api.GiB,
		Runtime:       defaultRuntime(),
		NetworkPool:   "10.213.0.0/16",
		NetworkPoolV6: "fd00:7063:6e00::/48",
		FirewallState: "/var/run/pcn-isolation.state",
		ProbeImage:    "busybox:1.37@sha256:5b0da975d434fb4475a57a353c505122dffbe8b066b7414a3a4391e20bc41028",
		LocalAPI:      "127.0.0.1:7444",
		Heartbeat:     api.Duration(10 * time.Second),
		Presence: Presence{
			GPUPercent:   defaultGPUPercent(),
			Fullscreen:   true,
			ThrottleCPUs: 2,
			Calm:         api.Duration(2 * time.Minute),
			Shutdown:     defaultShutdown(),
			WhileActive:  WhileActiveFull,
			ActiveIdle:   api.Duration(2 * time.Minute),
		},
	}
}

// SuggestMemory is how much memory jobs may use on a new device with that much in total: half of it,
// and at least 2 GiB less than there is, the most the settings allow. WSL gets only half of the computer's
// memory in the first place, so there it is the most.
func SuggestMemory(total api.Bytes, wsl bool) api.Bytes {
	if total <= 0 {
		return 4 * api.GiB
	}
	most := (total - 2*api.GiB) / api.GiB
	if half := (total/2 + api.GiB/2) / api.GiB; !wsl {
		most = min(most, half)
	}
	return max(1, most) * api.GiB
}

// defaultShutdown is the power-off command where the agent may use one without extra rights:
// under WSL2 it asks Windows, which lets a signed-in user's processes shut down. Elsewhere it is
// left empty, so the agent refuses until agent.yml names a command.
func defaultShutdown() []string {
	if !IsWSL() {
		return nil
	}
	return []string{WindowsSystem32 + "/shutdown.exe", "/s", "/t", "30"}
}

// WindowsSystem32 is where WSL2 finds Windows programs when they are not on PATH, as for a
// service started by systemd.
const WindowsSystem32 = "/mnt/c/Windows/System32"

// WindowsPowerShell runs commands on the side of Windows.
const WindowsPowerShell = WindowsSystem32 + "/WindowsPowerShell/v1.0/powershell.exe"

// IsWSL reports whether this is a Linux system inside WSL2.
func IsWSL() bool {
	if goruntime.GOOS != "linux" {
		return false
	}
	b, err := os.ReadFile("/proc/sys/kernel/osrelease")
	return err == nil && strings.Contains(strings.ToLower(string(b)), "microsoft")
}

func defaultRuntime() string {
	if goruntime.GOOS == "darwin" {
		return "apple"
	}
	return "docker"
}

// LoadAgent reads agent.yml from dir, applies defaults and then the settings the desktop app
// changed, from agent.local.yml.
func LoadAgent(dir string) (Agent, error) {
	a, err := LoadAgentFile(dir)
	if err != nil {
		return a, err
	}
	l, err := LoadLocal(dir)
	if err != nil {
		return a, err
	}
	l.Apply(&a)
	return a, a.Validate()
}

// LoadAgentFile reads agent.yml alone, as the person wrote it, with defaults.
func LoadAgentFile(dir string) (Agent, error) {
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
	if a.Limits.MaxJobs < 0 || a.Limits.CPUs <= 0 || a.Limits.Memory < 256*api.MiB {
		errs = append(errs, errors.New("limits need max_jobs >= 0 (0 is automatic), cpus > 0 and memory >= 256M"))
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
	if p := a.Presence; p.GPUPercent < 0 || p.GPUPercent > 100 || p.ThrottleCPUs < 0 || p.Calm < 0 || p.ActiveIdle < 0 {
		errs = append(errs, errors.New("presence needs gpu_percent between 0 and 100 and no negative throttle_cpus, calm or active_idle"))
	}
	switch a.Presence.WhileActive {
	case "", WhileActiveFull, WhileActiveGentle, WhileActiveAway:
	default:
		errs = append(errs, fmt.Errorf("presence.while_active must be full, gentle or away, got %q", a.Presence.WhileActive))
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
