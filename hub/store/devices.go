package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// OnlineAfter is how long a device counts as online after its last heartbeat.
const OnlineAfter = 30 * time.Second

// Grant is what a join code gives a device. Projects and Tags are fixed by the hub: a device with
// projects is limited to them, and its tags cannot be dropped by what it reports.
type Grant struct {
	Roles    []api.Role
	Projects []string
	Tags     []string
}

// CreateCode creates a one-time join code. Only its hash is stored.
func (s *Store) CreateCode(name string, g Grant, ttl time.Duration) (string, error) {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	raw := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
	code := raw[0:4] + "-" + raw[4:8] + "-" + raw[8:12] + "-" + raw[12:16]
	_, err := s.db.Exec(`INSERT INTO codes(hash, name, roles, projects, tags, expires) VALUES(?,?,?,?,?,?)`,
		hashCode(code), name, joinList(g.Roles), joinList(g.Projects), joinList(g.Tags), ms(s.Now().Add(ttl)))
	return code, err
}

func hashCode(code string) string {
	norm := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), "-", ""))
	h := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(h[:])
}

// RedeemCode consumes a join code for the device name it was created for and returns its grant.
func (s *Store) RedeemCode(code, name string) (Grant, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Grant{}, err
	}
	defer tx.Rollback()
	var codeName, roles, projects, tags string
	var expires int64
	var used bool
	err = tx.QueryRow(`SELECT name, roles, projects, tags, expires, used FROM codes WHERE hash = ?`, hashCode(code)).
		Scan(&codeName, &roles, &projects, &tags, &expires, &used)
	if errors.Is(err, sql.ErrNoRows) {
		return Grant{}, ErrCodeInvalid
	}
	if err != nil {
		return Grant{}, err
	}
	if used || ms(s.Now()) > expires || codeName != name {
		return Grant{}, ErrCodeInvalid
	}
	if _, err := tx.Exec(`UPDATE codes SET used = 1 WHERE hash = ?`, hashCode(code)); err != nil {
		return Grant{}, err
	}
	// Remove long expired codes while we are here.
	if _, err := tx.Exec(`DELETE FROM codes WHERE expires < ?`, ms(s.Now().Add(-24*time.Hour))); err != nil {
		return Grant{}, err
	}
	g := Grant{Roles: splitList[api.Role](roles), Projects: splitList[string](projects), Tags: splitList[string](tags)}
	return g, tx.Commit()
}

// RegisterDevice creates or re-enables a device with the given roles and no restrictions.
func (s *Store) RegisterDevice(name string, roles []api.Role) error {
	return s.Enroll(name, Grant{Roles: roles})
}

// Enroll creates or re-enables a device with a grant. Certificates issued to an earlier device of
// the same name stop working, so a lost machine cannot keep renewing its own.
func (s *Store) Enroll(name string, g Grant) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO devices(name, roles, projects, fixed_tags, tags, created) VALUES(?,?,?,?,?,?)
		ON CONFLICT(name) DO UPDATE SET roles = excluded.roles, projects = excluded.projects,
		fixed_tags = excluded.fixed_tags, tags = excluded.tags, revoked = 0`,
		name, joinList(g.Roles), joinList(g.Projects), joinList(g.Tags), joinList(g.Tags), ms(s.Now())); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE certs SET revoked = 1 WHERE device = ?`, name); err != nil {
		return err
	}
	return tx.Commit()
}

// RecordCert remembers an issued certificate so it can be revoked.
func (s *Store) RecordCert(device, serial string, notAfter time.Time) error {
	_, err := s.db.Exec(`INSERT INTO certs(serial, device, not_after) VALUES(?,?,?)`, serial, device, ms(notAfter))
	return err
}

