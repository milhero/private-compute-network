package main

import (
	"os/exec"
	"strings"
)

// closedNetworks are the networks this computer is on where Windows lets nobody reach it.
func closedNetworks() []string {
	out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command",
		"Get-NetConnectionProfile | Where-Object NetworkCategory -eq Public | ForEach-Object Name").Output()
	if err != nil {
		return nil
	}
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == '\r' || r == '\n' })
}
