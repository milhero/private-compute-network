package client

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/join"
	"github.com/milhero/private-compute-network/internal/pki"
)

// joinEvery is how often a new device asks whether it has been let in; tests shorten it.
var joinEvery = 2 * time.Second

// Errors of Join.
var (
	ErrNotYourHub  = errors.New("the hub that answered does not know this code")
	ErrJoinRefused = errors.New("too many wrong numbers were typed; make a new invitation")
)

// Join answers an invitation at hub and waits until somebody has confirmed it. show gets the number
// to type where the invitation was made, once the hub has proved that it knows the code.
func Join(ctx context.Context, hub string, code join.Code, req api.JoinRequest, show func(number string, roles []api.Role)) (api.JoinResponse, error) {
	c, ca, err := stranger(ctx, hub)
	if err != nil {
		return api.JoinResponse{}, err
	}
	key, nonce := code.Key(), join.NewNonce()
	req.ID, req.Commitment, req.Nonce = code.ID(), join.Commitment(nonce), ""
	req.Proof = join.DeviceProof(key, ca, req)
	hubNonce, shown := "", false
	for {
		var resp api.JoinResponse
		err := c.call(ctx, http.MethodPost, "/v1/join", req, &resp)
		switch {
		case err != nil && shown && ctx.Err() == nil && IsUnreachable(err):
			// The hub or the network is away for a moment.
		case err != nil:
			return api.JoinResponse{}, err
		case !join.Equal(resp.Proof, join.HubProof(key, ca, req, resp.Nonce)), !join.ValidNonce(resp.Nonce), hubNonce != "" && resp.Nonce != hubNonce:
			return api.JoinResponse{}, ErrNotYourHub
		case hubNonce == "":
			// The hub's part of the number is fixed, so this device may show its own.
			hubNonce, req.Nonce = resp.Nonce, nonce
			req.Proof = join.DeviceProof(key, ca, req)
			continue
		case resp.State == api.InvitationRefused:
			return api.JoinResponse{}, ErrJoinRefused
		case resp.State == api.InvitationConfirmed:
			if fp, err := pki.Fingerprint([]byte(resp.CAPEM)); err != nil || fp != ca {
				return api.JoinResponse{}, ErrNotYourHub
			}
			return resp, nil
		case !shown:
			shown = true
			show(join.Number(key, ca, req, hubNonce), resp.Roles)
		}
		select {
		case <-ctx.Done():
			return api.JoinResponse{}, ctx.Err()
		case <-time.After(joinEvery):
		}
	}
}

// Look asks the hub what the invitation with this code allows, without answering it.
func Look(ctx context.Context, hub string, code join.Code) ([]api.Role, error) {
	c, ca, err := stranger(ctx, hub)
	if err != nil {
		return nil, err
	}
	req := api.JoinRequest{ID: code.ID(), Look: true}
	req.Proof = join.DeviceProof(code.Key(), ca, req)
	var resp api.JoinResponse
	if err := c.call(ctx, http.MethodPost, "/v1/join", req, &resp); err != nil {
		return nil, err
	}
	if !join.Equal(resp.Proof, join.HubProof(code.Key(), ca, req, "")) {
		return nil, ErrNotYourHub
	}
	return resp.Roles, nil
}

// stranger connects to a hub of which only the address is known. Whoever answers first: from then on
// only the same one. If that is not the hub that made the invitation, the proofs do not fit, because
// they contain the CA.
func stranger(ctx context.Context, hub string) (c *Client, ca string, err error) {
	if ca, err = firstContact(ctx, hub); err != nil {
		return nil, "", err
	}
	cfg, err := pki.EnrollTLS(ca)
	if err != nil {
		return nil, "", err
	}
	c, err = newClient(hub, cfg)
	return c, ca, err
}

// firstContact returns the fingerprint of the CA that hub presents.
func firstContact(ctx context.Context, hub string) (string, error) {
	c, err := newClient(hub, pki.FirstContactTLS())
	if err != nil {
		return "", err
	}
	host, port := c.base.Hostname(), c.base.Port()
	if port == "" {
		port = "443"
	}
	conn, err := c.dial(ctx, net.JoinHostPort(host, port))
	if err != nil {
		return "", err
	}
	defer conn.Close()
	return pki.PresentedCA(conn.(*tls.Conn).ConnectionState())
}

// Invite makes an invitation for a new device.
func (c *Client) Invite(ctx context.Context, req api.InvitationRequest) (inv api.Invitation, err error) {
	return inv, c.call(ctx, http.MethodPost, "/v1/invitations", req, &inv)
}

// Invitations returns the invitations that have not expired.
func (c *Client) Invitations(ctx context.Context) (list []api.Invitation, err error) {
	return list, c.call(ctx, http.MethodGet, "/v1/invitations", nil, &list)
}

func (c *Client) Invitation(ctx context.Context, id string) (inv api.Invitation, err error) {
	return inv, c.call(ctx, http.MethodGet, "/v1/invitations/"+url.PathEscape(id), nil, &inv)
}

// ConfirmInvitation lets the device in that shows number.
func (c *Client) ConfirmInvitation(ctx context.Context, id, number string) (inv api.Invitation, err error) {
	return inv, c.call(ctx, http.MethodPost, "/v1/invitations/"+url.PathEscape(id)+"/confirm", api.ConfirmRequest{Number: number}, &inv)
}

func (c *Client) WithdrawInvitation(ctx context.Context, id string) error {
	return c.call(ctx, http.MethodDelete, "/v1/invitations/"+url.PathEscape(id), nil, nil)
}

// RemoveDevice ends a device's certificates, and those of the other identity of the same computer. It
// returns the names that are gone.
func (c *Client) RemoveDevice(ctx context.Context, name string) ([]string, error) {
	var removed api.Removed
	err := c.call(ctx, http.MethodDelete, "/v1/devices/"+url.PathEscape(name), nil, &removed)
	return removed.Names, err
}
