package runtime

import (
	"testing"

	"github.com/milhero/private-compute-network/api"
)

func TestDockerUsageSumsContainersPerJob(t *testing.T) {
	ps := "aaa111\tj-one\nbbb222\tj-one\nccc333\tj-two\n"
	stats := "aaa111\t250.50%\t1.5GiB / 8GiB\nbbb222\t30%\t512MiB / 1GiB\nccc333\t0.00%\t900kB / 2GB\nddd444\t99%\t1GiB / 2GiB\n"
	got := dockerUsage(ps, stats)
	want := map[string]api.JobUsage{
		"j-one": {CPUs: 2.805, Memory: api.Bytes(1.5*float64(api.GiB)) + 512*api.MiB},
		"j-two": {CPUs: 0, Memory: 900_000},
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for job, w := range want {
		g := got[job]
		if diff := g.CPUs - w.CPUs; diff > 1e-9 || diff < -1e-9 || g.Memory != w.Memory {
			t.Errorf("%s: got %+v, want %+v", job, g, w)
		}
	}
}

func TestDockerSize(t *testing.T) {
	for in, want := range map[string]api.Bytes{
		"0B": 0, "512B": 512, "1.5KiB": 1536, "2MiB": 2 * api.MiB, "1GiB": api.GiB,
		"900kB": 900_000, "3MB": 3_000_000, "1.2GB": 1_200_000_000, "": 0, "junk": 0,
	} {
		if got := dockerSize(in); got != want {
			t.Errorf("dockerSize(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestAppleUsageMapsContainersByJobLabel(t *testing.T) {
	ls := `[{"configuration":{"id":"pcn-x-j-one","labels":{"pcn.managed":"true","pcn.job":"j-one"}}},
	        {"configuration":{"id":"pcn-x-j-one-svc-db","labels":{"pcn.managed":"true","pcn.job":"j-one"}}},
	        {"configuration":{"id":"buildkit","labels":{}}}]`
	stats := `[{"id":"pcn-x-j-one","cpuUtilization":1.75,"memoryUsageBytes":1000},
	           {"id":"pcn-x-j-one-svc-db","cpuUtilization":0.25,"memoryUsageBytes":24},
	           {"id":"buildkit","cpuUtilization":3,"memoryUsageBytes":5}]`
	got, err := appleUsage([]byte(ls), []byte(stats))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["j-one"] != (api.JobUsage{CPUs: 2, Memory: 1024}) {
		t.Fatalf("got %+v", got)
	}
	if _, err := appleUsage([]byte("not json"), []byte(stats)); err == nil {
		t.Fatal("broken list output must be an error")
	}
}

func TestFakeReportsUsageOfRunningJobs(t *testing.T) {
	f := NewFake()
	f.Usages = map[string]api.JobUsage{"j-one": {CPUs: 1, Memory: 2}}
	got, err := f.Usage(t.Context())
	if err != nil || got["j-one"].CPUs != 1 {
		t.Fatalf("got %v, %v", got, err)
	}
	var _ Meter = f
	var _ Meter = &Docker{}
	var _ Meter = &Apple{}
}
