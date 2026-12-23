package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInitWritesTheProjectFile(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "My Shop")
	if err := os.MkdirAll(filepath.Join(repo, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (int, *testApp) {
		app := newApp(t, filepath.Join(repo, "src")) // from a folder below the root
		return app.Execute(context.Background(), args), app
	}
	if code, app := run("init"); code == 0 || !strings.Contains(app.err.String(), "git init") {
		t.Fatalf("without git: %d %s", code, app.err)
	}
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if code, app := run("run", "test"); code == 0 || !strings.Contains(app.err.String(), "pcn init writes one") {
		t.Fatalf("no file: %d %s", code, app.err)
	}
	os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module x\n\ngo 1.27\n"), 0o644)
	path := filepath.Join(repo, ".pcn.yml")

	code, app := run("init", "--print")
	if _, err := os.Stat(path); code != 0 || err == nil || !strings.Contains(app.out.String(), "go test ./...") {
		t.Fatalf("--print: %d %s %s", code, app.out, app.err)
	}
	if code, app := run("init"); code != 0 || !strings.Contains(app.out.String(), "found:  Go\n") || !strings.Contains(app.out.String(), "pcn run test") {
		t.Fatalf("%d %s %s", code, app.out, app.err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "\nproject: my-shop\n") {
		t.Fatalf("%s", b)
	}

	os.WriteFile(path, []byte("mine"), 0o644)
	if code, app := run("init"); code == 0 || !strings.Contains(app.err.String(), "is there already") {
		t.Fatalf("%d %s", code, app.err)
	}
	if b, _ := os.ReadFile(path); string(b) != "mine" {
		t.Fatal("overwrote the file")
	}
	if code, _ := run("init", "--force"); code != 0 {
		t.Fatal("--force refused")
	}

	// A project can bring .pcn.yml as a link to a file of the user.
	if runtime.GOOS == "windows" {
		return
	}
	other := filepath.Join(t.TempDir(), "profile")
	os.Remove(path)
	if err := os.Symlink(other, path); err != nil {
		t.Fatal(err)
	}
	if code, _ := run("init"); code == 0 {
		t.Error("wrote through a link")
	}
	if code, _ := run("init", "--force"); code != 0 {
		t.Error("--force refused")
	}
	if _, err := os.Lstat(other); err == nil {
		t.Error("wrote through a link")
	}
}
