// Package store keeps the hub's state in SQLite: devices, certificates, join codes, jobs, logs,
// audit log, encrypted secrets and toolbox versions.
package store

import (
	"crypto/rand"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

//go:embed schema.sql
var schemaV1 string

// schemaV2 adds what the forecast needs.
const schemaV2 = `
ALTER TABLE jobs ADD COLUMN forecast INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN score REAL NOT NULL DEFAULT 0;
CREATE INDEX jobs_history ON jobs(project, name, finished);
`

// schemaV3 adds restrictions a join code can carry: projects and tags fixed by the hub.
const schemaV3 = `
ALTER TABLE codes ADD COLUMN projects TEXT NOT NULL DEFAULT '';
ALTER TABLE codes ADD COLUMN tags TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN projects TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN fixed_tags TEXT NOT NULL DEFAULT '';
`

// schemaV4 adds Wake-on-LAN: how to wake a device, whether the hub may, and whether it is up
// because the hub woke it.
const schemaV4 = `
ALTER TABLE devices ADD COLUMN wake_mac TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN wake_broadcast TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN wake_auto INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN wake_boot INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN wake_idle_off INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN wake_last INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN wake_pending INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN wake_by_hub INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN wake_shutdown INTEGER NOT NULL DEFAULT 0; -- when the hub asked it to power off
ALTER TABLE devices ADD COLUMN busy_at INTEGER NOT NULL DEFAULT 0;
`

// schemaV5 adds signed results: the toolbox version a lease handed out and the hub's signature
// over what came back.
const schemaV5 = `
ALTER TABLE jobs ADD COLUMN toolbox_version TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN attestation BLOB;
`

// schemaV6 keeps the attack surface checks.
const schemaV6 = `
CREATE TABLE surface (
    checked INTEGER PRIMARY KEY,
    report  TEXT NOT NULL
);
`

// schemaV7 records which lease of a job was handed to its device, so it is handed out once.
const schemaV7 = `
ALTER TABLE jobs ADD COLUMN leased_gen INTEGER NOT NULL DEFAULT 0;
`

// schemaV8 remembers the key a client gave a submit, so a repeated submit finds the first job.
const schemaV8 = `
ALTER TABLE jobs ADD COLUMN submit_key TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX jobs_submit_key ON jobs(submitted_by, submit_key) WHERE submit_key != '';
`

// schemaV9 keeps why a device is blocked as a code next to the text (JSON, empty for none).
const schemaV9 = `
ALTER TABLE devices ADD COLUMN blocked_reason TEXT NOT NULL DEFAULT '';
`

// schemaV10 lists jobs by time and page by page.
const schemaV10 = `
CREATE INDEX jobs_created ON jobs(created, id);
`

// schemaV11 keeps the expected run time on the server for each assigned job, in milliseconds.
const schemaV11 = `
ALTER TABLE jobs ADD COLUMN baseline_run INTEGER NOT NULL DEFAULT 0;
`

// schemaV12 finds jobs by when they finished, for statistics.
const schemaV12 = `
CREATE INDEX jobs_finished ON jobs(finished);
`

// schemaV13 gives each device a color for the apps.
const schemaV13 = `
ALTER TABLE devices ADD COLUMN color TEXT NOT NULL DEFAULT '';
`

// schemaV14 keeps what the scheduler expected of every device when it assigned a job (JSON, empty
// for none).
const schemaV14 = `
ALTER TABLE jobs ADD COLUMN comparison TEXT NOT NULL DEFAULT '';
`

// schemaV15 keeps the most memory a job was seen using, to plan later runs with.
const schemaV15 = `
ALTER TABLE jobs ADD COLUMN peak_memory INTEGER NOT NULL DEFAULT 0;
`

// schemaV17 lets automatic waking pause until a time.
const schemaV17 = `
ALTER TABLE devices ADD COLUMN wake_paused_until INTEGER NOT NULL DEFAULT 0;
`

// schemaV19 keeps what a device's agent can do.
const schemaV19 = `
ALTER TABLE devices ADD COLUMN features TEXT NOT NULL DEFAULT '';
`

// schemaV20 finds earlier runs of the same files: the job's files, its JobSpec.Key, the archive of the
// toolbox a lease handed out, and for a job that did not run the one whose result it took.
const schemaV20 = `
ALTER TABLE jobs ADD COLUMN tree TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN spec_key TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN toolbox_blob TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN reused TEXT NOT NULL DEFAULT '';
CREATE INDEX jobs_tree ON jobs(tree, spec_key) WHERE tree != '';
`

// schemaV22 keeps how long a device may compute although it would be paused, and what people decided
// about where and when a queued job runs. The device of a job was already there, as pinned; asked_device
// is the one it was submitted for, which stays known when somebody decides otherwise. needs_memory
// remembers that a job ran out of memory on a device that gave it less than it asks for.
const schemaV22 = `
ALTER TABLE devices ADD COLUMN extension_until INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN extension_by TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN placed_force INTEGER NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN placed_first INTEGER NOT NULL DEFAULT 0; -- when it was put first, 0 for not
ALTER TABLE jobs ADD COLUMN placed_by TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN asked_device TEXT NOT NULL DEFAULT '';
UPDATE jobs SET asked_device = pinned;
ALTER TABLE jobs ADD COLUMN needs_memory INTEGER NOT NULL DEFAULT 0; -- what it asks for, once less was not enough
`

// Errors returned by the store.
var (
	ErrNotFound     = errors.New("not found")
	ErrCodeInvalid  = errors.New("join code invalid, used or expired")
	ErrStaleLease   = errors.New("lease no longer valid")
	ErrInvalidState = errors.New("invalid state transition")
)

// MaxAttempts is how often a job is started before it is given up as lost.
const MaxAttempts = 3

// MaxLogBytes caps the stored log of one job.
const MaxLogBytes = 50 << 20

// Store wraps the SQLite database.
type Store struct {
	db        *sql.DB
	masterKey []byte
	// Now is the clock; tests replace it.
	Now func() time.Time
	// BusyPercent is the CPU load of other programs from which a device takes no new jobs; 0 turns
	// the check off.
	BusyPercent float64
	overload    overload
	lacking     lacking
}

// Open opens or creates the database at path. masterKey (32 bytes) encrypts secrets.
func Open(path string, masterKey []byte) (*Store, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("master key must be 32 bytes")
	}
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	// One connection serialises all access: the hub's load is tiny and this rules out SQLITE_BUSY.
	db.SetMaxOpenConns(1)
	s := &Store{db: db, masterKey: masterKey, Now: time.Now}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.assignColors(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	migrations := []string{schemaV1, schemaV2, schemaV3, schemaV4, schemaV5, schemaV6, schemaV7, schemaV8, schemaV9, schemaV10, schemaV11, schemaV12, schemaV13, schemaV14, schemaV15, schemaV16, schemaV17, schemaV18, schemaV19, schemaV20, schemaV21, schemaV22}
	for start := time.Now(); ; {
		done, err := s.migrateNext(migrations)
		var busy *sqlite.Error
		if errors.As(err, &busy) && busy.Code()&0xff == sqlite3.SQLITE_BUSY && time.Since(start) < 5*time.Second {
			// Only one may turn on the write-ahead log, and SQLite does not wait for that by itself.
			time.Sleep(20 * time.Millisecond)
			continue
		}
		if done || err != nil {
			return err
		}
	}
}

// migrateNext applies the first migration that is missing. The hub and one of its commands may open a new
// database at the same moment; the transaction holds the lock for writing, so one waits for the other.
func (s *Store) migrateNext(migrations []string) (done bool, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var v int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return false, err
	}
	if v >= len(migrations) {
		return true, nil
	}
	if _, err := tx.Exec(migrations[v]); err != nil {
		return false, fmt.Errorf("migration %d: %w", v+1, err)
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", v+1)); err != nil {
		return false, err
	}
	return false, tx.Commit()
}

// LoadOrCreateMasterKey reads a 32-byte key file or creates one with mode 0600.
func LoadOrCreateMasterKey(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err == nil {
		if len(b) != 32 {
			return nil, fmt.Errorf("%s: expected 32 bytes", path)
		}
		return b, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	b = make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return nil, err
	}
	return b, nil
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMS(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.UnixMilli(v).UTC()
}

func joinList[T ~string](v []T) string {
	parts := make([]string, len(v))
	for i, x := range v {
		parts[i] = string(x)
	}
	return strings.Join(parts, ",")
}

func splitList[T ~string](s string) []T {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]T, len(parts))
	for i, p := range parts {
		out[i] = T(p)
	}
	return out
}
