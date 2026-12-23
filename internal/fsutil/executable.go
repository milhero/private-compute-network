package fsutil

import (
	"os"
	"os/exec"
	"path/filepath"
)

// Executable is the path of this program to write down for later. Package managers keep every version
// in a directory of its own and link to the newest one, so the link is the path that lasts.
func Executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	link, err := exec.LookPath(filepath.Base(exe))
	if err != nil {
		return exe, nil
	}
	a, errA := os.Stat(link)
	b, errB := os.Stat(exe)
	if errA != nil || errB != nil || !os.SameFile(a, b) {
		return exe, nil
	}
	return filepath.Abs(link)
}
