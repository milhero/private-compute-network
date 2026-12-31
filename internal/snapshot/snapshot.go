// Package snapshot packs a project's working tree (tracked files plus uncommitted changes, without
// ignored files) and job outputs as tar+zstd, and extracts such archives safely.
package snapshot

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// DefaultMaxBytes bounds snapshots and extractions (uncompressed).
const DefaultMaxBytes = 2 << 30

const (
	// maxWindow is how far back a compressed archive may refer. The decoder keeps that much in memory,
	// and the archive says how much it is.
	maxWindow = 128 << 20
	// maxHeaders is what headers and padding may add to the files of an archive.
	maxHeaders = 1 << 30
)

// Read opens a compressed archive whose files take up to maxBytes. It bounds the memory for unpacking
// and the length as a whole; the caller adds up the files. close must be called at the end.
func Read(r io.Reader, maxBytes int64) (tr *tar.Reader, close func(), err error) {
	zr, err := zstd.NewReader(r, zstd.WithDecoderMaxWindow(maxWindow))
	if err != nil {
		return nil, nil, err
	}
	return tar.NewReader(&bounded{zr, maxBytes + maxHeaders}), zr.Close, nil
}

// bounded fails with ErrTooLarge past its limit. An end there would look like the end of the archive
// and hide the files behind it.
type bounded struct {
	r    io.Reader
	left int64
}

func (b *bounded) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if b.left -= int64(n); b.left < 0 {
		return 0, ErrTooLarge
	}
	return n, err
}

// ErrTooLarge is returned when an archive exceeds its size limit.
var ErrTooLarge = errors.New("archive exceeds size limit")

// Info describes a created snapshot.
type Info struct {
	Root   string
	Commit string
	Dirty  bool
	Files  int
	Bytes  int64
	// Tree stands for the files and nothing else: equal for two snapshots with the same files, also
	// when their times or the commit differ.
	Tree string
	// Nested are the folders with a repository of their own, git submodules above all. git lists them as
	// one entry, and their files are not in the snapshot.
	Nested []string
}

// NotIgnored returns those of the paths below root that git would pick up: files a job writes there are
// part of the next snapshot.
func NotIgnored(root string, paths []string) []string {
	var out []string
	for _, p := range paths {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(p))); err != nil {
			continue
		}
		var ee *exec.ExitError
		if _, err := git(root, "check-ignore", "-q", "--", p); errors.As(err, &ee) && ee.ExitCode() == 1 {
			out = append(out, p)
		}
	}
	return out
}

// Root returns the top level of the git repository containing dir.
func Root(dir string) (string, error) {
	out, err := git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		if missing := HasGit(); missing != nil {
			return "", missing
		}
		return "", fmt.Errorf("%s is not inside a git repository", dir)
	}
	return filepath.FromSlash(strings.TrimSpace(string(out))), nil // git writes C:/Users on Windows
}

// AttachDir is where attached files appear in a snapshot, relative to the project root.
const AttachDir = ".pcn/attach"

// Attachment is a file from outside the working tree that travels with a snapshot, such as a
// schema dump a deploy script prepared. It appears as AttachDir/Name.
type Attachment struct {
	Name string
	Path string
}

var attachName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// Create writes the working tree of the repository at root to w.
func Create(root string, w io.Writer, maxBytes int64) (Info, error) {
	return CreateWith(root, w, maxBytes, nil)
}

// CreateWith is Create plus attached files.
func CreateWith(root string, w io.Writer, maxBytes int64, attach []Attachment) (Info, error) {
	info := Info{Root: root}
	if out, err := git(root, "rev-parse", "HEAD"); err == nil {
		info.Commit = strings.TrimSpace(string(out))
	}
	if out, err := git(root, "status", "--porcelain", "--untracked-files=normal"); err == nil {
		info.Dirty = len(bytes.TrimSpace(out)) > 0
	}
	list, err := git(root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return info, fmt.Errorf("list files: %w", err)
	}
	seen := map[string]bool{}
	var names []string
	for _, n := range strings.Split(string(list), "\x00") {
		if n != "" && !seen[n] && !strings.HasPrefix(n, AttachDir+"/") {
			seen[n] = true
			names = append(names, n)
		}
	}
	extra := map[string]string{}
	for _, a := range attach {
		if !attachName.MatchString(a.Name) {
			return info, fmt.Errorf("attachment name %q: use letters, digits, dot, dash and underscore", a.Name)
		}
		path, err := filepath.EvalSymlinks(a.Path)
		if err != nil {
			return info, fmt.Errorf("attachment %s: %w", a.Name, err)
		}
		fi, err := os.Stat(path)
		if err != nil {
			return info, fmt.Errorf("attachment %s: %w", a.Name, err)
		}
		if !fi.Mode().IsRegular() {
			return info, fmt.Errorf("attachment %s: %s is not a regular file", a.Name, a.Path)
		}
		name := AttachDir + "/" + a.Name
		if _, dup := extra[name]; dup {
			return info, fmt.Errorf("attachment %s given twice", a.Name)
		}
		extra[name] = path
		names = append(names, name)
	}
	var t tree
	n, size, err := pack(root, names, w, maxBytes, false, extra, &t, &info.Nested)
	info.Files, info.Bytes, info.Tree = n, size, t.sum()
	return info, err
}

