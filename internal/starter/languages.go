package starter

import (
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// newestPython is the version for projects that do not name one.
const newestPython = 14

func python(f folder) *Found {
	project := f.text("pyproject.toml")
	var requirements []string
	needs := project
	for _, n := range []string{"requirements.txt", "requirements-dev.txt", "requirements_dev.txt", "dev-requirements.txt", "requirements-test.txt", "requirements/dev.txt", "requirements/test.txt"} {
		if f.has(n) {
			requirements = append(requirements, "-r "+n)
			needs += f.text(n)
		}
	}
	if project == "" && requirements == nil && !f.has("setup.py", "Pipfile", "manage.py") {
		return nil
	}
	version := pythonVersion(f, project)
	named := strings.Contains(needs, "pytest")
	tests := named || f.has("pytest.ini", "conftest.py", "tests", "test") || len(f.find("_test.py")) > 0 ||
		slices.ContainsFunc(f.find(".py"), func(n string) bool { return strings.HasPrefix(filepath.Base(n), "test_") })
	django := f.has("manage.py") && !named

	j := Job{Name: "test", Image: "python:" + version, Cache: []string{"pip"}, Replaces: "pytest"}
	what := "Python with pip"
	table, group := pythonGroup(project, "pytest")
	switch {
	case f.has("uv.lock"):
		what = "Python with uv"
		j.Image, j.Cache = "ghcr.io/astral-sh/uv:python"+version+"-bookworm", []string{"uv"}
		run := "uv run --locked "
		switch {
		case table == "project.optional-dependencies":
			run += "--extra " + group + " "
		case table == "dependency-groups" && group != "dev":
			run += "--group " + group + " "
		case !named && !django:
			run += "--with pytest "
		}
		j.Run = []string{run + "pytest"}
		j.Replaces = "uv run pytest"
	case f.has("poetry.lock"):
		what = "Python with Poetry"
		with := ""
		if g := match(`^tool\.poetry\.group\.([A-Za-z0-9][A-Za-z0-9_-]*)\.dependencies$`, table); g != "" && g != "dev" {
			with = " --with " + g
		}
		j.Run = []string{"pip install --quiet poetry", "poetry install --no-interaction" + with, "poetry run pytest"}
		j.Replaces = "poetry run pytest"
	default:
		install := requirements
		if strings.Contains(project, "[build-system]") || strings.Contains(project, "[project]") || f.has("setup.py") {
			switch table {
			case "project.optional-dependencies":
				install = append(install, `-e ".[`+group+`]"`)
			case "dependency-groups":
				install = append(install, "-e .", "--group "+group)
			default:
				install = append(install, "-e .")
			}
		}
		if !named && !django {
			install = append(install, "pytest")
		}
		if len(install) > 0 {
			j.Run = append(j.Run, "pip install "+strings.Join(install, " "))
		}
		j.Run = append(j.Run, "python -m pytest")
	}
	if django {
		last := &j.Run[len(j.Run)-1]
		*last = strings.NewReplacer("python -m pytest", "python manage.py test", "run pytest", "run python manage.py test", "--locked pytest", "--locked python manage.py test").Replace(*last)
		j.Replaces = strings.NewReplacer("run pytest", "run python manage.py test").Replace(j.Replaces)
		if j.Replaces == "pytest" {
			j.Replaces = "python manage.py test"
		}
	}
	found := &Found{What: what}
	if tests || f.has("manage.py") {
		found.Jobs = []Job{j}
	}
	return found
}

// pythonGroup finds the table and the key of pyproject.toml that list a package.
func pythonGroup(project, name string) (table, key string) {
	assign := regexp.MustCompile(`^\s*"?([A-Za-z0-9][A-Za-z0-9_.-]*)"?\s*=`)
	for line := range strings.Lines(project) {
		if t := match(`^\s*\[([^\[\]]+)\]\s*(?:#.*)?$`, strings.TrimRight(line, "\r\n")); t != "" {
			table, key = t, ""
			continue
		}
		if m := assign.FindStringSubmatch(line); m != nil {
			key = m[1]
		}
		if strings.Contains(line, name) && !strings.HasPrefix(table, "tool."+name) {
			return table, key
		}
	}
	return "", ""
}

func pythonVersion(f folder, project string) string {
	if v := match(`^(3\.\d+)`, strings.TrimSpace(f.text(".python-version"))); v != "" {
		return v
	}
	wants := match(`(?m)^\s*(?:requires-python|python)\s*=\s*["']([^"']+)["']`, project)
	minor := newestPython
	if v := match(`(?:==|~=)\s*3\.(\d+)`, wants); v != "" {
		minor, _ = strconv.Atoi(v)
	} else if v := match(`<\s*3\.(\d+)`, wants); v != "" {
		top, _ := strconv.Atoi(v)
		minor = min(minor, top-1)
	}
	if v := match(`(?:>=|\^)\s*3\.(\d+)`, wants); v != "" {
		low, _ := strconv.Atoi(v)
		minor = max(minor, low)
	}
	return "3." + strconv.Itoa(minor)
}

func golang(f folder) *Found {
	mod := f.text("go.mod")
	if mod == "" {
		return nil
	}
	// From 1.21 on, Go fetches a newer version by itself when go.mod asks for one.
	version := "1"
	if v, _ := strconv.Atoi(match(`(?m)^go 1\.(\d+)`, mod)); v >= 21 {
		version = "1." + strconv.Itoa(v)
	}
	return &Found{What: "Go", Jobs: []Job{{Name: "test", Image: "golang:" + version, Run: []string{"go test ./..."}, Cache: []string{"go"}, Replaces: "go test ./..."}}}
}

func rust(f folder) *Found {
	if !f.has("Cargo.toml") {
		return nil
	}
	image := "rust:1"
	switch v := match(`(?m)^(?:channel\s*=\s*")?([a-z0-9.]+)"?\s*$`, cmp.Or(match(`(?m)^(channel\s*=.*)$`, f.text("rust-toolchain.toml")), f.text("rust-toolchain"))); {
	case strings.HasPrefix(v, "nightly"):
		image = "rustlang/rust:nightly"
	case strings.HasPrefix(v, "1."):
		image = "rust:" + v
	}
	command := "cargo test"
	if f.has("Cargo.lock") {
		command += " --locked"
	}
	return &Found{What: "Rust", Jobs: []Job{{Name: "test", Image: image, Run: []string{command}, Cache: []string{"cargo"}, Replaces: "cargo test"}}}
}

func maven(f folder) *Found {
	pom := f.text("pom.xml")
	if pom == "" {
		return nil
	}
	version := javaVersion(match(`<(?:maven\.compiler\.release|java\.version|maven\.compiler\.source|release)>\s*(?:1\.)?(\d+)\s*<`, pom))
	return &Found{What: "Java with Maven", Jobs: []Job{{Name: "test", Image: "maven:3-eclipse-temurin-" + version, Run: []string{"mvn -B test"}, Cache: []string{"maven"}, Replaces: "mvn test"}}}
}

func gradle(f folder) *Found {
	build := f.text("build.gradle.kts") + f.text("build.gradle")
	if build == "" && !f.has("settings.gradle", "settings.gradle.kts") {
		return nil
	}
	if strings.Contains(build, "com.android") || strings.Contains(f.text("settings.gradle.kts")+f.text("settings.gradle"), "com.android") {
		return &Found{What: "Android with Gradle"} // needs the Android SDK, which no small image has
	}
	version := javaVersion(match(`(?:JavaLanguageVersion\.of\(|jvmToolchain\(|VERSION_|(?:source|target)Compatibility\s*=\s*["']?)(?:1[._])?(\d+)`, build))
	image, run := "eclipse-temurin:"+version, "./gradlew test"
	if !f.has("gradlew") {
		image, run = "gradle:jdk"+version, "gradle test"
	}
	return &Found{What: "Java with Gradle", Jobs: []Job{{Name: "test", Image: image, Run: []string{run}, Cache: []string{"gradle"}, Replaces: run}}}
}

// javaVersion is the first long-term version that runs code for the given one.
func javaVersion(wanted string) string {
	n, _ := strconv.Atoi(wanted)
	for _, lts := range []int{17, 21, 25} {
		if n > 0 && n <= lts {
			return strconv.Itoa(lts)
		}
	}
	return "21"
}

func dotnet(f folder) *Found {
	projects := f.find(".csproj", ".fsproj", ".vbproj")
	if len(projects) == 0 || !(f.has("global.json") || len(f.find(".sln", ".slnx")) > 0 || slices.ContainsFunc(projects, func(p string) bool { return filepath.Dir(p) == filepath.Clean(string(f)) })) {
		return nil
	}
	newest, tests, windows := 0, false, false
	for _, p := range projects {
		b, _ := os.ReadFile(p)
		text := string(b)
		for _, m := range regexp.MustCompile(`net(\d+)\.0(-windows)?`).FindAllStringSubmatch(text, -1) {
			n, _ := strconv.Atoi(m[1])
			newest = max(newest, n)
			windows = windows || m[2] != ""
		}
		tests = tests || strings.Contains(text, "Microsoft.NET.Test.Sdk") || strings.Contains(text, "TUnit") || strings.Contains(text, "xunit.v3")
	}
	found := &Found{What: ".NET"}
	if newest == 0 {
		newest = 10
	}
	if tests && !windows {
		found.Jobs = []Job{{Name: "test", Image: "mcr.microsoft.com/dotnet/sdk:" + strconv.Itoa(newest) + ".0", Run: []string{"dotnet test"}, Cache: []string{"nuget"}, Replaces: "dotnet test"}}
	}
	return found
}
