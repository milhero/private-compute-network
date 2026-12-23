// Package paths knows where pcn keeps its configuration and data on each operating system.
package paths

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// AppName is the folder name on macOS and Windows.
const AppName = "Private Compute Network"

// The folders of the Linux service account.
const (
	SystemConfig = "/etc/pcn"
	SystemData   = "/var/lib/pcn"
)

// Paths are the two folders of a device.
type Paths struct {
	// Config holds settings, keys and certificates.
	Config string
	// Data holds job folders, caches and the local spool.
	Data string
}

// ForOS returns the folders for the current user. PCN_HOME puts both below one folder;
// PCN_CONFIG_DIR and PCN_DATA_DIR set them one by one (the Linux service uses /etc/pcn and
// /var/lib/pcn).
func ForOS() (Paths, error) {
	p, err := forOS()
	if err != nil {
		return p, err
	}
	if d := os.Getenv("PCN_CONFIG_DIR"); d != "" {
		p.Config = d
	}
	if d := os.Getenv("PCN_DATA_DIR"); d != "" {
		p.Data = d
	}
	return p, nil
}

// Hub returns the folders of the hub. On Linux these are the system folders for root, for the service
// account that owns them and wherever a hub is set up there already; otherwise the hub belongs to the
// current user and gets a folder of its own next to the device's files.
func Hub() (Paths, error) {
	if runtime.GOOS == "linux" && os.Getenv("PCN_HOME") == "" && systemHub() {
		return Paths{Config: SystemConfig, Data: SystemData}, nil
	}
	p, err := forOS()
	if err != nil {
		return p, err
	}
	return Paths{Config: filepath.Join(p.Config, "hub"), Data: filepath.Join(p.Data, "hub")}, nil
}

func systemHub() bool {
	return os.Geteuid() == 0 || ownedBySelf(SystemConfig) || hubIn(SystemConfig, "/etc/systemd/system/pcn-hub.service")
}

// hubIn reports whether a hub is set up in dir. An agent keeps its files there too and lets nobody else
// look; then the hub's service tells.
func hubIn(dir, unit string) bool {
	_, err := os.Stat(filepath.Join(dir, "hub.yml"))
	if errors.Is(err, os.ErrPermission) {
		_, err = os.Stat(unit)
	}
	return err == nil
}

func forOS() (Paths, error) {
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
		// The service account owns the system folders and uses them without further settings, so
		// `pcn-agent join`, which runs as that account, and the systemd unit agree.
		if ownedBySelf(SystemConfig) {
			return Paths{Config: SystemConfig, Data: SystemData}, nil
		}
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
