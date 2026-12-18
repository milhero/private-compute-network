package api

import "time"

// Stats counts finished jobs over a time range, per bucket and in total.
type Stats struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// Bucket is hour or day, in the time zone TZ.
	Bucket string `json:"bucket"`
	TZ     string `json:"tz"`
	// Group is device or project: what each row's key names.
	Group   string        `json:"group"`
	Buckets []StatsBucket `json:"buckets"`
	Totals  []StatsRow    `json:"totals"`
	// Saved is the time saved against the devices with the baseline tag; nil when no device has it.
	Saved *Saved `json:"saved,omitempty"`
}

// StatsBucket is one hour or day; Rows is empty when no job finished in it.
type StatsBucket struct {
	Start time.Time  `json:"start"`
	Rows  []StatsRow `json:"rows"`
}

// StatsRow counts the jobs of one device or project.
type StatsRow struct {
	Key       string `json:"key"`
	Jobs      int    `json:"jobs"`
	Succeeded int    `json:"succeeded"`
	// Failed counts failed, timed out and lost jobs.
	Failed    int `json:"failed"`
	Cancelled int `json:"cancelled"`
	// Compute is the run time of every counted job.
	Compute Duration `json:"compute"`
	// MedianRun is the median run time of the succeeded jobs.
	MedianRun Duration `json:"median_run"`
}

// Saved is how much sooner jobs finished than they would have on the baseline devices.
type Saved struct {
	BaselineTag string `json:"baseline_tag"`
	// Jobs counts the succeeded jobs that had a baseline.
	Jobs int `json:"jobs"`
	// Time is negative when the jobs ran slower than on the baseline devices.
	Time Duration `json:"time"`
}
