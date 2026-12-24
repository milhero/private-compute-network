package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/milhero/private-compute-network/api"
)

// Audit appends an entry to the audit log.
func (s *Store) Audit(actor, action, target, detail string) error {
	_, err := s.db.Exec(`INSERT INTO audit(at, actor, action, target, detail) VALUES(?,?,?,?,?)`, ms(s.Now()), actor, action, target, detail)
	return err
}

// AuditEntries returns the newest entries first.
func (s *Store) AuditEntries(limit int) ([]api.AuditEntry, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT at, actor, action, target, detail FROM audit ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.AuditEntry
	for rows.Next() {
		var e api.AuditEntry
		var at int64
		if err := rows.Scan(&at, &e.Actor, &e.Action, &e.Target, &e.Detail); err != nil {
			return nil, err
		}
		e.At = fromMS(at)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) aead() (cipher.AEAD, error) {
	block, err := aes.NewCipher(s.masterKey)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// PutSecret stores a secret value encrypted with the master key.
func (s *Store) PutSecret(project, name string, value []byte) error {
	g, err := s.aead()
	if err != nil {
		return err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	sealed := g.Seal(nil, nonce, value, []byte(project+"/"+name))
	_, err = s.db.Exec(`INSERT INTO secrets(project, name, nonce, value) VALUES(?,?,?,?)
		ON CONFLICT(project, name) DO UPDATE SET nonce = excluded.nonce, value = excluded.value`, project, name, nonce, sealed)
	return err
}

// Secrets decrypts the named secrets of a project. Missing names are reported as an error.
func (s *Store) Secrets(project string, names []string) (map[string]string, error) {
	g, err := s.aead()
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, n := range names {
		var nonce, sealed []byte
		err := s.db.QueryRow(`SELECT nonce, value FROM secrets WHERE project = ? AND name = ?`, project, n).Scan(&nonce, &sealed)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("secret " + n + " is not set for project " + project)
		}
		if err != nil {
			return nil, err
		}
		plain, err := g.Open(nil, nonce, sealed, []byte(project+"/"+n))
		if err != nil {
			return nil, errors.New("secret " + n + " cannot be decrypted")
		}
		out[n] = string(plain)
	}
	return out, nil
}

// PutToolbox records a toolbox image version stored as a blob.
func (s *Store) PutToolbox(t api.ToolboxRef) error {
	_, err := s.db.Exec(`INSERT INTO toolboxes(name, version, arch, blob, created) VALUES(?,?,?,?,?)
		ON CONFLICT(name, version, arch) DO UPDATE SET blob = excluded.blob, created = excluded.created`,
		t.Name, t.Version, t.Arch, t.Blob, ms(s.Now()))
	if err == nil {
		s.lacking.found(t.Name)
	}
	return err
}

// CurrentToolbox returns the newest version of a toolbox for an architecture.
func (s *Store) CurrentToolbox(name, arch string) (api.ToolboxRef, error) {
	t := api.ToolboxRef{Name: name, Arch: arch}
	err := s.db.QueryRow(`SELECT version, blob FROM toolboxes WHERE name = ? AND arch = ? ORDER BY created DESC, version DESC LIMIT 1`, name, arch).Scan(&t.Version, &t.Blob)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	return t, err
}

// Toolboxes returns the current version of every toolbox and architecture.
func (s *Store) Toolboxes() ([]api.ToolboxRef, error) {
	rows, err := s.db.Query(`SELECT t.name, t.version, t.arch, t.blob FROM toolboxes t
		WHERE t.created = (SELECT MAX(created) FROM toolboxes u WHERE u.name = t.name AND u.arch = t.arch)
		ORDER BY t.name, t.arch`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.ToolboxRef
	for rows.Next() {
		var t api.ToolboxRef
		if err := rows.Scan(&t.Name, &t.Version, &t.Arch, &t.Blob); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ReferencedBlobs lists blobs still needed: current toolboxes and blobs of jobs that are active or
// finished less than keepFor ago (snapshots are only needed while a job can still run).
func (s *Store) ReferencedBlobs(snapshotKeepMS, resultKeepMS int64) (map[string]bool, error) {
	keep := map[string]bool{}
	now := ms(s.Now())
	tbs, err := s.Toolboxes()
	if err != nil {
		return nil, err
	}
	for _, t := range tbs {
		keep[t.Blob] = true
	}
	rows, err := s.db.Query(`SELECT snapshot_blob, result_blob, state, finished FROM jobs
		WHERE state IN ('queued','assigned','running') OR finished > ?`, now-max(snapshotKeepMS, resultKeepMS))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var snap, result, state string
		var finished int64
		if err := rows.Scan(&snap, &result, &state, &finished); err != nil {
			return nil, err
		}
		active := !api.JobState(state).Terminal()
		if snap != "" && (active || finished > now-snapshotKeepMS) {
			keep[snap] = true
		}
		if result != "" && (active || finished > now-resultKeepMS) {
			keep[result] = true
		}
	}
	return keep, rows.Err()
}

// surfaceKeep is how many attack surface checks are kept.
const surfaceKeep = 50

// SaveSurface stores a finished attack surface check and drops the oldest beyond surfaceKeep.
func (s *Store) SaveSurface(r api.SurfaceReport) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`INSERT OR REPLACE INTO surface (checked, report) VALUES (?, ?)`, ms(r.Checked), string(b)); err != nil {
		return err
	}
	_, err = s.db.Exec(`DELETE FROM surface WHERE checked NOT IN (SELECT checked FROM surface ORDER BY checked DESC LIMIT ?)`, surfaceKeep)
	return err
}

// LastSurface returns the newest stored check.
func (s *Store) LastSurface() (api.SurfaceReport, bool, error) {
	var b string
	err := s.db.QueryRow(`SELECT report FROM surface ORDER BY checked DESC LIMIT 1`).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return api.SurfaceReport{}, false, nil
	}
	if err != nil {
		return api.SurfaceReport{}, false, err
	}
	var r api.SurfaceReport
	return r, true, json.Unmarshal([]byte(b), &r)
}
