// Package elevate lets a program do one step as the administrator of a Windows computer.
package elevate

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// Needed reports whether Windows has to be asked before this program may add a service.
func Needed() bool { return !windows.GetCurrentProcessToken().IsElevated() }

// Run starts this program once more with other arguments, after Windows has asked the user.
func Run(args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	line := make([]string, len(args))
	for i, a := range args {
		line[i] = syscall.EscapeArg(a)
	}
	c := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command",
		"$ErrorActionPreference = 'Stop'; $p = Start-Process -FilePath $env:PCN_EXE -ArgumentList $env:PCN_ARGS -Verb RunAs -WindowStyle Hidden -Wait -PassThru; exit $p.ExitCode")
	c.Env = append(os.Environ(), "PCN_EXE="+exe, "PCN_ARGS="+strings.Join(line, " "))
	if c.Run() != nil {
		return errors.New("Windows did not allow it, or it failed. To see more, run the same command in a terminal opened with \"Run as administrator\"")
	}
	return nil
}
