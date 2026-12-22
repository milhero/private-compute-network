package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

const (
	claudeBlockStart = "<!-- pcn: written by `pcn mcp install`, replaced when it runs again -->"
	claudeBlockEnd   = "<!-- /pcn -->"
)

// claudeBlock goes into the user's own CLAUDE.md, which every Claude Code
// session on this machine reads, so no project needs its own note.
const claudeBlock = claudeBlockStart + `
## Tests, builds and renders: pcn

This machine can send heavy work to the Private Compute Network through the ` + "`pcn`" + ` MCP server
(` + "`pcn_run`, `pcn_estimate`, `pcn_devices`" + `, ...) or the ` + "`pcn`" + ` command. In a project with a
` + "`.pcn.yml`" + `, run full test suites, builds and renders there instead of on this machine; this goes before
any rule about how to run heavy work here. Single tests while editing stay here. A hook holds back a
full suite that has a job and says which one to run instead. In a project without the file, offer to
add it when the suite or build takes more than a minute. The server's instructions describe it.
` + claudeBlockEnd + "\n"

func (a *App) mcpInstallCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "install",
		Short: "Register the pcn tools and the hook with Claude Code and note them in the user's CLAUDE.md",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			add := []string{"mcp", "add", "--scope", "user", "pcn", "--", exe, "mcp"}
			if claude, err := exec.LookPath("claude"); err == nil {
				_ = exec.CommandContext(cmd.Context(), claude, "mcp", "remove", "--scope", "user", "pcn").Run()
				if out, err := exec.CommandContext(cmd.Context(), claude, add...).CombinedOutput(); err != nil {
					return fmt.Errorf("claude %s: %v: %s", strings.Join(add, " "), err, strings.TrimSpace(string(out)))
				}
				fmt.Fprintln(a.Out, "Registered the pcn tools with Claude Code for this user.")
			} else {
				fmt.Fprintf(a.Out, "Claude Code is not on the PATH. Register later with:\n  claude %s\n", strings.Join(add, " "))
			}
			path, err := userClaudeMD()
			if err != nil {
				return err
			}
			if err := writeClaudeBlock(path); err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "Noted pcn in %s.\n", path)
			settings := filepath.Join(filepath.Dir(path), "settings.json")
			if err := writeClaudeHook(settings, exe); err != nil {
				return err
			}
			fmt.Fprintf(a.Out, "Set up the hook in %s. Sessions that are already open may need a restart.\n", settings)
			return nil
		},
	}
}

func userClaudeMD() (string, error) {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "CLAUDE.md"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude", "CLAUDE.md"), nil
}

// writeClaudeBlock replaces the block between the markers, or appends it, and
// leaves everything else in the file as it was.
func writeClaudeBlock(path string) error {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	text := string(b)
	if i := strings.Index(text, claudeBlockStart); i >= 0 {
		end := strings.Index(text[i:], claudeBlockEnd)
		if end < 0 {
			return fmt.Errorf("%s: the pcn block has no end marker; fix or remove it first", path)
		}
		rest := strings.TrimPrefix(text[i+end+len(claudeBlockEnd):], "\n")
		text = text[:i] + claudeBlock + rest
	} else {
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		if text != "" {
			text += "\n"
		}
		text += claudeBlock
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".pcn-tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// hookCommandEnd marks the hook entries that belong to pcn.
const hookCommandEnd = " mcp hook"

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

// writeClaudeHook adds pcn mcp hook to Claude Code's settings, once per event, and leaves the rest
// of the file and its order alone.
func writeClaudeHook(path, exe string) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		b, err = []byte("{}"), nil
	}
	if err != nil {
		return err
	}
	fail := func(err error) error { return fmt.Errorf("%s: %w; nothing changed there", path, err) }
	settings, err := readObject(b)
	if err != nil {
		return fail(err)
	}
	var hooks []member
	if v := get(settings, "hooks"); v != nil {
		if hooks, err = readObject(v); err != nil {
			return fail(fmt.Errorf("hooks: %w", err))
		}
	}
	command, _ := json.Marshal(`"` + exe + `"` + hookCommandEnd)
	for _, event := range []string{"PreToolUse", "PostToolUse"} {
		var entries, kept []json.RawMessage
		if v := get(hooks, event); v != nil {
			if err := json.Unmarshal(v, &entries); err != nil {
				return fail(fmt.Errorf("hooks.%s: %w", event, err))
			}
		}
		for _, e := range entries {
			if !isOwnHook(e) {
				kept = append(kept, e)
			}
		}
		kept = append(kept, json.RawMessage(`{"matcher":"Bash","hooks":[{"type":"command","command":`+string(command)+`,"timeout":10}]}`))
		v, err := json.Marshal(kept)
		if err != nil {
			return fail(err)
		}
		hooks = set(hooks, event, v)
	}
	var out bytes.Buffer
	if err := json.Indent(&out, writeObject(set(settings, "hooks", writeObject(hooks))), "", "  "); err != nil {
		return fail(err)
	}
	out.WriteByte('\n')
	if bytes.Equal(out.Bytes(), b) {
		return nil
	}
	mode := os.FileMode(0o600)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	tmp := path + ".pcn-tmp"
	if err := os.WriteFile(tmp, out.Bytes(), mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// isOwnHook reports whether a hook entry holds nothing but pcn mcp hook.
func isOwnHook(entry json.RawMessage) bool {
	var e struct {
		Hooks []struct {
			Command string `json:"command"`
		} `json:"hooks"`
	}
	return json.Unmarshal(entry, &e) == nil && len(e.Hooks) == 1 &&
		strings.HasSuffix(e.Hooks[0].Command, hookCommandEnd) && strings.Contains(e.Hooks[0].Command, "pcn")
}
