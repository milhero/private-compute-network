// Package shellcmd reads which programs a shell command would start, and where, without running it.
// It reports only what it is sure of: a word that depends on a variable, a substitution or a loop
// is left out rather than guessed.
package shellcmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Command is one program a shell command starts.
type Command struct {
	// Dir is the folder it runs in.
	Dir string
	// Args are the program and its arguments, brought to one form by canonical.
	Args []string
}

// Script is what Parse found.
type Script struct {
	Commands []Command
	// Vars names the variables the script sets for the programs it starts, such as DB_NAME in
	// "DB_NAME=x npm test" or "export DB_NAME=x". Sourcing a file counts as "source".
	Vars []string
}

// Parse reads a bash command that is started in dir.
func Parse(command, dir string) (Script, error) {
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(command), "")
	if err != nil {
		return Script{}, err
	}
	var r reader
	r.stmts(f.Stmts, &dir)
	return r.out, nil
}

type reader struct{ out Script }

func (r *reader) stmts(list []*syntax.Stmt, dir *string) {
	for _, s := range list {
		r.stmt(s, dir)
	}
}

// stmt follows one statement. dir is the folder of the shell that runs it; a statement that runs in
// a shell of its own gets a copy, so its cd ends with it. An empty dir means unknown.
func (r *reader) stmt(s *syntax.Stmt, dir *string) {
	if s == nil {
		return
	}
	if s.Background {
		own := *dir
		dir = &own
	}
	own := *dir
	switch c := s.Cmd.(type) {
	case *syntax.CallExpr:
		r.call(c, dir)
	case *syntax.DeclClause:
		if c.Variant.Value == "export" || c.Variant.Value == "declare" || c.Variant.Value == "typeset" {
			for _, a := range c.Args {
				if a.Name != nil {
					r.out.Vars = append(r.out.Vars, a.Name.Value)
				}
			}
		}
	case *syntax.BinaryCmd:
		if c.Op == syntax.Pipe || c.Op == syntax.PipeAll {
			left, right := *dir, *dir
			r.stmt(c.X, &left)
			r.stmt(c.Y, &right)
			return
		}
		r.stmt(c.X, dir)
		r.stmt(c.Y, dir)
	case *syntax.Subshell:
		r.stmts(c.Stmts, &own)
	case *syntax.Block:
		r.stmts(c.Stmts, dir)
	case *syntax.TimeClause:
		r.stmt(c.Stmt, dir)
	case *syntax.IfClause:
		for i := c; i != nil; i = i.Else {
			r.stmts(i.Cond, &own)
			r.stmts(i.Then, &own)
		}
		r.moved(dir, own)
	case *syntax.WhileClause:
		r.stmts(c.Cond, &own)
		r.stmts(c.Do, &own)
		r.moved(dir, own)
	case *syntax.ForClause:
		r.stmts(c.Do, &own)
		r.moved(dir, own)
	}
}

// moved forgets the folder after a branch or loop that may have changed it.
func (r *reader) moved(dir *string, after string) {
	if after != *dir {
		*dir = ""
	}
}

func (r *reader) call(c *syntax.CallExpr, dir *string) {
	if len(c.Args) == 0 {
		return // plain assignments stay in the shell
	}
	for _, a := range c.Assigns {
		r.out.Vars = append(r.out.Vars, a.Name.Value)
	}
	var args []string
	for _, w := range c.Args {
		s, ok := literal(w)
		if !ok {
			if len(args) > 0 && (args[0] == "cd" || args[0] == "pushd") {
				*dir = ""
			}
			return
		}
		args = append(args, s)
	}
	switch args[0] {
	case "cd", "pushd":
		*dir = enter(*dir, args[1:])
		return
	case "popd":
		*dir = ""
		return
	case "source", ".":
		r.out.Vars = append(r.out.Vars, "source")
		return
	case "env":
		r.out.Vars = append(r.out.Vars, "env")
		return
	}
	if *dir != "" {
		r.out.Commands = append(r.out.Commands, Command{Dir: *dir, Args: canonical(args)})
	}
}

func enter(dir string, args []string) string {
	if len(args) != 1 || args[0] == "-" {
		return ""
	}
	to := args[0]
	if to == "~" || strings.HasPrefix(to, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		to = filepath.Join(home, to[1:])
	}
	if strings.ContainsAny(to, "~*?[") {
		return ""
	}
	if runtime.GOOS == "windows" && strings.HasPrefix(to, "/") {
		to = gitBash(to)
	}
	if to == "" {
		return ""
	}
	if filepath.IsAbs(to) {
		return filepath.Clean(to)
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, to)
}

