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
	// Sender is the name under which the same computer sends jobs, when that is an identity of its own.
	Sender string
}

// CreateCode creates a one-time join code. Only its hash is stored.
func (s *Store) CreateCode(name string, g Grant, ttl time.Duration) (string, error) {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	raw := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
	code := raw[0:4] + "-" + raw[4:8] + "-" + raw[8:12] + "-" + raw[12:16]
	_, err := s.db.Exec(`INSERT INTO codes(hash, name, roles, projects, tags, sender, expires) VALUES(?,?,?,?,?,?,?)`,
		hashCode(code), name, joinList(g.Roles), joinList(g.Projects), joinList(g.Tags), g.Sender, ms(s.Now().Add(ttl)))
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
	var codeName, roles, projects, tags, sender string
	var expires int64
	var used bool
	err = tx.QueryRow(`SELECT name, roles, projects, tags, sender, expires, used FROM codes WHERE hash = ?`, hashCode(code)).
		Scan(&codeName, &roles, &projects, &tags, &sender, &expires, &used)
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
	g := Grant{Roles: splitList[api.Role](roles), Projects: splitList[string](projects), Tags: splitList[string](tags), Sender: sender}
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
	if _, err := tx.Exec(`INSERT INTO devices(name, roles, projects, fixed_tags, tags, sender, created) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(name) DO UPDATE SET roles = excluded.roles, projects = excluded.projects,
		fixed_tags = excluded.fixed_tags, tags = excluded.tags, revoked = 0,
		sender = CASE WHEN excluded.sender = '' AND devices.revoked = 0 THEN devices.sender ELSE excluded.sender END`,
		name, joinList(g.Roles), joinList(g.Projects), joinList(g.Tags), joinList(g.Tags), g.Sender, ms(s.Now())); err != nil {
		return err
	}
	if err := endIdentity(tx, name); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// The device is enrolled and its join code used up; a color is only decoration and Open
	// assigns missing ones again, so a failure here must not fail the enrollment.
	_ = s.assignColors()
	return nil
}

