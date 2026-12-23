package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/testhub"
)

// browse runs a command that opens the browser and returns the address it opened. The command ends
// with the test at the latest.
func browse(t *testing.T, app *testApp, args ...string) (address string, end func() int) {
	t.Helper()
	opened := make(chan string, 1)
	app.Open = func(address string) error {
		opened <- address
		return nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan int, 1)
	go func() { done <- app.Execute(ctx, args) }()
	select {
	case address = <-opened:
	case code := <-done:
		t.Fatalf("ended with %d: %s", code, app.err)
	}
	return address, func() int {
		cancel()
		return <-done
	}
}

// ask sends a request to the pages, signed in with the key of their address.
func ask(t *testing.T, address string) func(method, path, body string) (int, string) {
	t.Helper()
	base, key, _ := strings.Cut(address, "/#")
	token := ""
	send := func(method, path, body string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, base+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(b)
	}
	code, body := send("POST", "/session", `{"key":"`+key+`"}`)
	var session struct{ Token string }
	if err := json.Unmarshal([]byte(body), &session); code != 200 || err != nil {
		t.Fatalf("%d %s", code, body)
	}
	token = session.Token
	return send
}

func TestUI(t *testing.T) {
	h := testhub.New(t)
	app := newApp(t, t.TempDir())
	app.enroll(t, h, h.URL)
	address, end := browse(t, app, "ui")
	if !strings.HasPrefix(address, "http://127.0.0.1:") {
		t.Fatal(address)
	}
	send := ask(t, address)
	if code, body := send("GET", "/info", ""); code != 200 || !strings.Contains(body, `"device":"laptop"`) || !strings.Contains(body, `"hub_for_new":"`+h.URL+`"`) {
		t.Fatalf("%d %s", code, body)
	}

	// Managing devices is up to the hub. Once it is allowed there, it works without a restart.
	invite := func() (int, string) { return send("POST", "/v1/invitations", `{"roles":["client"]}`) }
	if code, body := invite(); code != 403 {
		t.Fatalf("%d %s", code, body)
	}
	if err := h.Server.Store.GrantRole("laptop", api.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if code, body := invite(); code >= 300 {
		t.Fatalf("%d %s", code, body)
	}

	if code := end(); code != 0 {
		t.Fatalf("%d %s", code, app.err)
	}
	if _, err := http.Get(address); err == nil {
		t.Fatal("still there")
	}
	if !strings.Contains(app.out.String(), "Opened in the browser.") {
		t.Fatal(app.out)
	}
}

func TestUIWithoutABrowser(t *testing.T) {
	h := testhub.New(t)
	for name, open := range map[string]func(string) error{
		"none":   func(string) error { return errNoBrowser },
		"broken": func(string) error { return errors.New("exit status 3") },
	} {
		app := newApp(t, t.TempDir())
		app.enroll(t, h, h.URL)
		app.Open = open
		out := &output{}
		app.Out = out
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan int, 1)
		go func() { done <- app.Execute(ctx, []string{"ui"}) }()
		ask(t, out.find(t, `(http://\S+)`))
		cancel()
		if code := <-done; code != 0 || strings.Contains(app.err.String(), "exit status 3") != (name == "broken") {
			t.Errorf("%s: %d %s", name, code, app.err)
		}
	}
}

func TestUIOnATakenPort(t *testing.T) {
	h := testhub.New(t)
	app := newApp(t, t.TempDir())
	app.enroll(t, h, h.URL)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	if code := app.call("ui", "--port", port); code == 0 || !strings.Contains(app.err.String(), "port "+port+" is not free") {
		t.Fatalf("%d %s", code, app.err)
	}
}

func TestDemoNeedsNoNetwork(t *testing.T) {
	app := newApp(t, t.TempDir())
	address, end := browse(t, app, "demo")
	if code, body := ask(t, address)("GET", "/v1/devices", ""); code != 200 || !strings.Contains(body, `"name":"old-laptop"`) {
		t.Fatalf("%d %s", code, body)
	}
	if code := end(); code != 0 {
		t.Fatalf("%d %s", code, app.err)
	}
}
