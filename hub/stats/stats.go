// Package stats counts finished jobs by hour or day for the desktop apps and Home Assistant.
package stats

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"time"
	_ "time/tzdata" // Windows and small containers have no time zone database

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
)

// Longest ranges per bucket size, in days.
const (
	MaxHourDays = 31
	MaxDayDays  = 366
)

// Query is a parsed statistics request.
type Query struct {
	From, To time.Time
	Bucket   string // hour | day
	Loc      *time.Location
	Group    string // device | project
}

// ParseQuery reads from, to, bucket, tz and group, with defaults: the seven days up to now, by day,
// in UTC, per device.
func ParseQuery(v url.Values, now time.Time) (Query, error) {
	q := Query{To: now, Bucket: "day", Loc: time.UTC, Group: "device"}
	if s := v.Get("tz"); s != "" {
		loc, err := time.LoadLocation(s)
		if err != nil {
			return q, fmt.Errorf("tz: unknown time zone %q", s)
		}
		q.Loc = loc
	}
	if s := v.Get("bucket"); s != "" {
		if s != "hour" && s != "day" {
			return q, errors.New("bucket must be hour or day")
		}
		q.Bucket = s
	}
	if s := v.Get("group"); s != "" {
		if s != "device" && s != "project" {
			return q, errors.New("group must be device or project")
		}
		q.Group = s
	}
	for name, t := range map[string]*time.Time{"from": &q.From, "to": &q.To} {
		if s := v.Get(name); s != "" {
			var err error
			if *t, err = time.Parse(time.RFC3339, s); err != nil {
				return q, fmt.Errorf("%s must be a time like 2027-01-12T00:00:00+01:00", name)
			}
		}
	}
	if v.Get("from") == "" {
		q.From = q.To.AddDate(0, 0, -7)
	}
	if !q.From.Before(q.To) {
		return q, errors.New("from must be before to")
	}
	limit := MaxDayDays
	if q.Bucket == "hour" {
		limit = MaxHourDays
	}
	if q.From.In(q.Loc).AddDate(0, 0, limit).Before(q.To) {
		return q, fmt.Errorf("from: a range by %s covers at most %d days", q.Bucket, limit)
	}
	return q, nil
}

// floor is the start of the bucket that holds t: the local midnight or the local full hour.
func (q Query) floor(t time.Time) time.Time {
	t = t.In(q.Loc)
	if q.Bucket == "day" {
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, q.Loc)
	}
	return t.Add(-time.Duration(t.Minute())*time.Minute - time.Duration(t.Second())*time.Second - time.Duration(t.Nanosecond()))
}

// next is the start of the bucket after the one starting at t: the floor of an instant inside
// the next day or hour, so buckets and jobs share one floor. Days follow the calendar, so a day
// with a daylight saving change has 23 or 25 hours; where the clocks skip midnight, the day starts
// where Go puts that midnight. Hours are real hours, so none repeats; where the clocks move by
// half an hour, the hour after the change starts at the new local full hour.
func (q Query) next(t time.Time) time.Time {
	step := time.Hour
	if q.Bucket == "day" {
		step = 36 * time.Hour // days last 22 to 26 hours: this lands inside the next one
	}
	if n := q.floor(t.Add(step)); n.After(t) {
		return n
	}
	return t.Add(step)
}

// Compute counts jobs per bucket and key. haveBaseline says whether any device carries the
// baseline tag; without one there is nothing to save time against.
func Compute(q Query, jobs []store.FinishedJob, baselineTag string, haveBaseline bool) api.Stats {
	out := api.Stats{From: q.From, To: q.To, Bucket: q.Bucket, TZ: q.Loc.String(), Group: q.Group, Buckets: []api.StatsBucket{}}
	index := map[int64]int{} // by start in Unix nanoseconds: equal instants may differ as time.Time
	for t := q.floor(q.From); t.Before(q.To); t = q.next(t) {
		index[t.UnixNano()] = len(out.Buckets)
		out.Buckets = append(out.Buckets, api.StatsBucket{Start: t, Rows: []api.StatsRow{}})
	}
	per := make([]map[string]*tally, len(out.Buckets))
	total := map[string]*tally{}
	var saved api.Saved
	for _, j := range jobs {
		if j.Finished.Before(q.From) || !j.Finished.Before(q.To) {
			continue
		}
		i, ok := index[q.floor(j.Finished).UnixNano()]
		if !ok {
			continue
		}
		key := j.Device
		if q.Group == "project" {
			key = j.Project
		}
		if per[i] == nil {
			per[i] = map[string]*tally{}
		}
		add(per[i], key, j)
		add(total, key, j)
		if j.State == api.JobSucceeded && j.Baseline > 0 {
			saved.Jobs++
			saved.Time += api.Duration(j.Baseline - j.Run)
		}
	}
	for i, m := range per {
		out.Buckets[i].Rows = rows(m)
	}
	out.Totals = rows(total)
	if haveBaseline {
		saved.BaselineTag = baselineTag
		out.Saved = &saved
	}
	return out
}

type tally struct {
	row  api.StatsRow
	runs []time.Duration
}

func add(m map[string]*tally, key string, j store.FinishedJob) {
	t := m[key]
	if t == nil {
		t = &tally{row: api.StatsRow{Key: key}}
		m[key] = t
	}
	t.row.Jobs++
	t.row.Compute += api.Duration(j.Run)
	switch j.State {
	case api.JobSucceeded:
		t.row.Succeeded++
		t.runs = append(t.runs, j.Run)
	case api.JobCancelled:
		t.row.Cancelled++
	default:
		t.row.Failed++
	}
}

func rows(m map[string]*tally) []api.StatsRow {
	out := []api.StatsRow{}
	for _, t := range m {
		t.row.MedianRun = api.Duration(median(t.runs))
		out = append(out, t.row)
	}
	sort.Slice(out, func(i, k int) bool { return out[i].Key < out[k].Key })
	return out
}

func median(d []time.Duration) time.Duration {
	if len(d) == 0 {
		return 0
	}
	d = slices.Clone(d)
	slices.Sort(d)
	n := len(d)
	if n%2 == 1 {
		return d[n/2]
	}
	return (d[n/2-1] + d[n/2]) / 2
}
