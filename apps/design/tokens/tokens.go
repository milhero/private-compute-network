// Package tokens reads apps/design/tokens.json, the one place with the colors, radii, spacing and
// font sizes of the desktop apps and pcn ui, and writes the C#, Swift and CSS files they read them from.
package tokens

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

// Surfaces are the neutral colors of one theme.
type Surfaces struct {
	Background    string `json:"background"`
	Sidebar       string `json:"sidebar"`
	Card          string `json:"card"`
	Selection     string `json:"selection"`
	Hover         string `json:"hover"`
	Line          string `json:"line"`
	Text          string `json:"text"`
	TextSecondary string `json:"text_secondary"`
	TextTertiary  string `json:"text_tertiary"`
}

// Pair is one color for the light and one for the dark theme.
type Pair struct {
	Light string `json:"light"`
	Dark  string `json:"dark"`
}

// Named is a color of a palette the apps refer to by name.
type Named struct {
	Name  string `json:"name"`
	Light string `json:"light"`
	Dark  string `json:"dark"`
}

// Set is the whole file.
type Set struct {
	Surfaces struct {
		Light Surfaces `json:"light"`
		Dark  Surfaces `json:"dark"`
	} `json:"surfaces"`
	Accents []Named `json:"accents"`
	Devices []Named `json:"devices"`
	Meaning struct {
		Success Pair `json:"success"`
		Failure Pair `json:"failure"`
		Waiting Pair `json:"waiting"`
		Paused  Pair `json:"paused"`
	} `json:"meaning"`
	// Tray is the ink of the Windows tray icons on a light and on a dark taskbar; only the icon
	// script reads it.
	Tray struct {
		OnLight string `json:"on_light"`
		OnDark  string `json:"on_dark"`
	} `json:"tray"`
	Radius struct {
		Card    float64 `json:"card"`
		Control float64 `json:"control"`
	} `json:"radius"`
	Space struct {
		Tiny   float64 `json:"tiny"`
		Small  float64 `json:"small"`
		Medium float64 `json:"medium"`
		Large  float64 `json:"large"`
		Huge   float64 `json:"huge"`
	} `json:"space"`
	FontSize struct {
		Caption  float64 `json:"caption"`
		Body     float64 `json:"body"`
		Subtitle float64 `json:"subtitle"`
		Title    float64 `json:"title"`
		Display  float64 `json:"display"`
	} `json:"font_size"`
	FontScale struct {
		Small  float64 `json:"small"`
		Normal float64 `json:"normal"`
		Large  float64 `json:"large"`
	} `json:"font_scale"`
}

// Load reads and checks a tokens file.
func Load(path string) (Set, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Set{}, err
	}
	return Parse(b)
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Parse checks every value: colors are #rrggbb, every palette color has both themes, names are
// unique, numbers are positive and no key is unknown.
func Parse(b []byte) (Set, error) {
	var s Set
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&s); err != nil {
		return Set{}, fmt.Errorf("tokens: %w", err)
	}
	var problems []string
	check := func(key, c string) {
		if !hexColor.MatchString(c) {
			problems = append(problems, fmt.Sprintf("%s: %q is not #rrggbb", key, c))
		}
	}
	walk(reflect.ValueOf(s), "", func(key string, v reflect.Value) {
		switch v.Kind() {
		case reflect.String:
			check(key, v.String())
		case reflect.Float64:
			if v.Float() <= 0 {
				problems = append(problems, key+": must be above 0")
			}
		}
	})
	for _, p := range []struct {
		key    string
		colors []Named
	}{{"accents", s.Accents}, {"devices", s.Devices}} {
		if len(p.colors) == 0 {
			problems = append(problems, p.key+": empty")
		}
		seen := map[string]bool{}
		for _, c := range p.colors {
			if !regexp.MustCompile(`^[a-z]+$`).MatchString(c.Name) {
				problems = append(problems, fmt.Sprintf("%s: name %q must be lower-case letters", p.key, c.Name))
			}
			if seen[c.Name] {
				problems = append(problems, fmt.Sprintf("%s: %s appears twice", p.key, c.Name))
			}
			seen[c.Name] = true
		}
	}
	if len(problems) > 0 {
		return Set{}, fmt.Errorf("tokens: %s", strings.Join(problems, "; "))
	}
	return s, nil
}

