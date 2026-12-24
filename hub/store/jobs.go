package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/api"
)

const jobColumns = `id, spec, state, device, attempt, lease_gen, snapshot_blob, result_blob, commit_hash, dirty,
	submitted_by, exit_code, error, local, created, started, finished, pinned, cancel_requested, assigned,
	forecast, timings, leased_gen, baseline_run, comparison, tree, reused,
	placed_force, placed_first, placed_by, asked_device, needs_memory`

type rowScanner interface{ Scan(dest ...any) error }

// scanJob reads one row selected with jobColumns.
func scanJob(r rowScanner) (JobRow, error) {
	var j JobRow
	var spec, state, timings, comparison string
	var exit sql.NullInt64
	var created, started, finished, assigned, forecast, baseline, first int64
	var placed api.Placement
	if err := r.Scan(&j.ID, &spec, &state, &j.Device, &j.Attempt, &j.LeaseGen, &j.SnapshotBlob, &j.ResultBlob,
		&j.Commit, &j.Dirty, &j.SubmittedBy, &exit, &j.Error, &j.Local, &created, &started, &finished,
		&placed.Device, &j.CancelRequested, &assigned, &forecast, &timings, &j.LeasedGen, &baseline, &comparison, &j.Tree, &j.Reused,
		&placed.Force, &first, &placed.By, &j.Asked, &j.NeedsMemory); err != nil {
		return j, err
	}
	if err := json.Unmarshal([]byte(spec), &j.Spec); err != nil {
		return j, err
	}
	j.State = api.JobState(state)
	if placed.First = first > 0; placed.Set() {
		j.Placement = &placed
	}
	j.First = fromMS(first)
	if exit.Valid {
		v := int(exit.Int64)
		j.ExitCode = &v
	}
	j.Created, j.Started, j.Finished, j.Assigned = fromMS(created), fromMS(started), fromMS(finished), fromMS(assigned)
	j.Forecast = api.Duration(time.Duration(forecast) * time.Millisecond)
	j.Baseline = time.Duration(baseline) * time.Millisecond
	if comparison != "" && j.State != api.JobQueued {
		// A job that went back to the queue gets a new comparison with its next device.
		_ = json.Unmarshal([]byte(comparison), &j.Comparison)
	}
	var t api.Timings
	if json.Unmarshal([]byte(timings), &t) == nil && (t.Run > 0 || t.Fetch > 0) {
		j.Timings = &t
	}
	return j, nil
}

// JobRow is a job plus the scheduling fields that are not part of the public contract.
type JobRow struct {
	api.Job
	CancelRequested bool
	// Asked is the device the job was submitted for, "" for any.
	Asked string
	// First is when a person put the job before all others; zero for one that queues as it came.
	First    time.Time
	Assigned time.Time
	// LeasedGen is the lease generation last handed to the device; equal to LeaseGen once the
	// current lease went out.
	LeasedGen int64
	// Baseline is the expected run time on the server, stored when the job was assigned; 0 when
	// the job ran on the server or the server could not have run it.
	Baseline time.Duration
	// Expected is the memory the job will likely use, filled in by the scheduler and not stored;
	// 0 means all it may use.
	Expected api.Bytes
	// ExpectedCPUs is the same for cores.
	ExpectedCPUs float64
	// Peak is the most memory an earlier run was seen using, filled in by the scheduler; 0 when unknown.
	Peak api.Bytes
	// NeedsMemory is set once the job ran out of memory on a device that gave it less than it asks for:
	// from then on it only runs where it gets that much.
	NeedsMemory api.Bytes
	// Waited is how long a queued job has waited, filled in by the scheduler.
	Waited time.Duration
}

// Pinned is the only device the job may run on, "" for any.
func (j JobRow) Pinned() string {
	if j.Placement == nil {
		return ""
	}
	return j.Placement.Device
}

// ForcedOn reports whether a person started the job on this device against the hub's rules.
func (j JobRow) ForcedOn(device string) bool {
	return j.Placement != nil && j.Placement.Force && j.Placement.Device == device
}

// NewJobID makes up the ID of a job.
func NewJobID() string {
	b := make([]byte, 7)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return "j-" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))[:10]
}

