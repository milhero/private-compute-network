package paths

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestHubIn(t *testing.T) {
	dir := t.TempDir()
	unit := filepath.Join(t.TempDir(), "pcn-hub.service")
	if hubIn(dir, unit) {
		t.Fatal("a hub in an empty folder")
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		// An agent keeps its files here and lets nobody else look.
		os.Chmod(dir, 0)
		if hubIn(dir, unit) {
			t.Fatal("took an agent's folder for a hub")
		}
		os.WriteFile(unit, nil, 0o600)
		if !hubIn(dir, unit) {
			t.Fatal("missed a hub it may not look at")
		}
		os.Chmod(dir, 0o700)
	}
	os.WriteFile(filepath.Join(dir, "hub.yml"), nil, 0o600)
	if !hubIn(dir, unit) {
		t.Fatal("missed a hub")
	}
}
