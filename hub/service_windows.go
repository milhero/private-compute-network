package main

import (
	"errors"
	"os"
	"os/exec"
	"os/user"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

func accountName() (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return u.Username, nil
}

// needsAdministrator reports whether Windows has to be asked before this program may add a service.
func needsAdministrator() bool { return !windows.GetCurrentProcessToken().IsElevated() }

// asAdministrator runs this program once more with other arguments, after Windows has asked the user.
func asAdministrator(args ...string) error {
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

// closedNetworks are the networks this computer is on where Windows lets nobody reach it.
func closedNetworks() []string {
	out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command",
		"Get-NetConnectionProfile | Where-Object NetworkCategory -eq Public | ForEach-Object Name").Output()
	if err != nil {
		return nil
	}
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == '\r' || r == '\n' })
}
