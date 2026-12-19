package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// schemaV16 keeps what devices measure: per minute and per hour for each device, and summed up for
// each job.
const schemaV16 = `
ALTER TABLE jobs ADD COLUMN measured TEXT NOT NULL DEFAULT '';
CREATE TABLE measurements (
    device TEXT NOT NULL,
    span   INTEGER NOT NULL, -- 60000 or 3600000: the milliseconds one row covers
    at     INTEGER NOT NULL, -- when it starts
    data   TEXT NOT NULL,    -- name -> [samples, mean, highest]
    PRIMARY KEY (device, span, at)
) WITHOUT ROWID;
`

// How long measurements are kept: minutes to look at the last days, hours for the long run.
const (
	KeepMinutes = 14 * 24 * time.Hour
	KeepHours   = 2 * 365 * 24 * time.Hour
)

// measure adds one load report to the device's current minute and hour and to its running jobs.
func (s *Store) measure(name string, load api.Load) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now, values := s.Now(), load.Values()
	for _, span := range []time.Duration{time.Minute, time.Hour} {
		at := ms(now.UTC().Truncate(span))
		var data string
		err := tx.QueryRow(`SELECT data FROM measurements WHERE device=? AND span=? AND at=?`, name, span.Milliseconds(), at).Scan(&data)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		sums := api.Measures{}
		if data != "" {
			_ = json.Unmarshal([]byte(data), &sums)
		}
		sums.Add(values)
		b, err := json.Marshal(sums)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO measurements(device, span, at, data) VALUES(?,?,?,?)
			ON CONFLICT(device, span, at) DO UPDATE SET data=excluded.data`, name, span.Milliseconds(), at, string(b)); err != nil {
			return err
		}
	}
	for id, u := range load.Jobs {
		var text string
		err := tx.QueryRow(`SELECT measured FROM jobs WHERE id=? AND device=? AND state IN ('assigned','running')`, id, name).Scan(&text)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		m := parseMeasured(text)
		if m == nil {
			m = &api.JobMeasured{}
		}
		if m.Device == nil {
			m.Device = api.Measures{}
		}
		if m.Job == nil {
			m.Job = api.Measures{}
		}
		m.Device.Add(values)
		m.Job.Add(u.Values())
		b, err := json.Marshal(m)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE jobs SET measured=? WHERE id=?`, string(b), id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func parseMeasured(text string) *api.JobMeasured {
	if text == "" {
		return nil
	}
	var m api.JobMeasured
	if json.Unmarshal([]byte(text), &m) != nil {
		return nil
	}
	return &m
}

// Measured is what was measured for a job so far; nil when nothing was.
func (s *Store) Measured(id string) (*api.JobMeasured, error) {
	var text string
	if err := s.db.QueryRow(`SELECT measured FROM jobs WHERE id=?`, id).Scan(&text); err != nil {
		return nil, err
	}
	return parseMeasured(text), nil
}

// startMeasured is the measurement of a job about to start on a device: the state it finds there.
func startMeasured(tx *sql.Tx, device string) string {
	var text string
	var load api.Load
	if tx.QueryRow(`SELECT load FROM devices WHERE name=?`, device).Scan(&text) != nil || json.Unmarshal([]byte(text), &load) != nil {
		return ""
	}
	b, err := json.Marshal(api.JobMeasured{Start: load.Values()})
	if err != nil {
		return ""
	}
	return string(b)
}

// Measurements returns a device's minutes or hours since from, oldest first.
func (s *Store) Measurements(device string, span time.Duration, from time.Time) ([]api.MeasurePoint, error) {
	rows, err := s.db.Query(`SELECT at, data FROM measurements WHERE device=? AND span=? AND at>=? ORDER BY at`, device, span.Milliseconds(), ms(from))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.MeasurePoint
	for rows.Next() {
		var at int64
		var data string
		if err := rows.Scan(&at, &data); err != nil {
			return nil, err
		}
		p := api.MeasurePoint{At: fromMS(at), Values: api.Measures{}}
		if json.Unmarshal([]byte(data), &p.Values) == nil {
			out = append(out, p)
		}
	}
	return out, rows.Err()
}

// PruneMeasurements drops what is older than KeepMinutes and KeepHours.
func (s *Store) PruneMeasurements() error {
	now := s.Now()
	_, err := s.db.Exec(`DELETE FROM measurements WHERE (span=? AND at<?) OR (span=? AND at<?)`,
		time.Minute.Milliseconds(), ms(now.Add(-KeepMinutes)), time.Hour.Milliseconds(), ms(now.Add(-KeepHours)))
	return err
}