// CreateJob queues a new job.
func (s *Store) CreateJob(req api.SubmitRequest, by string) (api.Job, error) {
	spec, err := json.Marshal(req.Spec)
	if err != nil {
		return api.Job{}, err
	}
	if req.Key != "" {
		if id, err := s.SubmittedJob(by, req.Key); err == nil {
			return s.Job(id)
		}
	}
	id := NewJobID()
	_, err = s.db.Exec(`INSERT INTO jobs(id, project, name, spec, state, pinned, asked_device, snapshot_blob, commit_hash, dirty, submitted_by, created, submit_key, tree, spec_key)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, id, req.Spec.Project, req.Spec.Name, string(spec), string(api.JobQueued), req.Device, req.Device,
		req.SnapshotBlob, req.Commit, req.Dirty, by, ms(s.Now()), req.Key, req.Tree, req.Spec.Key())
	if err != nil {
		// The same submit arrived twice at once; the other one created the job.
		if req.Key != "" {
			if id, lookupErr := s.SubmittedJob(by, req.Key); lookupErr == nil {
				return s.Job(id)
			}
		}
		return api.Job{}, err
	}
	return s.Job(id)
}

// Reuse is a job that takes the result of an earlier one.
type Reuse struct {
	// ID is the new job, From the one that ran.
	ID, From string
	// Result is the archive with the outputs, "" for a job without any.
	Result string
	// Attestation is the hub's signature under the new job, Log what its log says.
	Attestation []byte
	Log         string
}

// CreateReused records a job that succeeded without running.
func (s *Store) CreateReused(req api.SubmitRequest, by string, r Reuse) (api.Job, error) {
	spec, err := json.Marshal(req.Spec)
	if err != nil {
		return api.Job{}, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return api.Job{}, err
	}
	defer tx.Rollback()
	now := ms(s.Now())
	if _, err := tx.Exec(`INSERT INTO jobs(id, project, name, spec, state, snapshot_blob, result_blob, commit_hash, dirty, submitted_by, exit_code,
		created, started, finished, submit_key, tree, spec_key, reused, attestation, log_gen, log_seq, log_bytes)
		VALUES(?,?,?,?,?,?,?,?,?,?,0,?,?,?,?,?,?,?,?,1,1,?)`, r.ID, req.Spec.Project, req.Spec.Name, string(spec), string(api.JobSucceeded),
		req.SnapshotBlob, r.Result, req.Commit, req.Dirty, by, now, now, now, req.Key, req.Tree, req.Spec.Key(), r.From, r.Attestation, len(r.Log)); err != nil {
		return api.Job{}, err
	}
	if _, err := tx.Exec(`INSERT INTO logs(job, gen, seq, start, data) VALUES(?,1,1,0,?)`, r.ID, []byte(r.Log)); err != nil {
		return api.Job{}, err
	}
	if err := tx.Commit(); err != nil {
		return api.Job{}, err
	}
	return s.Job(r.ID)
}

// Passed returns the runs that succeeded with these files and this JobSpec.Key, newest first.
func (s *Store) Passed(tree, key string, limit int) ([]JobRow, error) {
	return s.queryJobs(`WHERE tree = ? AND tree != '' AND spec_key = ? AND state = 'succeeded' AND local = 0 AND reused = ''
		ORDER BY finished DESC LIMIT ?`, tree, key, limit)
}

// SubmittedJob returns the ID of the job that by submitted with key.
func (s *Store) SubmittedJob(by, key string) (string, error) {
	var id string
	err := s.db.QueryRow(`SELECT id FROM jobs WHERE submitted_by = ? AND submit_key = ?`, by, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return id, err
}

// RecordLocal stores a job that ran locally while the hub was unreachable.
func (s *Store) RecordLocal(r api.LocalReport, by string) (api.Job, error) {
	if !r.State.Terminal() {
		return api.Job{}, fmt.Errorf("%w: local report must be terminal", ErrInvalidState)
	}
	spec, err := json.Marshal(r.Spec)
	if err != nil {
		return api.Job{}, err
	}
	id := NewJobID()
	_, err = s.db.Exec(`INSERT INTO jobs(id, project, name, spec, state, device, attempt, commit_hash, dirty, submitted_by, exit_code, local, created, started, finished, tree)
		VALUES(?,?,?,?,?,?,1,?,?,?,?,1,?,?,?,?)`, id, r.Spec.Project, r.Spec.Name, string(spec), string(r.State), by,
		r.Commit, r.Dirty, by, r.ExitCode, ms(r.Started), ms(r.Started), ms(r.Finished), r.Tree)
	if err != nil {
		return api.Job{}, err
	}
	return s.Job(id)
}

// Job returns one job.
func (s *Store) Job(id string) (api.Job, error) {
	r, err := s.JobRow(id)
	return r.Job, err
}

// JobRow returns one job with scheduling fields.
func (s *Store) JobRow(id string) (JobRow, error) {
	rows, err := s.queryJobs(`WHERE id = ?`, id)
	if err != nil {
		return JobRow{}, err
	}
	if len(rows) == 0 {
		return JobRow{}, ErrNotFound
	}
	return rows[0], nil
}

// JobFilter selects jobs for listing.
type JobFilter struct {
	States  []api.JobState
	Project string
	Name    string
	Device  string
	// Owner limits the list to jobs this device submitted or runs.
	Owner string
	// Since and Until limit the list to jobs created in [Since, Until); zero means open.
	Since, Until time.Time
	// Before continues a list after this job, the last one of the previous page.
	Before string
	Limit  int
}

// ErrUnknownCursor is returned when Before names no job.
var ErrUnknownCursor = errors.New("unknown job to continue after")

// Jobs lists jobs, newest first.
func (s *Store) Jobs(f JobFilter) ([]api.Job, error) {
	var where []string
	var args []any
	if len(f.States) > 0 {
		ph := strings.TrimSuffix(strings.Repeat("?,", len(f.States)), ",")
		where = append(where, "state IN ("+ph+")")
		for _, st := range f.States {
			args = append(args, string(st))
		}
	}
	if f.Project != "" {
		where = append(where, "project = ?")
		args = append(args, f.Project)
	}
	if f.Name != "" {
		where = append(where, "name = ?")
		args = append(args, f.Name)
	}
	if f.Device != "" {
		where = append(where, "device = ?")
		args = append(args, f.Device)
	}
	if f.Owner != "" {
		where = append(where, "(submitted_by = ? OR device = ?)")
		args = append(args, f.Owner, f.Owner)
	}
	if !f.Since.IsZero() {
		where = append(where, "created >= ?")
		args = append(args, ms(f.Since))
	}
	if !f.Until.IsZero() {
		where = append(where, "created < ?")
		args = append(args, ms(f.Until))
	}
	if f.Before != "" {
		var created int64
		err := s.db.QueryRow(`SELECT created FROM jobs WHERE id = ?`, f.Before).Scan(&created)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUnknownCursor
		}
		if err != nil {
			return nil, err
		}
		where = append(where, "(created < ? OR (created = ? AND id < ?))")
		args = append(args, created, created, f.Before)
	}
	q := ""
	if len(where) > 0 {
		q = "WHERE " + strings.Join(where, " AND ")
	}
	if f.Limit <= 0 || f.Limit > 1000 {
		f.Limit = 100
	}
	q += " ORDER BY created DESC, id DESC LIMIT ?"
	args = append(args, f.Limit)
	rows, err := s.queryJobs(q, args...)
	if err != nil {
		return nil, err
	}
	out := make([]api.Job, len(rows))
	for i, r := range rows {
		out[i] = r.Job
	}
	return out, nil
}

// ActiveJobs returns queued, assigned and running jobs for the scheduler: those a person put first, the
// latest of them before the others, then the rest, oldest first.
func (s *Store) ActiveJobs() ([]JobRow, error) {
	return s.queryJobs(`WHERE state IN ('queued','assigned','running') ORDER BY placed_first DESC, created`)
}

func (s *Store) queryJobs(where string, args ...any) ([]JobRow, error) {
	rows, err := s.db.Query(`SELECT `+jobColumns+` FROM jobs `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JobRow
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// transition runs fn inside a transaction after loading the job, and checks the state change.
func (s *Store) transition(id string, fn func(tx *sql.Tx, j JobRow) (api.JobState, error)) (api.Job, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return api.Job{}, err
	}
	defer tx.Rollback()
	rows, err := s.queryJobsTx(tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return api.Job{}, ErrNotFound
	}
	if err != nil {
		return api.Job{}, err
	}
	to, err := fn(tx, rows)
	if err != nil {
		return api.Job{}, err
	}
	if to != rows.State && !api.ValidTransition(rows.State, to) {
		return api.Job{}, fmt.Errorf("%w: %s -> %s", ErrInvalidState, rows.State, to)
	}
	if err := tx.Commit(); err != nil {
		return api.Job{}, err
	}
	return s.Job(id)
}

func (s *Store) queryJobsTx(tx *sql.Tx, id string) (JobRow, error) {
	return scanJob(tx.QueryRow(`SELECT `+jobColumns+` FROM jobs WHERE id = ?`, id))
}

// Assign hands a queued job to a device and starts a new lease generation. forecast is the run time
// expected there, kept to measure the forecast's accuracy.
func (s *Store) Assign(id, device string, forecast, baseline time.Duration, comparison []api.DeviceEstimate) (api.Job, error) {
	compared := ""
	if len(comparison) > 0 {
		b, err := json.Marshal(comparison)
		if err != nil {
			return api.Job{}, err
		}
		compared = string(b)
	}
	return s.transition(id, func(tx *sql.Tx, j JobRow) (api.JobState, error) {
		if j.State != api.JobQueued {
			return "", fmt.Errorf("%w: job is %s", ErrInvalidState, j.State)
		}
		if p := j.Pinned(); p != "" && p != device {
			// Somebody decided so while the scheduler still compared the devices.
			return "", fmt.Errorf("%w: job is only for %s", ErrInvalidState, p)
		}
		_, err := tx.Exec(`UPDATE jobs SET state='assigned', device=?, lease_gen=lease_gen+1, assigned=?, forecast=?, baseline_run=?, comparison=?, peak_memory=0, measured=? WHERE id=?`,
			device, ms(s.Now()), forecast.Milliseconds(), baseline.Milliseconds(), compared, startMeasured(tx, device), id)
		return api.JobAssigned, err
	})
}

// Place sets where and when a queued job runs, replacing what was decided before.
func (s *Store) Place(id string, p api.Placement) (api.Job, error) {
	return s.transition(id, func(tx *sql.Tx, j JobRow) (api.JobState, error) {
		if j.State != api.JobQueued {
			return "", fmt.Errorf("%w: job is %s", ErrInvalidState, j.State)
		}
		// The job put first last goes before the others; one that already is keeps its place.
		var first int64
		if p.First {
			if first = ms(s.Now()); !j.First.IsZero() {
				first = ms(j.First)
			}
		}
		_, err := tx.Exec(`UPDATE jobs SET pinned=?, placed_force=?, placed_first=?, placed_by=? WHERE id=?`, p.Device, p.Force, first, p.By, id)
		return api.JobQueued, err
	})
}

// Unassign returns an assigned job that was never started to the queue without counting an attempt.
func (s *Store) Unassign(id string) (api.Job, error) {
	return s.transition(id, func(tx *sql.Tx, j JobRow) (api.JobState, error) {
		if j.State != api.JobAssigned {
			return "", fmt.Errorf("%w: job is %s", ErrInvalidState, j.State)
		}
		if j.CancelRequested {
			_, err := tx.Exec(`UPDATE jobs SET state='cancelled', finished=?, lease_gen=lease_gen+1 WHERE id=?`, ms(s.Now()), id)
			return api.JobCancelled, err
		}
		_, err := tx.Exec(`UPDATE jobs SET state='queued', device='', lease_gen=lease_gen+1, assigned=0 WHERE id=?`, id)
		return api.JobQueued, err
	})
}

func checkLease(j JobRow, device string, gen int64) error {
	if j.Device != device || j.LeaseGen != gen || (j.State != api.JobAssigned && j.State != api.JobRunning) {
		return ErrStaleLease
	}
	return nil
}

// NextLease returns the oldest job assigned to a device whose current lease has not been handed
// out yet. Without that check an agent taking several jobs could get the same job again while it
// is still starting it.
func (s *Store) NextLease(device string) (JobRow, error) {
	rows, err := s.queryJobs(`WHERE device = ? AND state = 'assigned' AND leased_gen != lease_gen ORDER BY assigned LIMIT 1`, device)
	if err != nil {
		return JobRow{}, err
	}
	if len(rows) == 0 {
		return JobRow{}, ErrNotFound
	}
	return rows[0], nil
}

// MarkLeased records that lease gen of a job went to its device. If the device never starts it,
// the pickup timeout takes the job back.
func (s *Store) MarkLeased(id string, gen int64) error {
	_, err := s.db.Exec(`UPDATE jobs SET leased_gen = ? WHERE id = ? AND lease_gen = ? AND state = 'assigned'`, gen, id, gen)
	return err
}

// Start marks a leased job as running and counts the attempt.
func (s *Store) Start(id, device string, gen int64) (api.Job, error) {
	return s.transition(id, func(tx *sql.Tx, j JobRow) (api.JobState, error) {
		if err := checkLease(j, device, gen); err != nil {
			return "", err
		}
		if j.State == api.JobRunning {
			return api.JobRunning, nil
		}
		_, err := tx.Exec(`UPDATE jobs SET state='running', started=?, attempt=attempt+1 WHERE id=?`, ms(s.Now()), id)
		return api.JobRunning, err
	})
}

// Finish closes a lease with a terminal state. A report for an outdated lease returns ErrStaleLease.
func (s *Store) Finish(id, device string, r api.FinishReport) (api.Job, error) {
	if !r.State.Terminal() || r.State == api.JobLost {
		return api.Job{}, fmt.Errorf("%w: finish state %s", ErrInvalidState, r.State)
	}
	return s.transition(id, func(tx *sql.Tx, j JobRow) (api.JobState, error) {
		if err := checkLease(j, device, r.LeaseGen); err != nil {
			return "", err
		}
		if !j.Started.IsZero() {
			r.Timings = byHubClock(r.Timings, s.Now().Sub(j.Started))
		}
		timings, _ := json.Marshal(r.Timings)
		_, err := tx.Exec(`UPDATE jobs SET state=?, exit_code=?, error=?, result_blob=?, timings=?, finished=?,
			started=CASE WHEN started=0 THEN ? ELSE started END, attestation=? WHERE id=?`,
			string(r.State), r.ExitCode, r.Error, r.ResultBlob, string(timings), ms(s.Now()), ms(s.Now()), r.Attestation, id)
		return r.State, err
	})
}

// slowClock is how much more time may pass at the hub than a device counted for its clock to be the reason:
// a report that came late because the hub was away, or a computer that slept, makes more of a difference.
// Up to handover is what the start and the end of a job take beside it.
const (
	slowClock = 1.25
	handover  = 5 * time.Second
)

// byHubClock corrects what a device measured with a clock that runs slow: in WSL it loses up to a tenth.
// Forecasts and the time saved would be off by as much. took is how long the job had the device.
func byHubClock(t api.Timings, took time.Duration) api.Timings {
	counted := t.Fetch + t.Prepare + t.Run + t.Collect
	if counted <= 0 || took-counted.D() <= handover {
		return t
	}
	f := float64(took) / float64(counted)
	if f > slowClock {
		return t
	}
	for _, d := range []*api.Duration{&t.Fetch, &t.Prepare, &t.Run, &t.Collect} {
		*d = api.Duration(float64(*d) * f)
	}
	return t
}

// SetLeaseToolbox records the toolbox version handed out with a lease ("local" when the device
// uses its own image) and its archive, so the signed result can name it.
func (s *Store) SetLeaseToolbox(id string, gen int64, version, blob string) error {
	if version == "" {
		version = api.LocalVersion
	}
	_, err := s.db.Exec(`UPDATE jobs SET toolbox_version = ?, toolbox_blob = ? WHERE id = ? AND lease_gen = ?`, version, blob, id, gen)
	return err
}

// LeaseToolbox returns the toolbox version of the job's current lease and its archive.
func (s *Store) LeaseToolbox(id string) (version, blob string, err error) {
	err = s.db.QueryRow(`SELECT toolbox_version, toolbox_blob FROM jobs WHERE id = ?`, id).Scan(&version, &blob)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNotFound
	}
	return version, blob, err
}

// Attestation returns the signed statement of a job's result, or ErrNotFound when there is none.
func (s *Store) Attestation(id string) ([]byte, error) {
	var b []byte
	err := s.db.QueryRow(`SELECT attestation FROM jobs WHERE id = ?`, id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && len(b) == 0) {
		return nil, ErrNotFound
	}
	return b, err
}

// Requeue puts an assigned or running job back into the queue after its device was lost. After
// MaxAttempts started attempts, or when cancellation was requested, the job ends instead.
func (s *Store) Requeue(id, reason string) (api.Job, error) {
	return s.transition(id, func(tx *sql.Tx, j JobRow) (api.JobState, error) {
		if j.State != api.JobAssigned && j.State != api.JobRunning {
			return "", fmt.Errorf("%w: job is %s", ErrInvalidState, j.State)
		}
		switch {
		case j.CancelRequested:
			_, err := tx.Exec(`UPDATE jobs SET state='cancelled', error=?, finished=?, lease_gen=lease_gen+1 WHERE id=?`, reason, ms(s.Now()), id)
			return api.JobCancelled, err
		case j.Attempt >= MaxAttempts:
			_, err := tx.Exec(`UPDATE jobs SET state='lost', error=?, finished=?, lease_gen=lease_gen+1 WHERE id=?`, reason, ms(s.Now()), id)
			return api.JobLost, err
		}
		_, err := tx.Exec(`UPDATE jobs SET state='queued', device='', error=?, lease_gen=lease_gen+1, assigned=0 WHERE id=?`, reason, id)
		return api.JobQueued, err
	})
}

// HandBack puts a job back into the queue whose device turned out unable to run it. needs is the memory it
// asks for when it ran out of less: it then runs where it gets all of it, and so do the next jobs of its
// kind, whether this one succeeds or not.
func (s *Store) HandBack(id, device string, gen int64, needs api.Bytes, reason string) (api.Job, error) {
	return s.transition(id, func(tx *sql.Tx, j JobRow) (api.JobState, error) {
		if err := checkLease(j, device, gen); err != nil {
			return "", err
		}
		_, err := tx.Exec(`UPDATE jobs SET state='queued', device='', error=?, lease_gen=lease_gen+1, assigned=0, needs_memory=MAX(needs_memory, ?) WHERE id=?`, reason, needs, id)
		return api.JobQueued, err
	})
}

// PeakMemory is the most memory the current run of a job was seen using.
func (s *Store) PeakMemory(id string) (peak api.Bytes, err error) {
	err = s.db.QueryRow(`SELECT peak_memory FROM jobs WHERE id = ?`, id).Scan(&peak)
	return peak, err
}

// Cancel ends a queued job at once, or asks the agent of an active job to stop it.
func (s *Store) Cancel(id string) (api.Job, error) {
	return s.transition(id, func(tx *sql.Tx, j JobRow) (api.JobState, error) {
		switch j.State {
		case api.JobQueued:
			_, err := tx.Exec(`UPDATE jobs SET state='cancelled', finished=? WHERE id=?`, ms(s.Now()), id)
			return api.JobCancelled, err
		case api.JobAssigned, api.JobRunning:
			if j.State == api.JobAssigned && j.LeasedGen != j.LeaseGen {
				// The device has not received it yet; nothing to stop.
				_, err := tx.Exec(`UPDATE jobs SET state='cancelled', finished=?, lease_gen=lease_gen+1 WHERE id=?`, ms(s.Now()), id)
				return api.JobCancelled, err
			}
			_, err := tx.Exec(`UPDATE jobs SET cancel_requested=1 WHERE id=?`, id)
			return j.State, err
		}
		return j.State, nil
	})
}

// CancelRequested lists active jobs on a device that should be stopped.
func (s *Store) CancelRequested(device string) ([]string, error) {
	rows, err := s.db.Query(`SELECT id FROM jobs WHERE device = ? AND cancel_requested = 1 AND state IN ('assigned','running')`, device)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// AppendLog stores one log chunk of a leased job. Chunks must arrive in order; a repeated sequence
// number is ignored so agents can retry safely. Beyond MaxLogBytes a single marker is stored.
func (s *Store) AppendLog(id, device string, gen, seq int64, data []byte) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	j, err := s.queryJobsTx(tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := checkLease(j, device, gen); err != nil {
		return err
	}
	var lastGen, lastSeq, bytes int64
	if err := tx.QueryRow(`SELECT log_gen, log_seq, log_bytes FROM jobs WHERE id = ?`, id).Scan(&lastGen, &lastSeq, &bytes); err != nil {
		return err
	}
	if lastGen != gen {
		lastSeq = 0 // a new attempt numbers its chunks from 1 again
	}
	if seq <= lastSeq {
		return nil
	}
	if seq != lastSeq+1 {
		return fmt.Errorf("%w: log chunk %d out of order (expected %d)", ErrInvalidState, seq, lastSeq+1)
	}
	switch {
	case bytes >= MaxLogBytes:
		data = nil
	case bytes+int64(len(data)) > MaxLogBytes:
		data = append(data[:MaxLogBytes-bytes:MaxLogBytes-bytes], "\n[pcn: log truncated at 50 MB]\n"...)
	}
	if len(data) > 0 {
		if _, err := tx.Exec(`INSERT INTO logs(job, gen, seq, start, data) VALUES(?,?,?,?,?)`, id, gen, seq, bytes, data); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE jobs SET log_gen = ?, log_seq = ?, log_bytes = log_bytes + ? WHERE id = ?`, gen, seq, len(data), id); err != nil {
		return err
	}
	return tx.Commit()
}

