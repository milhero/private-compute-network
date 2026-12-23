package main

import (
	"bytes"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/testhub"
)

// output can be read while a command writes it.
type output struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.Write(p)
}

func (o *output) find(t *testing.T, re string) string {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		o.mu.Lock()
		m := regexp.MustCompile(re).FindStringSubmatch(o.b.String())
		o.mu.Unlock()
		if m != nil {
			return m[1]
		}
	}
	t.Fatalf("no %s in\n%s", re, o.b.String())
	return ""
}

func TestAddAndRemoveADevice(t *testing.T) {
	h := testhub.New(t)
	mac, air := newApp(t, t.TempDir()), newApp(t, t.TempDir())
	if err := config.SaveClient(h.Enroll(t, mac.Paths.Config, "mac", h.URL, api.RoleClient, api.RoleAdmin)); err != nil {
		t.Fatal(err)
	}
	if code := air.call("devices"); code == 0 || !strings.Contains(air.err.String(), "pcn join") {
		t.Fatalf("%d %s", code, air.err)
	}
	if code := mac.call("invite", "--for", "send"); code != 0 {
		t.Fatal(mac.err)
	}
	m := regexp.MustCompile(`pcn join (\S+) --hub (\S+)`).FindStringSubmatch(mac.out.String())
	if m == nil {
		t.Fatal(mac.out)
	}
	out := &output{}
	air.Out = out
	joined := make(chan int, 1)
	go func() { joined <- air.call("join", strings.ToLower(m[1]), "--hub", m[2], "--name", "air") }()
	number := out.find(t, `(?m)^  (\d{3} \d{3})$`)
	mac.out.Reset()
	if code := mac.call("confirm", number); code != 0 || !strings.Contains(mac.out.String(), "air is in. It may send jobs.") {
		t.Fatalf("%d %s %s", code, mac.out, mac.err)
	}
	if code := <-joined; code != 0 {
		t.Fatal(air.err)
	}
	if code := air.call("devices"); code != 0 {
		t.Fatal(air.err)
	}

	// The new computer may not invite, and is told before any question.
	air.answering(t)
	if code := air.call("invite"); code == 0 || !strings.Contains(air.err.String(), "pcn-hub grant air admin") {
		t.Fatalf("%d %s", code, air.err)
	}
	if code := air.call("join", m[1]); code == 0 || !strings.Contains(air.err.String(), "already in a network") {
		t.Fatalf("%d %s", code, air.err)
	}

	p := mac.answering(t, "air", "yes")
	if code := mac.call("remove"); code != 0 || !strings.Contains(mac.out.String(), "air is removed") {
		t.Fatalf("%d %s", code, mac.err)
	}
	if len(p.offered[0]) != 1 {
		t.Fatalf("offered itself: %+v", p.offered[0])
	}
	air.err.Reset()
	if code := air.call("devices"); code == 0 {
		t.Fatal("still in after it was removed")
	}
	if code := mac.call("remove", "air"); code == 0 {
		t.Fatal("removed it twice")
	}
}
