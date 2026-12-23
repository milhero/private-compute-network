package main

import (
	"os"
	"strings"
	"testing"
)

func TestTextsAreCurrent(t *testing.T) {
	want, err := generate("..")
	if err != nil {
		t.Fatal(err)
	}
	have, err := os.ReadFile("../" + outFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != strings.ReplaceAll(string(have), "\r\n", "\n") {
		t.Errorf("%s is out of date: run make texts", outFile)
	}
	// The pages run on every system.
	for _, own := range []string{"this Mac", "This Mac", "diesem Mac", "Dieser Mac", "dieser Mac"} {
		if strings.Contains(string(want), own) {
			t.Errorf("a text speaks of %q", own)
		}
	}
}
