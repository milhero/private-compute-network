package shellcmd

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseFindsWhatRunsAndWhere(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"npx vitest run", "/w: vitest run"},
		{"cd apps/web && pnpm exec vitest run 2>&1 | tail -5", "/w/apps/web: vitest run; /w/apps/web: tail -5"},
		{"cd '/x/y z' && limit 5G --name a -- pnpm exec vitest run --maxWorkers=4 --reporter=dot", "/x/y z: vitest run"},
		{"(cd a && npm run test); npm test", "/w/a: npm test; /w: npm test"},
		{"cd a & npm test", "/w: npm test"},
		{"time nice timeout 60 pytest -q", "/w: pytest -q"},
		{"pnpm --filter ./web run test", "/w: pnpm --filter ./web test"},
		{"npm test -- pytest", "/w: npm test -- pytest"},
		{`cat "C:\Users\ann"`, `/w: cat C:\Users\ann`},
		{`cat "a\\b"`, ""},
		// Text about a command is not the command.
		{"ps aux | grep pytest", "/w: ps aux; /w: grep pytest"},
		{"cat > run.sh <<'EOF'\nnpx vitest run\nEOF", "/w: cat"},
		{"git commit -m 'npx vitest run'", "/w: git commit -m npx vitest run"},
		// What depends on a variable is unknown.
		{"for s in a b; do pnpm --filter \"$s\" test; done", ""},
		{"cd \"$W\" && npx vitest run", ""},
		{"cd $(git rev-parse --show-toplevel) && npm test", ""},
		{"if true; then cd a; fi; npm test", "/w: true"},
		{"cd - && npm test", ""},
	} {
		s, err := Parse(c.in, "/w")
		if err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		var got []string
		for _, x := range s.Commands {
			x = x.Unwrap()
			got = append(got, filepath.ToSlash(x.Dir)+": "+strings.Join(x.Args, " "))
		}
		want := c.want
		if runtime.GOOS == "windows" {
			want = strings.ReplaceAll(want, "/x/y z", "X:/y z")
		}
		if g := strings.Join(got, "; "); g != want {
			t.Errorf("%s\n got %s\nwant %s", c.in, g, want)
		}
	}
}

func TestParseReportsVariables(t *testing.T) {
	for in, want := range map[string]string{
		"DB_NAME=x npm test":              "DB_NAME",
		"export A=1 B=2; npm test":        "A,B",
		"L=/tmp/log; npm test > $L":       "",
		"source .env && npm test":         "source",
		"env A=1 npm test":                "env",
		"PCN_DISABLE=1 limit 3 -- pytest": "PCN_DISABLE",
	} {
		s, err := Parse(in, "/w")
		if err != nil || strings.Join(s.Vars, ",") != want {
			t.Errorf("%s: %v %v, want %s", in, s.Vars, err, want)
		}
	}
}

func TestOneWantsASinglePlainCommandInTheProject(t *testing.T) {
	if c, err := One("cd apps/web && npx vitest run", "/w"); err != nil || filepath.ToSlash(c.Dir) != "/w/apps/web" {
		t.Fatalf("%+v %v", c, err)
	}
	for _, bad := range []string{"", "npm test && npm run build", "A=1 npm test", "npm test $X", "cd ../other && npm test", "npm test |"} {
		if c, err := One(bad, "/w"); err == nil {
			t.Errorf("%q accepted as %+v", bad, c)
		}
	}
}

func TestGitBashFolders(t *testing.T) {
	for in, want := range map[string]string{
		"/c/Users/ann/app": "C:/Users/ann/app",
		"/D":               "D:/",
		"/tmp/x":           "",
		"/1/x":             "",
		"/":                "",
	} {
		if got := gitBash(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}
