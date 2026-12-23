package main

import (
	"io/fs"
	"testing"

	"github.com/milhero/private-compute-network/deploy"
)

func TestStays(t *testing.T) {
	for exe, want := range map[string]bool{
		"/usr/bin/pcn-agent":          true,
		"/opt/homebrew/bin/pcn-agent": true,
		"/home/ann/pcn/pcn-agent":     false,
		"/tmp/pcn-agent":              false,
	} {
		if stays(exe) != want {
			t.Errorf("%s: %v", exe, !want)
		}
	}
}

// What the scripts read has to come with the program.
func TestScriptsAreInside(t *testing.T) {
	for _, name := range []string{
		"linux/install-agent.sh", "linux/uninstall-agent.sh", "linux/pcn-agent.service.in", "linux/pcn-isolation.service",
		"linux/pcn-isolation.nft.in", "linux/pcn-awake.rules",
		"macos/install-agent.sh", "macos/uninstall-agent.sh", "macos/pcn.agent.plist.in", "macos/pcn.isolation.plist",
		"macos/pcn-isolation.in", "macos/pcn-isolation.pf.in",
	} {
		if b, err := fs.ReadFile(deploy.Files, name); err != nil || len(b) == 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
}
