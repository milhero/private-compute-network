// Package schema holds the JSON schema of .pcn.yml, which editors use to complete and check the file.
package schema

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"go.yaml.in/yaml/v3"

	"github.com/milhero/private-compute-network/api"
)

func load(t *testing.T) (*jsonschema.Schema, *jsonschema.Resolved) {
	t.Helper()
	b, err := os.ReadFile("pcn.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var s jsonschema.Schema
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	r, err := s.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &s, r
}

func yamlKeys(v any) []string {
	var out []string
	for _, f := range reflect.VisibleFields(reflect.TypeOf(v)) {
		if key, _, _ := strings.Cut(f.Tag.Get("yaml"), ","); key != "-" {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

func TestSchemaKnowsEveryKey(t *testing.T) {
	s, _ := load(t)
	job := s.Definitions["job"]
	for name, c := range map[string]struct {
		props map[string]*jsonschema.Schema
		v     any
	}{
		"file": {s.Properties, api.ProjectFile{}}, "job": {job.Properties, api.JobSpec{}}, "service": {s.Definitions["service"].Properties, api.Service{}},
		"resources": {job.Properties["resources"].Properties, api.Resources{}}, "outputs": {job.Properties["outputs"].Properties, api.Outputs{}},
	} {
		var got []string
		for k, p := range c.props {
			got = append(got, k)
			if p.Description == "" {
				t.Errorf("%s: %s has no description", name, k)
			}
		}
		sort.Strings(got)
		if want := yamlKeys(c.v); !slices.Equal(got, want) {
			t.Errorf("%s: schema has %v, the file format %v", name, got, want)
		}
	}
}

// The schema and the parser agree on what is a valid file.
func TestSchemaAgreesWithTheParser(t *testing.T) {
	_, r := load(t)
	good := []string{
		"version: 1\njobs: {a: {run: x}}",
		"version: 1\nproject: p\njobs: {a: {run: x, image: 'node:22', kind: build, timeout: 1h30m, shards: 4, network: none, locality: vps-only}}",
		"version: 1\njobs: {a: {run: x, resources: {cpus: 0.5, memory: 512M, gpu: true}, env: {A: 1, B: x}, secrets: [TOKEN], time_zone: Europe/Berlin}}",
		"version: 1\njobs: {a: {run: x, arch: [arm64], target_arch: arm64, outputs: {reports: [r], artifacts: [dist]}, replaces: [npm test]}}",
		"version: 1\njobs: {a: {run: x, services: {db: {image: 'postgres:18', env: {A: b}, tmpfs: [/data], ready: pg_isready, ready_timeout: 90s, memory: 1.5GiB, cpus: 2, command: [x]}}}}",
	}
	good = append(good, "version: 1\njobs: {a: {run: x, network: none, reuse: 7d}}", "version: 1\njobs: {a: {run: x, network: none, reuse: 1d12h}}", "version: 1\njobs: {a: {run: x, network: none, reuse: 90m}}")
	for _, c := range []string{"npm", "pnpm", "yarn", "bun", "pip", "uv", "go", "cargo", "maven", "gradle", "nuget", "playwright"} {
		good = append(good, "version: 1\njobs: {a: {run: x, cache: ["+c+"]}}")
	}
	bad := []string{
		"version: 2\njobs: {a: {run: x}}", "version: 1", "version: 1\njobs: {}", "version: 1\njobs: {a: {}}",
		"version: 1\njobs: {a: {run: x, rn: y}}", "version: 1\njobs: {A: {run: x}}", "version: 1\njobs: {a: {run: x, kind: deploy}}",
		"version: 1\njobs: {a: {run: x, cache: [composer]}}", "version: 1\njobs: {a: {run: x, toolbox: node, image: 'node:22'}}",
		"version: 1\njobs: {a: {run: x, arch: [riscv]}}", "version: 1\njobs: {a: {run: x, timeout: 30}}", "version: 1\njobs: {a: {run: x, resources: {memory: lots}}}",
		"version: 1\njobs: {a: {run: x, services: {db: {ready: x}}}}", "version: 1\njobs: {a: {run: x, network: none, reuse: always}}", "version: 1\njobs: {a: {run: x, shards: 1000}}",
	}
	check := func(text string) (parser, schema error) {
		var v any
		if err := yaml.Unmarshal([]byte(text), &v); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(v)
		var instance any
		json.Unmarshal(b, &instance)
		_, parser = api.ParseProjectFile([]byte(text))
		return parser, r.Validate(instance)
	}
	for _, text := range good {
		if p, s := check(text); p != nil || s != nil {
			t.Errorf("%s\nparser: %v\nschema: %v", text, p, s)
		}
	}
	for _, text := range bad {
		if p, s := check(text); p == nil || s == nil {
			t.Errorf("%s\nparser: %v\nschema: %v", text, p, s)
		}
	}
}
