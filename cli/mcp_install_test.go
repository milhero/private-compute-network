package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
)

// computer is one with nothing but the named programs, which only write down how they are called. The
// settings of whoever runs the tests are out of reach.
func computer(t *testing.T, names ...string) (home string, calls func() string) {
	t.Helper()
	home = t.TempDir()
	bin := filepath.Join(home, "bin")
	os.Mkdir(bin, 0o755)
	log := filepath.Join(home, "calls")
	for _, name := range names {
		file, fake := name, "#!/bin/sh\necho "+name+" \"$@\" >> '"+log+"'\n"
		if goruntime.GOOS == "windows" {
			file, fake = name+".bat", "@echo "+name+" %* >> \""+log+"\"\r\n"
		}
		if err := os.WriteFile(filepath.Join(bin, file), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	for _, v := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(v, home)
	}
	for _, v := range []string{"CLAUDE_CONFIG_DIR", "COPILOT_HOME"} {
		t.Setenv(v, "")
	}
	return home, func() string {
		b, _ := os.ReadFile(log)
		os.Remove(log)
		return string(b)
	}
}

func put(t *testing.T, path, text string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMCPInstallSetsUpClaudeCode(t *testing.T) {
	home, calls := computer(t, "claude")
	note, settings := filepath.Join(home, ".claude", "CLAUDE.md"), filepath.Join(home, ".claude", "settings.json")
	const mine = "# Mine\n\nKeep this.\n"
	put(t, note, mine)
	put(t, settings, "{\n    \"model\": \"x\"\n}\n")
	app := newApp(t, t.TempDir())
	for range 2 {
		if code := app.Execute(context.Background(), []string{"mcp", "install"}); code != 0 {
			t.Fatalf("code %d: %s", code, app.err)
		}
	}
	text := read(t, note)
	if !strings.HasPrefix(text, mine) || strings.Count(text, "<!-- pcn") != 1 ||
		!strings.Contains(text, ".pcn.yml") || !strings.Contains(text, "<!-- /pcn -->") {
		t.Fatalf("CLAUDE.md:\n%s", text)
	}
	if s := read(t, settings); !strings.Contains(s, "mcp hook") || !strings.HasPrefix(s, "{\n    \"model\": \"x\",\n    \"hooks\"") {
		t.Fatalf("settings:\n%s", s)
	}
	exe, _ := os.Executable()
	c := calls()
	if !strings.Contains(c, "claude mcp remove --scope user pcn") || !strings.Contains(c, "claude mcp add --scope user pcn -- "+exe+" mcp") {
		t.Fatalf("calls:\n%s", c)
	}

	if code := app.Execute(context.Background(), []string{"mcp", "uninstall"}); code != 0 {
		t.Fatalf("code %d: %s", code, app.err)
	}
	if text := read(t, note); text != mine {
		t.Fatalf("CLAUDE.md:\n%q", text)
	}
	if c := calls(); !strings.Contains(c, "claude mcp remove --scope user pcn") {
		t.Fatalf("calls:\n%s", c)
	}
}

func TestMCPInstallUsesTheCommandsOfOthers(t *testing.T) {
	home, calls := computer(t, "codex", "gemini", "opencode")
	app := newApp(t, t.TempDir())
	if code := app.Execute(context.Background(), []string{"mcp", "install"}); code != 0 {
		t.Fatalf("code %d: %s", code, app.err)
	}
	exe, _ := os.Executable()
	c := calls()
	for _, want := range []string{
		"codex mcp add pcn -- " + exe + " mcp",
		"gemini mcp add --scope user pcn " + exe + " mcp",
		"opencode mcp add pcn --global -- " + exe + " mcp",
	} {
		if !strings.Contains(c, want) {
			t.Errorf("no %q in\n%s", want, c)
		}
	}
	// Nothing for programs that are not here.
	for _, dir := range []string{".claude", ".cursor", ".copilot"} {
		if isDir(filepath.Join(home, dir)) {
			t.Error("made", dir)
		}
	}
	older, newer := filepath.Join(home, "opencode", "opencode.jsonc"), filepath.Join(home, "opencode", "opencode.json")
	put(t, older, `{"theme": "x", "mcp": {"pcn": {"type": "local"}}}`)
	put(t, newer, `{"mcp": {"servers": {"pcn": {"type": "local"}, "other": {}}}}`)
	if code := app.Execute(context.Background(), []string{"mcp", "uninstall"}); code != 0 {
		t.Fatalf("code %d: %s", code, app.err)
	}
	if c := calls(); !strings.Contains(c, "codex mcp remove pcn") || !strings.Contains(c, "gemini mcp remove --scope user pcn") {
		t.Fatalf("calls:\n%s", c)
	}
	if o, n := read(t, older), read(t, newer); strings.Contains(o+n, "pcn") || strings.Contains(o, "mcp") || !strings.Contains(o, "theme") || !strings.Contains(n, "other") {
		t.Fatalf("opencode:\n%s%s", o, n)
	}
}

func TestMCPInstallInAFile(t *testing.T) {
	home, _ := computer(t, "code")
	cursor, copilot := filepath.Join(home, ".cursor", "mcp.json"), filepath.Join(home, ".copilot", "mcp-config.json")
	const mine = "{\n\t\"mcpServers\": {\n\t\t\"other\": {\n\t\t\t\"command\": \"x\"\n\t\t}\n\t}\n}\n"
	put(t, cursor, mine)
	app := newApp(t, t.TempDir())
	install := func(args ...string) {
		t.Helper()
		if code := app.Execute(context.Background(), append([]string{"mcp"}, args...)); code != 0 {
			t.Fatalf("code %d: %s %s", code, app.out, app.err)
		}
	}
	install("install")

	type server struct {
		Type, Command string
		Args, Tools   []string
		Env           map[string]string
	}
	servers := func(path string) map[string]server {
		t.Helper()
		var f struct{ McpServers map[string]server }
		if err := json.Unmarshal([]byte(read(t, path)), &f); err != nil {
			t.Fatal(err)
		}
		return f.McpServers
	}
	exe, _ := os.Executable()
	for path, tools := range map[string]int{cursor: 0, copilot: 1} {
		s := servers(path)["pcn"]
		if s.Type != "stdio" || s.Command != exe || len(s.Args) != 1 || s.Args[0] != "mcp" || len(s.Tools) != tools {
			t.Errorf("%s: %+v", path, s)
		}
	}
	if servers(cursor)["other"].Command != "x" {
		t.Error("lost the other server")
	}

	// What the user added to the entry stays, also when pcn has moved.
	put(t, copilot, `{"mcpServers": {"pcn": {"type": "stdio", "command": "/old/pcn", "args": ["mcp"], "env": {"PCN_HOME": "/x"}, "tools": ["pcn_run"]}}}`)
	install("install", "copilot")
	if s := servers(copilot)["pcn"]; s.Command != exe || s.Env["PCN_HOME"] != "/x" || s.Tools[0] != "pcn_run" {
		t.Errorf("%+v", s)
	}

	install("uninstall")
	if got := read(t, cursor); got != mine {
		t.Errorf("cursor:\n%s", got)
	}
	if got := read(t, copilot); strings.TrimSpace(got) != "{}" {
		t.Errorf("copilot:\n%s", got)
	}
}

func TestMCPInstallGoesOnAfterAFailure(t *testing.T) {
	home, _ := computer(t)
	cursor, copilot := filepath.Join(home, ".cursor", "mcp.json"), filepath.Join(home, ".copilot", "mcp-config.json")
	const comments = "{\n  // mine\n  \"mcpServers\": {}\n}\n"
	put(t, copilot, comments)
	put(t, cursor, "")
	app := newApp(t, t.TempDir())
	if code := app.Execute(context.Background(), []string{"mcp", "install"}); code == 0 {
		t.Fatal("no word of the failure")
	}
	if read(t, copilot) != comments {
		t.Error("changed a file it cannot read")
	}
	if !strings.Contains(read(t, cursor), `"pcn"`) {
		t.Error("Cursor had to wait for Copilot")
	}
	if !strings.Contains(app.out.String(), "nothing changed there") || !strings.Contains(app.err.String(), "not done: GitHub Copilot") {
		t.Errorf("%s\n%s", app.out, app.err)
	}
	if code := app.Execute(context.Background(), []string{"mcp", "install", "codex"}); code == 0 || !strings.Contains(app.out.String(), "codex mcp add pcn -- ") {
		t.Errorf("code %d: %s", code, app.out)
	}
	if code := app.Execute(context.Background(), []string{"mcp", "install", "emacs"}); code == 0 {
		t.Error("took a program it does not know")
	}
}

func TestMCPInstallWithoutPrograms(t *testing.T) {
	computer(t)
	app := newApp(t, t.TempDir())
	if code := app.Execute(context.Background(), []string{"mcp", "install"}); code != 0 {
		t.Fatalf("code %d: %s", code, app.err)
	}
	if out := app.out.String(); !strings.Contains(out, "Cursor") || !strings.Contains(out, " mcp\n") {
		t.Fatal(out)
	}
}

func TestSettingsStayALink(t *testing.T) {
	dir := t.TempDir()
	real, link := filepath.Join(dir, "dotfiles.json"), filepath.Join(dir, "settings.json")
	put(t, real, "{}")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	if err := writeClaudeHook(link, "/usr/local/bin/pcn"); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link is gone", err)
	}
	if !strings.Contains(read(t, real), "mcp hook") {
		t.Fatal("wrote elsewhere")
	}
}
