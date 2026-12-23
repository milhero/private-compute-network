// Command gen writes web/texts.js: the texts of the desktop apps that the pages use, with those only the
// pages have. Run it with go generate in internal/ui.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	catalogFile = "../../apps/macos/Resources/Localizable.xcstrings"
	ownFile     = "texts.json"
	outFile     = "web/texts.js"
)

func main() {
	out, err := generate(".")
	if err == nil {
		err = os.WriteFile(outFile, out, 0o644)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

// text is a sentence by its language.
type text map[string]string

var languages = []string{"de", "en"}

// A key in the scripts is a string of its own; one that ends in _ stands for all keys that begin so.
var literal = regexp.MustCompile(`'([A-Z][A-Za-z0-9]*(?:_[A-Za-z0-9_]*)?)'`)

// generate renders texts.js for the scripts of dir, the folder of the package ui.
func generate(dir string) ([]byte, error) {
	all, err := catalog(filepath.Join(dir, catalogFile))
	if err != nil {
		return nil, err
	}
	own := map[string]text{}
	b, err := os.ReadFile(filepath.Join(dir, ownFile))
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &own); err != nil {
		return nil, fmt.Errorf("%s: %w", ownFile, err)
	}
	for key, t := range own {
		if _, ok := all[key]; ok {
			return nil, fmt.Errorf("%s: the desktop apps have a text %s, too", ownFile, key)
		}
		all[key] = t
	}
	used, err := usedKeys(filepath.Join(dir, "web"), all)
	if err != nil {
		return nil, err
	}
	for key := range own {
		if !used[key] {
			return nil, fmt.Errorf("%s: nothing uses %s", ownFile, key)
		}
	}
	out := map[string]map[string]string{}
	for _, l := range languages {
		out[l] = map[string]string{}
		for key := range used {
			if all[key][l] == "" {
				return nil, fmt.Errorf("%s has no text in %q", key, l)
			}
			out[l][key] = all[key][l]
		}
	}
	var buf bytes.Buffer
	buf.WriteString("// Generated from texts.json and the texts of the desktop apps. Do not edit; run make texts.\n\nexport const texts = ")
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		return nil, err
	}
	return append(bytes.TrimSuffix(buf.Bytes(), []byte("\n")), ";\n"...), nil
}

func usedKeys(web string, all map[string]text) (map[string]bool, error) {
	scripts, err := filepath.Glob(filepath.Join(web, "*.js"))
	if err != nil {
		return nil, err
	}
	keys := slices.Sorted(maps.Keys(all))
	used := map[string]bool{}
	for _, script := range scripts {
		if filepath.Base(script) == filepath.Base(outFile) {
			continue
		}
		b, err := os.ReadFile(script)
		if err != nil {
			return nil, err
		}
		for _, m := range literal.FindAllSubmatch(b, -1) {
			name := string(m[1])
			_, known := all[name]
			switch {
			case known:
				used[name] = true
			case strings.HasSuffix(name, "_"):
				for _, key := range keys {
					if strings.HasPrefix(key, name) {
						used[key] = true
					}
				}
			case strings.Contains(name, "_"):
				return nil, fmt.Errorf("%s: there is no text %s", filepath.Base(script), name)
			}
		}
	}
	return used, nil
}

// catalog reads the texts of the desktop apps.
func catalog(path string) (map[string]text, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var file struct {
		Strings map[string]struct {
			Localizations map[string]struct {
				StringUnit struct {
					Value string `json:"value"`
				} `json:"stringUnit"`
			} `json:"localizations"`
		} `json:"strings"`
	}
	if err := json.Unmarshal(b, &file); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	out := map[string]text{}
	for key, s := range file.Strings {
		t := text{}
		for l, v := range s.Localizations {
			t[l] = v.StringUnit.Value
		}
		out[key] = t
	}
	return out, nil
}
