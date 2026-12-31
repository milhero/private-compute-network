package snapshot

import (
	"archive/tar"
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %v %s", args, err, out)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCreateWorkingTree(t *testing.T) {
	repo := t.TempDir()
	run(t, repo, "git", "init", "-q")
	run(t, repo, "git", "config", "user.email", "t@example.com")
	run(t, repo, "git", "config", "user.name", "t")
	write(t, filepath.Join(repo, ".gitignore"), "ignored.txt\nnode_modules/\n")
	write(t, filepath.Join(repo, "tracked.txt"), "v1")
	write(t, filepath.Join(repo, "deleted.txt"), "x")
	run(t, repo, "git", "add", ".")
	run(t, repo, "git", "commit", "-q", "-m", "init")
	write(t, filepath.Join(repo, "tracked.txt"), "v2 uncommitted")
	write(t, filepath.Join(repo, "untracked.txt"), "new")
	write(t, filepath.Join(repo, "ignored.txt"), "secret")
	write(t, filepath.Join(repo, "node_modules", "x.js"), "dep")
	os.Remove(filepath.Join(repo, "deleted.txt"))

	var buf bytes.Buffer
	info, err := Create(repo, &buf, DefaultMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Dirty || info.Commit == "" {
		t.Fatalf("info %+v", info)
	}
	dest := t.TempDir()
	if err := Extract(&buf, dest, DefaultMaxBytes); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "tracked.txt")); string(b) != "v2 uncommitted" {
		t.Fatalf("tracked: %q", b)
	}
	for _, want := range []string{"untracked.txt", ".gitignore"} {
		if _, err := os.Stat(filepath.Join(dest, want)); err != nil {
			t.Errorf("%s missing", want)
		}
	}
	for _, absent := range []string{"ignored.txt", "node_modules/x.js", "deleted.txt", ".git"} {
		if _, err := os.Stat(filepath.Join(dest, absent)); err == nil {
			t.Errorf("%s should not be in the snapshot", absent)
		}
	}
}

func TestCreateNamesWhatItLeavesOut(t *testing.T) {
	repo, lib := t.TempDir(), t.TempDir()
	for _, dir := range []string{repo, lib} {
		run(t, dir, "git", "init", "-q")
		write(t, filepath.Join(dir, "a.txt"), "a")
		run(t, dir, "git", "add", ".")
		run(t, dir, "git", "-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-q", "-m", "init")
	}
	run(t, repo, "git", "-c", "protocol.file.allow=always", "submodule", "add", "-q", lib, "vendor/lib")
	write(t, filepath.Join(repo, "other", "b.txt"), "b")
	run(t, filepath.Join(repo, "other"), "git", "init", "-q")

	info, err := Create(repo, io.Discard, DefaultMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"other", "vendor/lib"}; !slices.Equal(slices.Sorted(slices.Values(info.Nested)), want) {
		t.Errorf("left out %q, want %q", info.Nested, want)
	}
}

func evil(t *testing.T, entries ...*tar.Header) *bytes.Buffer {
	var buf bytes.Buffer
	zw, _ := zstd.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, h := range entries {
		tw.WriteHeader(h)
		if h.Typeflag == tar.TypeReg {
			tw.Write(make([]byte, h.Size))
		}
	}
	tw.Close()
	zw.Close()
	return &buf
}

func TestRootTellsAMissingGitFromAMissingRepository(t *testing.T) {
	if _, err := Root(t.TempDir()); err == nil || !strings.Contains(err.Error(), "not inside a git repository") {
		t.Errorf("no repository: %v", err)
	}
	if runtime.GOOS == "windows" {
		t.Skip("the rest needs a shell script as git")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if _, err := Root(t.TempDir()); err == nil || !strings.Contains(err.Error(), "git is missing") {
		t.Errorf("no git: %v", err)
	}
	// A Mac without Apple's developer tools has a git that only says so.
	stub := "#!/bin/sh\necho 'xcode-select: note: No developer tools were found' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Root(t.TempDir()); err == nil || !strings.Contains(err.Error(), "git is missing") {
		t.Errorf("git without the tools: %v", err)
	}
	for system, want := range map[string]string{"darwin": "xcode-select --install", "windows": "winget install Git.Git", "linux": "package git"} {
		if got := getGit(system); !strings.Contains(got, want) {
			t.Errorf("%s: %s", system, got)
		}
	}
}

