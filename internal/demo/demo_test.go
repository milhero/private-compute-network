package demo

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
)

func TestDemo(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("TMP", os.Getenv("TMPDIR")) // Windows
	n, err := Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	defer func() {
		if !closed {
			n.Close()
		}
	}()
	devices, err := n.Client.Devices(t.Context())
	if err != nil || len(devices) != len(machines) {
		t.Fatalf("%v %+v", err, devices)
	}
	jobs, err := n.Client.Jobs(t.Context(), client.JobQuery{Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	states := map[api.JobState]int{}
	for _, j := range jobs {
		states[j.State]++
	}
	if states[api.JobSucceeded] < 100 || states[api.JobFailed] == 0 || states[api.JobRunning] == 0 {
		t.Fatalf("%v", states)
	}
	// The devices pretend, but do go on: a running job writes to its log.
	for _, j := range jobs {
		if j.State == api.JobRunning {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			log, err := n.Client.Logs(ctx, j.ID, 0, true)
			if err != nil {
				t.Fatal(err)
			}
			b := make([]byte, 2)
			if _, err := io.ReadFull(log, b); err != nil || string(b) != "$ " {
				t.Fatalf("%q %v", b, err)
			}
			log.Close()
			break
		}
	}

	closed = true
	n.Close()
	if left, err := os.ReadDir(os.TempDir()); err != nil || len(left) > 0 {
		t.Fatalf("%v %v stayed", err, left)
	}
}

func TestDemoEndsWhileItStarts(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	n, err := Start(ctx)
	if err == nil {
		n.Close()
	} else if !strings.Contains(err.Error(), "cancel") {
		t.Fatal(err)
	}
}