// assignColors gives every device that runs jobs and has no color one, in the order they joined:
// the first palette color no device has, or once all are taken the least used, earliest on a tie.
func (s *Store) assignColors() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	used := map[string]int{}
	var todo []string
	rows, err := tx.Query(`SELECT name, roles, color FROM devices WHERE revoked = 0 ORDER BY created, name`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var name, roles, color string
		if err := rows.Scan(&name, &roles, &color); err != nil {
			rows.Close()
			return err
		}
		switch {
		case color != "":
			used[color]++
		case slices.Contains(splitList[api.Role](roles), api.RoleAgent):
			todo = append(todo, name)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, name := range todo {
		c := leastUsed(used)
		used[c]++
		if _, err := tx.Exec(`UPDATE devices SET color = ? WHERE name = ?`, c, name); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func leastUsed(used map[string]int) string {
	best := api.DeviceColors[0]
	for _, c := range api.DeviceColors[1:] {
		if used[c] < used[best] {
			best = c
		}
	}
	return best
}

// SetColor changes the color the apps show for a device.
func (s *Store) SetColor(name, color string) error {
	if !api.ValidColor(color) {
		return errors.New("unknown color " + color)
	}
	res, err := s.db.Exec(`UPDATE devices SET color = ? WHERE name = ? AND revoked = 0`, color, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeviceRoles returns the roles the hub holds for a device that is not revoked.
func (s *Store) DeviceRoles(name string) ([]api.Role, error) {
	var roles string
	err := s.db.QueryRow(`SELECT roles FROM devices WHERE name = ? AND revoked = 0`, name).Scan(&roles)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return splitList[api.Role](roles), nil
}

// GrantRole adds a role to a device. Its certificate carries the role from its next renewal on.
func (s *Store) GrantRole(name string, role api.Role) error {
	roles, err := s.DeviceRoles(name)
	if err != nil {
		return err
	}
	if slices.Contains(roles, role) {
		return nil
	}
	if _, err = s.db.Exec(`UPDATE devices SET roles = ? WHERE name = ?`, joinList(append(roles, role)), name); err != nil {
		return err
	}
	return s.assignColors()
}

// RecordCert remembers an issued certificate so it can be revoked.
func (s *Store) RecordCert(device, serial string, notAfter time.Time) error {
	_, err := s.db.Exec(`INSERT INTO certs(serial, device, not_after) VALUES(?,?,?)`, serial, device, ms(notAfter))
	return err
}

// RemoveRole takes a role away. That counts at once, whatever the device's certificate says.
func (s *Store) RemoveRole(name string, role api.Role) error {
	roles, err := s.DeviceRoles(name)
	if err != nil {
		return err
	}
	left := slices.DeleteFunc(roles, func(r api.Role) bool { return r == role })
	if len(left) == 0 {
		return errors.New("this is the only role of the device; revoke the device instead")
	}
	_, err = s.db.Exec(`UPDATE devices SET roles = ? WHERE name = ?`, joinList(left), name)
	return err
}

// CertRoles returns what the hub lets the device do that a certificate was issued to, and
// ErrNotFound when the certificate is unknown or revoked.
func (s *Store) CertRoles(serial string) ([]api.Role, error) {
	var roles string
	err := s.db.QueryRow(`SELECT d.roles FROM certs c JOIN devices d ON d.name = c.device WHERE c.serial = ? AND c.revoked = 0 AND d.revoked = 0`, serial).Scan(&roles)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return splitList[api.Role](roles), err
}

// Identities returns the names of the computer that a device is: its own, and the one it sends jobs with
// or the one of its agent, when it has two.
func (s *Store) Identities(name string) ([]string, error) {
	rows, err := s.db.Query(`SELECT name FROM devices WHERE revoked = 0 AND (name = ?1 OR sender = ?1
		OR name = (SELECT sender FROM devices WHERE name = ?1 AND revoked = 0)) ORDER BY name != ?1`, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(names) == 0 || names[0] != name {
		return nil, ErrNotFound
	}
	return names, nil
}

// Revoke takes a computer out of the network, with all its identities, and returns their names.
func (s *Store) Revoke(name string) ([]string, error) {
	names, err := s.Identities(name)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for _, n := range names {
		if _, err := tx.Exec(`UPDATE devices SET revoked = 1 WHERE name = ?`, n); err != nil {
			return nil, err
		}
		if err := endIdentity(tx, n); err != nil {
			return nil, err
		}
	}
	return names, tx.Commit()
}

// endIdentity revokes the certificates issued to a name, and the codes and the invitation it could get
// another one with. What the device computed is no longer reused either, since it may
// have been removed because nobody trusts it any more.
func endIdentity(tx *sql.Tx, name string) error {
	if _, err := tx.Exec(`UPDATE certs SET revoked = 1 WHERE device = ?`, name); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE jobs SET spec_key = '' WHERE device = ? AND spec_key != ''`, name); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM codes WHERE name = ? AND used = 0`, name); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM invitations WHERE device = ? AND state = ?`, name, string(api.InvitationConfirmed))
	return err
}

// ApplyHeartbeat stores an agent's reported state.
func (s *Store) ApplyHeartbeat(name string, hb api.Heartbeat) error {
	limits, _ := json.Marshal(hb.Limits)
	load, _ := json.Marshal(hb.Load)
	// An agent from before reason codes sends only the text.
	r := hb.BlockedReason
	if r == nil && hb.Blocked != "" {
		r = api.ReasonOther(hb.Blocked)
	}
	// What the device itself reports goes first; the check still sees every heartbeat.
	if busy := s.overload.check(name, s.Now(), s.BusyPercent, hb); r == nil {
		r = busy
	}
	// Older apps and Home Assistant read only the text.
	if r != nil && hb.Blocked == "" {
		hb.Blocked = r.Text()
	}
	reason := ""
	if r != nil {
		b, _ := json.Marshal(r)
		reason = string(b)
	}
	// Tags fixed at enrollment stay, whatever the device reports.
	reported := strings.Join(hb.Tags, ",")
	now := ms(s.Now())
	_, err := s.db.Exec(`UPDATE devices SET os=?, arch=?, runtime=?, version=?, features=?,
		tags = CASE WHEN fixed_tags = '' THEN ? WHEN ? = '' THEN fixed_tags ELSE fixed_tags || ',' || ? END,
		isolated=?, blocked=?, blocked_reason=?, limits=?, load=?, last_seen=?,
		score = CASE WHEN ? > 0 THEN ? ELSE score END,
		wake_boot = CASE WHEN wake_pending = 1 AND ? - wake_last BETWEEN 1 AND ? THEN ? - wake_last ELSE wake_boot END,
		wake_pending = 0,
		busy_at = CASE WHEN ? THEN ? ELSE busy_at END,
		wake_by_hub = CASE WHEN ? THEN 0 ELSE wake_by_hub END,
		wake_shutdown = CASE WHEN ? OR ? THEN 0 ELSE wake_shutdown END
		WHERE name=?`,
		hb.OS, hb.Arch, hb.Runtime, hb.Version, strings.Join(hb.Features, ","), reported, reported, reported, hb.Isolated, hb.Blocked, reason, string(limits), string(load), now,
		hb.Score, hb.Score,
		now, MaxBoot.Milliseconds(), now,
		len(hb.Running) > 0, now,
		hb.InUse, hb.InUse, len(hb.Running) > 0, name)
	if err != nil {
		return err
	}
	for id, u := range hb.Load.Jobs {
		if _, err := s.db.Exec(`UPDATE jobs SET peak_memory = ? WHERE id = ? AND device = ? AND peak_memory < ?`, u.Memory, id, name, u.Memory); err != nil {
			return err
		}
	}
	return s.Measure(name, hb.Load)
}

// MaxBoot is the longest start that still counts as a measured boot time; a device that shows up
// later was not started by the wake signal.
const MaxBoot = 15 * time.Minute

// WakeTarget is where a magic packet for a device goes.
type WakeTarget struct {
	MAC       string
	Broadcast string
}

// SetWake changes how a device is woken. An empty MAC turns waking off.
func (s *Store) SetWake(name string, w api.WakeSettings) error {
	sets, args := []string{}, []any{}
	if w.MAC != nil {
		sets, args = append(sets, "wake_mac = ?"), append(args, *w.MAC)
		if *w.MAC == "" {
			sets = append(sets, "wake_auto = 0", "wake_by_hub = 0", "wake_shutdown = 0", "wake_pending = 0")
		}
	}
	if w.Broadcast != nil {
		sets, args = append(sets, "wake_broadcast = ?"), append(args, *w.Broadcast)
	}
	if w.Auto != nil {
		sets, args = append(sets, "wake_auto = ?"), append(args, *w.Auto)
	}
	if w.PauseFor != nil {
		var until int64
		if d := w.PauseFor.D(); d > 0 {
			until = ms(s.Now().Add(d))
		}
		sets, args = append(sets, "wake_paused_until = ?"), append(args, until)
	}
	if w.IdleOff != nil {
		sets, args = append(sets, "wake_idle_off = ?"), append(args, w.IdleOff.D().Milliseconds())
	}
	if len(sets) == 0 {
		_, err := s.Device(name)
		return err
	}
	res, err := s.db.Exec(`UPDATE devices SET `+strings.Join(sets, ", ")+` WHERE name = ? AND revoked = 0`, append(args, name)...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// WakeTarget returns where to send the magic packet; ok is false when waking is off.
func (s *Store) WakeTarget(name string) (WakeTarget, bool, error) {
	var t WakeTarget
	err := s.db.QueryRow(`SELECT wake_mac, wake_broadcast FROM devices WHERE name = ? AND revoked = 0`, name).Scan(&t.MAC, &t.Broadcast)
	if errors.Is(err, sql.ErrNoRows) {
		return t, false, ErrNotFound
	}
	return t, err == nil && t.MAC != "", err
}

// MarkWoken records that the hub sent a wake signal; the device then counts as woken by the hub
// until it shuts down or its user takes it over.
func (s *Store) MarkWoken(name string) error {
	_, err := s.db.Exec(`UPDATE devices SET wake_last = ?, wake_pending = 1, wake_by_hub = 1, wake_shutdown = 0 WHERE name = ?`, ms(s.Now()), name)
	return err
}

// AskShutdown flags a device woken by the hub to power off with its next heartbeat. A device that
// runs a job again or is used by someone loses the flag.
func (s *Store) AskShutdown(name string) error {
	_, err := s.db.Exec(`UPDATE devices SET wake_shutdown = ? WHERE name = ? AND wake_by_hub = 1`, ms(s.Now()), name)
	return err
}

// ClearWoken forgets that the hub woke a device, after it went off or its user took over.
func (s *Store) ClearWoken(name string) error {
	_, err := s.db.Exec(`UPDATE devices SET wake_by_hub = 0, wake_shutdown = 0 WHERE name = ?`, name)
	return err
}

// ShutdownAsked reports whether the next heartbeat response tells the device to power off.
func (s *Store) ShutdownAsked(name string) bool {
	var v int64
	s.db.QueryRow(`SELECT wake_shutdown FROM devices WHERE name = ?`, name).Scan(&v)
	return v > 0
}

// SetPause sets a device's pause mode. While an extension lasts, a pause after the job waits for its end;
// a pause now ends it.
func (s *Store) SetPause(name string, mode api.PauseMode) error {
	return s.changeDevice(`UPDATE devices SET paused = ?, extension_until = CASE WHEN ? THEN 0 ELSE extension_until END WHERE name = ? AND revoked = 0`,
		string(mode), mode == api.PauseNow, name)
}

// SetExtension lets a device compute until a time whatever pauses it meanwhile. A zero time ends that,
// and the pause that waited takes effect. A device that was paused at once comes back paused after its job:
// what it started meanwhile may finish.
func (s *Store) SetExtension(name string, until time.Time, by string) error {
	if until.IsZero() {
		return s.changeDevice(`UPDATE devices SET extension_until = 0, extension_by = '' WHERE name = ? AND revoked = 0`, name)
	}
	return s.changeDevice(`UPDATE devices SET extension_until = ?, extension_by = ?, paused = CASE paused WHEN ? THEN ? ELSE paused END WHERE name = ? AND revoked = 0`,
		ms(until), by, string(api.PauseNow), string(api.PauseAfterJob), name)
}

func (s *Store) changeDevice(query string, args ...any) error {
	res, err := s.db.Exec(query, args...)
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
	rows, err := s.db.Query(`SELECT name, roles, projects, tags, os, arch, runtime, version, features, isolated, blocked, blocked_reason, paused, limits, load, last_seen, score, color,
		wake_mac, wake_auto, wake_boot, wake_idle_off, wake_last, wake_by_hub, wake_shutdown, busy_at, wake_paused_until, extension_until, extension_by FROM devices `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.Device
	now := s.Now()
	for rows.Next() {
		var d api.Device
		var roles, projects, tags, features, reason, paused, limits, load string
		var lastSeen int64
		var mac string
		var w api.Wake
		var boot, idleOff, lastWake, shutdownAt, busyAt, pausedUntil, extendedUntil int64
		var extendedBy string
		if err := rows.Scan(&d.Name, &roles, &projects, &tags, &d.OS, &d.Arch, &d.Runtime, &d.Version, &features, &d.Isolated, &d.Blocked, &reason, &paused, &limits, &load, &lastSeen, &d.Score, &d.Color,
			&mac, &w.Auto, &boot, &idleOff, &lastWake, &w.ByHub, &shutdownAt, &busyAt, &pausedUntil, &extendedUntil, &extendedBy); err != nil {
			return nil, err
		}
		if mac != "" {
			w.BootTime, w.IdleOff = api.Duration(time.Duration(boot)*time.Millisecond), api.Duration(time.Duration(idleOff)*time.Millisecond)
			if w.BootTime == 0 {
				w.BootTime = api.Duration(api.DefaultBootTime)
			}
			if w.IdleOff == 0 {
				w.IdleOff = api.Duration(api.DefaultIdleOff)
			}
			w.LastWake, w.BusyAt = fromMS(lastWake), fromMS(busyAt)
			if pausedUntil > ms(now) {
				w.PausedUntil = fromMS(pausedUntil)
			}
			if shutdownAt > 0 {
				w.ShutdownAt = fromMS(shutdownAt)
			}
			d.Wake = &w
		}
		d.Roles = splitList[api.Role](roles)
		d.Projects = splitList[string](projects)
		d.Features, d.LacksToolboxes = splitList[string](features), s.lacking.of(d.Name, now)
		d.Tags = slices.Compact(slices.Sorted(slices.Values(splitList[string](tags))))
		d.Paused = api.PauseMode(paused)
		if extendedUntil > ms(now) {
			// Readers that know no extensions see what counts for them: that the device takes jobs.
			d.Extension = &api.Extension{Until: fromMS(extendedUntil), By: extendedBy, Then: d.Paused}
			d.Paused = api.PauseOff
		}
		if reason != "" {
			d.BlockedReason = new(api.Reason)
			_ = json.Unmarshal([]byte(reason), d.BlockedReason)
		}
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
