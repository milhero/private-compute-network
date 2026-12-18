package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStatsBaselineTag(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hub.yml")
	os.WriteFile(path, []byte("listen: \":7443\"\n"), 0o600)
	c, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Stats.BaselineTag != "vps" {
		t.Fatalf("default baseline tag %q", c.Stats.BaselineTag)
	}
	os.WriteFile(path, []byte("stats:\n  baseline_tag: cloud\n"), 0o600)
	if c, _ = loadConfig(path); c.Stats.BaselineTag != "cloud" {
		t.Fatalf("baseline tag %q", c.Stats.BaselineTag)
	}
	os.WriteFile(path, []byte("stats:\n  baseline_tag: \"\"\n"), 0o600)
	if _, err := loadConfig(path); err == nil {
		t.Fatal("empty baseline tag accepted")
	}
}
