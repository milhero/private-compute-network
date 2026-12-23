package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/internal/fsutil"
)

// program can use the pcn tools over MCP.
type program struct {
	name  string // for pcn mcp install <name>
	title string
	found func() bool
	// add sets pcn up, and does it anew when it was already. Both say what they did.
	add    func(ctx context.Context, exe string) (string, error)
	remove func(ctx context.Context) (string, error)
}

// programs are changed with their own command where they have one: it knows the place and the format of
// their settings best.
var programs = []program{
	{
		name: "claude", title: "Claude Code",
		found: func() bool {
			path, err := userClaudeMD()
			return onPath("claude") || err == nil && isDir(filepath.Dir(path))
		},
		add:    addToClaude,
		remove: removeFromClaude,
	},
	{
		name: "codex", title: "Codex",
		found: func() bool { return onPath("codex") },
		add: func(ctx context.Context, exe string) (string, error) {
			return "set up", tell(ctx, "codex", "mcp", "add", "pcn", "--", exe, "mcp")
		},
		remove: func(ctx context.Context) (string, error) {
			return "removed", tell(ctx, "codex", "mcp", "remove", "pcn")
		},
	},
	inFile("copilot", "GitHub Copilot in VS Code and the terminal", copilotFile, func() bool {
		conf, err := os.UserConfigDir()
		return onPath("copilot") || onPath("code") || err == nil && isDir(filepath.Join(conf, "Code"))
	}),
	inFile("cursor", "Cursor", cursorFile, func() bool { return onPath("cursor") }),
	{
		name: "gemini", title: "Gemini CLI",
		found: func() bool { return onPath("gemini") },
		add: func(ctx context.Context, exe string) (string, error) {
			return "set up", tell(ctx, "gemini", "mcp", "add", "--scope", "user", "pcn", exe, "mcp")
		},
		remove: func(ctx context.Context) (string, error) {
			return "removed", tell(ctx, "gemini", "mcp", "remove", "--scope", "user", "pcn")
		},
	},
	{
		name: "opencode", title: "opencode",
		found: func() bool { return onPath("opencode") },
		add: func(ctx context.Context, exe string) (string, error) {
			err := tell(ctx, "opencode", "mcp", "add", "pcn", "--global", "--", exe, "mcp")
			if err != nil {
				// Up to 1.19 it knows no --global and always takes the settings of the user.
				err = tell(ctx, "opencode", "mcp", "add", "pcn", "--", exe, "mcp")
			}
			return "set up", err
		},
		remove: removeFromOpencode,
	},
}

func (a *App) mcpInstallCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "install [program ...]",
		Short: "Set up the pcn tools in the coding agents on this computer",
		Long: `Sets up the pcn tools in every program below that is on this computer, or only in the ones named.
Claude Code also gets a note in the user's CLAUDE.md and a hook. Run it again after moving pcn.

` + programList(),
		ValidArgs: programNames(),
		Args:      cobra.OnlyValidArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			exe, err := fsutil.Executable()
			if err != nil {
				return err
			}
			n, err := a.eachProgram(args, func(p program) (string, error) { return p.add(cmd.Context(), exe) })
			if n > 0 {
				fmt.Fprintln(a.Out, "Programs that are open already may need a restart.")
			}
			if n == 0 && err == nil {
				fmt.Fprintf(a.Out, "None of these is on this computer:\n\n%s\nAny other program that can start an MCP server (stdio) needs this command:\n  %s mcp\n", programList(), quoted(exe))
			}
			return err
		},
	}
}

func (a *App) mcpUninstallCmd() *cobra.Command {
	return &cobra.Command{
		Use:       "uninstall [program ...]",
		Short:     "Take the pcn tools out of the coding agents on this computer",
		ValidArgs: programNames(),
		Args:      cobra.OnlyValidArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := a.eachProgram(args, func(p program) (string, error) { return p.remove(cmd.Context()) })
			return err
		},
	}
}

// eachProgram goes through the named programs, or those on this computer. One that fails does not keep
// the others from their turn.
func (a *App) eachProgram(names []string, do func(program) (string, error)) (done int, err error) {
	var failed []string
	for _, p := range programs {
		if len(names) > 0 && !slices.Contains(names, p.name) || len(names) == 0 && !p.found() {
			continue
		}
		did, err := do(p)
		if err != nil {
			fmt.Fprintf(a.Out, "%s: %v\n", p.title, err)
			failed = append(failed, p.title)
			continue
		}
		fmt.Fprintf(a.Out, "%s: %s\n", p.title, did)
		done++
	}
	if len(failed) > 0 {
		return done, fmt.Errorf("not done: %s", strings.Join(failed, ", "))
	}
	return done, nil
}