func TestExtractRejectsEscapes(t *testing.T) {
	cases := map[string][]*tar.Header{
		"dotdot":   {{Name: "../x", Typeflag: tar.TypeReg, Size: 1, Mode: 0o644}},
		"absolute": {{Name: "/etc/x", Typeflag: tar.TypeReg, Size: 1, Mode: 0o644}},
		"symlink out": {
			{Name: "l", Typeflag: tar.TypeSymlink, Linkname: "../../etc", Mode: 0o777},
		},
		"through symlink": {
			{Name: "l", Typeflag: tar.TypeSymlink, Linkname: "sub", Mode: 0o777},
			{Name: "sub/../../x", Typeflag: tar.TypeReg, Size: 1, Mode: 0o644},
		},
		"device": {{Name: "dev", Typeflag: tar.TypeChar, Mode: 0o644}},
		"chained symlinks": {
			{Name: "a/b", Typeflag: tar.TypeDir, Mode: 0o755},
			{Name: "a/b/up", Typeflag: tar.TypeSymlink, Linkname: "..", Mode: 0o777},
			{Name: "a/b/up/x", Typeflag: tar.TypeSymlink, Linkname: "../..", Mode: 0o777},
		},
		// Each link stays inside on its own; followed together, the second leads out, because
		// "top" lands at the root, not where its name suggests.
		"link through a link to the root": {
			{Name: "d1/d2/d3", Typeflag: tar.TypeDir, Mode: 0o755},
			{Name: "d1/d2/d3/top", Typeflag: tar.TypeSymlink, Linkname: "../../..", Mode: 0o777},
			{Name: "d1/d2/d3/out", Typeflag: tar.TypeSymlink, Linkname: "top/../x", Mode: 0o777},
		},
		// The link is checked while "sub" is a directory; a later entry makes "sub" a link to
		// the root, after which the earlier link leads out.
		"directory turned into a link later": {
			{Name: "d/sub", Typeflag: tar.TypeDir, Mode: 0o755},
			{Name: "d/out", Typeflag: tar.TypeSymlink, Linkname: "sub/../../x", Mode: 0o777},
			{Name: "d/sub", Typeflag: tar.TypeSymlink, Linkname: "..", Mode: 0o777},
		},
	}
	for name, entries := range cases {
		parent := t.TempDir()
		dest := filepath.Join(parent, "dest")
		if err := Extract(evil(t, entries...), dest, DefaultMaxBytes); err == nil {
			t.Errorf("%s: expected error", name)
		}
		if _, err := os.Stat(filepath.Join(parent, "x")); err == nil {
			t.Errorf("%s: file written outside", name)
		}
	}
}

func TestExtractDoesNotWriteThroughExistingSymlink(t *testing.T) {
	parent := t.TempDir()
	dest := filepath.Join(parent, "dest")
	os.MkdirAll(dest, 0o755)
	outside := filepath.Join(parent, "outside")
	os.MkdirAll(outside, 0o755)
	os.Symlink(outside, filepath.Join(dest, "reports"))
	err := Extract(evil(t, &tar.Header{Name: "reports/junit.xml", Typeflag: tar.TypeReg, Size: 3, Mode: 0o644}), dest, DefaultMaxBytes)
	if err == nil {
		t.Fatal("write through symlinked directory accepted")
	}
	if _, err := os.Stat(filepath.Join(outside, "junit.xml")); err == nil {
		t.Fatal("file written outside through symlink")
	}
}

func TestPackOutputsReportsMissing(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "coverage", "a.json"), "{}")
	write(t, filepath.Join(root, "junit.xml"), "<x/>")
	var buf bytes.Buffer
	missing, err := Pack(root, []string{"coverage", "junit.xml", "nope.xml"}, &buf, DefaultMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || missing[0] != "nope.xml" {
		t.Fatalf("missing %v", missing)
	}
	dest := t.TempDir()
	if err := Extract(&buf, dest, DefaultMaxBytes); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "coverage", "a.json")); err != nil {
		t.Fatal("directory output not packed")
	}
}

func TestSizeLimit(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "big"), string(make([]byte, 2048)))
	var buf bytes.Buffer
	if _, err := Pack(root, []string{"big"}, &buf, 1024); err == nil {
		t.Fatal("size limit ignored when packing")
	}
}

