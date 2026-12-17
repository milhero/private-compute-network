// Package paths knows where pcn keeps its configuration and data on each operating system.
package paths

import (
	"os"
	"path/filepath"
	"runtime"
)

// AppName is the folder name on macOS and Windows.
const AppName = "Private Compute Network"

// Paths are the two folders of a device.
type Paths struct {
	// Config holds settings, keys and certificates.
	Config string
	// Data holds job folders, caches and the local spool.
	Data string
}

// ForOS returns the folders for the current user. PCN_HOME overrides both (the Linux service sets
// it to /var/lib/pcn).
func ForOS() (Paths, error) {
	if h := os.Getenv("PCN_HOME"); h != "" {
		return Paths{Config: filepath.Join(h, "config"), Data: filepath.Join(h, "data")}, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, err
	}
	switch runtime.GOOS {
	case "darwin":
		base := filepath.Join(home, "Library", "Application Support", AppName)
		return Paths{Config: filepath.Join(base, "config"), Data: filepath.Join(base, "data")}, nil
	case "windows":
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			base = filepath.Join(home, "AppData", "Local")
		}
		base = filepath.Join(base, AppName)
		return Paths{Config: filepath.Join(base, "config"), Data: filepath.Join(base, "data")}, nil
	default:
		cfg := os.Getenv("XDG_CONFIG_HOME")
		if cfg == "" {
			cfg = filepath.Join(home, ".config")
		}
		data := os.Getenv("XDG_DATA_HOME")
		if data == "" {
			data = filepath.Join(home, ".local", "share")
		}
		return Paths{Config: filepath.Join(cfg, "pcn"), Data: filepath.Join(data, "pcn")}, nil
	}
}
