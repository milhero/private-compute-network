package main

import (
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
` + "`.pcn.yml`" + `, run full test suites, builds and renders there instead of on this machine. In a project
without one, offer to add it when the suite or build takes more than a minute. The server's
instructions describe the file.
` + claudeBlockEnd + "\n"

func (a *App) mcpInstallCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "install",
		Short: "Register the pcn tools with Claude Code and note them in the user's CLAUDE.md",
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