// CertRevoked reports whether a certificate serial is unknown or revoked.
func (s *Store) CertRevoked(serial string) bool {
	var revoked bool
	err := s.db.QueryRow(`SELECT c.revoked OR d.revoked FROM certs c JOIN devices d ON d.name = c.device WHERE c.serial = ?`, serial).Scan(&revoked)
	return err != nil || revoked
}

// Revoke disables a device and all its certificates.
func (s *Store) Revoke(name string) error {
	res, err := s.db.Exec(`UPDATE devices SET revoked = 1 WHERE name = ?`, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, err = s.db.Exec(`UPDATE certs SET revoked = 1 WHERE device = ?`, name)
	return err
}

// ApplyHeartbeat stores an agent's reported state.
func (s *Store) ApplyHeartbeat(name string, hb api.Heartbeat) error {
	limits, _ := json.Marshal(hb.Limits)
	load, _ := json.Marshal(hb.Load)
	// Tags fixed at enrollment stay, whatever the device reports.
	reported := strings.Join(hb.Tags, ",")
	_, err := s.db.Exec(`UPDATE devices SET os=?, arch=?, runtime=?, version=?,
		tags = CASE WHEN fixed_tags = '' THEN ? WHEN ? = '' THEN fixed_tags ELSE fixed_tags || ',' || ? END,
		isolated=?, blocked=?, limits=?, load=?, last_seen=?,
		score = CASE WHEN ? > 0 THEN ? ELSE score END WHERE name=?`,
		hb.OS, hb.Arch, hb.Runtime, hb.Version, reported, reported, reported, hb.Isolated, hb.Blocked, string(limits), string(load), ms(s.Now()),
		hb.Score, hb.Score, name)
	return err
}

// SetPause sets a device's pause mode.
func (s *Store) SetPause(name string, mode api.PauseMode) error {
	res, err := s.db.Exec(`UPDATE devices SET paused = ? WHERE name = ? AND revoked = 0`, string(mode), name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Device returns one device.
func (s *Store) Device(name string) (api.Device, error) {
	devs, err := s.devices(`WHERE name = ? AND revoked = 0`, name)
	if err != nil {
		return api.Device{}, err
	}
	if len(devs) == 0 {
		return api.Device{}, ErrNotFound
	}
	return devs[0], nil
}

// Devices returns all active devices with online state and running jobs.
func (s *Store) Devices() ([]api.Device, error) {
	return s.devices(`WHERE revoked = 0 ORDER BY name`)
}

func (s *Store) devices(where string, args ...any) ([]api.Device, error) {
	rows, err := s.db.Query(`SELECT name, roles, projects, tags, os, arch, runtime, version, isolated, blocked, paused, limits, load, last_seen, score FROM devices `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.Device
	now := s.Now()
	for rows.Next() {
		var d api.Device
		var roles, projects, tags, paused, limits, load string
		var lastSeen int64
		if err := rows.Scan(&d.Name, &roles, &projects, &tags, &d.OS, &d.Arch, &d.Runtime, &d.Version, &d.Isolated, &d.Blocked, &paused, &limits, &load, &lastSeen, &d.Score); err != nil {
			return nil, err
		}
		d.Roles = splitList[api.Role](roles)
		d.Projects = splitList[string](projects)
		d.Tags = slices.Compact(slices.Sorted(slices.Values(splitList[string](tags))))
		d.Paused = api.PauseMode(paused)
		_ = json.Unmarshal([]byte(limits), &d.Limits)
		_ = json.Unmarshal([]byte(load), &d.Load)
		d.LastSeen = fromMS(lastSeen)
		d.Online = lastSeen > 0 && now.Sub(d.LastSeen) < OnlineAfter
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		running, err := s.activeJobIDs(out[i].Name)
		if err != nil {
			return nil, err
		}
		out[i].Running = running
	}
	return out, nil
}

func (s *Store) activeJobIDs(device string) ([]string, error) {
	rows, err := s.db.Query(`SELECT id FROM jobs WHERE device = ? AND state IN ('assigned','running') ORDER BY created`, device)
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
