package sched

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
)

func autoDev(f func(*api.Device)) api.Device {
	return dev("pc", func(d *api.Device) {
		d.Limits = api.Limits{MaxJobs: 11, AutoJobs: true, CPUs: 11, Memory: 21 * api.GiB}
		d.Load = api.Load{CPUPercent: 40, MemFree: 20 * api.GiB, MemTotal: 24 * api.GiB}
		if f != nil {
			f(d)
		}
	})
}

func TestAnotherJobNeedsRoom(t *testing.T) {
	asks := func(cpus float64, memory api.Bytes) store.JobRow {
		return job(func(s *api.JobSpec) { s.Resources.CPUs, s.Resources.Memory = cpus, memory })
	}
	one := Usage{Jobs: 1, CPUs: 4, ExpectedCPUs: 4, Memory: 8 * api.GiB, Expected: 8 * api.GiB, Growth: 5 * api.GiB}
	for _, c := range []struct {
		name string
		job  store.JobRow
		d    api.Device
		u    Usage
		ok   bool
	}{
		{"beside one", asks(4, 8*api.GiB), autoDev(nil), one, true},
		{"three of four cores on eleven", asks(4, 2*api.GiB), autoDev(nil), Usage{Jobs: 2, CPUs: 8, ExpectedCPUs: 8, Expected: 8 * api.GiB}, true},
		{"cores used up", asks(4, api.GiB), autoDev(nil), Usage{Jobs: 3, CPUs: 12, ExpectedCPUs: 12}, false},
		{"processor already full", asks(1, api.GiB), autoDev(func(d *api.Device) { d.Load.CPUPercent = 92 }), one, false},
		{"first job ignores the load", asks(4, 8*api.GiB), autoDev(func(d *api.Device) { d.Load.CPUPercent, d.Load.MemFree = 95, api.GiB }), Usage{}, true},
		{"over the memory limit", asks(1, 14*api.GiB), autoDev(nil), one, false},
		{"memory not free", asks(1, 8*api.GiB), autoDev(func(d *api.Device) { d.Load.MemFree = 14 * api.GiB }), one, false},
		{"file cache in WSL can be used again", asks(1, 8*api.GiB), autoDev(func(d *api.Device) {
			d.Load.HostMemFree, d.Load.HostMemTotal = 10*api.GiB, 32*api.GiB
			d.Load.Sensors = map[string]float64{api.SensorMemCached: float64(8 * api.GiB)}
		}), one, true},
		{"but never more than WSL has free", asks(1, 8*api.GiB), autoDev(func(d *api.Device) {
			d.Load.MemFree = 9 * api.GiB
			d.Load.HostMemFree, d.Load.HostMemTotal = 10*api.GiB, 32*api.GiB
			d.Load.Sensors = map[string]float64{api.SensorMemCached: float64(8 * api.GiB)}
		}), one, false},
		{"Windows needs its memory", asks(1, 8*api.GiB), autoDev(func(d *api.Device) { d.Load.HostMemFree, d.Load.HostMemTotal = 10*api.GiB, 32*api.GiB }), one, false},
		{"fixed number stays as it was", asks(4, 8*api.GiB), autoDev(func(d *api.Device) { d.Limits.AutoJobs, d.Limits.MaxJobs, d.Load.CPUPercent = false, 2, 95 }), one, true},
	} {
		if _, reason, ok := Pick(c.job, []api.Device{c.d}, map[string]Usage{"pc": c.u}); ok != c.ok {
			t.Errorf("%s: ok=%v (%s)", c.name, ok, reason.Text())
		}
	}
	small := asks(1, 8*api.GiB)
	small.Expected = 3 * api.GiB
	d := autoDev(func(d *api.Device) { d.Load.MemFree = 11 * api.GiB })
	if _, reason, ok := Pick(small, []api.Device{d}, map[string]Usage{"pc": one}); !ok {
		t.Errorf("planned with what it asks for, not what it uses: %s", reason.Text())
	}
}

func TestExpectedMemory(t *testing.T) {
	spec := job(func(s *api.JobSpec) { s.Resources.Memory = 8 * api.GiB }).Spec
	runs := []store.Run{{PeakMemory: 2 * api.GiB}, {}, {PeakMemory: api.GiB}}
	if got := expectedMemory(spec, runs); got != 8*api.GiB {
		t.Fatalf("two measured runs are enough: %s", got.Human())
	}
	runs = append(runs, store.Run{PeakMemory: api.GiB})
	if got := expectedMemory(spec, runs); got <= 2*api.GiB || got >= 3*api.GiB {
		t.Fatalf("got %s", got.Human())
	}
	if got := expectedMemory(spec, append(runs, store.Run{PeakMemory: 8 * api.GiB})); got != 8*api.GiB {
		t.Fatalf("more than the job may use: %s", got.Human())
	}
}

// Jobs that ask for much and use little run side by side once the hub has seen it.
func TestMeasuredRunsMakeRoom(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "hub.db"), bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	st.Now = func() time.Time { return now }
	st.RegisterDevice("pc", []api.Role{api.RoleAgent})
	beat := func(jobs map[string]api.JobUsage) {
		st.ApplyHeartbeat("pc", api.Heartbeat{Arch: "amd64", Isolated: true, Limits: api.Limits{MaxJobs: 11, AutoJobs: true, CPUs: 11, Memory: 21 * api.GiB},
			Load: api.Load{CPUPercent: 30, MemFree: 22 * api.GiB, MemTotal: 24 * api.GiB, Jobs: jobs}})
	}
	beat(nil)
	s := New(st, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	submit := func(n int) (ids []string) {
		for range n {
			spec := api.JobSpec{Project: "p", Name: "tests", Run: "true", Resources: api.Resources{CPUs: 3, Memory: 12 * api.GiB}}
			spec.ApplyDefaults()
			j, err := st.CreateJob(api.SubmitRequest{Spec: spec}, "vps")
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, j.ID)
		}
		return ids
	}
	assigned := func(ids []string) (n int) {
		for _, id := range ids {
			if j, _ := st.Job(id); j.State == api.JobAssigned {
				n++
			}
		}
		return n
	}
	ids := submit(2)
	s.Pass()
	if n := assigned(ids); n != 1 {
		t.Fatalf("%d of two unknown jobs started, want 1", n)
	}
	for i := range 3 {
		var id string
		for _, x := range ids {
			if j, _ := st.Job(x); j.State == api.JobAssigned {
				id = x
			}
		}
		j, _ := st.Job(id)
		st.Start(id, "pc", j.LeaseGen)
		beat(map[string]api.JobUsage{id: {Memory: 2 * api.GiB}})
		now = now.Add(time.Minute)
		beat(map[string]api.JobUsage{id: {Memory: api.GiB}})
		if _, err := st.Finish(id, "pc", api.FinishReport{LeaseGen: j.LeaseGen, State: api.JobSucceeded, Timings: api.Timings{Run: api.Duration(time.Minute)}}); err != nil {
			t.Fatal(i, err)
		}
		ids = append(ids, submit(1)...)
		beat(nil)
		s.Pass()
	}
	runs, _ := st.History("p", "tests", 0, 20)
	if len(runs) != 3 || runs[0].PeakMemory != 2*api.GiB {
		t.Fatalf("peaks not kept: %s", fmt.Sprintf("%+v", runs))
	}
	submitted := submit(3)
	s.Pass()
	if n := assigned(append(ids, submitted...)); n != 4 {
		t.Fatalf("%d jobs side by side, want 4 (12 cores asked of 11)", n)
	}
}