// walk calls f for every leaf value, keyed by its JSON path; palette entries use their name.
func walk(v reflect.Value, key string, f func(string, reflect.Value)) {
	switch v.Kind() {
	case reflect.Struct:
		t := v.Type()
		for i := range t.NumField() {
			name := strings.Split(t.Field(i).Tag.Get("json"), ",")[0]
			if v.Field(i).Kind() == reflect.String && t.Name() == "Named" && name == "name" {
				continue
			}
			walk(v.Field(i), join(key, name), f)
		}
	case reflect.Slice:
		for i := range v.Len() {
			e := v.Index(i)
			k := strconv.Itoa(i)
			if n, ok := e.Interface().(Named); ok && n.Name != "" {
				k = n.Name
			}
			walk(e, join(key, k), f)
		}
	default:
		f(key, v)
	}
}

func join(a, b string) string {
	if a == "" {
		return b
	}
	return a + "." + b
}

// fields lists a struct's values with their JSON names, in declaration order.
func fields(v any) []field {
	rv := reflect.ValueOf(v)
	var out []field
	for i := range rv.NumField() {
		out = append(out, field{strings.Split(rv.Type().Field(i).Tag.Get("json"), ",")[0], rv.Field(i).Interface()})
	}
	return out
}

type field struct {
	name  string
	value any
}

func pascal(s string) string {
	parts := strings.Split(s, "_")
	for i, p := range parts {
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, "")
}

func camel(s string) string {
	p := pascal(s)
	return strings.ToLower(p[:1]) + p[1:]
}

// argb turns #rrggbb into an opaque 0xAARRGGBB literal.
func argb(c string) string { return "0xFF" + strings.ToUpper(c[1:]) }

func number(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func names(colors []Named) []string {
	out := make([]string, len(colors))
	for i, c := range colors {
		out[i] = strconv.Quote(c.Name)
	}
	return out
}

// theme lists one theme's colors: surfaces, then meaning colors.
func theme(s Set, dark bool) []field {
	surf, pick := s.Surfaces.Light, func(p Pair) string { return p.Light }
	if dark {
		surf, pick = s.Surfaces.Dark, func(p Pair) string { return p.Dark }
	}
	out := fields(surf)
	for _, m := range fields(s.Meaning) {
		out = append(out, field{m.name, pick(m.value.(Pair))})
	}
	return out
}

func palette(colors []Named, dark bool) []field {
	out := make([]field, len(colors))
	for i, c := range colors {
		out[i] = field{c.Name, c.Light}
		if dark {
			out[i].value = c.Dark
		}
	}
	return out
}

const header = "Generated from apps/design/tokens.json by apps/design/cmd/tokens. Do not edit; run make tokens."

// CSharp renders PCN.Core.Design.Tokens.
func CSharp(s Set) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "// %s\n\nnamespace PCN.Core.Design;\n\npublic static class Tokens\n{\n", header)
	fmt.Fprintf(&b, "    public static readonly IReadOnlyList<string> AccentNames = [%s];\n", strings.Join(names(s.Accents), ", "))
	fmt.Fprintf(&b, "    public static readonly IReadOnlyList<string> DeviceNames = [%s];\n", strings.Join(names(s.Devices), ", "))
	for _, t := range []struct {
		name string
		dark bool
	}{{"Light", false}, {"Dark", true}} {
		fmt.Fprintf(&b, "\n    public static class %s\n    {\n", t.name)
		for _, f := range theme(s, t.dark) {
			fmt.Fprintf(&b, "        public const uint %s = %s;\n", pascal(f.name), argb(f.value.(string)))
		}
		for _, p := range []struct {
			name   string
			colors []Named
		}{{"Accents", s.Accents}, {"Devices", s.Devices}} {
			fmt.Fprintf(&b, "\n        public static readonly IReadOnlyDictionary<string, uint> %s = new Dictionary<string, uint>\n        {\n", p.name)
			for _, f := range palette(p.colors, t.dark) {
				fmt.Fprintf(&b, "            [%q] = %s,\n", f.name, argb(f.value.(string)))
			}
			b.WriteString("        };\n")
		}
		b.WriteString("    }\n")
	}
	for _, g := range sizes(s) {
		fmt.Fprintf(&b, "\n    public static class %s\n    {\n", pascal(g.name))
		for _, f := range g.values {
			fmt.Fprintf(&b, "        public const double %s = %s;\n", pascal(f.name), number(f.value.(float64)))
		}
		b.WriteString("    }\n")
	}
	b.WriteString("}\n")
	return b.Bytes()
}

