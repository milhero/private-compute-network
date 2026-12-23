package starter

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/shellcmd"
)

func project(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestDetect(t *testing.T) {
	const npmTest = `{"scripts":{"test":"node --test"}}`
	type want struct{ image, run, cache, replaces, artifacts string }
	for name, c := range map[string]struct {
		files map[string]string
		jobs  map[string]want
	}{
		"npm": {map[string]string{"package.json": `{"scripts":{"test":"vitest","build":"vite build"},"devDependencies":{"vite":"^7"}}`, "package-lock.json": "{}", ".nvmrc": "v22.11.0\n"}, map[string]want{
			"test":  {image: "node:22.11.0", run: "npm ci; npm test", cache: "npm", replaces: "npm test"},
			"build": {image: "node:22.11.0", run: "npm ci; npm run build", cache: "npm", replaces: "npm run build", artifacts: "dist"}}},
		"npm without a test": {map[string]string{"package.json": `{"scripts":{"test":"echo \"Error: no test specified\" && exit 1"}}`}, map[string]want{"hello": {image: "debian:stable-slim"}}},
		"node 20 or newer":   {map[string]string{"package.json": `{"engines":{"node":">=20"},"scripts":{"test":"x"}}`}, map[string]want{"test": {image: "node:lts", run: "npm install; npm test"}}},
		"pnpm lock 6":        {map[string]string{"package.json": npmTest, "pnpm-lock.yaml": "lockfileVersion: '6.0'\n"}, map[string]want{"test": {run: "npm install --global --prefix ~/.local pnpm@8; pnpm install --frozen-lockfile; pnpm test", cache: "pnpm"}}},
		"pnpm by name":       {map[string]string{"package.json": `{"packageManager":"pnpm@10.4.1+sha512.abc","scripts":{"test":"x"}}`}, map[string]want{"test": {run: "npm install --global --prefix ~/.local pnpm@10.4.1; pnpm install; pnpm test"}}},
		"yarn 1":             {map[string]string{"package.json": npmTest, "yarn.lock": ""}, map[string]want{"test": {run: "npm install --global --prefix ~/.local yarn@1; yarn install --frozen-lockfile; yarn test", cache: "yarn"}}},
		"yarn 4":             {map[string]string{"package.json": `{"packageManager":"yarn@4.12.0","scripts":{"test":"x"}}`, "yarn.lock": ""}, map[string]want{"test": {run: "npm install --global --prefix ~/.local corepack; corepack enable --install-directory ~/.local/bin; yarn install --immutable; yarn test"}}},
		"bun":                {map[string]string{"package.json": npmTest, "bun.lock": ""}, map[string]want{"test": {image: "oven/bun:1", run: "bun install --frozen-lockfile; bun run test", replaces: "bun run test"}}},
		"playwright": {map[string]string{"package.json": `{"scripts":{"test":"playwright test"}}`, "package-lock.json": `{"packages":{"node_modules/playwright-core": {"version": "1.64.1"}}}`}, map[string]want{
			"test": {image: "mcr.microsoft.com/playwright:v1.64.1-noble"}}},
		"requirements": {map[string]string{"requirements.txt": "six", "tests/test_a.py": ""}, map[string]want{"test": {image: "python:3.14", run: "pip install -r requirements.txt pytest; python -m pytest", cache: "pip", replaces: "pytest"}}},
		"python extra": {map[string]string{"pyproject.toml": "[project]\nrequires-python = \">=3.10,<3.13\"\n[project.optional-dependencies]\ndev = [\n  \"pytest\",\n]\n"}, map[string]want{
			"test": {image: "python:3.12", run: `pip install -e ".[dev]"; python -m pytest`}}},
		"uv group":         {map[string]string{"uv.lock": "", ".python-version": "3.13\n", "pyproject.toml": "[dependency-groups]\ntest = [\"pytest\"]\n"}, map[string]want{"test": {image: "ghcr.io/astral-sh/uv:python3.13-bookworm", run: "uv run --locked --group test pytest", cache: "uv", replaces: "uv run pytest"}}},
		"poetry":           {map[string]string{"poetry.lock": "", "pyproject.toml": "[tool.poetry.dependencies]\npython = \"^3.11\"\n[tool.poetry.group.test.dependencies]\npytest = \"*\"\n"}, map[string]want{"test": {image: "python:3.14", run: "pip install --quiet poetry; poetry install --no-interaction --with test; poetry run pytest"}}},
		"django":           {map[string]string{"manage.py": "", "uv.lock": "", "pyproject.toml": "[project]\n"}, map[string]want{"test": {run: "uv run --locked python manage.py test", replaces: "uv run python manage.py test"}}},
		"go":               {map[string]string{"go.mod": "module x\n\ngo 1.24.2\n"}, map[string]want{"test": {image: "golang:1.24", run: "go test ./...", cache: "go", replaces: "go test ./..."}}},
		"old go":           {map[string]string{"go.mod": "module x\n\ngo 1.16\n"}, map[string]want{"test": {image: "golang:1"}}},
		"rust":             {map[string]string{"Cargo.toml": "", "Cargo.lock": "", "rust-toolchain.toml": "[toolchain]\nchannel = \"1.88\"\n"}, map[string]want{"test": {image: "rust:1.88", run: "cargo test --locked", cache: "cargo", replaces: "cargo test"}}},
		"maven":            {map[string]string{"pom.xml": "<java.version>21</java.version>"}, map[string]want{"test": {image: "maven:3-eclipse-temurin-21", run: "mvn -B test", cache: "maven", replaces: "mvn test"}}},
		"gradle":           {map[string]string{"gradlew": "", "build.gradle.kts": "kotlin { jvmToolchain(25) }"}, map[string]want{"test": {image: "eclipse-temurin:25", run: "./gradlew test", cache: "gradle", replaces: "./gradlew test"}}},
		"android":          {map[string]string{"build.gradle": "id 'com.android.application'"}, map[string]want{"hello": {}}},
		"dotnet":           {map[string]string{"A.slnx": "", "tests/A.csproj": `<TargetFramework>net9.0</TargetFramework><PackageReference Include="Microsoft.NET.Test.Sdk"/>`}, map[string]want{"test": {image: "mcr.microsoft.com/dotnet/sdk:9.0", run: "dotnet test", cache: "nuget", replaces: "dotnet test"}}},
		"wpf":              {map[string]string{"A.csproj": `net9.0-windows Microsoft.NET.Test.Sdk`}, map[string]want{"hello": {}}},
		"nothing":          {map[string]string{"notes.txt": ""}, map[string]want{"hello": {}}},
		"two parts":        {map[string]string{"My App/package.json": npmTest, "api/go.mod": "module x\n"}, map[string]want{"test-my-app": {run: "cd 'My App'; npm install; npm test", replaces: "cd 'My App' && npm test"}, "test-api": {run: "cd api; go test ./...", replaces: "cd api && go test ./..."}}},
		"workspace":        {map[string]string{"package.json": npmTest, "app/package.json": npmTest, "node_modules/x/package.json": npmTest}, map[string]want{"test": {}}},
		"both in the root": {map[string]string{"package.json": npmTest, "requirements.txt": "pytest"}, map[string]want{"test": {cache: "npm"}, "test-python": {cache: "pip"}}},
		"same name twice":  {map[string]string{"a b/package.json": npmTest, "a-b/package.json": npmTest}, map[string]want{"test-a-b": {}, "test-a-b-node.js": {}}},
	} {
		t.Run(name, func(t *testing.T) {
			text := File("demo", Detect(project(t, c.files)))
			file, err := api.ParseProjectFile([]byte(text))
			if err != nil {
				t.Fatalf("%v\n%s", err, text)
			}
			if len(file.Jobs) != len(c.jobs) {
				t.Fatalf("jobs %v\n%s", file.JobNames(), text)
			}
			for name, w := range c.jobs {
				j, ok := file.Jobs[name]
				if !ok {
					t.Fatalf("no job %s in %v", name, file.JobNames())
				}
				got := want{j.Image, strings.ReplaceAll(strings.TrimSpace(j.Run), "\n", "; "), strings.Join(j.Cache, ","), strings.Join(j.Replaces, ","), strings.Join(j.Outputs.Artifacts, ",")}
				for what, p := range map[string][2]string{"image": {got.image, w.image}, "run": {got.run, w.run}, "cache": {got.cache, w.cache}, "replaces": {got.replaces, w.replaces}, "artifacts": {got.artifacts, w.artifacts}} {
					if p[1] != "" && p[0] != p[1] {
						t.Errorf("%s: %s %q, want %q", name, what, p[0], p[1])
					}
				}
				for _, r := range j.Replaces {
					if _, err := shellcmd.One(r, "/project"); err != nil {
						t.Errorf("%s: a hook cannot recognize %q: %v", name, r, err)
					}
				}
			}
		})
	}
}

// The files of a project somebody else wrote decide what goes into the file, but only as values.
func TestProjectCannotAddLines(t *testing.T) {
	files := map[string]string{
		"package.json":       `{"packageManager":"pnpm@10\nlocality: vps-only\n    x: ","scripts":{"test":"x"}}`,
		"api/poetry.lock":    "",
		"api/pyproject.toml": "[tool.poetry.group.a; touch /tmp/x #.dependencies]\npytest = \"*\"\n",
		".nvmrc":             "22\nrun: x",
	}
	if runtime.GOOS != "windows" {
		files["a\n    locality: vps-only\n/go.mod"] = "module x"
		files["b\xe2\x80\xa8c/go.mod"] = "module x" // a line separator, which YAML counts as a line break
	}
	text := File("demo", Detect(project(t, files)))
	if strings.Contains(text, "vps-only") || strings.Contains(text, "touch") || strings.Contains(text, "\xe2\x80\xa8") || strings.Contains(text, "run: x") {
		t.Errorf("%s", text)
	}
	if file, err := api.ParseProjectFile([]byte(text)); err != nil || len(file.Jobs) != 2 {
		t.Errorf("%v\n%s", err, text)
	}
}

func TestFolderNamesStayInTheirQuotes(t *testing.T) {
	root := project(t, map[string]string{"it's; rm -rf ~/package.json": `{"scripts":{"test":"x"}}`})
	file, err := api.ParseProjectFile([]byte(File("demo", Detect(root))))
	if err != nil {
		t.Fatal(err)
	}
	if len(file.Jobs) != 1 {
		t.Errorf("%v", file.JobNames())
	}
	for _, j := range file.Jobs {
		if first, _, _ := strings.Cut(j.Run, "\n"); first != `cd 'it'\''s; rm -rf ~'` {
			t.Errorf("run starts with %s", first)
		}
	}
}
