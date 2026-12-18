// Package cache keeps dependency caches (pnpm store, Maven repository and so on) between jobs, one
// bucket per project and kind, and keeps their total size under a limit by evicting the least
// recently used bucket that no job is using.
package cache

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/milhero/private-compute-network/internal/fsutil"
)

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

// Cache manages the buckets below one directory.
type Cache struct {
	dir   string
	limit atomic.Int64

	mu    sync.Mutex
	locks map[string]int
	sizes map[string]int64
	used  map[string]time.Time
}

// Open scans dir (creating it if needed) and returns a cache with the given limit in bytes.
func Open(dir string, limit int64) (*Cache, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	c := &Cache{dir: dir, locks: map[string]int{}, sizes: map[string]int64{}, used: map[string]time.Time{}}
	c.limit.Store(limit)
	projects, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, p := range projects {
		if !p.IsDir() {
			continue
		}
		kinds, err := os.ReadDir(filepath.Join(dir, p.Name()))
		if err != nil {
			continue
		}
		for _, k := range kinds {
			if !k.IsDir() {
				continue
			}
			key := filepath.Join(p.Name(), k.Name())
			path := filepath.Join(dir, key)
			c.sizes[key] = fsutil.DirSize(path)
			if info, err := os.Stat(path); err == nil {
				c.used[key] = info.ModTime()
			}
		}
	}
	return c, nil
}

// Acquire returns the directory of a bucket and locks it against eviction until release is called.
func (c *Cache) Acquire(kind, bucket string) (path string, release func(), err error) {
	if !namePattern.MatchString(kind) || !namePattern.MatchString(bucket) {
		return "", nil, fmt.Errorf("invalid cache bucket %q/%q", bucket, kind)
	}
	key := filepath.Join(bucket, kind)
	path = filepath.Join(c.dir, key)
	if err := os.MkdirAll(path, 0o700); err != nil {
		return "", nil, err
	}
	c.mu.Lock()
	c.locks[key]++
	c.mu.Unlock()
	var once sync.Once
	release = func() {
		once.Do(func() {
			size := fsutil.DirSize(path)
			now := time.Now()
			_ = os.Chtimes(path, now, now)
			c.mu.Lock()
			c.locks[key]--
			if c.locks[key] <= 0 {
				delete(c.locks, key)
			}
			c.sizes[key] = size
			c.used[key] = now
			c.mu.Unlock()
		})
	}
	return path, release, nil
}

// Usage returns the total size of all buckets as of their last release.
func (c *Cache) Usage() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	var n int64
	for _, s := range c.sizes {
		n += s
	}
	return n
}

// Limit returns the configured limit.
func (c *Cache) Limit() int64 { return c.limit.Load() }

// SetLimit changes the limit; the next Enforce trims to it.
func (c *Cache) SetLimit(n int64) { c.limit.Store(n) }

// Enforce evicts least recently used unlocked buckets until usage is under the limit. Buckets in
// use are never touched, so usage can stay above the limit while jobs run.
func (c *Cache) Enforce() (freed int64, err error) { return c.TrimTo(c.limit.Load()) }

// TrimTo evicts least recently used unlocked buckets until usage is at most target.
func (c *Cache) TrimTo(target int64) (freed int64, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var total int64
	keys := make([]string, 0, len(c.sizes))
	for k, s := range c.sizes {
		total += s
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return c.used[keys[i]].Before(c.used[keys[j]]) })
	for _, k := range keys {
		if total <= target {
			break
		}
		if c.locks[k] > 0 {
			continue
		}
		if rerr := fsutil.RemoveAll(filepath.Join(c.dir, k)); rerr != nil {
			err = rerr
			continue
		}
		freed += c.sizes[k]
		total -= c.sizes[k]
		delete(c.sizes, k)
		delete(c.used, k)
	}
	return freed, err
}
