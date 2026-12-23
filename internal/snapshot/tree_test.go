package snapshot

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestTree(t *testing.T) {
	repo := t.TempDir()
	run(t, repo, "git", "init", "-q")
	write(t, filepath.Join(repo, "a.txt"), "a")
	write(t, filepath.Join(repo, "dir", "b.txt"), "b")
	attached := filepath.Join(t.TempDir(), "x")
	write(t, attached, "1")
	tree := func(attach ...Attachment) string {
		t.Helper()
		var buf bytes.Buffer
		info, err := CreateWith(repo, &buf, DefaultMaxBytes, attach)
		if err != nil {
			t.Fatal(err)
		}
		// The hub gets the same answer from the archive.
		got, err := Tree(&buf, DefaultMaxBytes)
		if err != nil || got != info.Tree || len(got) != 64 {
			t.Fatalf("%v: %q, packed %q", err, got, info.Tree)
		}
		return got
	}
	first := tree()
	old := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(repo, "a.txt"), old, old)
	run(t, repo, "git", "add", ".")
	if tree() != first {
		t.Error("times or the git state count")
	}
	seen := map[string]string{first: "first"}
	change := func(what string, attach ...Attachment) {
		t.Helper()
		if got := tree(attach...); seen[got] != "" {
			t.Errorf("%s: same as %s", what, seen[got])
		} else {
			seen[got] = what
		}
	}
	change("attachment", Attachment{Name: "x", Path: attached})
	write(t, filepath.Join(repo, "a.txt"), "b")
	change("content")
	os.Rename(filepath.Join(repo, "a.txt"), filepath.Join(repo, "c.txt"))
	change("name")
	if runtime.GOOS != "windows" {
		os.Chmod(filepath.Join(repo, "c.txt"), 0o755)
		change("mode")
		os.Remove(filepath.Join(repo, "c.txt"))
		os.Symlink("dir/b.txt", filepath.Join(repo, "c.txt"))
		change("link")
	}
}

func TestTreeRefusesArchivesWithTwoReadings(t *testing.T) {
	file := func(name string) *tar.Header { return &tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644} }
	for what, entries := range map[string][]*tar.Header{
		"twice":        {file("a"), file("a")},
		"twice, dot":   {file("a"), file("./a")},
		"outside":      {file("../a")},
		"special file": {{Name: "a", Typeflag: tar.TypeFifo}},
	} {
		if got, err := Tree(evil(t, entries...), DefaultMaxBytes); err == nil {
			t.Errorf("%s: %s", what, got)
		}
	}
	if _, err := Tree(evil(t, &tar.Header{Name: "a", Typeflag: tar.TypeReg, Size: 10}), 5); err == nil {
		t.Error("larger than allowed")
	}
}
