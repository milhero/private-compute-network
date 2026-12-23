package main

import (
	"bytes"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
)

// fakeWSL answers like wsl.exe of that version, with these distributions, and writes down how it was called.
func fakeWSL(t *testing.T, version string, distributions ...string) (w wsl, said *bytes.Buffer, calls func() string) {
	t.Helper()
	if goruntime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := `#!/bin/sh
echo "$*" >> '` + log + `'
case "$1" in
	--version) [ -n "` + version + `" ] || exit 1; printf 'WSL-Version: ` + version + `\nKernelversion: 6.18.58.1-1\n' ;;
	--list) printf '` + strings.Join(distributions, "\\n") + `\n' ;;
	--distribution) echo "env $WSLENV" >> '` + log + `'; cat >> '` + log + `' ;;
esac
`
	exe := filepath.Join(dir, "wsl")
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	said = &bytes.Buffer{}
	return wsl{exe: exe, out: said}, said, func() string { b, _ := os.ReadFile(log); return string(b) }
}

func TestWSLReady(t *testing.T) {
	w, _, _ := fakeWSL(t, "2.4.4.0")
	if err := w.ready(t.Context()); err != nil {
		t.Error(err)
	}
	w, _, _ = fakeWSL(t, "2.3.26.0")
	if err := w.ready(t.Context()); err == nil || !strings.Contains(err.Error(), "wsl --update") {
		t.Errorf("an old WSL: %v", err)
	}
	w, said, calls := fakeWSL(t, "")
	if err := w.ready(t.Context()); err == nil || !strings.Contains(err.Error(), "restart Windows") {
		t.Errorf("no WSL: %v", err)
	}
	if !strings.Contains(calls(), "--install --no-distribution") || !strings.Contains(said.String(), "missing") {
		t.Errorf("it does not install WSL: %s\n%s", calls(), said)
	}
}

func TestWSLDistribution(t *testing.T) {
	w, _, _ := fakeWSL(t, "3.0.5.0", "Ubuntu", "pcn-old")
	if w.exists(t.Context()) {
		t.Error("another distribution counts")
	}
	if err := w.handOn(t.Context(), []string{"check"}); err == nil || !strings.Contains(err.Error(), "service install") {
		t.Errorf("a command without the distribution: %v", err)
	}
	t.Setenv("PCN_HOME", t.TempDir())
	t.Setenv("WSLENV", "GOPATH/p")
	w, _, calls := fakeWSL(t, "3.0.5.0", "Ubuntu", "pcn")
	if !w.exists(t.Context()) {
		t.Error("the distribution is not found")
	}
	if err := w.prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--distribution pcn --user root", "need docker.io", "env GOPATH/p:PCN_WINDOWS_CONFIG/up"} {
		if !strings.Contains(strings.ReplaceAll(calls(), "$need docker.io", "need docker.io"), want) {
			t.Errorf("%q is missing in\n%s", want, calls())
		}
	}
}
