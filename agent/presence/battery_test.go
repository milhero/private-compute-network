package presence

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDischarging(t *testing.T) {
	for name, c := range map[string]struct {
		supplies map[string]map[string]string
		want     bool
	}{
		"desktop":           {nil, false},
		"laptop plugged in": {map[string]map[string]string{"AC": {"type": "Mains"}, "BAT0": {"type": "Battery", "status": "Charging"}}, false},
		"full and plugged":  {map[string]map[string]string{"BAT0": {"type": "Battery", "status": "Full"}}, false},
		"on battery":        {map[string]map[string]string{"AC": {"type": "Mains"}, "BAT0": {"type": "Battery", "status": "Discharging"}}, true},
		"wireless mouse":    {map[string]map[string]string{"hidpp": {"type": "Battery", "scope": "Device", "status": "Discharging"}}, false},
	} {
		dir := t.TempDir()
		for supply, files := range c.supplies {
			os.Mkdir(filepath.Join(dir, supply), 0o755)
			for f, v := range files {
				os.WriteFile(filepath.Join(dir, supply, f), []byte(v+"\n"), 0o644)
			}
		}
		if got := discharging(dir); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestMacOnBattery(t *testing.T) {
	for out, want := range map[string]bool{
		"Now drawing from 'Battery Power'\n -InternalBattery-0 (id=1)\t81%; discharging; 4:12 remaining present: true\n": true,
		"Now drawing from 'AC Power'\n -InternalBattery-0 (id=1)\t100%; charged; 0:00 remaining present: true\n":         false,
		"Now drawing from 'AC Power'\n": false,
		"":                              false,
	} {
		if macOnBattery([]byte(out)) != want {
			t.Errorf("%q", out)
		}
	}
}
