package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/pki"
)

const (
	// renewRetry is how long to leave the hub alone after a try, also one of another pcn process.
	renewRetry   = time.Hour
	renewTimeout = 5 * time.Second
)

// connect opens the hub with this device's certificate. An agent renews its own; that of a device
// that only sends jobs has nobody but the commands somebody runs.
func (a *App) connect(id config.Identity) (*client.Client, error) {
	if err := id.Expired(); err != nil {
		return nil, err
	}
	c, err := client.New(id)
	if err != nil {
		// Another pcn process may be replacing key and certificate right now.
		time.Sleep(200 * time.Millisecond)
		if c, err = client.New(id); err != nil {
			return nil, err
		}
	}
	if id.Role != "client" || !renewalDue(id) || !claimRenewal(id) {
		return c, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), renewTimeout)
	defer cancel()
	// The old certificate works for weeks after the first try, so a failure can wait for the next.
	_ = renew(ctx, id, c)
	return c, nil
}

func renewalDue(id config.Identity) bool {
	b, err := os.ReadFile(id.CertPath())
	if err != nil {
		return false
	}
	cert, err := pki.ParseCert(b)
	return err == nil && pki.NeedsRenewal(cert, time.Now())
}

// claimRenewal makes sure that one process renews, and not at every command while the hub is away.
func claimRenewal(id config.Identity) bool {
	path := filepath.Join(id.Dir, id.Role+".renew")
	if fi, err := os.Stat(path); err == nil && time.Since(fi.ModTime()) > renewRetry {
		os.Remove(path)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	return f.Close() == nil
}

// renew replaces the certificate, with the roles the hub has for this device now.
func renew(ctx context.Context, id config.Identity, c *client.Client) error {
	keyPEM, csrPEM, err := pki.NewKeyAndCSR(id.Name)
	if err != nil {
		return err
	}
	resp, err := c.Renew(ctx, csrPEM)
	if err != nil {
		return err
	}
	if err := id.SaveEnrollment(keyPEM, resp); err != nil {
		return err
	}
	return c.SetCertificate([]byte(resp.CertPEM), keyPEM)
}

// adminClient connects to the hub as a device that may manage others. The right may be newer than
// this device's certificate, so that is renewed before giving up.
func (a *App) adminClient(ctx context.Context) (*client.Client, error) {
	id, err := a.identity()
	if err != nil {
		return nil, err
	}
	c, err := a.connect(id)
	if err != nil {
		return nil, err
	}
	_, err = c.Invitations(ctx)
	if client.IsCode(err, api.ErrCodeForbidden) && id.Role == "client" {
		if err := renew(ctx, id, c); err != nil {
			return nil, err
		}
		_, err = c.Invitations(ctx)
	}
	if client.IsCode(err, api.ErrCodeForbidden) {
		roles := "admin"
		if have, err := id.Roles(); err == nil && !slices.Contains(have, api.RoleClient) {
			roles = "client,admin"
		}
		return nil, fmt.Errorf("this device may not manage others. Do it on one that may, or allow it on the hub: pcn-hub grant %s %s", id.Name, roles)
	}
	return c, err
}
