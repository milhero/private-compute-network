package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExecutableIsTheLinkOnThePath(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	link := filepath.Join(dir, filepath.Base(exe))

	// Another program of the same name is not this one.
	if err := os.WriteFile(link, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := Executable(); err != nil || got != exe {
		t.Fatal(got, err)
	}
	os.Remove(link)
	if err := os.Symlink(exe, link); err != nil {
		t.Skip(err)
	}
	if got, err := Executable(); err != nil || got != link {
		t.Fatal(got, err)
	}
}