// Pack writes the given paths below root (files or whole directories) to w. Paths that do not exist
// are returned in missing; they are not an error, because a failing test run may not produce them.
//
// The tree below root may have been written by an untrusted job, so a declared path whose parent
// resolves outside root (through a symlinked directory) is refused, and symlinks are stored as
// links, never followed.
func Pack(root string, paths []string, w io.Writer, maxBytes int64) (missing []string, err error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, p := range paths {
		clean, err := cleanName(p)
		if err != nil {
			return missing, err
		}
		full := filepath.Join(realRoot, filepath.FromSlash(clean))
		if _, err := os.Lstat(full); err != nil {
			missing = append(missing, p)
			continue
		}
		if err := insideDir(realRoot, filepath.Dir(full)); err != nil {
			return missing, fmt.Errorf("%s: %w", p, err)
		}
		err = filepath.WalkDir(full, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(realRoot, path)
			if err != nil {
				return err
			}
			names = append(names, filepath.ToSlash(rel))
			return nil
		})
		if err != nil {
			return missing, err
		}
	}
	_, _, err = pack(realRoot, names, w, maxBytes, true, nil, nil, nil)
	return missing, err
}

// pack writes names below root and adds them to t if that is set; a name in extra is read from the path
// it maps to instead. Names that are folders are left out and end up in nested if that is set.
func pack(root string, names []string, w io.Writer, maxBytes int64, strict bool, extra map[string]string, t *tree, nested *[]string) (files int, total int64, err error) {
	zw, err := zstd.NewWriter(w, zstd.WithEncoderLevel(zstd.SpeedDefault))
	if err != nil {
		return 0, 0, err
	}
	tw := tar.NewWriter(zw)
	for _, name := range names {
		full := filepath.Join(root, filepath.FromSlash(name))
		if p, ok := extra[name]; ok {
			full = p
		}
		fi, err := os.Lstat(full)
		if errors.Is(err, os.ErrNotExist) && !strict {
			continue // tracked but deleted in the working tree
		}
		if err != nil {
			return files, total, err
		}
		hdr := &tar.Header{Name: name, ModTime: fi.ModTime(), Mode: 0o644, Format: tar.FormatPAX}
		switch {
		case fi.Mode().IsRegular():
			hdr.Typeflag = tar.TypeReg
			hdr.Size = fi.Size()
			if fi.Mode()&0o111 != 0 {
				hdr.Mode = 0o755
			}
		case fi.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(full)
			if err != nil {
				return files, total, err
			}
			hdr.Typeflag = tar.TypeSymlink
			hdr.Linkname = filepath.ToSlash(target)
			hdr.Mode = 0o777
		default:
			if fi.IsDir() && nested != nil {
				*nested = append(*nested, strings.TrimSuffix(name, "/"))
			}
			continue // directories come implicitly; submodules and special files are skipped
		}
		total += hdr.Size
		if total > maxBytes {
			return files, total, fmt.Errorf("%w (%d MB)", ErrTooLarge, maxBytes>>20)
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return files, total, err
		}
		what := hdr.Linkname
		if hdr.Typeflag == tar.TypeReg {
			f, err := os.Open(full)
			if err != nil {
				return files, total, err
			}
			h := sha256.New()
			_, err = io.CopyN(io.MultiWriter(tw, h), f, hdr.Size)
			f.Close()
			if err != nil {
				return files, total, fmt.Errorf("%s: %w", name, err)
			}
			what = hex.EncodeToString(h.Sum(nil))
		}
		if t != nil {
			if err := t.add(name, hdr.Typeflag, hdr.Mode, what); err != nil {
				return files, total, err
			}
		}
		files++
	}
	if err := tw.Close(); err != nil {
		return files, total, err
	}
	return files, total, zw.Close()
}

// Extract unpacks an archive into dest. It rejects absolute paths, paths leaving dest, links that
// point outside dest, writing through symlinks, and anything but files, directories and symlinks.
func Extract(r io.Reader, dest string, maxBytes int64) error {
	return ExtractFiltered(r, dest, maxBytes, nil)
}

