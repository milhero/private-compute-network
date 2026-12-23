package main

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

var errNoBrowser = errors.New("no browser on this screen")

// remote reports whether somebody sits at another computer and is logged in here.
func remote() bool { return os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" }

// openBrowser opens an address in the browser of whoever sits at this computer.
func openBrowser(address string) error {
	if remote() {
		return errNoBrowser
	}
	var cmd *exec.Cmd
	switch {
	case runtime.GOOS == "darwin":
		// Other users see the arguments of a command, but not what it reads.
		cmd = exec.Command("osascript", "-")
		cmd.Stdin = strings.NewReader(`open location "` + address + `"`)
	case runtime.GOOS == "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", address)
	case inWSL():
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", address)
	case os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "":
		return errNoBrowser
	default:
		cmd = exec.Command("xdg-open", address)
	}
	// Ctrl+C here must not end a browser that was started for this.
	ownGroup(cmd)
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return errNoBrowser
		}
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(3 * time.Second):
		// Some systems keep the command until the browser is closed.
		return nil
	}
}

// inWSL reports a Linux inside Windows, where the browser is that of Windows.
func inWSL() bool {
	b, err := os.ReadFile("/proc/sys/kernel/osrelease")
	return err == nil && strings.Contains(strings.ToLower(string(b)), "microsoft")
}
