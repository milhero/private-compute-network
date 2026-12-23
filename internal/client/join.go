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
	"github.com/milhero/private-compute-network/internal/lan"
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
func Join(ctx context.Context, hub string, code join.Code, req api.JoinRequest, show func(number string, roles []api.Role)) (api.EnrollResponse, error) {
	ca, err := firstContact(ctx, hub)
	if err != nil {
		return api.EnrollResponse{}, err
	}
	// Whoever it was: from now on only the same one. If that is not the hub that made the invitation,
	// the proofs do not fit, because they contain the CA.
	cfg, err := pki.EnrollTLS(ca)
	if err != nil {
		return api.EnrollResponse{}, err
	}
	c, err := newClient(hub, cfg)
	if err != nil {
		return api.EnrollResponse{}, err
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
			return api.EnrollResponse{}, err
		case !join.Equal(resp.Proof, join.HubProof(key, ca, req, resp.Nonce)), !join.ValidNonce(resp.Nonce), hubNonce != "" && resp.Nonce != hubNonce:
			return api.EnrollResponse{}, ErrNotYourHub
		case hubNonce == "":
			// The hub's part of the number is fixed, so this device may show its own.
			hubNonce, req.Nonce = resp.Nonce, nonce
			req.Proof = join.DeviceProof(key, ca, req)
			continue
		case resp.State == api.InvitationRefused:
			return api.EnrollResponse{}, ErrJoinRefused
		case resp.State == api.InvitationConfirmed:
			if fp, err := pki.Fingerprint([]byte(resp.CAPEM)); err != nil || fp != ca {
				return api.EnrollResponse{}, ErrNotYourHub
			}
			return resp.EnrollResponse, nil
		case !shown:
			shown = true
			show(join.Number(key, ca, req, hubNonce), resp.Roles)
		}
		select {
		case <-ctx.Done():
			return api.EnrollResponse{}, ctx.Err()
		case <-time.After(joinEvery):
		}
	}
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
	addr := net.JoinHostPort(host, port)
	var conn net.Conn
	if lan.IsHubName(host) {
		conn, err = c.dialByName(ctx, host, addr)
	} else {
		conn, err = c.handshake(ctx, host, addr)
	}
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

// RemoveDevice ends a device's certificates.
func (c *Client) RemoveDevice(ctx context.Context, name string) error {
	return c.call(ctx, http.MethodDelete, "/v1/devices/"+url.PathEscape(name), nil, nil)
}
