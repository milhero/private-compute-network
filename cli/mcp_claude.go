package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	before, after, found, err := splitAtBlock(path)
	if err != nil {
		return err
	}
	if !found && before != "" {
		before = strings.TrimSuffix(before, "\n") + "\n\n"
	}
	return writeSettings(path, []byte(before+claudeBlock+after))
}

func removeClaudeBlock(path string) error {
	before, after, found, err := splitAtBlock(path)
	if err != nil || !found {
		return err
	}
	if after == "" {
		before = strings.TrimSuffix(before, "\n")
	}
	return writeSettings(path, []byte(before+after))
}

// splitAtBlock reads what stands before and after the block. Without one, all of it stands before.
func splitAtBlock(path string) (before, after string, found bool, err error) {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", "", false, err
	}
	before, rest, found := strings.Cut(string(b), claudeBlockStart)
	if !found {
		return before, "", false, nil
	}
	_, after, ok := strings.Cut(rest, claudeBlockEnd)
	if !ok {
		return "", "", false, fmt.Errorf("%s: the pcn block has no end marker; fix or remove it first", path)
	}
	return before, strings.TrimPrefix(after, "\n"), true, nil
}

// hookCommandEnd marks the hook entries that belong to pcn.
const hookCommandEnd = " mcp hook"

// writeClaudeHook adds pcn mcp hook to Claude Code's settings, once per event, and leaves the rest
// of the file and its order alone.
func writeClaudeHook(path, exe string) error {
	command, _ := json.Marshal(`"` + exe + `"` + hookCommandEnd)
	return changeClaudeHooks(path, json.RawMessage(`{"matcher":"Bash","hooks":[{"type":"command","command":`+string(command)+`,"timeout":10}]}`))
}

func removeClaudeHook(path string) error { return changeClaudeHooks(path) }

func changeClaudeHooks(path string, own ...json.RawMessage) error {
	return changeJSON(path, func(settings []member) ([]member, error) {
		return within(settings, "hooks", func(hooks []member) ([]member, error) {
			for _, event := range []string{"PreToolUse", "PostToolUse"} {
				var entries []json.RawMessage
				if v := get(hooks, event); v != nil {
					if err := json.Unmarshal(v, &entries); err != nil {
						return nil, fmt.Errorf("%s: %w", event, err)
					}
				}
				entries = append(slices.DeleteFunc(entries, isOwnHook), own...)
				if len(entries) == 0 {
					hooks = drop(hooks, event)
					continue
				}
				v, err := json.Marshal(entries)
				if err != nil {
					return nil, err
				}
				hooks = set(hooks, event, v)
			}
			return hooks, nil
		})
	})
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
