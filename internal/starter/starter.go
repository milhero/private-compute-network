// Package starter writes a first .pcn.yml from what it finds in a project: which language, which
// package manager, and how the project runs its tests.
package starter

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Job is a job the project can start with.
type Job struct {
	Name, Kind, Image string
	Run, Cache        []string
	Artifacts         []string
	// Replaces is the command the job stands for on the developer's machine.
	Replaces string
}

// Found is one part of a project.
type Found struct {
	// What names it for people, such as "Node.js with pnpm"; Dir is its folder, "" for the root.
	What, Dir string
	Jobs      []Job
}

// Detect looks at the root of a project and at the folders right below it. A folder counts only when
// it holds something the root does not: the root of a workspace already tests its packages.
func Detect(root string) []Found {
	var out []Found
	var seen []string
	look := func(dir string) {
		for _, detect := range []func(folder) *Found{node, python, golang, rust, maven, gradle, dotnet} {
			f := detect(folder(filepath.Join(root, dir)))
			if f == nil || (dir != "" && slices.Contains(seen, language(f.What))) {
				continue
			}
			f.Dir = dir
			out = append(out, *f)
		}
	}
	look("")
	for _, f := range out {
		if len(f.Jobs) > 0 {
			seen = append(seen, language(f.What))
		}
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && printable(e.Name()) && !slices.Contains([]string{"node_modules", "vendor", "target", "dist", "build", "venv"}, e.Name()) {
			look(e.Name())
		}
	}
	return out
}

// printable refuses folder names with line breaks and the like, which would add lines of their own to
// the file.
func printable(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}

func language(what string) string {
	first, _, _ := strings.Cut(what, " with ")
	return first
}

// Schema is where editors find the keys of the file.
const Schema = "https://raw.githubusercontent.com/milhero/private-compute-network/main/schema/pcn.schema.json"

const docs = "https://github.com/milhero/private-compute-network/blob/main/docs/project-file.md"

var notInName = regexp.MustCompile(`[^a-z0-9._-]+`)

// File is the .pcn.yml for what Detect found. Without a single job it holds an example to change.
func File(project string, found []Found) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# yaml-language-server: $schema=%s\n# All keys: %s\nversion: 1\nproject: %s\njobs:\n", Schema, docs, project)
	used := map[string]bool{}
	for _, f := range found {
		for _, j := range f.Jobs {
			if f.Dir != "" {
				j.Name += "-" + slug(f.Dir)
				j.Run = append([]string{"cd " + quote(f.Dir)}, j.Run...)
				if j.Replaces != "" {
					j.Replaces = "cd " + quote(f.Dir) + " && " + j.Replaces
				}
				for i, a := range j.Artifacts {
					j.Artifacts[i] = f.Dir + "/" + a
				}
			}
			if used[j.Name] {
				j.Name += "-" + slug(language(f.What))
			}
			for base, n := j.Name, 2; used[j.Name]; n++ {
				j.Name = fmt.Sprintf("%s-%d", base, n)
			}
			used[j.Name] = true
			writeJob(&b, j)
		}
	}
	if len(used) == 0 {
		b.WriteString("  # An example. Put the commands of your project under run.\n")
		writeJob(&b, Job{Name: "hello", Image: "debian:stable-slim", Run: []string{"echo \"Hello from $(uname -m) with $PCN_CPUS CPUs\"", "ls"}})
	}
	return b.String()
}

// slug makes a part of a job name.
func slug(s string) string {
	s = strings.Trim(notInName.ReplaceAllString(strings.ToLower(s), "-"), "-._")
	return strings.Trim(s[:min(len(s), 40)], "-._")
}

func writeJob(b *strings.Builder, j Job) {
	fmt.Fprintf(b, "  %s:\n", j.Name)
	if j.Kind != "" {
		fmt.Fprintf(b, "    kind: %s\n", j.Kind)
	}
	fmt.Fprintf(b, "    image: %s\n    run: |\n", j.Image)
	for _, line := range j.Run {
		fmt.Fprintf(b, "      %s\n", line)
	}
	if len(j.Cache) > 0 {
		fmt.Fprintf(b, "    cache: [%s]\n", strings.Join(j.Cache, ", "))
	}
	if len(j.Artifacts) > 0 {
		b.WriteString("    outputs:\n      artifacts:\n")
		for _, a := range j.Artifacts {
			fmt.Fprintf(b, "        - %s\n", yamlString(a))
		}
	}
	if j.Replaces != "" {
		fmt.Fprintf(b, "    replaces:\n      - %s\n", yamlString(j.Replaces))
	}
}

var plain = regexp.MustCompile(`^[A-Za-z0-9./][A-Za-z0-9 ._/&=-]*$`)

func yamlString(s string) string {
	if plain.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func quote(s string) string {
	if regexp.MustCompile(`^[A-Za-z0-9._/-]+$`).MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// folder reads the files of one folder of the project.
type folder string

func (f folder) has(names ...string) bool {
	return slices.ContainsFunc(names, func(n string) bool {
		_, err := os.Stat(filepath.Join(string(f), n))
		return err == nil
	})
}

// text is a file's content, "" when there is none.
func (f folder) text(name string) string {
	b, _ := os.ReadFile(filepath.Join(string(f), name))
	return string(b)
}

// find lists the files with one of the endings, down to two folders below.
func (f folder) find(endings ...string) []string {
	var out []string
	for _, pattern := range []string{"*", "*/*", "*/*/*"} {
		names, _ := filepath.Glob(filepath.Join(string(f), pattern))
		for _, n := range names {
			if slices.ContainsFunc(endings, func(e string) bool { return strings.HasSuffix(n, e) }) && !strings.Contains(n, "node_modules") {
				out = append(out, n)
			}
		}
	}
	return out
}

// match returns the first group of the first match, or "".
func match(pattern, text string) string {
	if m := regexp.MustCompile(pattern).FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}
