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
	rows, err := s.db.Query(`SELECT id, key, roles, projects, tags, created_by, expires, state, device, system, csr, commitment, nonce, number, tries,
		EXISTS(SELECT 1 FROM devices d WHERE d.name = device AND d.revoked = 1)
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
			&inv.Commitment, &inv.Nonce, &inv.Number, &tries, &inv.Replaces); err != nil {
			return nil, err
		}
		inv.Roles, inv.Projects, inv.Tags = splitList[api.Role](roles), splitList[string](projects), splitList[string](tags)
		inv.State, inv.Expires, inv.TriesLeft = api.InvitationState(state), fromMS(expires), max(0, maxTries-tries)
		out = append(out, inv)
	}
	return out, rows.Err()
}

// AnswerInvitation keeps an invitation for the first device that knows the code. The same device may
// ask again; the invitation is used up for any other. nonce is the hub's part of the number.
func (s *Store) AnswerInvitation(id string, r api.JoinRequest, nonce string) (Invitation, error) {
	inv, err := s.Invitation(id)
	if err != nil {
		return inv, err
	}
	if inv.CSRPEM == "" {
		if err := s.nameFree(r.Name); err != nil {
			return inv, err
		}
		if _, err := s.db.Exec(`UPDATE invitations SET device = ?, system = ?, csr = ?, commitment = ?, nonce = ? WHERE id = ? AND csr = ''`,
			r.Name, r.System, r.CSRPEM, r.Commitment, nonce, id); err != nil {
			return inv, err
		}
		if inv, err = s.Invitation(id); err != nil {
			return inv, err
		}
	}
	if inv.CSRPEM != r.CSRPEM || inv.Commitment != r.Commitment {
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

func (s *Store) nameFree(name string) error {
	switch _, err := s.DeviceRoles(name); {
	case err == nil:
		return ErrNameTaken
	case errors.Is(err, ErrNotFound):
		return nil
	default:
		return err
	}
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
	if err := s.nameFree(inv.Device); err != nil {
		return inv.Invitation, err
	}
	if err := s.Enroll(inv.Device, Grant{Roles: inv.Roles, Projects: inv.Projects, Tags: inv.Tags}); err != nil {
		return inv.Invitation, err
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
