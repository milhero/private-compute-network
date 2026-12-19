package store

import (
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
)

func TestMeasurements(t *testing.T) {
	s, _ := openTest(t)
	now := time.Date(2026, 12, 19, 12, 0, 5, 0, time.UTC)
	s.Now = func() time.Time { return now }
	s.RegisterDevice("pc", []api.Role{api.RoleAgent})
	beat := func(temp float64, jobs map[string]api.JobUsage) {
		t.Helper()
		if err := s.ApplyHeartbeat("pc", api.Heartbeat{Load: api.Load{CPUPercent: 50, Cores: 10, MemTotal: 1, Jobs: jobs,
			Sensors: map[string]float64{api.SensorGPUTemp: temp}}}); err != nil {
			t.Fatal(err)
		}
	}
	beat(40, nil)
	j, err := s.CreateJob(api.SubmitRequest{Spec: api.JobSpec{Project: "p", Name: "n"}}, "x")
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.Assign(j.ID, "pc", 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(10 * time.Second)
	beat(60, map[string]api.JobUsage{j.ID: {CPUs: 2, Memory: 100}, "j-unknown": {CPUs: 1}})
	now = now.Add(time.Minute)
	beat(80, map[string]api.JobUsage{j.ID: {CPUs: 4, Memory: 50}})

	minutes, err := s.Measurements("pc", time.Minute, now.Add(-time.Hour))
	if err != nil || len(minutes) != 2 {
		t.Fatal(minutes, err)
	}
	if m := minutes[0].Values[api.SensorGPUTemp]; m.N != 2 || m.Mean != 50 || m.Max != 60 {
		t.Fatalf("first minute %+v", m)
	}
	hours, err := s.Measurements("pc", time.Hour, now.Add(-time.Hour))
	if err != nil || len(hours) != 1 || hours[0].Values[api.SensorGPUTemp].N != 3 {
		t.Fatal(hours, err)
	}

	s.Start(j.ID, "pc", a.LeaseGen)
	if _, err := s.Finish(j.ID, "pc", api.FinishReport{State: api.JobSucceeded, LeaseGen: a.LeaseGen, Timings: api.Timings{Run: api.Duration(time.Minute)}}); err != nil {
		t.Fatal(err)
	}
	beat(99, map[string]api.JobUsage{j.ID: {CPUs: 9}}) // after the end: no longer part of the run
	runs, failed, err := s.RecentRuns(10)
	if err != nil || len(runs) != 1 || len(failed) != 0 {
		t.Fatal(runs, failed, err)
	}
	m := runs[0].Measured
	if m == nil || m.Start[api.SensorGPUTemp] != 40 || m.Device[api.SensorGPUTemp].Max != 80 {
		t.Fatalf("device %+v", m)
	}
	if c := m.Job[api.JobCPUs]; c.N != 2 || c.Mean != 3 || m.Job[api.JobMemory].Max != 100 {
		t.Fatalf("job %+v", m.Job)
	}

	now = now.Add(KeepMinutes + time.Hour)
	if err := s.PruneMeasurements(); err != nil {
		t.Fatal(err)
	}
	if left, _ := s.Measurements("pc", time.Minute, time.Time{}); len(left) != 0 {
		t.Fatalf("%d old minutes kept", len(left))
	}
	if left, _ := s.Measurements("pc", time.Hour, time.Time{}); len(left) != 1 {
		t.Fatalf("%d hours", len(left))
	}
}
