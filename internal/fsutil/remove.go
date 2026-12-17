// Package fsutil holds small file system helpers shared by agent components.
package fsutil

import (
	"io/fs"
	"os"
	"path/filepath"
)

// RemoveAll deletes a tree even when jobs left read-only directories behind (the Go module cache
// does that on purpose). It never follows symlinks.
func RemoveAll(path string) error {
	err := os.RemoveAll(path)
	if err == nil {
		return nil
	}
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(path)
}

// DirSize sums the sizes of regular files below path without following symlinks.
func DirSize(path string) int64 {
	var n int64
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}
