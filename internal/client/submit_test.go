package client_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/testhub"
)

// A hub from before images drops the field it does not know and would run the job in a toolbox.
func TestSubmitTakesBackAJobAnOldHubMisread(t *testing.T) {
	h := testhub.New(t)
	c, err := client.New(h.Enroll(t, t.TempDir(), "laptop", h.URL, api.RoleClient))
	if err != nil {
		t.Fatal(err)
	}
	snapshot := []byte("snapshot")
	sum := sha256.Sum256(snapshot)
	blob := hex.EncodeToString(sum[:])
	if err := c.PutBlob(context.Background(), bytes.NewReader(snapshot), blob, int64(len(snapshot))); err != nil {
		t.Fatal(err)
	}
	req := api.SubmitRequest{Spec: api.JobSpec{Project: "demo", Name: "test", Run: "true", Image: "node:22"}, SnapshotBlob: blob}
	if j, err := c.Submit(context.Background(), req); err != nil || j.Spec.Image != "node:22" {
		t.Fatalf("%+v %v", j.Spec, err)
	}

	current := h.TS.Config.Handler
	h.TS.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/jobs" {
			b, _ := io.ReadAll(r.Body)
			b = bytes.Replace(b, []byte(`"image":`), []byte(`"unknown":`), 1)
			r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(b)), int64(len(b))
		}
		current.ServeHTTP(w, r)
	})
	j, err := c.Submit(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "update pcn-hub") {
		t.Fatalf("no error: %+v", j)
	}
	if got, err := c.Job(context.Background(), j.ID); err != nil || got.State != api.JobCancelled {
		t.Errorf("the job stayed: %+v %v", got.State, err)
	}
}
