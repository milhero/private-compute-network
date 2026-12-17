//go:build !windows

package paths

import (
	"os"
	"syscall"
)

func ownedBySelf(dir string) bool {
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid() && os.Getuid() != 0
}