func programNames() []string {
	var names []string
	for _, p := range programs {
		names = append(names, p.name)
	}
	return names
}

func programList() string {
	var b strings.Builder
	for _, p := range programs {
		fmt.Fprintf(&b, "  %-9s %s\n", p.name, p.title)
	}
	return b.String()
}

func onPath(bin string) bool {
	_, err := exec.LookPath(bin)
	return err == nil
}

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// tell runs a program's own command.
func tell(ctx context.Context, bin string, args ...string) error {
	line := bin
	for _, arg := range args {
		line += " " + quoted(arg)
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return fmt.Errorf("%s is not on the PATH; once it is, run\n  %s", bin, line)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.WaitDelay = time.Second
	if out, err := cmd.CombinedOutput(); err != nil {
		if len(out) > 1000 {
			out = out[:1000]
		}
		return fmt.Errorf("%s: %w\n%s", line, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func quoted(arg string) string {
	if strings.Contains(arg, " ") {
		return `"` + arg + `"`
	}
	return arg
}

func addToClaude(ctx context.Context, exe string) (string, error) {
	note, err := userClaudeMD()
	if err != nil {
		return "", err
	}
	if err := writeClaudeBlock(note); err != nil {
		return "", err
	}
	settings := filepath.Join(filepath.Dir(note), "settings.json")
	if err := writeClaudeHook(settings, exe); err != nil {
		return "", err
	}
	// It does not replace a server of the same name.
	_ = tell(ctx, "claude", "mcp", "remove", "--scope", "user", "pcn")
	if err := tell(ctx, "claude", "mcp", "add", "--scope", "user", "pcn", "--", exe, "mcp"); err != nil {
		return "", err
	}
	return "set up, with a note in " + note + " and a hook in " + settings, nil
}

func removeFromClaude(ctx context.Context) (string, error) {
	note, err := userClaudeMD()
	if err != nil {
		return "", err
	}
	if err := removeClaudeBlock(note); err != nil {
		return "", err
	}
	if err := removeClaudeHook(filepath.Join(filepath.Dir(note), "settings.json")); err != nil {
		return "", err
	}
	err = tell(ctx, "claude", "mcp", "remove", "--scope", "user", "pcn")
	if err != nil && strings.Contains(err.Error(), "No MCP server") {
		err = nil
	}
	return "removed", err
}

// removeFromOpencode does by hand what opencode has no command for.
func removeFromOpencode(context.Context) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cmp.Or(os.Getenv("XDG_CONFIG_HOME"), filepath.Join(home, ".config")), "opencode")
	for _, name := range []string{"opencode.json", "opencode.jsonc"} {
		err = errors.Join(err, changeJSON(filepath.Join(dir, name), func(m []member) ([]member, error) {
			return within(m, "mcp", func(mcp []member) ([]member, error) {
				if get(mcp, "servers") == nil {
					return drop(mcp, "pcn"), nil
				}
				return within(mcp, "servers", func(servers []member) ([]member, error) { return drop(servers, "pcn"), nil })
			})
		}))
	}
	return "removed", err
}

// inFile is a program without such a command, whose file lists the servers under mcpServers.
func inFile(name, title string, path func() (string, error), found func() bool) program {
	change := func(what string, server func([]member) ([]member, error)) (string, error) {
		file, err := path()
		if err != nil {
			return "", err
		}
		err = changeJSON(file, func(m []member) ([]member, error) {
			return within(m, "mcpServers", func(servers []member) ([]member, error) { return server(servers) })
		})
		return what + file, err
	}
	return program{
		name: name, title: title,
		found: func() bool {
			file, err := path()
			return found() || err == nil && isDir(filepath.Dir(file))
		},
		add: func(_ context.Context, exe string) (string, error) {
			return change("set up in ", func(servers []member) ([]member, error) {
				// What the user added to the entry stays.
				return within(servers, "pcn", func(entry []member) ([]member, error) {
					command, err := json.Marshal(exe)
					entry = set(entry, "type", json.RawMessage(`"stdio"`))
					entry = set(entry, "command", command)
					entry = set(entry, "args", json.RawMessage(`["mcp"]`))
					if name == "copilot" && get(entry, "tools") == nil {
						entry = set(entry, "tools", json.RawMessage(`["*"]`))
					}
					return entry, err
				})
			})
		},
		remove: func(context.Context) (string, error) {
			return change("removed from ", func(servers []member) ([]member, error) { return drop(servers, "pcn"), nil })
		},
	}
}

func copilotFile() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(cmp.Or(os.Getenv("COPILOT_HOME"), filepath.Join(home, ".copilot")), "mcp-config.json"), err
}

func cursorFile() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".cursor", "mcp.json"), err
}
