package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/pki"
)

// remoteJob is what the hub may hold for a part that then ran locally: the job it answered with,
// or, when no answer came, the key of the submit.
type remoteJob struct {
	ID, Key string
}

// spoolEntry is a local run the hub has not heard of yet.
type spoolEntry struct {
	Report       api.LocalReport `json:"report"`
	CancelRemote string          `json:"cancel_remote,omitempty"`
}

func (a *App) spoolDir() string { return filepath.Join(a.Paths.Data, "spool") }

func (a *App) spool(e spoolEntry) error {
	if err := os.MkdirAll(a.spoolDir(), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	// Parts that ran side by side can finish in the same instant; the suffix keeps them apart.
	r := make([]byte, 3)
	rand.Read(r)
	name := fmt.Sprintf("%d-%x.json", time.Now().UnixNano(), r)
	return pki.WriteFileAtomic(filepath.Join(a.spoolDir(), name), b, 0o600)
}

// A claim is an empty file next to the spool file that a pcn is sending. After claimStale it no longer
// counts: that pcn was stopped before it could finish.
const (
	claimSuffix = ".claimed"
	claimStale  = 10 * time.Minute
)

// flushSpool reports local runs to the hub, oldest first, and cancels jobs that were queued on the
// hub before pcn fell back to a local run. It stops at the first network problem. Each file is
// claimed first, so two pcn running at once never report the same run twice. Renaming the file would
// not do as a claim: on Windows two renames of one file can both succeed.
func (a *App) flushSpool(ctx context.Context, c *client.Client) {
	entries, err := os.ReadDir(a.spoolDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		path := filepath.Join(a.spoolDir(), e.Name())
		if strings.HasSuffix(path, claimSuffix) {
			if fi, err := os.Stat(path); err == nil && time.Since(fi.ModTime()) > claimStale {
				os.Remove(path)
			}
			continue
		}
		claim, err := os.OpenFile(path+claimSuffix, os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			continue
		}
		claim.Close()
		sent := a.sendSpooled(ctx, c, path)
		if sent {
			os.Remove(path) // before the claim, so that nobody finds it unclaimed
		}
		os.Remove(path + claimSuffix)
		if !sent {
			return
		}
	}
}

// sendSpooled sends one spool file and reports whether it is done with, sent or dropped.
func (a *App) sendSpooled(ctx context.Context, c *client.Client, path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	var s spoolEntry
	if json.Unmarshal(b, &s) != nil {
		return true
	}
	if s.CancelRemote != "" {
		if _, err := c.Cancel(ctx, s.CancelRemote); client.IsUnreachable(err) {
			return false
		}
	}
	if _, err := c.ReportLocal(ctx, s.Report); err != nil {
		if client.IsUnreachable(err) {
			return false
		}
		fmt.Fprintf(a.Err, "pcn: hub refused a local run report, dropping it: %v\n", err)
	}
	return true
}
