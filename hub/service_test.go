package main

import (
	"encoding/xml"
	"io"
	"runtime"
	"slices"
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
	plist := s.content
	if s.file != "/Users/ann/Library/LaunchAgents/pcn.hub.plist" || !strings.Contains(plist, "<string>/Users/ann/Library/Application Support/R&amp;D/hub.yml</string>") {
		t.Errorf("%+v", s)
	}
	for d := xml.NewDecoder(strings.NewReader(plist)); ; {
		if _, err := d.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	s, err = newService("linux", "/home/ann", "ann", "/home/ann/my apps/pcn-hub", "/home/ann/100%/$x/hub.yml")
	if err != nil {
		t.Fatal(err)
	}
	if want := `ExecStart="/home/ann/my apps/pcn-hub" --config "/home/ann/100%%/$$x/hub.yml" serve`; !strings.Contains(s.content, want+"\n") {
		t.Errorf("want %s in\n%s", want, s.content)
	}
	s, err = newService("windows", `C:\Users\ann`, `PC\ann`, `C:\pcn\pcn-hub.exe`, `C:\Users\ann\my hub\hub.yml`)
	if err != nil || s.file != "" || s.logs != `C:\Users\ann\my hub\hub.log` {
		t.Fatalf("%+v %v", s, err)
	}
	if want := `PCN_HUB_ARGS=--config "C:\Users\ann\my hub\hub.yml" serve --log "C:\Users\ann\my hub\hub.log"`; !slices.Contains(s.env, want) {
		t.Errorf("want %s in %q", want, s.env)
	}
	if strings.Contains(windowsTask, `"`) {
		t.Error("the script for PowerShell has a double quote, which ends its argument")
	}
	if _, err := newService("plan9", "/", "1", "/pcn-hub", "/hub.yml"); err == nil {
		t.Error("no error where there is no service")
	}
}
