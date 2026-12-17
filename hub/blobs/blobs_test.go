package blobs

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func files(t *testing.T, dir string) int {
	n := 0
	filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func TestPutAndOpen(t *testing.T) {
	s, _ := New(t.TempDir(), 1<<20)
	data := []byte("hello")
	sha, n, err := s.Put(bytes.NewReader(data), sum(data), int64(len(data)))
	if err != nil || n != 5 || sha != sum(data) {
		t.Fatalf("put: %s %d %v", sha, n, err)
	}
	f, err := s.Open(sha)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got := make([]byte, 10)
	m, _ := f.Read(got)
	if string(got[:m]) != "hello" {
		t.Fatalf("content %q", got[:m])
	}
}

func TestHashMismatchLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	s, _ := New(dir, 1<<20)
	_, _, err := s.Put(strings.NewReader("hello"), sum([]byte("other")), -1)
	if !errors.Is(err, ErrMismatch) {
		t.Fatalf("err %v", err)
	}
	if n := files(t, dir); n != 0 {
		t.Fatalf("%d files left", n)
	}
	if used, _ := s.Usage(); used != 0 {
		t.Fatalf("usage %d", used)
	}
}

func TestQuotaLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	s, _ := New(dir, 10)
	if _, _, err := s.Put(strings.NewReader("12345678901"), "", -1); !errors.Is(err, ErrQuota) {
		t.Fatalf("err %v", err)
	}
	if _, _, err := s.Put(strings.NewReader("1234567890"), "", 100); !errors.Is(err, ErrQuota) {
		t.Fatalf("size hint ignored: %v", err)
	}
	if n := files(t, dir); n != 0 {
		t.Fatalf("%d files left", n)
	}
	if _, _, err := s.Put(strings.NewReader("1234567890"), "", -1); err != nil {
		t.Fatalf("exact quota rejected: %v", err)
	}
}

func TestConcurrentSameContent(t *testing.T) {
	dir := t.TempDir()
	s, _ := New(dir, 1<<20)
	data := []byte("same content")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := s.Put(bytes.NewReader(data), "", -1); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := files(t, dir); n != 1 {
		t.Fatalf("%d files", n)
	}
	if used, _ := s.Usage(); used != int64(len(data)) {
		t.Fatalf("usage %d", used)
	}
}

func TestGC(t *testing.T) {
	s, _ := New(t.TempDir(), 1<<20)
	a, _, _ := s.Put(strings.NewReader("a"), "", -1)
	b, _, _ := s.Put(strings.NewReader("b"), "", -1)
	removed, err := s.GC(func(sha string) bool { return sha == a }, -time.Second)
	if err != nil || removed != 1 || !s.Has(a) || s.Has(b) {
		t.Fatalf("gc removed %d, err %v", removed, err)
	}
	if _, err := s.Open("../../etc/passwd"); !errors.Is(err, ErrInvalid) {
		t.Fatal("path traversal id accepted")
	}
}

func TestUploadKeepsDiskFree(t *testing.T) {
	s, err := New(t.TempDir(), 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	s.MinFree = 1000
	s.DiskFree = func(string) (uint64, bool) { return 1500, true }
	if _, _, err := s.Put(strings.NewReader("small"), "", 5); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Put(strings.NewReader(strings.Repeat("x", 600)), "", 600); !errors.Is(err, ErrDiskFull) {
		t.Fatalf("err %v", err)
	}
	// The reservation was given back.
	if _, _, err := s.Put(strings.NewReader("again"), "", 5); err != nil {
		t.Fatal(err)
	}
}
