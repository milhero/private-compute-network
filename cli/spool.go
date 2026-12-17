package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/pki"
)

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

// flushSpool reports local runs to the hub, oldest first, and cancels jobs that were queued on the
// hub before pcn fell back to a local run. It stops at the first network problem.
func (a *App) flushSpool(ctx context.Context, c *client.Client) {
	entries, err := os.ReadDir(a.spoolDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		path := filepath.Join(a.spoolDir(), e.Name())
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var s spoolEntry
		if json.Unmarshal(b, &s) != nil {
			os.Remove(path)
			continue
		}
		if s.CancelRemote != "" {
			if _, err := c.Cancel(ctx, s.CancelRemote); client.IsUnreachable(err) {
				return
			}
		}
		if _, err := c.ReportLocal(ctx, s.Report); err != nil {
			if client.IsUnreachable(err) {
				return
			}
			fmt.Fprintf(a.Err, "pcn: hub refused a local run report, dropping it: %v\n", err)
		}
		os.Remove(path)
	}
}
