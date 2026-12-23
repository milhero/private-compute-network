package tokens

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// The generated files are committed; they must match tokens.json.
func TestGeneratedFilesMatch(t *testing.T) {
	set, err := Load("../tokens.json")
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string][]byte{
		"../../windows/PCN.Core/Design/Tokens.g.cs": CSharp(set),
		"../../macos/Sources/PCNKit/Tokens.swift":   Swift(set),
		"../../../internal/ui/web/tokens.css":       CSS(set),
	} {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s does not match tokens.json; run make tokens", path)
		}
	}
}

func TestOutputNamesAndValues(t *testing.T) {
	set, err := Load("../tokens.json")
	if err != nil {
		t.Fatal(err)
	}
	cs, sw := string(CSharp(set)), string(Swift(set))
	for _, want := range []string{
		"public const uint Background = 0xFF1C1C1E;",
		"public const uint TextSecondary = 0xFFA1A1A6;",
		`["blue"] = 0xFF0A84FF,`,
		"public const double Card = 12;",
		`public static readonly IReadOnlyList<string> DeviceNames = ["blue", "purple", "teal", "green", "orange", "pink", "indigo", "yellow"];`,
	} {
		if !strings.Contains(cs, want) {
			t.Errorf("C# lacks %q", want)
		}
	}
	for _, want := range []string{
		"public static let background: UInt32 = 0xFF1C1C1E",
		"public static let textSecondary: UInt32 = 0xFFA1A1A6",
		`"blue": 0xFF0A84FF,`,
		"public static let card: Double = 12",
	} {
		if !strings.Contains(sw, want) {
			t.Errorf("Swift lacks %q", want)
		}
	}
}

func TestRejectsBadValues(t *testing.T) {
	good, err := os.ReadFile("../tokens.json")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ from, to, key string }{
		"bad color":     {`"background": "#1c1c1e"`, `"background": "1c1c1e"`, "background"},
		"missing dark":  {`"name": "purple", "light": "#af52de", "dark": "#bf5af2"`, `"name": "purple", "light": "#af52de"`, "purple"},
		"repeated name": {`"name": "teal"`, `"name": "blue"`, "blue"},
		"unknown key":   {`"card": 12`, `"card": 12, "pill": 99`, "pill"},
	} {
		bad := strings.Replace(string(good), c.from, c.to, 1)
		if bad == string(good) {
			t.Fatalf("%s: %q not in tokens.json", name, c.from)
		}
		_, err := Parse([]byte(bad))
		if err == nil || !strings.Contains(err.Error(), c.key) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