// Swift renders the Tokens enum of PCNKit.
func Swift(s Set) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "// %s\n\npublic enum Tokens {\n", header)
	fmt.Fprintf(&b, "    public static let accentNames = [%s]\n", strings.Join(names(s.Accents), ", "))
	fmt.Fprintf(&b, "    public static let deviceNames = [%s]\n", strings.Join(names(s.Devices), ", "))
	for _, t := range []struct {
		name string
		dark bool
	}{{"Light", false}, {"Dark", true}} {
		fmt.Fprintf(&b, "\n    public enum %s {\n", t.name)
		for _, f := range theme(s, t.dark) {
			fmt.Fprintf(&b, "        public static let %s: UInt32 = %s\n", camel(f.name), argb(f.value.(string)))
		}
		for _, p := range []struct {
			name   string
			colors []Named
		}{{"accents", s.Accents}, {"devices", s.Devices}} {
			fmt.Fprintf(&b, "\n        public static let %s: [String: UInt32] = [\n", p.name)
			for _, f := range palette(p.colors, t.dark) {
				fmt.Fprintf(&b, "            %q: %s,\n", f.name, argb(f.value.(string)))
			}
			b.WriteString("        ]\n")
		}
		b.WriteString("    }\n")
	}
	for _, g := range sizes(s) {
		fmt.Fprintf(&b, "\n    public enum %s {\n", pascal(g.name))
		for _, f := range g.values {
			fmt.Fprintf(&b, "        public static let %s: Double = %s\n", camel(f.name), number(f.value.(float64)))
		}
		b.WriteString("    }\n")
	}
	b.WriteString("}\n")
	return b.Bytes()
}

type group struct {
	name   string
	values []field
}

func sizes(s Set) []group {
	return []group{
		{"radius", fields(s.Radius)},
		{"space", fields(s.Space)},
		{"font_size", fields(s.FontSize)},
		{"font_scale", fields(s.FontScale)},
	}
}

// CSS renders the custom properties of the pages of pcn ui. The browser says which theme is on.
func CSS(s Set) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "/* %s */\n", header)
	colors := func(indent string, dark bool) {
		for _, f := range theme(s, dark) {
			fmt.Fprintf(&b, "%s--%s: %s;\n", indent, strings.ReplaceAll(f.name, "_", "-"), f.value)
		}
		fmt.Fprintf(&b, "%s--accent: %s;\n", indent, palette(s.Accents, dark)[0].value)
		for _, f := range palette(s.Devices, dark) {
			fmt.Fprintf(&b, "%s--device-%s: %s;\n", indent, f.name, f.value)
		}
	}
	b.WriteString("\n:root {\n")
	colors("  ", false)
	for _, g := range []struct {
		name  string
		value any
	}{{"radius", s.Radius}, {"space", s.Space}, {"font", s.FontSize}} {
		for _, f := range fields(g.value) {
			fmt.Fprintf(&b, "  --%s-%s: %spx;\n", g.name, f.name, number(f.value.(float64)))
		}
	}
	b.WriteString("}\n\n@media (prefers-color-scheme: dark) {\n  :root {\n")
	colors("    ", true)
	b.WriteString("  }\n}\n")
	return b.Bytes()
}
