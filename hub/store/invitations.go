package store

import (
	"crypto/subtle"
	"errors"
	"slices"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// schemaV18 keeps invitations for new devices until they expire. key is derived from the code; the
// code itself is not stored.
const schemaV18 = `
CREATE TABLE invitations (
    id         TEXT PRIMARY KEY,
    key        BLOB NOT NULL,
    roles      TEXT NOT NULL,
    projects   TEXT NOT NULL,
    tags       TEXT NOT NULL,
    created_by TEXT NOT NULL,
    expires    INTEGER NOT NULL,
    state      TEXT NOT NULL,
    device     TEXT NOT NULL DEFAULT '',
    system     TEXT NOT NULL DEFAULT '',
    csr        TEXT NOT NULL DEFAULT '',
    commitment TEXT NOT NULL DEFAULT '',
    nonce      TEXT NOT NULL DEFAULT '',
    number     TEXT NOT NULL DEFAULT '',
    tries      INTEGER NOT NULL DEFAULT 0
);
`

// schemaV21 is for computers with two identities, see api.JoinRequest.Split and Grant.Sender.
const schemaV21 = `
ALTER TABLE invitations ADD COLUMN split INTEGER NOT NULL DEFAULT 0;
ALTER TABLE invitations ADD COLUMN desktop INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN sender TEXT NOT NULL DEFAULT '';
ALTER TABLE codes ADD COLUMN sender TEXT NOT NULL DEFAULT '';
`

// maxTries is how many numbers may be typed for one invitation.
const maxTries = 3

// collectTime is how long a confirmed device has to fetch its certificate.
const collectTime = 5 * time.Minute

// Errors of invitations.
var (
	ErrWrongNumber     = errors.New("that is not the number the device shows")
	ErrNameTaken       = errors.New("another device already has this name")
	ErrAlreadyAnswered = errors.New("another device has already answered this invitation; make a new one")
)

// Invitation is an invitation with what only the hub may know.
type Invitation struct {
	api.Invitation
	Key                               []byte
	CSRPEM, Commitment, Nonce, Number string
	// Split is set when the device sends jobs under a name of its own, Desktop when its agent may do so, too.
	Split, Desktop bool
}

// identities are the names the device gets and what each may do. The one that asks for a certificate
// comes last.
func (inv Invitation) identities() (names []string, grants []Grant) {
	all := Grant{Roles: inv.Roles, Projects: inv.Projects, Tags: inv.Tags}
	if !inv.Split {
		return []string{inv.Device}, []Grant{all}
	}
	runs, sends := all, all
	runs.Sender = api.SenderName(inv.Device)
	if !inv.Desktop {
		runs.Roles = []api.Role{api.RoleAgent}
	}
	sends.Roles = slices.DeleteFunc(slices.Clone(all.Roles), func(r api.Role) bool { return r == api.RoleAgent })
	return []string{inv.Device, runs.Sender}, []Grant{runs, sends}
}

// Sender is the name and the roles the device's certificate is for.
func (inv Invitation) Sender() (name string, roles []api.Role) {
	names, grants := inv.identities()
	return names[len(names)-1], grants[len(grants)-1].Roles
}

// AgentCode makes the code with which the agent of a split device enrolls. Only the last one is good.
func (s *Store) AgentCode(inv Invitation) (string, error) {
	names, grants := inv.identities()
	if _, err := s.db.Exec(`DELETE FROM codes WHERE name = ? AND used = 0`, names[0]); err != nil {
		return "", err
	}
	return s.CreateCode(names[0], grants[0], collectTime)
}

// Invite stores an invitation.
func (s *Store) Invite(id string, key []byte, g Grant, by string, ttl time.Duration) (api.Invitation, error) {
	if _, err := s.db.Exec(`DELETE FROM invitations WHERE expires < ?`, ms(s.Now())); err != nil {
		return api.Invitation{}, err
	}
	if _, err := s.db.Exec(`INSERT INTO invitations(id, key, roles, projects, tags, created_by, expires, state) VALUES(?,?,?,?,?,?,?,?)`,
		id, key, joinList(g.Roles), joinList(g.Projects), joinList(g.Tags), by, ms(s.Now().Add(ttl)), string(api.InvitationOpen)); err != nil {
		return api.Invitation{}, err
	}
	inv, err := s.Invitation(id)
	return inv.Invitation, err
}

// Invitation returns an invitation that has not expired.
func (s *Store) Invitation(id string) (Invitation, error) {
	list, err := s.invitations(`AND id = ?`, id)
	if err != nil {
		return Invitation{}, err
	}
	if len(list) == 0 {
		return Invitation{}, ErrCodeInvalid
	}
	return list[0], nil
}

// Invitations returns the invitations that have not expired, oldest first.
func (s *Store) Invitations() ([]api.Invitation, error) {
	list, err := s.invitations(`ORDER BY expires, id`)
	out := make([]api.Invitation, len(list))
	for i, inv := range list {
		out[i] = inv.Invitation
	}
	return out, err
}

func (s *Store) invitations(where string, args ...any) ([]Invitation, error) {
	rows, err := s.db.Query(`SELECT id, key, roles, projects, tags, created_by, expires, state, device, system, csr, commitment, nonce, number, tries, split, desktop
		FROM invitations WHERE expires >= ? `+where, slices.Concat([]any{ms(s.Now())}, args)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Invitation
	for rows.Next() {
		var inv Invitation
		var roles, projects, tags, state string
		var expires int64
		var tries int
		if err := rows.Scan(&inv.ID, &inv.Key, &roles, &projects, &tags, &inv.CreatedBy, &expires, &state, &inv.Device, &inv.System, &inv.CSRPEM,
			&inv.Commitment, &inv.Nonce, &inv.Number, &tries, &inv.Split, &inv.Desktop); err != nil {
			return nil, err
		}
		inv.Roles, inv.Projects, inv.Tags = splitList[api.Role](roles), splitList[string](projects), splitList[string](tags)
		inv.State, inv.Expires, inv.TriesLeft = api.InvitationState(state), fromMS(expires), max(0, maxTries-tries)
		out = append(out, inv)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for i := range out {
		names, _ := out[i].identities()
		for _, name := range names {
			var removed bool
			if err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM devices WHERE name = ? AND revoked = 1)`, name).Scan(&removed); err != nil {
				return nil, err
			}
			out[i].Replaces = out[i].Replaces || removed
		}
	}
	return out, nil
}

// AnswerInvitation keeps an invitation for the first device that knows the code. The same device may
// ask again; the invitation is used up for any other. nonce is the hub's part of the number.
func (s *Store) AnswerInvitation(id string, r api.JoinRequest, nonce string) (Invitation, error) {
	inv, err := s.Invitation(id)
	if err != nil {
		return inv, err
	}
	if inv.CSRPEM == "" {
		inv.Device, inv.Split, inv.Desktop = r.Name, r.Split, r.Desktop
		if err := s.namesFree(inv); err != nil {
			return inv, err
		}
		if _, err := s.db.Exec(`UPDATE invitations SET device = ?, system = ?, csr = ?, commitment = ?, nonce = ?, split = ?, desktop = ? WHERE id = ? AND csr = ''`,
			r.Name, r.System, r.CSRPEM, r.Commitment, nonce, r.Split, r.Desktop, id); err != nil {
			return inv, err
		}
		if inv, err = s.Invitation(id); err != nil {
			return inv, err
		}
	}
	if inv.CSRPEM != r.CSRPEM || inv.Commitment != r.Commitment || inv.Split != r.Split || inv.Desktop != r.Desktop {
		return inv, ErrAlreadyAnswered
	}
	return inv, nil
}

// ShowNumber notes which number the device shows. From now on it can be confirmed.
func (s *Store) ShowNumber(id, number string) (Invitation, error) {
	if _, err := s.db.Exec(`UPDATE invitations SET state = ?, number = ? WHERE id = ? AND state = ?`,
		string(api.InvitationAnswered), number, id, string(api.InvitationOpen)); err != nil {
		return Invitation{}, err
	}
	return s.Invitation(id)
}

func (s *Store) namesFree(inv Invitation) error {
	names, _ := inv.identities()
	for _, name := range names {
		if _, err := s.DeviceRoles(name); err == nil {
			return ErrNameTaken
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}

// ConfirmInvitation lets the device in that answered, when number is the one it shows. Every call
// uses up a try, and after the last one the invitation is refused.
func (s *Store) ConfirmInvitation(id, number string) (api.Invitation, error) {
	res, err := s.db.Exec(`UPDATE invitations SET tries = tries + 1 WHERE id = ? AND state = ? AND tries < ? AND expires >= ?`,
		id, string(api.InvitationAnswered), maxTries, ms(s.Now()))
	if err != nil {
		return api.Invitation{}, err
	}
	inv, err := s.Invitation(id)
	if err != nil {
		return inv.Invitation, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return inv.Invitation, ErrInvalidState
	}
	if subtle.ConstantTimeCompare([]byte(inv.Number), []byte(number)) != 1 {
		if inv.TriesLeft == 0 {
			_, err = s.db.Exec(`UPDATE invitations SET state = ? WHERE id = ?`, string(api.InvitationRefused), id)
		}
		return inv.Invitation, errors.Join(ErrWrongNumber, err)
	}
	if err := s.namesFree(inv); err != nil {
		return inv.Invitation, err
	}
	names, grants := inv.identities()
	for i, name := range names {
		if err := s.Enroll(name, grants[i]); err != nil {
			return inv.Invitation, err
		}
	}
	if _, err := s.db.Exec(`UPDATE invitations SET state = ?, expires = ? WHERE id = ?`,
		string(api.InvitationConfirmed), ms(s.Now().Add(collectTime)), id); err != nil {
		return inv.Invitation, err
	}
	inv, err = s.Invitation(id)
	return inv.Invitation, err
}

// WithdrawInvitation ends an invitation. A device that was let in stays.
func (s *Store) WithdrawInvitation(id string) error {
	res, err := s.db.Exec(`DELETE FROM invitations WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
