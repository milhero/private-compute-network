package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/milhero/private-compute-network/api"
)

// LocalFile holds the settings the desktop app changed. The agent writes it and reads it after
// agent.yml, which stays as the person wrote it.
const LocalFile = "agent.local.yml"

// Local is the content of agent.local.yml; a nil field leaves agent.yml's value.
type Local struct {
	WhileActive *string      `yaml:"while_active,omitempty"`
	Limits      *LocalLimits `yaml:"limits,omitempty"`
	CacheLimit  *api.Bytes   `yaml:"cache_limit,omitempty"`
}

// LocalLimits are the limits the desktop app may change.
type LocalLimits struct {
	CPUs   *float64   `yaml:"cpus,omitempty"`
	Memory *api.Bytes `yaml:"memory,omitempty"`
	GPU    *bool      `yaml:"gpu,omitempty"`
}

var localKeys = map[string][]string{"while_active": nil, "limits": {"cpus", "memory", "gpu"}, "cache_limit": nil}

// LoadLocal reads agent.local.yml from dir; a missing file is empty. Keys it does not know are
// ignored with a warning, so the file cannot change what only agent.yml may set.
func LoadLocal(dir string) (Local, error) {
	var l Local
	path := filepath.Join(dir, LocalFile)
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	var raw map[string]any
	if err := yaml.Unmarshal(b, &raw); err != nil {
		return l, fmt.Errorf("%s: %w", path, err)
	}
	for k, v := range raw {
		sub, ok := localKeys[k]
		if !ok {
			slog.Default().Warn("ignoring a setting agent.local.yml may not change", "file", path, "key", k)
			continue
		}
		if m, isMap := v.(map[string]any); isMap {
			for kk := range m {
				if !slices.Contains(sub, kk) {
					slog.Default().Warn("ignoring a setting agent.local.yml may not change", "file", path, "key", k+"."+kk)
				}
			}
		}
	}
	if err := yaml.NewDecoder(bytes.NewReader(b)).Decode(&l); err != nil && !errors.Is(err, io.EOF) {
		return l, fmt.Errorf("%s: %w", path, err)
	}
	return l, nil
}

// SaveLocal writes agent.local.yml atomically.
func SaveLocal(dir string, l Local) error {
	return saveYAML(filepath.Join(dir, LocalFile), l)
}

// Apply sets the fields the local file holds.
func (l Local) Apply(a *Agent) {
	if l.WhileActive != nil {
		a.Presence.WhileActive = *l.WhileActive
	}
	if l.CacheLimit != nil {
		a.CacheLimit = *l.CacheLimit
	}
	if l.Limits != nil {
		if l.Limits.CPUs != nil {
			a.Limits.CPUs = *l.Limits.CPUs
		}
		if l.Limits.Memory != nil {
			a.Limits.Memory = *l.Limits.Memory
		}
		if l.Limits.GPU != nil {
			a.Limits.GPU = *l.Limits.GPU
		}
	}
}
