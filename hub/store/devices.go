package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// OnlineAfter is how long a device counts as online after its last heartbeat.
const OnlineAfter = 30 * time.Second

// CreateCode creates a one-time join code. Only its hash is stored.
func (s *Store) CreateCode(name string, roles []api.Role, ttl time.Duration) (string, error) {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	raw := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
	code := raw[0:4] + "-" + raw[4:8] + "-" + raw[8:12] + "-" + raw[12:16]
	_, err := s.db.Exec(`INSERT INTO codes(hash, name, roles, expires) VALUES(?,?,?,?)`,
		hashCode(code), name, joinList(roles), ms(s.Now().Add(ttl)))
	return code, err
}

func hashCode(code string) string {
	norm := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), "-", ""))
	h := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(h[:])
}

// RedeemCode consumes a join code for the device name it was created for and returns its roles.
func (s *Store) RedeemCode(code, name string) ([]api.Role, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var codeName, roles string
	var expires int64
	var used bool
	err = tx.QueryRow(`SELECT name, roles, expires, used FROM codes WHERE hash = ?`, hashCode(code)).Scan(&codeName, &roles, &expires, &used)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCodeInvalid
	}
	if err != nil {
		return nil, err
	}
	if used || ms(s.Now()) > expires || codeName != name {
		return nil, ErrCodeInvalid
	}
	if _, err := tx.Exec(`UPDATE codes SET used = 1 WHERE hash = ?`, hashCode(code)); err != nil {
		return nil, err
	}
	// Remove long expired codes while we are here.
	if _, err := tx.Exec(`DELETE FROM codes WHERE expires < ?`, ms(s.Now().Add(-24*time.Hour))); err != nil {
		return nil, err
	}
	return splitList[api.Role](roles), tx.Commit()
}

// RegisterDevice creates or re-enables a device with the given roles.
func (s *Store) RegisterDevice(name string, roles []api.Role) error {
	_, err := s.db.Exec(`INSERT INTO devices(name, roles, created) VALUES(?,?,?)
		ON CONFLICT(name) DO UPDATE SET roles = excluded.roles, revoked = 0`, name, joinList(roles), ms(s.Now()))
	return err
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
	_, err := s.db.Exec(`UPDATE devices SET os=?, arch=?, runtime=?, version=?, tags=?, isolated=?, blocked=?, limits=?, load=?, last_seen=?,
		score = CASE WHEN ? > 0 THEN ? ELSE score END WHERE name=?`,
		hb.OS, hb.Arch, hb.Runtime, hb.Version, strings.Join(hb.Tags, ","), hb.Isolated, hb.Blocked, string(limits), string(load), ms(s.Now()),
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
	rows, err := s.db.Query(`SELECT name, roles, tags, os, arch, runtime, version, isolated, blocked, paused, limits, load, last_seen, score FROM devices `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.Device
	now := s.Now()
	for rows.Next() {
		var d api.Device
		var roles, tags, paused, limits, load string
		var lastSeen int64
		if err := rows.Scan(&d.Name, &roles, &tags, &d.OS, &d.Arch, &d.Runtime, &d.Version, &d.Isolated, &d.Blocked, &paused, &limits, &load, &lastSeen, &d.Score); err != nil {
			return nil, err
		}
		d.Roles = splitList[api.Role](roles)
		d.Tags = splitList[string](tags)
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