// Logs returns the log of a job from a byte offset.
func (s *Store) Logs(id string, offset int64) ([]byte, error) {
	rows, err := s.db.Query(`SELECT start, data FROM logs WHERE job = ? AND start + length(data) > ? ORDER BY start`, id, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []byte
	for rows.Next() {
		var start int64
		var data []byte
		if err := rows.Scan(&start, &data); err != nil {
			return nil, err
		}
		if start < offset {
			data = data[offset-start:]
		}
		out = append(out, data...)
	}
	return out, rows.Err()
}

// PruneLogs deletes logs of jobs finished before the cutoff.
func (s *Store) PruneLogs(before time.Time) error {
	_, err := s.db.Exec(`DELETE FROM logs WHERE job IN (SELECT id FROM jobs WHERE finished > 0 AND finished < ?)`, ms(before))
	return err
}

// Run is one finished attempt of a job, as forecast history.
type Run struct {
	ID       string
	Device   string
	State    api.JobState
	Timings  api.Timings
	Forecast time.Duration
	Finished time.Time
	// PeakMemory is the most memory the run was seen using; 0 when nobody measured.
	PeakMemory api.Bytes
	// NeedsMemory is what the job asked for when it ran out of less on its way, see HandBack.
	NeedsMemory api.Bytes
	// CPUs is what the job asked for then. The scheduler lowers it to what the device gave.
	CPUs float64
	// Solo is the run time without other jobs beside it, worked out by the scheduler and not stored;
	// 0 means as measured.
	Solo time.Duration
}

// DeviceRun is one finished run, to learn how much jobs on a device slow each other down.
type DeviceRun struct {
	ID, Device, Project, Name string
	Shards                    int
	// CPUs is the cores it kept busy as far as known, Allowed the cores it asked for.
	CPUs, Allowed float64
	// Run is how long the job's command took. Start and End are when, by the hub's clock.
	Run        time.Duration
	Start, End time.Time
	// Measured is nil for runs from before devices reported it.
	Measured *api.JobMeasured
}

// RecentRuns returns the latest runs on all devices, newest first, with the time their own command
// ran. The runs in failed did not succeed: they took processor time from others but say
// nothing about how long the job takes.
func (s *Store) RecentRuns(limit int) (runs []DeviceRun, failed map[string]bool, err error) {
	rows, err := s.db.Query(`SELECT id, device, project, name, state, timings, started, finished,
		COALESCE(json_extract(spec, '$.shards'), 0), COALESCE(json_extract(spec, '$.resources.cpus'), 0), measured FROM jobs
		WHERE local = 0 AND finished > 0 AND device != '' ORDER BY finished DESC LIMIT ?`, limit)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	failed = map[string]bool{}
	for rows.Next() {
		var r DeviceRun
		var state, timings, measured string
		var started, finished int64
		if err := rows.Scan(&r.ID, &r.Device, &r.Project, &r.Name, &state, &timings, &started, &finished, &r.Shards, &r.CPUs, &measured); err != nil {
			return nil, nil, err
		}
		var t api.Timings
		_ = json.Unmarshal([]byte(timings), &t)
		if t.Run <= 0 {
			continue
		}
		r.Run, r.Allowed, r.Measured = t.Run.D(), r.CPUs, parseMeasured(measured)
		r.End = fromMS(finished).Add(-t.Collect.D())
		r.Start = r.End.Add(-r.Run)
		// Never earlier than the hub knows it started, whatever the device's clock measured.
		if at := fromMS(started); started > 0 && r.Start.Before(at) {
			r.Start = at
		}
		if state != string(api.JobSucceeded) {
			failed[r.ID] = true
		}
		runs = append(runs, r)
	}
	return runs, failed, rows.Err()
}

// History returns the latest finished runs of a project's job, newest first. Cancelled runs and
// local fallback runs are left out: they say nothing about how long the job takes on a device.
// Only runs split into the same number of parts count, since a part of four takes about a
// quarter of the whole.
func (s *Store) History(project, name string, shards, limit int) ([]Run, error) {
	if shards <= 1 {
		shards = 0
	}
	rows, err := s.db.Query(`SELECT id, device, state, timings, forecast, finished, peak_memory, needs_memory, COALESCE(json_extract(spec, '$.resources.cpus'), 0) FROM jobs
		WHERE project = ? AND name = ? AND local = 0 AND reused = '' AND state IN ('succeeded','failed','timed_out') AND finished > 0
		AND COALESCE(json_extract(spec, '$.shards'), 0) = ?
		ORDER BY finished DESC LIMIT ?`, project, name, shards, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		var r Run
		var state, timings string
		var forecast, finished int64
		if err := rows.Scan(&r.ID, &r.Device, &state, &timings, &forecast, &finished, &r.PeakMemory, &r.NeedsMemory, &r.CPUs); err != nil {
			return nil, err
		}
		r.State = api.JobState(state)
		_ = json.Unmarshal([]byte(timings), &r.Timings)
		r.Forecast = time.Duration(forecast) * time.Millisecond
		r.Finished = fromMS(finished)
		out = append(out, r)
	}
	return out, rows.Err()
}

// Transfers returns recent snapshot sizes and fetch times of a device, to estimate its bandwidth.
func (s *Store) Transfers(device string, limit int) ([]api.Timings, error) {
	rows, err := s.db.Query(`SELECT timings FROM jobs WHERE device = ? AND local = 0 AND finished > 0
		ORDER BY finished DESC LIMIT ?`, device, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.Timings
	for rows.Next() {
		var timings string
		if err := rows.Scan(&timings); err != nil {
			return nil, err
		}
		var t api.Timings
		if json.Unmarshal([]byte(timings), &t) == nil && t.Snapshot > 0 && t.Fetch > 0 {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

// SubmitterHasBlob reports whether a blob is the snapshot or result of a job the device submitted.
func (s *Store) SubmitterHasBlob(device, sha string) bool {
	var n int
	err := s.db.QueryRow(`SELECT count(*) FROM jobs WHERE submitted_by = ? AND (snapshot_blob = ? OR result_blob = ?)`, device, sha, sha).Scan(&n)
	return err == nil && n > 0
}

// FinishedJob is what the statistics need of one finished job.
type FinishedJob struct {
	Device, Project string
	State           api.JobState
	// Run is the agent's run phase; 0 when the job never ran.
	Run, Baseline time.Duration
	Finished      time.Time
}

// FinishedJobs returns the jobs that finished in [from, to) on a device. Jobs cancelled before any
// device took them used no compute and are left out.
func (s *Store) FinishedJobs(from, to time.Time) ([]FinishedJob, error) {
	rows, err := s.db.Query(`SELECT device, project, state, timings, baseline_run, finished FROM jobs
		WHERE finished >= ? AND finished < ? AND device != ''`, ms(from), ms(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FinishedJob
	for rows.Next() {
		var j FinishedJob
		var state, timings string
		var baseline, finished int64
		if err := rows.Scan(&j.Device, &j.Project, &state, &timings, &baseline, &finished); err != nil {
			return nil, err
		}
		j.State = api.JobState(state)
		if !j.State.Terminal() {
			continue
		}
		var t api.Timings
		_ = json.Unmarshal([]byte(timings), &t)
		j.Run, j.Baseline, j.Finished = t.Run.D(), time.Duration(baseline)*time.Millisecond, fromMS(finished)
		out = append(out, j)
	}
	return out, rows.Err()
}
