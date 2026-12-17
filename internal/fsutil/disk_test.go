package fsutil

import "testing"

func TestDiskFree(t *testing.T) {
	if free, ok := DiskFree(t.TempDir()); !ok || free == 0 {
		t.Fatalf("free %d ok %v", free, ok)
	}
	if _, ok := DiskFree("/does/not/exist"); ok {
		t.Fatal("free space of a missing directory")
	}
}
