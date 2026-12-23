package presence

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// OnBattery reports whether this machine runs on its own battery.
func OnBattery(ctx context.Context) bool {
	if runtime.GOOS == "darwin" {
		out, err := run(ctx, "/usr/bin/pmset", "-g", "batt")
		return err == nil && macOnBattery(out)
	}
	return discharging("/sys/class/power_supply")
}

// macOnBattery reads the first line of pmset -g batt: Now drawing from 'Battery Power'
func macOnBattery(pmset []byte) bool {
	first, _, _ := bytes.Cut(pmset, []byte("\n"))
	return bytes.Contains(first, []byte("'Battery Power'"))
}

// discharging is true while one of the machine's own batteries is being used up. Batteries of mice and
// keyboards say so in their scope. WSL shows the battery of Windows here.
func discharging(dir string) bool {
	read := func(supply, file string) string {
		b, _ := os.ReadFile(filepath.Join(supply, file))
		return strings.TrimSpace(string(b))
	}
	supplies, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, s := range supplies {
		if read(s, "type") == "Battery" && read(s, "scope") != "Device" && read(s, "status") == "Discharging" {
			return true
		}
	}
	return false
}
