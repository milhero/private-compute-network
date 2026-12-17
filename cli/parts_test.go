package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/testhub"
)

// shardRun writes reports/part-<n>.txt and fails part failPart with exit code 4.
func shardRun(failPart string, seen *sync.Map) func(context.Context, runtime.RunSpec, io.Writer) (int, error) {
	return func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		if strings.HasPrefix(s.JobID, "probe-") {
			return 0, nil
		}
		env, _ := os.ReadFile(s.EnvFile)
		part, total := "", ""
		for line := range strings.Lines(string(env)) {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "PCN_SHARD="); ok {
				part = v
			}
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "PCN_SHARDS="); ok {
				total = v
			}
		}
		seen.Store(part, total)
		fmt.Fprintf(out, "part %s of %s\nno newline", part, total)
		dir := filepath.Join(s.Mounts[0].Source, "reports")
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "part-"+part+".txt"), []byte(part), 0o644)
		if part == failPart {
			return 4, nil
		}
		return 0, nil
	}
}

func TestShardsRunAcrossDevicesAndMerge(t *testing.T) {
	h := testhub.New(t)
	var seen sync.Map
	for _, name := range []string{"pc", "mac"} {
		rt := runtime.NewFake()
		rt.Images["pcn-toolbox/base:local"] = true
		rt.RunFunc = shardRun("2", &seen)
		startAgent(t, h, name, rt)
	}
	repo := gitRepo(t)
	app := newApp(t, repo)
	app.enroll(t, h, h.URL)

	code := app.Execute(context.Background(), []string{"run", "test", "--wait", "--shards", "3", "--json"})
	if code != 4 {
		t.Fatalf("code %d: %s", code, app.err)
	}
	var jobs []api.Job
	if err := json.Unmarshal(app.out.Bytes(), &jobs); err != nil || len(jobs) != 3 {
		t.Fatalf("json %v: %s", err, app.out)
	}
	for i, j := range jobs {
		if j.Spec.Shard != i+1 || j.Spec.Shards != 3 {
			t.Fatalf("part %d: %+v", i, j.Spec)
		}
	}
	for _, p := range []string{"1", "2", "3"} {
		if v, ok := seen.Load(p); !ok || v != "3" {
			t.Fatalf("part %s saw %v", p, v)
		}
		if _, err := os.Stat(filepath.Join(repo, "reports", "part-"+p+".txt")); err != nil {
			t.Fatalf("outputs of part %s missing", p)
		}
	}
	log := app.err.String()
	for _, want := range []string{"[1/3] part 1 of 3\n", "[3/3] no newline\n", "1 of 3 parts failed: test 2/3"} {
		if !strings.Contains(log, want) {
			t.Fatalf("missing %q in\n%s", want, log)
		}
	}
}

func TestShardsLocallyAndOnePart(t *testing.T) {
	repo := gitRepo(t)
	os.WriteFile(filepath.Join(repo, ".pcn.yml"), []byte(strings.Replace(pcnYML, "timeout: 5m", "timeout: 5m\n    shards: 2", 1)), 0o644)
	app := newApp(t, repo)
	var seen sync.Map
	app.fake.RunFunc = shardRun("", &seen)
	if code := app.Execute(context.Background(), []string{"run", "test", "--wait", "--local"}); code != 0 {
		t.Fatalf("code %d: %s", code, app.err)
	}
	if !strings.Contains(app.out.String(), "[2/2] part 2 of 2") {
		t.Fatalf("log %s", app.out)
	}
	seen = sync.Map{}
	app.fake.RunFunc = shardRun("", &seen)
	if code := app.Execute(context.Background(), []string{"run", "test", "--local", "--shard", "2"}); code != 0 {
		t.Fatalf("one part: %d %s", code, app.err)
	}
	if _, ok := seen.Load("1"); ok {
		t.Fatal("part 1 ran although only part 2 was asked for")
	}
	if code := app.Execute(context.Background(), []string{"run", "test", "--local", "--shard", "3"}); code != ExitPCNError {
		t.Fatalf("part out of range: %d", code)
	}
	if code := app.Execute(context.Background(), []string{"run", "test", "--local", "--shards", "1", "--shard", "1"}); code != ExitPCNError {
		t.Fatalf("part of a whole job: %d", code)
	}
}

func TestPartWriterKeepsLinesWhole(t *testing.T) {
	var out bytes.Buffer
	var mu sync.Mutex
	w := partOutput(&out, &mu, api.JobSpec{Shards: 4, Shard: 3}, 4)
	w.Write([]byte("a\nb"))
	w.Write([]byte("c\n\nd"))
	w.Flush()
	if out.String() != "[3/4] a\n[3/4] bc\n[3/4] \n[3/4] d\n" {
		t.Fatalf("%q", out.String())
	}
	out.Reset()
	plain := partOutput(&out, &mu, api.JobSpec{}, 1)
	plain.Write([]byte("x"))
	plain.Flush()
	if out.String() != "x" {
		t.Fatalf("%q", out.String())
	}
}
