package main

import (
	"encoding/xml"
	"io"
	"runtime"
	"strings"
	"testing"
)

func TestServiceFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("has neither launchd nor systemd")
	}
	s, err := newService("darwin", "/Users/ann", "501", "/opt/homebrew/bin/pcn-hub", "/Users/ann/Library/Application Support/R&D/hub.yml")
	if err != nil {
		t.Fatal(err)
	}
	if s.file != "/Users/ann/Library/LaunchAgents/pcn.hub.plist" || !strings.Contains(s.content, "<string>/Users/ann/Library/Application Support/R&amp;D/hub.yml</string>") {
		t.Errorf("%+v", s)
	}
	for d := xml.NewDecoder(strings.NewReader(s.content)); ; {
		if _, err := d.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	s, err = newService("linux", "/home/ann", "1000", "/home/ann/my apps/pcn-hub", "/home/ann/100%/$x/hub.yml")
	if err != nil {
		t.Fatal(err)
	}
	if want := `ExecStart="/home/ann/my apps/pcn-hub" --config "/home/ann/100%%/$$x/hub.yml" serve`; !strings.Contains(s.content, want+"\n") {
		t.Errorf("want %s in\n%s", want, s.content)
	}
	if _, err := newService("plan9", "/", "1", "/pcn-hub", "/hub.yml"); err == nil {
		t.Error("no error where there is no service")
	}
}
