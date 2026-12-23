package api

import (
	"bytes"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// ProjectFileName is looked up at the root of a project.
const ProjectFileName = ".pcn.yml"

// ProjectFile is the parsed .pcn.yml of a project.
type ProjectFile struct {
	Version int                `yaml:"version"`
	Project string             `yaml:"project"`
	Jobs    map[string]JobSpec `yaml:"jobs"`
}

// Defaults applied to every job that does not set the field.
const (
	DefaultToolbox    = "base"
	DefaultTimeout    = 30 * time.Minute
	DefaultTargetArch = "amd64"
	DefaultCPUs       = 2
	DefaultMemory     = 4 * GiB
	// DefaultServiceMemory is what a service may use that asks for nothing.
	DefaultServiceMemory = GiB
	// minDefaultMemory is the least a job gets that asks for nothing, on however small a device.
	minDefaultMemory = GiB / 2
	MaxTimeout       = 24 * time.Hour
	// MaxReuse is how long a result may be reused at most.
	MaxReuse = 30 * 24 * time.Hour
)

var (
	namePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)
	imagePattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]{0,254}$`)
	envPattern    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	knownArch     = map[string]bool{"amd64": true, "arm64": true}
	knownCacheDir = map[string]bool{"pnpm": true, "npm": true, "maven": true, "gradle": true, "pip": true, "uv": true, "go": true, "playwright": true,
		"yarn": true, "bun": true, "cargo": true, "nuget": true}
)

// ParseProjectFile parses and validates a .pcn.yml. Unknown keys are rejected so typos surface early.
func ParseProjectFile(b []byte) (*ProjectFile, error) {
	var p ProjectFile
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("%s: %w", ProjectFileName, err)
	}
	if p.Version != 1 {
		return nil, fmt.Errorf("%s: unsupported version %d (expected 1)", ProjectFileName, p.Version)
	}
	if p.Project != "" && !namePattern.MatchString(p.Project) {
		return nil, fmt.Errorf("%s: invalid project name %q", ProjectFileName, p.Project)
	}
	if len(p.Jobs) == 0 {
		return nil, fmt.Errorf("%s: no jobs defined", ProjectFileName)
	}
	for name := range p.Jobs {
		if _, err := p.Job(name); err != nil {
			return nil, err
		}
	}
	return &p, nil
}

// JobNames returns the declared job names in stable order.
func (p *ProjectFile) JobNames() []string {
	names := make([]string, 0, len(p.Jobs))
	for n := range p.Jobs {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Job returns one job with defaults applied and validated.
func (p *ProjectFile) Job(name string) (JobSpec, error) {
	s, ok := p.Jobs[name]
	if !ok {
		return JobSpec{}, fmt.Errorf("job %q not found in %s (available: %s)", name, ProjectFileName, strings.Join(p.JobNames(), ", "))
	}
	s.Name = name
	s.Project = p.Project
	s.ApplyDefaults()
	if err := s.Validate(); err != nil {
		return JobSpec{}, fmt.Errorf("%s: job %q: %w", ProjectFileName, name, err)
	}
	return s, nil
}

// ApplyDefaults fills unset fields.
func (s *JobSpec) ApplyDefaults() {
	if s.Kind == "" {
		s.Kind = KindTest
	}
	if s.Toolbox == "" && s.Image == "" {
		s.Toolbox = DefaultToolbox
	}
	if s.Timeout == 0 {
		s.Timeout = Duration(DefaultTimeout)
	}
	if s.Resources.CPUs == 0 {
		s.Resources.CPUs = DefaultCPUs
	}
	if s.Resources.Memory == 0 {
		s.Resources.Memory, s.Resources.MemoryDefault = DefaultMemory, true
	}
	if s.Locality == "" {
		s.Locality = LocalityAnywhere
	}
	if s.Network == "" {
		s.Network = NetworkInternet
	}
	if s.TargetArch == "" {
		s.TargetArch = DefaultTargetArch
	}
	if s.Shards == 1 {
		s.Shards = 0
	}
	for n, svc := range s.Services {
		if svc.ReadyTimeout == 0 {
			svc.ReadyTimeout = Duration(time.Minute)
			s.Services[n] = svc
		}
	}
}

// Validate checks a spec with defaults applied.
func (s *JobSpec) Validate() error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	if !namePattern.MatchString(s.Name) {
		add("invalid job name %q", s.Name)
	}
	if s.Project != "" && !namePattern.MatchString(s.Project) {
		add("invalid project name %q", s.Project)
	}
	switch s.Kind {
	case KindTest, KindBuild, KindVideo:
	default:
		add("unknown kind %q (test, build, video)", s.Kind)
	}
	switch {
	case s.Image != "" && s.Toolbox != "":
		add("a job runs in a toolbox or in an image, not in both")
	case s.Image != "":
		if err := CheckImage(s.Image); err != nil {
			add("%v", err)
		}
	case !namePattern.MatchString(s.Toolbox):
		add("invalid toolbox %q", s.Toolbox)
	}
	if s.TimeZone != "" && !ValidTimeZone(s.TimeZone) {
		add("invalid time_zone %q (an IANA name such as Europe/Berlin)", s.TimeZone)
	}
	if strings.TrimSpace(s.Run) == "" {
		add("run is empty")
	}
	switch {
	case s.Shards < 0 || s.Shards > MaxShards:
		add("shards must be between 1 and %d", MaxShards)
	case s.Shards <= 1 && s.Shard != 0:
		add("shard is set but the job is not split")
	case s.Shards > 1 && (s.Shard < 0 || s.Shard > s.Shards):
		add("shard must be between 1 and %d", s.Shards)
	}
	if s.Timeout <= 0 || s.Timeout.D() > MaxTimeout {
		add("timeout must be between 1s and %s", MaxTimeout)
	}
	if s.Resources.CPUs <= 0 || s.Resources.CPUs > 256 {
		add("resources.cpus out of range")
	}
	if s.Resources.Memory < 64*MiB {
		add("resources.memory must be at least 64M")
	}
	switch s.Locality {
	case LocalityAnywhere, LocalityHome, LocalityVPSOnly:
	default:
		add("unknown locality %q (anywhere, home, vps-only)", s.Locality)
	}
	switch s.Network {
	case NetworkInternet, NetworkNone:
	default:
		add("unknown network %q (internet, none)", s.Network)
	}
	if s.Reuse != 0 {
		switch {
		case s.Reuse < 0 || s.Reuse.D() > MaxReuse:
			add("reuse must be at most 30d")
		case s.Network != NetworkNone:
			add("reuse needs network: none, because what a job loads from the internet can change")
		case len(s.Secrets) > 0:
			add("reuse does not go with secrets, because their values can change")
		case s.Locality == LocalityVPSOnly:
			add("reuse does not go with locality: vps-only")
		}
	}
	for _, a := range append(append([]string{}, s.Arch...), s.TargetArch) {
		if !knownArch[a] {
			add("unknown architecture %q (amd64, arm64)", a)
		}
	}
	for n, svc := range s.Services {
		if !namePattern.MatchString(n) {
			add("invalid service name %q", n)
		}
		if err := CheckImage(svc.Image); err != nil {
			add("service %q: %v", n, err)
		}
		for k, v := range svc.Env {
			if !envPattern.MatchString(k) {
				add("service %q: invalid env name %q", n, k)
			}
			if strings.ContainsAny(v, "\r\n") {
				add("service %q: env %s must be a single line", n, k)
			}
		}
		for _, t := range svc.Tmpfs {
			if !path.IsAbs(t) || strings.ContainsAny(t, ":, ") {
				add("service %q: tmpfs %q must be an absolute path without options", n, t)
			}
		}
		if svc.CPUs < 0 || svc.CPUs > 64 {
			add("service %q: cpus must be between 0 and 64", n)
		}
	}
	for _, o := range append(append([]string{}, s.Outputs.Artifacts...), s.Outputs.Reports...) {
		if err := ValidateRelPath(o); err != nil {
			add("output %q: %v", o, err)
		}
	}
	for k, v := range s.Env {
		if !envPattern.MatchString(k) {
			add("invalid env name %q", k)
		}
		if strings.ContainsAny(v, "\r\n") {
			add("env %s must be a single line", k)
		}
	}
	for _, k := range s.Secrets {
		if !envPattern.MatchString(k) {
			add("invalid secret name %q", k)
		}
	}
	for _, t := range s.AvoidTags {
		if !namePattern.MatchString(t) {
			add("invalid tag %q", t)
		}
	}
	for _, c := range s.Cache {
		if !knownCacheDir[c] {
			add("unknown cache %q", c)
		}
	}
	return errors.Join(errs...)
}

// ValidateRelPath accepts clean paths inside the project root.
func ValidateRelPath(p string) error {
	if p == "" {
		return errors.New("empty path")
	}
	if path.IsAbs(p) || strings.HasPrefix(p, "\\") || (len(p) > 1 && p[1] == ':') {
		return errors.New("must be relative")
	}
	c := path.Clean(p)
	if c == ".." || strings.HasPrefix(c, "../") {
		return errors.New("must stay inside the project")
	}
	return nil
}

// ValidName reports whether s is a valid project, job, tag or service name.
func ValidName(s string) bool { return namePattern.MatchString(s) }
