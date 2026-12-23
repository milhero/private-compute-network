package starter

import (
	"encoding/json"
	"strings"
)

type packageJSON struct {
	PackageManager string            `json:"packageManager"`
	Scripts        map[string]string `json:"scripts"`
	Engines        map[string]string `json:"engines"`
	Dependencies   map[string]string `json:"dependencies"`
	DevDeps        map[string]string `json:"devDependencies"`
}

func (p packageJSON) uses(name string) bool {
	return p.Dependencies[name] != "" || p.DevDeps[name] != ""
}

// distFolders are where build tools put their result unless told otherwise.
var distFolders = []struct{ tool, dir string }{
	{"astro", "dist"}, {"@angular/cli", "dist"}, {"react-scripts", "build"}, {"@sveltejs/kit", ""}, {"next", ""}, {"nuxt", ""}, {"vite", "dist"},
}

func node(f folder) *Found {
	var p packageJSON
	if json.Unmarshal([]byte(f.text("package.json")), &p) != nil {
		return nil
	}
	name, version, _ := strings.Cut(p.PackageManager, "@")
	version = match(`^(\d+(?:\.\d+){0,2}(?:-[0-9A-Za-z.]+)?)(?:\+|$)`, version)
	if name == "" {
		switch {
		case f.has("pnpm-lock.yaml"):
			name = "pnpm"
		case f.has("yarn.lock"):
			name = "yarn"
		case f.has("bun.lock", "bun.lockb"):
			name = "bun"
		default:
			name = "npm"
		}
	}
	image := "node:" + nodeVersion(f, p)
	var install []string
	run := name + " run "
	switch name {
	case "pnpm":
		if version == "" {
			version = pnpmFor(match(`(?m)^lockfileVersion: '?(\d+)`, f.text("pnpm-lock.yaml")))
		}
		install = []string{"npm install --global --prefix ~/.local pnpm@" + version, "pnpm install" + ifThere(f, " --frozen-lockfile", "pnpm-lock.yaml")}
	case "yarn":
		if version == "" || strings.HasPrefix(version, "1.") {
			install = []string{"npm install --global --prefix ~/.local yarn@1", "yarn install" + ifThere(f, " --frozen-lockfile", "yarn.lock")}
		} else {
			install = []string{"npm install --global --prefix ~/.local corepack", "corepack enable --install-directory ~/.local/bin", "yarn install" + ifThere(f, " --immutable", "yarn.lock")}
		}
	case "bun":
		image = "oven/bun:1"
		install = []string{"bun install" + ifThere(f, " --frozen-lockfile", "bun.lock", "bun.lockb")}
	default:
		name = "npm"
		install = []string{"npm install"}
		if f.has("package-lock.json", "npm-shrinkwrap.json") {
			install = []string{"npm ci"}
		}
	}

	found := &Found{What: "Node.js with " + name}
	if test := p.Scripts["test"]; test != "" && !strings.Contains(test, "no test specified") {
		command := name + " test"
		if name == "bun" {
			command = run + "test" // bun test is bun's own test runner, not the script
		}
		if strings.Contains(test, "playwright") {
			// The browsers belong to one exact version of Playwright.
			if v := playwrightVersion(f); v != "" {
				image = "mcr.microsoft.com/playwright:v" + v + "-noble"
			}
		}
		found.Jobs = append(found.Jobs, Job{Name: "test", Image: image, Run: append(install[:len(install):len(install)], command), Cache: []string{name}, Replaces: command})
	}
	if p.Scripts["build"] != "" {
		j := Job{Name: "build", Kind: "build", Image: image, Run: append(install[:len(install):len(install)], run+"build"), Cache: []string{name}, Replaces: run + "build"}
		for _, d := range distFolders {
			if p.uses(d.tool) {
				if d.dir != "" {
					j.Artifacts = []string{d.dir}
				}
				break
			}
		}
		found.Jobs = append(found.Jobs, j)
	}
	return found
}

func ifThere(f folder, flag string, files ...string) string {
	if f.has(files...) {
		return flag
	}
	return ""
}

// pnpmFor is a pnpm that reads the lock file as it is.
func pnpmFor(lockfile string) string {
	switch lockfile {
	case "5":
		return "7"
	case "6":
		return "8"
	}
	return "10"
}

// nodeVersion is the tag of the official image: the version the project names, else the current LTS.
func nodeVersion(f folder, p packageJSON) string {
	for _, v := range []string{f.text(".nvmrc"), f.text(".node-version"), p.Engines["node"]} {
		if v = match(`^[v^~]?(\d+(?:\.\d+){0,2})(?:\.x|\.\*)*$`, strings.TrimSpace(v)); v != "" {
			return v
		}
	}
	return "lts"
}

func playwrightVersion(f folder) string {
	if v := match(`node_modules/playwright-core"\s*:\s*\{\s*"version"\s*:\s*"([\d.]+)"`, f.text("package-lock.json")); v != "" {
		return v
	}
	for _, lock := range []string{"pnpm-lock.yaml", "yarn.lock", "bun.lock"} {
		text := f.text(lock)
		if v := match(`playwright-core@(\d+\.\d+\.\d+)`, text); v != "" {
			return v
		}
		if v := match(`(?m)^"?playwright-core@.*:\n\s+version:? "?([\d.]+)`, text); v != "" {
			return v
		}
	}
	return ""
}
