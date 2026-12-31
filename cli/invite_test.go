package main

import (
	"bytes"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/pki"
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

func notAfter(t *testing.T, id config.Identity) time.Time {
	t.Helper()
	b, err := os.ReadFile(id.CertPath())
	if err != nil {
		t.Fatal(err)
	}
	cert, err := pki.ParseCert(b)
	if err != nil {
		t.Fatal(err)
	}
	return cert.NotAfter
}

// A device that only sends jobs has no agent that would keep its certificate from expiring.
func TestCommandsRenewTheCertificate(t *testing.T) {
	h := testhub.New(t)
	app := newApp(t, t.TempDir())
	app.enroll(t, h, h.URL)
	id, err := app.identity()
	if err != nil {
		t.Fatal(err)
	}
	// old replaces the certificate by one that ends in ten days.
	old := func() {
		t.Helper()
		key, csr, err := pki.NewKeyAndCSR(id.Name)
		if err != nil {
			t.Fatal(err)
		}
		cert, serial, end, err := h.Server.CA.Issue(csr, id.Name, []api.Role{api.RoleClient}, 10*24*time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.Server.Store.RecordCert(id.Name, serial, end); err != nil {
			t.Fatal(err)
		}
		if err := id.SaveEnrollment(key, api.EnrollResponse{CertPEM: string(cert), CAPEM: string(h.Server.CA.CertPEM)}); err != nil {
			t.Fatal(err)
		}
	}
	old()
	for range 2 { // the second time with the new certificate
		if code := app.call("devices"); code != 0 {
			t.Fatal(app.err)
		}
		if left := time.Until(notAfter(t, id)); left < 80*24*time.Hour {
			t.Fatalf("ends in %s", left)
		}
	}
	// Right after a try another one waits, so that an unreachable hub does not slow every command.
	old()
	if code := app.call("devices"); code != 0 || time.Until(notAfter(t, id)) > 11*24*time.Hour {
		t.Fatalf("tried again at once: %s", app.err)
	}
}

// A device that was off until its certificate ran out says so, goes on by itself where it can, and comes
// back with a new invitation.
func TestAnExpiredCertificate(t *testing.T) {
	h := testhub.New(t)
	app, _ := secondComputer(t, h, "darwin", "send", "--name", "air")
	id, err := app.identity()
	if err != nil {
		t.Fatal(err)
	}
	key, csr, err := pki.NewKeyAndCSR(id.Name)
	if err != nil {
		t.Fatal(err)
	}
	cert, _, _, err := h.Server.CA.Issue(csr, id.Name, []api.Role{api.RoleClient}, -time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := id.SaveEnrollment(key, api.EnrollResponse{CertPEM: string(cert), CAPEM: string(h.Server.CA.CertPEM)}); err != nil {
		t.Fatal(err)
	}
	want := []string{"the certificate of air ran out on ", "pcn remove air", "pcn invite", "pcn setup CODE"}
	says := func(what, text string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("%s lacks %q: %s", what, w, text)
			}
		}
	}
	if code := app.call("devices"); code == 0 {
		t.Error("devices worked")
	}
	says("devices", app.err.String())
	app.Out = app.out
	app.out.Reset()
	app.call("doctor")
	says("doctor", app.out.String())

	app.Dir = gitRepo(t)
	app.err.Reset()
	if code := app.call("run", "test", "--wait"); code != 0 || !strings.Contains(app.err.String(), "running locally") {
		t.Fatalf("%d %s", code, app.err)
	}
	says("run --wait", app.err.String())
	for _, args := range [][]string{{"run", "test"}, {"run", "test", "--wait", "--no-fallback"}} {
		if code := app.call(args...); code != ExitPCNError {
			t.Errorf("%v: %d", args, code)
		}
		says(strings.Join(args, " "), app.err.String())
	}

	// The old certificate does not stand in the way of a new one.
	for _, command := range []string{"setup", "join"} {
		if code := app.call(command, "K7QM-2FXD-9PLA-WX3B", "--hub", closedPort(t)); code == 0 || strings.Contains(app.err.String(), "already in a network") {
			t.Errorf("%s: %d %s", command, code, app.err)
		}
	}
}

// pcn-hub grant takes effect with the next command, not with the next renewal in some weeks.
func TestGrantedAdminMayInviteAtOnce(t *testing.T) {
	h := testhub.New(t)
	app := newApp(t, t.TempDir())
	app.enroll(t, h, h.URL)
	if code := app.call("invite", "--for", "send"); code == 0 || !strings.Contains(app.err.String(), "pcn-hub grant laptop admin") {
		t.Fatalf("%d %s", code, app.err)
	}
	if err := h.Server.Store.GrantRole("laptop", api.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if code := app.call("invite", "--for", "send"); code != 0 {
		t.Fatal(app.err)
	}
}

func TestAddAndRemoveADevice(t *testing.T) {
	h := testhub.New(t)
	mac, air := newApp(t, t.TempDir()), newApp(t, t.TempDir())
	if err := config.SaveClient(h.Enroll(t, mac.Paths.Config, "mac", h.URL, api.RoleClient, api.RoleAdmin)); err != nil {
		t.Fatal(err)
	}
	if code := air.call("devices"); code == 0 || !strings.Contains(air.err.String(), "pcn setup") {
		t.Fatalf("%d %s", code, air.err)
	}
	if code := mac.call("invite", "--for", "send"); code != 0 {
		t.Fatal(mac.err)
	}
	m := regexp.MustCompile(`pcn setup (\S+) --hub (\S+)`).FindStringSubmatch(mac.out.String())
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
