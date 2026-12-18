package main

import (
	"errors"
	"testing"
)

func TestZoneName(t *testing.T) {
	link := func(target string) func(string) (string, error) {
		return func(string) (string, error) {
			if target == "" {
				return "", errors.New("no link")
			}
			return target, nil
		}
	}
	for _, c := range []struct{ tz, target, want string }{
		{"Europe/Berlin", "", "Europe/Berlin"},
		{":Europe/Lisbon", "", "Europe/Lisbon"},
		{"", "/usr/share/zoneinfo/Europe/Berlin", "Europe/Berlin"},
		{"", "/var/db/timezone/zoneinfo/America/New_York", "America/New_York"},
		{":/etc/localtime", "../usr/share/zoneinfo/Asia/Tokyo", "Asia/Tokyo"},
		{"", "/etc/somewhere", ""},
		{"", "", ""},
		{"not a zone", "", ""},
	} {
		if got := zoneName(c.tz, link(c.target)); got != c.want {
			t.Errorf("TZ %q link %q: got %q, want %q", c.tz, c.target, got, c.want)
		}
	}
}