// ExtractFiltered is Extract that skips every entry allow rejects. It is used where the archive
// comes from another device and only some paths are expected, such as job outputs.
func ExtractFiltered(r io.Reader, dest string, maxBytes int64, allow func(name string, typeflag byte) bool) error {
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	realDest, err := filepath.EvalSymlinks(dest)
	if err != nil {
		return err
	}
	tr, end, err := Read(r, maxBytes)
	if err != nil {
		return err
	}
	defer end()
	var total int64
	var links []string
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			// A later entry can turn a directory an earlier link passes through into a link, so
			// check every link again against the finished tree.
			for _, l := range links {
				dest, err := os.Readlink(l)
				if err != nil {
					continue
				}
				if err := linkStaysInside(realDest, l, dest); err != nil {
					os.Remove(l)
					rel, _ := filepath.Rel(realDest, l)
					return fmt.Errorf("%s: %w", filepath.ToSlash(rel), err)
				}
			}
			return nil
		}
		if err != nil {
			return err
		}
		name, err := cleanName(hdr.Name)
		if err != nil {
			return err
		}
		if allow != nil && !allow(name, hdr.Typeflag) {
			continue
		}
		target := filepath.Join(realDest, filepath.FromSlash(name))
		if err := ensureDirInside(realDest, filepath.Dir(target)); err != nil {
			return fmt.Errorf("%s: %w", hdr.Name, err)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			total += hdr.Size
			if total > maxBytes {
				return ErrTooLarge
			}
			if err := writeFile(target, tr, hdr); err != nil {
				return err
			}
		case tar.TypeSymlink:
			link := filepath.FromSlash(hdr.Linkname)
			if filepath.IsAbs(link) {
				return fmt.Errorf("%s: absolute symlink target", hdr.Name)
			}
			if err := linkStaysInside(realDest, target, link); err != nil {
				return fmt.Errorf("%s: %w", hdr.Name, err)
			}
			_ = os.Remove(target)
			if err := os.Symlink(link, target); err != nil {
				return err
			}
			links = append(links, target)
		default:
			return fmt.Errorf("%s: unsupported entry type %q", hdr.Name, hdr.Typeflag)
		}
	}
}

func writeFile(target string, r io.Reader, hdr *tar.Header) error {
	// Never write through an existing symlink.
	if fi, err := os.Lstat(target); err == nil && (fi.Mode()&fs.ModeSymlink != 0 || fi.IsDir()) {
		if err := os.RemoveAll(target); err != nil {
			return err
		}
	}
	mode := os.FileMode(0o644)
	if hdr.Mode&0o111 != 0 {
		mode = 0o755
	}
	tmp := target + ".pcn-tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := io.CopyN(f, r, hdr.Size); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, target)
}

func cleanName(n string) (string, error) {
	n = strings.TrimPrefix(n, "./")
	if n == "" || strings.HasPrefix(n, "/") || strings.Contains(n, "\\") || (len(n) > 1 && n[1] == ':') {
		return "", fmt.Errorf("%q: invalid path", n)
	}
	c := filepath.ToSlash(filepath.Clean(filepath.FromSlash(n)))
	if c == ".." || strings.HasPrefix(c, "../") {
		return "", fmt.Errorf("%q: path leaves the destination", n)
	}
	return c, nil
}

// ensureDirInside creates dir, but only after checking that its closest existing ancestor
// resolves inside root, so no directory is ever created outside through a symlink.
func ensureDirInside(root, dir string) error {
	existing := dir
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}
		existing = parent
	}
	if err := insideDir(root, existing); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return insideDir(root, dir)
}

// linkStaysInside follows link, as the symlink at path would, one name at a time, and fails as
// soon as it leaves root. Each name that is itself a link is resolved where it really points, so
// a chain of links that each look harmless cannot lead out. A link to a name that does not exist
// yet is fine as long as the path to it stays inside.
func linkStaysInside(root, path, link string) error {
	cur, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return err
	}
	inside := func(p string) bool { return p == root || strings.HasPrefix(p, root+string(filepath.Separator)) }
	if !inside(cur) {
		return errors.New("symlink points outside")
	}
	for _, part := range strings.Split(filepath.ToSlash(link), "/") {
		switch part {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
		default:
			next := filepath.Join(cur, part)
			if fi, err := os.Lstat(next); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
				if next, err = filepath.EvalSymlinks(next); err != nil {
					return fmt.Errorf("symlink through a link that does not resolve: %w", err)
				}
			}
			cur = next
		}
		if !inside(cur) {
			return errors.New("symlink points outside")
		}
	}
	return nil
}

// insideDir checks that dir, after resolving symlinks, is root or below it.
func insideDir(root, dir string) error {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("path resolves outside the destination")
	}
	return nil
}

// ResolveCommit returns the full hash of a revision such as HEAD in the repository at dir.
func ResolveCommit(dir, rev string) (string, error) {
	out, err := git(dir, "rev-parse", "--verify", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// HasGit reports a missing git, and how to get it. It also catches the git of a Mac without Apple's
// developer tools, a program that only says that they are missing.
func HasGit() error {
	if exec.Command("git", "--version").Run() == nil {
		return nil
	}
	return errors.New("pcn packs a project with git, and git is missing on this computer. " + getGit(runtime.GOOS))
}

func getGit(system string) string {
	switch system {
	case "darwin":
		return "Get it with: xcode-select --install"
	case "windows":
		return "Get it with: winget install Git.Git, then open a new terminal"
	}
	return "Install the package git"
}

func git(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
