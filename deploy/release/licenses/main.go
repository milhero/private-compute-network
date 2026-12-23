// Command licenses prints the licenses of everything the programs are built from. The archives and packages
// have to carry them.
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var licenseFile = regexp.MustCompile(`(?i)^(licen[sc]e|copying|notice|patents)`)

func main() {
	log.SetFlags(0)
	log.SetPrefix("licenses: ")
	dirs := map[string]string{"Go": golang("", "env", "GOROOT")}
	for _, goos := range []string{"linux", "darwin", "windows"} {
		out := golang(goos, "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}\t{{.Dir}}{{end}}{{end}}", "./cli", "./agent", "./hub")
		for line := range strings.Lines(out) {
			if name, dir, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok {
				dirs[name] = dir
			}
		}
	}
	w := bufio.NewWriter(os.Stdout)
	fmt.Fprintln(w, "The programs of the Private Compute Network contain the software below, under these licenses.")
	for _, name := range slices.Sorted(maps.Keys(dirs)) {
		files, err := os.ReadDir(dirs[name])
		if err != nil {
			log.Fatal(err)
		}
		found := false
		for _, f := range files {
			if f.IsDir() || !licenseFile.MatchString(f.Name()) {
				continue
			}
			text, err := os.ReadFile(filepath.Join(dirs[name], f.Name()))
			if err != nil {
				log.Fatal(err)
			}
			found = true
			line := strings.Repeat("=", 80)
			fmt.Fprintf(w, "\n%s\n%s, %s\n%s\n\n%s\n", line, name, f.Name(), line, bytes.TrimSpace(text))
		}
		if !found {
			log.Fatalf("%s has no license file in %s", name, dirs[name])
		}
	}
	if err := w.Flush(); err != nil {
		log.Fatal(err)
	}
}

func golang(goos string, args ...string) string {
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if goos != "" {
		cmd.Env = append(cmd.Env, "GOOS="+goos)
	}
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		log.Fatalf("go %s: %v", args[0], err)
	}
	return strings.TrimSpace(string(out))
}
