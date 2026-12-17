//go:build !unix

package fsutil

// DiskFree is not measured on this system.
func DiskFree(dir string) (uint64, bool) { return 0, false }
