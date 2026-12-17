// Package blobs is the hub's content-addressed file store for snapshots, results and toolbox images.
// Files are written atomically and checked against their SHA-256, and the total size is bounded.
package blobs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/milhero/private-compute-network/internal/fsutil"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

// Errors returned by the store.
var (
	ErrQuota    = errors.New("blob store quota exceeded")
	ErrDiskFull = errors.New("the hub's disk is almost full")
	ErrMismatch = errors.New("content does not match its hash")
	ErrNotFound = errors.New("blob not found")
	ErrInvalid  = errors.New("invalid blob id")
)

var shaPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Store keeps blobs under dir/sha256/ab/<sha>.
type Store struct {
	dir   string
	quota int64
	// MinFree is the free disk space uploads must leave; 0 checks nothing.
	MinFree int64
	// DiskFree measures free space; tests replace it.
	DiskFree func(dir string) (uint64, bool)

	mu       sync.Mutex
	used     int64
	reserved int64
}

// New opens the store and measures its current size. Leftover temporary files are removed.
func New(dir string, quota int64) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "sha256"), 0o750); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, quota: quota, DiskFree: fsutil.DiskFree}
	err := filepath.WalkDir(filepath.Join(dir, "sha256"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !shaPattern.MatchString(d.Name()) {
			return os.Remove(p)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		s.used += info.Size()
		return nil
	})
	return s, err
}

// Dir is where the store keeps its files.
func (s *Store) Dir() string { return s.dir }

// Valid reports whether id looks like a SHA-256 hex digest.
func Valid(id string) bool { return shaPattern.MatchString(id) }

func (s *Store) path(sha string) string {
	return filepath.Join(s.dir, "sha256", sha[:2], sha)
}

// Has reports whether a blob exists.
func (s *Store) Has(sha string) bool {
	if !Valid(sha) {
		return false
	}
	_, err := os.Stat(s.path(sha))
	return err == nil
}

// Put stores r. When expectSHA is set the content must match it. size is a hint for the quota check
// (use -1 when unknown); the quota is enforced on the bytes actually written either way.
func (s *Store) Put(r io.Reader, expectSHA string, size int64) (string, int64, error) {
	if expectSHA != "" && !Valid(expectSHA) {
		return "", 0, ErrInvalid
	}
	if expectSHA != "" && s.Has(expectSHA) {
		// Content-addressed: drain and accept, nothing to store.
		n, err := io.Copy(io.Discard, r)
		return expectSHA, n, err
	}
	if size > 0 && !s.reserve(size) {
		return "", 0, ErrQuota
	}
	if s.MinFree > 0 && s.DiskFree != nil {
		if free, ok := s.DiskFree(s.dir); ok && int64(free)-max(size, 0) < s.MinFree {
			if size > 0 {
				s.release(size)
			}
			return "", 0, ErrDiskFull
		}
	}
	defer func() {
		if size > 0 {
			s.release(size)
		}
	}()

	tmpDir := filepath.Join(s.dir, "sha256")
	tmp, err := os.CreateTemp(tmpDir, ".upload-*")
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	limit := s.remaining()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(r, limit+1))
	if err != nil {
		tmp.Close()
		return "", 0, err
	}
	if n > limit {
		tmp.Close()
		return "", 0, ErrQuota
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return "", 0, err
	}
	if err := tmp.Close(); err != nil {
		return "", 0, err
	}
	sha := hex.EncodeToString(h.Sum(nil))
	if expectSHA != "" && sha != expectSHA {
		return "", 0, fmt.Errorf("%w: got %s", ErrMismatch, sha)
	}
	dst := s.path(sha)
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return "", 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(dst); err == nil {
		return sha, n, nil
	}
	// Parallel uploads without a size hint are only bounded here.
	if s.used+n > s.quota {
		return "", 0, ErrQuota
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return "", 0, err
	}
	s.used += n
	return sha, n, nil
}

func (s *Store) reserve(n int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.used+s.reserved+n > s.quota {
		return false
	}
	s.reserved += n
	return true
}

func (s *Store) release(n int64) {
	s.mu.Lock()
	s.reserved -= n
	s.mu.Unlock()
}

// remaining is the space left for one upload; its own reservation counts as available.
func (s *Store) remaining() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return max(0, s.quota-s.used)
}

// Open returns a reader for a blob.
// Size returns a blob's size, or 0 when it is missing.
func (s *Store) Size(sha string) int64 {
	if !s.Has(sha) {
		return 0
	}
	fi, err := os.Stat(s.path(sha))
	if err != nil {
		return 0
	}
	return fi.Size()
}

func (s *Store) Open(sha string) (*os.File, error) {
	if !Valid(sha) {
		return nil, ErrInvalid
	}
	f, err := os.Open(s.path(sha))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return f, err
}

// Delete removes a blob.
func (s *Store) Delete(sha string) error {
	if !Valid(sha) {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	info, err := os.Stat(s.path(sha))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := os.Remove(s.path(sha)); err != nil {
		return err
	}
	s.used -= info.Size()
	return nil
}

// Usage returns the bytes stored and the quota.
func (s *Store) Usage() (used, quota int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.used, s.quota
}

// GC deletes every blob older than minAge for which keep returns false.
func (s *Store) GC(keep func(sha string) bool, minAge time.Duration) (removed int, err error) {
	cutoff := time.Now().Add(-minAge)
	err = filepath.WalkDir(filepath.Join(s.dir, "sha256"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !Valid(d.Name()) {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.ModTime().After(cutoff) || keep(d.Name()) {
			return nil
		}
		if err := s.Delete(d.Name()); err != nil {
			return err
		}
		removed++
		return nil
	})
	return removed, err
}