func TestPackRefusesSymlinkedParent(t *testing.T) {
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "agent.key"), []byte("secret"), 0o600)
	root := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "reports")); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := Pack(root, []string{"reports/agent.key"}, &buf, 1<<20); err == nil {
		t.Fatal("followed a symlinked directory out of the job")
	}
	// The link itself may be returned, but only as a link.
	buf.Reset()
	if _, err := Pack(root, []string{"reports"}, &buf, 1<<20); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if err := Extract(&buf, dest, 1<<20); err == nil {
		if b, err := os.ReadFile(filepath.Join(dest, "reports", "agent.key")); err == nil && string(b) == "secret" {
			t.Fatal("secret content leaked through link")
		}
	}
	if _, err := Pack(root, []string{"../x"}, &buf, 1<<20); err == nil {
		t.Fatal("accepted path leaving root")
	}
}

func TestExtractFilteredSkipsUndeclared(t *testing.T) {
	var buf bytes.Buffer
	zw, _ := zstd.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, n := range []string{"reports/junit.xml", ".git/hooks/pre-commit", "reportsx/evil"} {
		tw.WriteHeader(&tar.Header{Name: n, Mode: 0o755, Size: 1, Typeflag: tar.TypeReg})
		tw.Write([]byte("x"))
	}
	tw.WriteHeader(&tar.Header{Name: "reports/link", Linkname: "../.git", Typeflag: tar.TypeSymlink})
	tw.Close()
	zw.Close()
	dest := t.TempDir()
	allow := func(name string, typ byte) bool {
		return typ != tar.TypeSymlink && (name == "reports" || len(name) > 8 && name[:8] == "reports/")
	}
	if err := ExtractFiltered(&buf, dest, 1<<20, allow); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{".git/hooks/pre-commit", "reportsx/evil", "reports/link"} {
		if _, err := os.Lstat(filepath.Join(dest, n)); err == nil {
			t.Errorf("%s extracted", n)
		}
	}
	if _, err := os.Stat(filepath.Join(dest, "reports/junit.xml")); err != nil {
		t.Fatal("declared output missing")
	}
}

func TestExtractNeverCreatesDirsOutside(t *testing.T) {
	outside := t.TempDir()
	dest := t.TempDir()
	os.Symlink(outside, filepath.Join(dest, "out"))
	var buf bytes.Buffer
	zw, _ := zstd.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	tw.WriteHeader(&tar.Header{Name: "out/new/dir/file", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg})
	tw.Write([]byte("x"))
	tw.Close()
	zw.Close()
	if err := Extract(&buf, dest, 1<<20); err == nil {
		t.Fatal("wrote through symlinked directory")
	}
	if _, err := os.Stat(filepath.Join(outside, "new")); err == nil {
		t.Fatal("created a directory outside")
	}
}

func TestAttachmentsTravelWithTheSnapshot(t *testing.T) {
	repo := t.TempDir()
	run(t, repo, "git", "init", "-q")
	write(t, filepath.Join(repo, "a.txt"), "a")
	write(t, filepath.Join(repo, ".pcn", "attach", "schema.sql"), "from the tree")
	outside := filepath.Join(t.TempDir(), "dump.sql")
	write(t, outside, "dump")
	link := filepath.Join(t.TempDir(), "link.sql")
	os.Symlink(outside, link)

	var buf bytes.Buffer
	if _, err := CreateWith(repo, &buf, DefaultMaxBytes, []Attachment{{Name: "schema.sql", Path: link}}); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if err := Extract(&buf, dest, DefaultMaxBytes); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(filepath.Join(dest, ".pcn", "attach", "schema.sql"))
	b, _ := os.ReadFile(filepath.Join(dest, ".pcn", "attach", "schema.sql"))
	if err != nil || !fi.Mode().IsRegular() || string(b) != "dump" {
		t.Fatalf("attachment %v %q", err, b)
	}
	for _, bad := range []Attachment{{Name: "../x", Path: outside}, {Name: "x", Path: t.TempDir()}, {Name: "x", Path: "/does/not/exist"}} {
		if _, err := CreateWith(repo, io.Discard, DefaultMaxBytes, []Attachment{bad}); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}
