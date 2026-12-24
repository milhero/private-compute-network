package stats

import (
	"encoding/json"
	"net/url"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
)

var day = time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC)

func finished(device, project string, state api.JobState, run, baseline time.Duration, at time.Time) store.FinishedJob {
	return store.FinishedJob{Device: device, Project: project, State: state, Run: run, Baseline: baseline, Finished: at}
}

func sample() []store.FinishedJob {
	return []store.FinishedJob{
		finished("pc", "wp", api.JobSucceeded, 60*time.Second, 0, day.Add(9*time.Hour)),
		finished("pc", "films", api.JobSucceeded, 120*time.Second, 0, day.Add(10*time.Hour)),
		finished("pc", "wp", api.JobTimedOut, 300*time.Second, 0, day.Add(11*time.Hour)),
		finished("vps", "wp", api.JobCancelled, 0, 0, day.Add(12*time.Hour)),
	}
}

func query(t *testing.T, q string) Query {
	t.Helper()
	v, _ := url.ParseQuery(q)
	got, err := ParseQuery(v, day.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func row(rows []api.StatsRow, key string) api.StatsRow {
	for _, r := range rows {
		if r.Key == key {
			return r
		}
	}
	return api.StatsRow{}
}

func TestComputeCountsByDevice(t *testing.T) {
	s := Compute(query(t, ""), sample(), "vps", true)
	pc := row(s.Totals, "pc")
	want := api.StatsRow{Key: "pc", Jobs: 3, Succeeded: 2, Failed: 1, Compute: api.Duration(480 * time.Second), MedianRun: api.Duration(90 * time.Second)}
	if pc != want {
		t.Fatalf("pc %+v", pc)
	}
	if vps := row(s.Totals, "vps"); vps.Jobs != 1 || vps.Cancelled != 1 || vps.Compute != 0 || vps.MedianRun != 0 {
		t.Fatalf("vps %+v", vps)
	}
	if len(s.Buckets) != 7 || s.Bucket != "day" || s.TZ != "UTC" || s.Group != "device" {
		t.Fatalf("%d buckets, %s %s %s", len(s.Buckets), s.Bucket, s.TZ, s.Group)
	}
	last := s.Buckets[6]
	if !last.Start.Equal(day) || len(last.Rows) != 2 {
		t.Fatalf("last bucket %v with %d rows", last.Start, len(last.Rows))
	}
	if len(s.Buckets[0].Rows) != 0 {
		t.Fatal("empty bucket has rows")
	}
}

func TestComputeGroupsByProject(t *testing.T) {
	s := Compute(query(t, "group=project"), sample(), "vps", true)
	if wp := row(s.Totals, "wp"); wp.Jobs != 3 || wp.Succeeded != 1 || wp.Failed != 1 || wp.Cancelled != 1 || wp.Compute != api.Duration(360*time.Second) {
		t.Fatalf("wp %+v", wp)
	}
	if a := row(s.Totals, "films"); a.Jobs != 1 || a.MedianRun != api.Duration(120*time.Second) {
		t.Fatalf("films %+v", a)
	}
}

func starts(t *testing.T, q string) []time.Time {
	t.Helper()
	s := Compute(query(t, q), nil, "vps", false)
	var out []time.Time
	seen := map[time.Time]bool{}
	for _, b := range s.Buckets {
		if seen[b.Start] {
			t.Fatalf("bucket %v twice", b.Start)
		}
		seen[b.Start] = true
		out = append(out, b.Start)
	}
	return out
}

func TestDaylightSavingDays(t *testing.T) {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	days := starts(t, "tz=Europe/Berlin&bucket=day&from=2027-03-27T00:00:00%2B01:00&to=2027-03-29T00:00:00%2B02:00")
	if len(days) != 2 || !days[0].Equal(time.Date(2027, 3, 27, 0, 0, 0, 0, berlin)) || !days[1].Equal(time.Date(2027, 3, 28, 0, 0, 0, 0, berlin)) {
		t.Fatalf("days %v", days)
	}
	if h := starts(t, "tz=Europe/Berlin&bucket=hour&from=2027-03-28T00:00:00%2B01:00&to=2027-03-29T00:00:00%2B02:00"); len(h) != 23 {
		t.Fatalf("spring day has %d hours", len(h))
	}
	if h := starts(t, "tz=Europe/Berlin&bucket=hour&from=2027-10-31T00:00:00%2B02:00&to=2027-11-01T00:00:00%2B01:00"); len(h) != 25 {
		t.Fatalf("autumn day has %d hours", len(h))
	}
	// A job finished in the repeated hour lands in the second of the two buckets.
	at := time.Date(2027, 10, 31, 1, 30, 0, 0, time.UTC) // 02:30 CET, the second 02:xx
	s := Compute(query(t, "tz=Europe/Berlin&bucket=hour&from=2027-10-31T00:00:00%2B02:00&to=2027-11-01T00:00:00%2B01:00"),
		[]store.FinishedJob{finished("pc", "wp", api.JobSucceeded, time.Minute, 0, at)}, "vps", true)
	for i, b := range s.Buckets {
		if len(b.Rows) > 0 && i != 3 {
			t.Fatalf("job in bucket %d (%v)", i, b.Start)
		}
	}
}

func TestSavedTime(t *testing.T) {
	jobs := []store.FinishedJob{
		finished("pc", "wp", api.JobSucceeded, 40*time.Second, 100*time.Second, day.Add(time.Hour)),
		finished("pc", "wp", api.JobSucceeded, 70*time.Second, 50*time.Second, day.Add(2*time.Hour)),
		finished("pc", "wp", api.JobFailed, 10*time.Second, 100*time.Second, day.Add(3*time.Hour)),
		finished("vps", "wp", api.JobSucceeded, 90*time.Second, 0, day.Add(4*time.Hour)),
	}
	s := Compute(query(t, ""), jobs, "vps", true)
	if s.Saved == nil || s.Saved.Time != api.Duration(40*time.Second) || s.Saved.Jobs != 2 || s.Saved.BaselineTag != "vps" {
		t.Fatalf("saved %+v", s.Saved)
	}
	if s := Compute(query(t, ""), jobs, "vps", false); s.Saved != nil {
		t.Fatalf("saved without a server: %+v", s.Saved)
	}
	slower := Compute(query(t, ""), jobs[1:2], "vps", true)
	b, _ := json.Marshal(slower)
	var back api.Stats
	if err := json.Unmarshal(b, &back); err != nil || back.Saved.Time != api.Duration(-20*time.Second) {
		t.Fatalf("round trip %s: %+v %v", b, back.Saved, err)
	}
}

func TestStatsQueryErrors(t *testing.T) {
	now := day
	for q, want := range map[string]string{
		"bucket=hour&from=2026-12-01T00:00:00Z&to=2027-01-10T00:00:00Z": "31 days",
		"from=2025-01-01T00:00:00Z&to=2027-01-10T00:00:00Z":             "366 days",
		"tz=Mars/Base": "tz",
		"group=team":   "group",
		"bucket=week":  "bucket",
		"from=2027-01-11T00:00:00Z&to=2027-01-10T00:00:00Z": "from",
		"from=yesterday": "from",
	} {
		v, _ := url.ParseQuery(q)
		_, err := ParseQuery(v, now)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", q, err)
		}
	}
}

// counted reports whether a job that finished at the given time shows up in a bucket and the
// totals of the range.
func counted(t *testing.T, q string, at time.Time) bool {
	t.Helper()
	s := Compute(query(t, q), []store.FinishedJob{finished("pc", "wp", api.JobSucceeded, time.Minute, 0, at)}, "vps", true)
	in := 0
	for _, b := range s.Buckets {
		in += len(b.Rows)
	}
	return in == 1 && len(s.Totals) == 1
}

// Where the clocks skip midnight, the day still has a bucket and the days after it keep theirs.
func TestSkippedMidnight(t *testing.T) {
	santiago, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Skip("no time zone data")
	}
	q := "tz=America/Santiago&bucket=day&from=2026-09-04T00:00:00-04:00&to=2026-09-10T00:00:00-03:00"
	for _, at := range []time.Time{
		time.Date(2026, 9, 6, 12, 0, 0, 0, santiago),
		time.Date(2026, 9, 8, 12, 0, 0, 0, santiago),
	} {
		if !counted(t, q, at) {
			t.Errorf("job at %v not counted", at)
		}
	}
	if days := starts(t, q); len(days) != 6 {
		t.Fatalf("%d days: %v", len(days), days)
	}
}

// Where the clocks move by half an hour, the hours after the change keep their buckets.
func TestHalfHourShift(t *testing.T) {
	lh, err := time.LoadLocation("Australia/Lord_Howe")
	if err != nil {
		t.Skip("no time zone data")
	}
	q := "tz=Australia/Lord_Howe&bucket=hour&from=2026-10-04T00:00:00%2B10:30&to=2026-10-04T06:00:00%2B11:00"
	at := time.Date(2026, 10, 4, 4, 10, 0, 0, lh)
	if !counted(t, q, at) {
		t.Fatalf("job at %v not counted", at)
	}
}

// pcn demo counts, too, on Windows, which has no time zone database.
func TestBringsItsTimeZones(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Skip(err)
	}
	if !slices.Contains(strings.Fields(string(out)), "time/tzdata") {
		t.Fatal("stats does not bring the time zones it looks up")
	}
}
