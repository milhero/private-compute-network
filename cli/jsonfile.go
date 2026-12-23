package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/milhero/private-compute-network/internal/pki"
)

// member is one key of a JSON object. A list of them keeps the order of the user's file.
type member struct {
	key   string
	value json.RawMessage
}

func readObject(b []byte) ([]member, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("not a JSON object")
	}
	var out []member
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return nil, err
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		out = append(out, member{k.(string), v})
	}
	_, err := dec.Token()
	return out, err
}

func writeObject(m []member) json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, e := range m {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(e.key)
		b.Write(k)
		b.WriteByte(':')
		b.Write(e.value)
	}
	b.WriteByte('}')
	return b.Bytes()
}

// set replaces the value of a key or appends it.
func set(m []member, key string, v json.RawMessage) []member {
	for i := range m {
		if m[i].key == key {
			m[i].value = v
			return m
		}
	}
	return append(m, member{key, v})
}

func get(m []member, key string) json.RawMessage {
	for _, e := range m {
		if e.key == key {
			return e.value
		}
	}
	return nil
}

func drop(m []member, key string) []member {
	return slices.DeleteFunc(m, func(e member) bool { return e.key == key })
}

// within changes the object under a key. An object that ends up empty goes away, unless it was there.
func within(m []member, key string, change func([]member) ([]member, error)) ([]member, error) {
	var inner []member
	var err error
	v := get(m, key)
	if v != nil {
		if inner, err = readObject(v); err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
	}
	had := len(inner) > 0
	if inner, err = change(inner); err != nil {
		return nil, fmt.Errorf("%s: %w", key, err)
	}
	if len(inner) == 0 && (had || v == nil) {
		return drop(m, key), nil
	}
	return set(m, key, writeObject(inner)), nil
}

// changeJSON changes the object in a settings file of another program. What it cannot read, a file with
// comments for example, it leaves alone.
func changeJSON(path string, change func([]member) ([]member, error)) error {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	fail := func(err error) error { return fmt.Errorf("%s: %w; nothing changed there", path, err) }
	var m []member
	if len(bytes.TrimSpace(b)) > 0 {
		if m, err = readObject(b); err != nil {
			return fail(err)
		}
	}
	old := writeObject(m)
	if m, err = change(m); err != nil {
		return fail(err)
	}
	changed := writeObject(m)
	if bytes.Equal(old, changed) {
		return nil
	}
	var out bytes.Buffer
	if err := json.Indent(&out, changed, "", indentOf(b)); err != nil {
		return fail(err)
	}
	out.WriteByte('\n')
	return writeSettings(path, out.Bytes())
}

// indentOf is how far the first line inside of an object is indented.
func indentOf(b []byte) string {
	if _, rest, ok := bytes.Cut(b, []byte("\n")); ok {
		if n := len(rest) - len(bytes.TrimLeft(rest, " \t")); n > 0 {
			return string(rest[:n])
		}
	}
	return "  "
}

// writeSettings replaces a file of the user's in one step and keeps its mode. A link stays a link: some
// people keep their settings in a repository.
func writeSettings(path string, b []byte) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	mode := os.FileMode(0o600)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return pki.WriteFileAtomic(path, b, mode)
}
