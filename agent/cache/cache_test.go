package cache

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func fill(t *testing.T, c *Cache, kind, bucket string, size int) func() {
	t.Helper()
	path, release, err := c.Acquire(kind, bucket)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "data"), make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	return release
}

func TestEnforceEvictsOldestUnlocked(t *testing.T) {
	c, err := Open(t.TempDir(), 2500)
	if err != nil {
		t.Fatal(err)
	}
	fill(t, c, "pnpm", "oldest", 1000)()
	time.Sleep(10 * time.Millisecond)
	fill(t, c, "pnpm", "middle", 1000)()
	time.Sleep(10 * time.Millisecond)
	fill(t, c, "maven", "newest", 1000)()

	_, again, _ := c.Acquire("pnpm", "oldest")
	defer again()
	c.mu.Lock()
	c.used[filepath.Join("oldest", "pnpm")] = time.Unix(1, 0)
	c.mu.Unlock()

	freed, err := c.Enforce()
	if err != nil {
		t.Fatal(err)
	}
	if freed != 1000 {
		t.Fatalf("freed %d", freed)
	}
	if _, err := os.Stat(filepath.Join(c.dir, "oldest", "pnpm", "data")); err != nil {
		t.Fatal("locked bucket was removed")
	}
	if _, err := os.Stat(filepath.Join(c.dir, "middle", "pnpm")); !os.IsNotExist(err) {
		t.Fatal("least recently used unlocked bucket kept")
	}
	if c.Usage() > c.Limit() {
		t.Fatalf("usage %d over limit", c.Usage())
	}
}

func TestReopenKeepsSizes(t *testing.T) {
	dir := t.TempDir()
	c, _ := Open(dir, 1<<20)
	fill(t, c, "go", "proj", 4096)()
	// Read-only directories like the Go module cache leaves behind must not block eviction.
	ro := filepath.Join(dir, "proj", "go", "mod")
	os.MkdirAll(ro, 0o700)
	os.WriteFile(filepath.Join(ro, "f"), []byte("x"), 0o400)
	os.Chmod(ro, 0o500)

	c2, err := Open(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if c2.Usage() != 4097 {
		t.Fatalf("usage %d", c2.Usage())
	}
	if _, err := c2.Enforce(); err != nil {
		t.Fatal(err)
	}
	if c2.Usage() != 0 {
		t.Fatalf("usage %d", c2.Usage())
	}
}

func TestRejectsBadNames(t *testing.T) {
	c, _ := Open(t.TempDir(), 1)
	for _, b := range []string{"..", "../x", "", "A", "a/b"} {
		if _, _, err := c.Acquire("pnpm", b); err == nil {
			t.Errorf("bucket %q accepted", b)
		}
	}
}

func TestSetLimit(t *testing.T) {
	c, err := Open(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{"a", "b"} {
		path, release, err := c.Acquire("npm", b)
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(path, "f"), make([]byte, 300<<10), 0o644)
		release()
	}
	if c.Usage() < 600<<10 {
		t.Fatalf("usage %d", c.Usage())
	}
	c.SetLimit(400 << 10)
	if c.Limit() != 400<<10 {
		t.Fatalf("limit %d", c.Limit())
	}
	c.Enforce()
	if c.Usage() > 400<<10 {
		t.Fatalf("usage after enforce %d", c.Usage())
	}
}