// gitBash turns a folder as Git Bash on Windows writes it, such as /c/Users/ann, into C:/Users/ann.
// Its other folders, such as /tmp, are not where the name says, so they are "", unknown.
func gitBash(dir string) string {
	drive, rest, _ := strings.Cut(dir[1:], "/")
	if len(drive) != 1 || !('a' <= drive[0]|0x20 && drive[0]|0x20 <= 'z') {
		return ""
	}
	return strings.ToUpper(drive) + ":/" + rest
}

// escapes reports whether text in double quotes has a backslash that means something to the shell.
// In "C:\Users\ann" the backslashes stand for themselves.
func escapes(s string) bool {
	for _, e := range []string{"\\\\", "\\$", "\\`", "\\\"", "\\\n"} {
		if strings.Contains(s, e) {
			return true
		}
	}
	return false
}

// literal returns the text of a word that has no part the shell would work out.
func literal(w *syntax.Word) (string, bool) {
	var b strings.Builder
	for _, p := range w.Parts {
		switch p := p.(type) {
		case *syntax.Lit:
			if strings.Contains(p.Value, "\\") {
				return "", false
			}
			b.WriteString(p.Value)
		case *syntax.SglQuoted:
			if p.Dollar {
				return "", false
			}
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			for _, q := range p.Parts {
				l, ok := q.(*syntax.Lit)
				if !ok || escapes(l.Value) {
					return "", false
				}
				b.WriteString(l.Value)
			}
		default:
			return "", false
		}
	}
	return b.String(), true
}

// quiet are options that change how much a test runner prints or how many workers it starts, not
// what it tests.
var quiet = []string{"--maxWorkers=", "--max-workers=", "--reporter=", "--color=", "--color", "--no-color", "--silent"}

// canonical brings the usual spellings of a command to one form: "npx x" and "pnpm exec x" are x,
// "pnpm run test" is "pnpm test".
func canonical(args []string) []string {
	args = slices.DeleteFunc(slices.Clone(args), func(a string) bool {
		return slices.ContainsFunc(quiet, func(q string) bool {
			return a == q || strings.HasSuffix(q, "=") && strings.HasPrefix(a, q)
		})
	})
	switch {
	case len(args) > 1 && args[0] == "npx" && !strings.HasPrefix(args[1], "-"):
		return args[1:]
	case len(args) > 2 && args[0] == "pnpm" && args[1] == "exec":
		return args[2:]
	}
	if i := slices.Index(args, "run"); i > 0 && len(args) > i+1 && (args[0] == "pnpm" || args[0] == "npm") {
		return slices.Delete(args, i, i+1)
	}
	return args
}

// Unwrap returns the command a wrapper such as "nice", "timeout 60" or "limit 3G -- npm test" starts,
// or the command itself.
func (c Command) Unwrap() Command {
	a := c.Args
	switch {
	case len(a) > 1 && a[0] == "nice" && !strings.HasPrefix(a[1], "-"):
		return Command{c.Dir, canonical(a[1:])}.Unwrap()
	case len(a) > 2 && a[0] == "timeout" && !strings.HasPrefix(a[1], "-"):
		return Command{c.Dir, canonical(a[2:])}.Unwrap()
	}
	switch a[0] {
	case "npm", "pnpm", "yarn", "npx":
		return c // here "--" passes arguments on
	}
	if i := slices.Index(a, "--"); i > 0 && i+1 < len(a) {
		return Command{c.Dir, canonical(a[i+1:])}.Unwrap()
	}
	return c
}

// One reads a line that must be exactly one command without variables, relative to root, as the
// project file lists them.
func One(line, root string) (Command, error) {
	s, err := Parse(line, root)
	if err != nil {
		return Command{}, err
	}
	if len(s.Commands) != 1 || len(s.Vars) > 0 {
		return Command{}, errors.New("must be one plain command, with a cd in front at most")
	}
	c := s.Commands[0]
	if rel, err := filepath.Rel(root, c.Dir); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return Command{}, fmt.Errorf("%s is outside the project", c.Dir)
	}
	return c, nil
}
