package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const sample = `
version: 1
project: example
jobs:
  api-tests:
    run: pnpm test
    toolbox: node
    services:
      db:
        image: mariadb:10.11
        tmpfs: [/var/lib/mysql]
        ready: mariadb-admin ping
    outputs:
      reports: [apps/api/junit.xml]
`

func TestParseProjectFileDefaults(t *testing.T) {
	p, err := ParseProjectFile([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	j, err := p.Job("api-tests")
	if err != nil {
		t.Fatal(err)
	}
	if j.Project != "example" || j.Name != "api-tests" {
		t.Fatalf("names: %q %q", j.Project, j.Name)
	}
	if j.Kind != KindTest || j.Timeout.D() != 30*time.Minute || j.Network != NetworkInternet ||
		j.Locality != LocalityAnywhere || j.TargetArch != "amd64" || j.Resources.CPUs != 2 || j.Resources.Memory != 4*GiB {
		t.Fatalf("defaults not applied: %+v", j)
	}
	if j.Services["db"].ReadyTimeout.D() != time.Minute {
		t.Fatalf("service ready timeout default missing")
	}
}

func TestImageTakesThePlaceOfTheToolbox(t *testing.T) {
	p, err := ParseProjectFile([]byte("version: 1\njobs: {a: {run: x, image: 'ghcr.io/astral-sh/uv:python3.14-bookworm'}, b: {run: x}}"))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := p.Job("a")
	b, _ := p.Job("b")
	if a.Toolbox != "" || a.RunsIn() != "ghcr.io/astral-sh/uv:python3.14-bookworm" || len(a.Features()) != 1 {
		t.Errorf("a: %+v", a)
	}
	if b.Toolbox != "base" || b.RunsIn() != "base toolbox" || len(b.Features()) != 0 {
		t.Errorf("b: %+v", b)
	}
}

func TestParseProjectFileRejects(t *testing.T) {
	cases := map[string]string{
		"version":           "version: 2\njobs: {a: {run: x}}",
		"kind":              "version: 1\njobs: {a: {run: x, kind: deploy}}",
		"locality":          "version: 1\njobs: {a: {run: x, locality: moon}}",
		"timeout":           "version: 1\njobs: {a: {run: x, timeout: -5m}}",
		"service":           "version: 1\njobs: {a: {run: x, services: {db: {tmpfs: [/x]}}}}",
		"dotdot":            "version: 1\njobs: {a: {run: x, outputs: {reports: [../x.xml]}}}",
		"absolute":          "version: 1\njobs: {a: {run: x, outputs: {artifacts: [/etc/passwd]}}}",
		"image and toolbox": "version: 1\njobs: {a: {run: x, image: 'node:22', toolbox: node}}",
		"image flag":        "version: 1\njobs: {a: {run: x, image: '--privileged'}}",
		"image at home":     "version: 1\njobs: {a: {run: x, image: 'nas.local/node:22'}}",
		"unknown":           "version: 1\njobs: {a: {run: x, rn: y}}",
		"empty run":         "version: 1\njobs: {a: {run: ' '}}",
		"arch":              "version: 1\njobs: {a: {run: x, arch: [riscv]}}",
		"no jobs":           "version: 1\n",
		"reuse, internet":   "version: 1\njobs: {a: {run: x, reuse: 1d}}",
		"reuse, secrets":    "version: 1\njobs: {a: {run: x, network: none, reuse: 1d, secrets: [T]}}",
		"reuse, vps-only":   "version: 1\njobs: {a: {run: x, network: none, reuse: 1d, locality: vps-only}}",
		"reuse, too long":   "version: 1\njobs: {a: {run: x, network: none, reuse: 31d}}",
		"reuse, negative":   "version: 1\njobs: {a: {run: x, network: none, reuse: -1h}}",
		"name":              "version: 1\njobs: {A_B: {run: x}}",
	}
	for name, in := range cases {
		if _, err := ParseProjectFile([]byte(in)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestJobStateTransitions(t *testing.T) {
	ok := [][2]JobState{{JobQueued, JobAssigned}, {JobAssigned, JobQueued}, {JobAssigned, JobRunning}, {JobRunning, JobSucceeded}, {JobRunning, JobQueued}}
	bad := [][2]JobState{{JobSucceeded, JobRunning}, {JobQueued, JobSucceeded}, {JobLost, JobQueued}, {JobCancelled, JobAssigned}}
	for _, c := range ok {
		if !ValidTransition(c[0], c[1]) {
			t.Errorf("%s -> %s should be valid", c[0], c[1])
		}
	}
	for _, c := range bad {
		if ValidTransition(c[0], c[1]) {
			t.Errorf("%s -> %s should be invalid", c[0], c[1])
		}
	}
	if !JobLost.Terminal() || JobRunning.Terminal() {
		t.Error("terminal classification wrong")
	}
}

func TestBytesParse(t *testing.T) {
	cases := map[string]Bytes{"512M": 512 * MiB, "4G": 4 * GiB, "1.5G": 3 * GiB / 2, "1024": 1024, "2GiB": 2 * GiB, "20gb": 20 * GiB}
	for in, want := range cases {
		got, err := ParseBytes(in)
		if err != nil || got != want {
			t.Errorf("%s: got %d %v, want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "x", "-1G", "G"} {
		if _, err := ParseBytes(in); err == nil {
			t.Errorf("%q: expected error", in)
		}
	}
}

func TestParseDuration(t *testing.T) {
	for in, want := range map[string]time.Duration{"7d": 7 * 24 * time.Hour, "1d12h": 36 * time.Hour, "90m": 90 * time.Minute, "0d": 0} {
		if got, err := ParseDuration(in); err != nil || got != want {
			t.Errorf("%s: %v %v", in, got, err)
		}
	}
	for _, in := range []string{"", "d", "-1d", "1.5d", "7", "1d2", "99999d", "week"} {
		if got, err := ParseDuration(in); err == nil {
			t.Errorf("%q: %v", in, got)
		}
	}
}

// The key must be the same on the machine that submits a job and on the hub, and change with
// everything a job can notice.
func TestSpecKey(t *testing.T) {
	p, _ := ParseProjectFile([]byte(sample))
	spec, _ := p.Job("api-tests")
	b, _ := json.Marshal(spec)
	var back JobSpec
	json.Unmarshal(b, &back)
	back.ApplyDefaults()
	back.AvoidTags, back.NoWake, back.Reuse = []string{TagVPS}, true, Duration(time.Hour)
	if back.Key() != spec.Key() || len(spec.Key()) != 64 {
		t.Fatalf("%s, %s", spec.Key(), back.Key())
	}
	for what, change := range map[string]func(*JobSpec){
		"run": func(s *JobSpec) { s.Run += " " }, "env": func(s *JobSpec) { s.Env = map[string]string{"A": "1"} },
		"zone": func(s *JobSpec) { s.TimeZone = "Asia/Tokyo" }, "part": func(s *JobSpec) { s.Shards, s.Shard = 2, 1 },
		"cpus": func(s *JobSpec) { s.Resources.CPUs++ }, "project": func(s *JobSpec) { s.Project = "other" },
	} {
		other := spec
		if change(&other); other.Key() == spec.Key() {
			t.Errorf("%s does not count", what)
		}
	}
}

func TestJSONRoundTrip(t *testing.T) {
	p, _ := ParseProjectFile([]byte(sample))
	j, _ := p.Job("api-tests")
	b, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"timeout":"30m0s"`) || !strings.Contains(string(b), `"memory":4294967296`) {
		t.Fatalf("unexpected encoding: %s", b)
	}
	var back JobSpec
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Timeout != j.Timeout || back.Resources.Memory != j.Resources.Memory || back.Services["db"].Image != "mariadb:10.11" {
		t.Fatalf("round trip mismatch: %+v", back)
	}
}

func TestServiceImageCannotBeAFlag(t *testing.T) {
	for _, img := range []string{"--privileged", "", "a b", "-x"} {
		s := JobSpec{Name: "t", Kind: KindTest, Toolbox: "base", Run: "true", Timeout: Duration(time.Minute),
			Resources: Resources{CPUs: 1, Memory: 64 * MiB}, Locality: LocalityAnywhere, Network: NetworkNone, TargetArch: "amd64",
			Services: map[string]Service{"db": {Image: img}}}
		if s.Validate() == nil {
			t.Errorf("image %q accepted", img)
		}
	}
}

func TestShardsValidation(t *testing.T) {
	base := JobSpec{Name: "j", Run: "true"}
	base.ApplyDefaults()
	for _, c := range []struct {
		shards, shard int
		ok            bool
	}{{0, 0, true}, {4, 0, true}, {4, 4, true}, {4, 5, false}, {0, 1, false}, {MaxShards + 1, 1, false}, {-1, 0, false}} {
		s := base
		s.Shards, s.Shard = c.shards, c.shard
		if err := s.Validate(); (err == nil) != c.ok {
			t.Errorf("shards %d shard %d: %v", c.shards, c.shard, err)
		}
	}
	one := base
	one.Shards = 1
	one.ApplyDefaults()
	if one.Shards != 0 || one.Label() != "j" {
		t.Fatalf("one part is the whole job: %+v", one)
	}
	if s := (JobSpec{Name: "api", Shards: 4, Shard: 2}); s.Label() != "api 2/4" {
		t.Fatal(s.Label())
	}
}

func TestUVCacheAccepted(t *testing.T) {
	p, err := ParseProjectFile([]byte("version: 1\nproject: p\njobs:\n  t:\n    run: uv run pytest\n    cache: [uv, pip]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if j, err := p.Job("t"); err != nil || len(j.Cache) != 2 {
		t.Fatalf("%v %+v", err, j)
	}
}
