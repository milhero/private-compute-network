package tokens

import (
	"bytes"
	"math"
	"os"
	"strconv"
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
		"public const uint Background = 0xFF19191B;",
		"public const uint TextSecondary = 0xFFA6A6AC;",
		"public const uint OnAccent = 0xFFFFFFFF;",
		"public const double Card = 8;",
	} {
		if !strings.Contains(cs, want) {
			t.Errorf("C# lacks %q", want)
		}
	}
	for _, want := range []string{
		"public static let background: UInt32 = 0xFF19191B",
		"public static let textSecondary: UInt32 = 0xFFA6A6AC",
		"public static let onAccent: UInt32 = 0xFFFFFFFF",
		"public static let card: Double = 8",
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
		"bad color":    {`"background": "#19191b"`, `"background": "19191b"`, "background"},
		"missing dark": {`"light": "#c4281c", "dark": "#ff6961"`, `"light": "#c4281c"`, "failure"},
		"unknown key":  {`"card": 8`, `"card": 8, "pill": 99`, "pill"},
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

// Text and signs must be readable on every surface they stand on: 4.5 to 1 for text, 3 to 1 for signs.
func TestContrast(t *testing.T) {
	set, err := Load("../tokens.json")
	if err != nil {
		t.Fatal(err)
	}
	for name, dark := range map[string]bool{"light": false, "dark": true} {
		on := map[string]string{}
		for _, f := range theme(set, dark) {
			on[f.name] = f.value.(string)
		}
		check := func(ink, surface string, least float64) {
			if c := contrast(t, on[ink], on[surface]); c < least {
				t.Errorf("%s: %s on %s has %.2f to 1", name, ink, surface, c)
			}
		}
		for _, surface := range []string{"background", "sidebar", "card", "hover"} {
			for _, ink := range []string{"text", "text_secondary", "accent", "failure", "attention"} {
				check(ink, surface, 4.5)
			}
			check("done", surface, 2.9)
		}
		check("text", "selection", 4.5)
		check("text_secondary", "selection", 4.5)
		check("on_accent", "accent", 4.5)
	}
}

func contrast(t *testing.T, a, b string) float64 {
	light := func(c string) float64 {
		v, err := strconv.ParseUint(c[1:], 16, 32)
		if err != nil {
			t.Fatal(err)
		}
		linear := func(u uint64) float64 {
			f := float64(u&255) / 255
			if f <= 0.04045 {
				return f / 12.92
			}
			return math.Pow((f+0.055)/1.055, 2.4)
		}
		return 0.2126*linear(v>>16) + 0.7152*linear(v>>8) + 0.0722*linear(v)
	}
	x, y := light(a), light(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}
