package ui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/demo"
	"github.com/milhero/private-compute-network/internal/testhub"
	"github.com/milhero/private-compute-network/internal/ui"
)

type page struct {
	t      *testing.T
	server *ui.Server
	token  string
}

func open(t *testing.T, before func(context.Context)) *page {
	t.Helper()
	h := testhub.New(t)
	c, err := client.New(h.Enroll(t, t.TempDir(), "mac", h.URL, api.RoleClient, api.RoleAdmin))
	if err != nil {
		t.Fatal(err)
	}
	return &page{t: t, server: ui.New(c, ui.Info{Device: "mac", Hub: h.URL}, before)}
}

// ask sends a request as the browser would; header pairs come after the body.
func (p *page) ask(method, path, body string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, strings.NewReader(body))
	if p.token != "" {
		r.Header.Set("Authorization", "Bearer "+p.token)
	}
	for i := 0; i < len(header); i += 2 {
		if header[i] == "Host" {
			r.Host = header[i+1]
		}
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	p.server.ServeHTTP(w, r)
	return w
}

func (p *page) want(w *httptest.ResponseRecorder, status int, code string) {
	p.t.Helper()
	var e api.APIError
	if w.Code >= 400 {
		json.Unmarshal(w.Body.Bytes(), &e)
	}
	if w.Code != status || e.Code != code {
		p.t.Fatalf("got %d %s, want %d %s", w.Code, w.Body, status, code)
	}
}

// key is the one in a new address.
func (p *page) key() string {
	p.t.Helper()
	_, key, ok := strings.Cut(p.server.Address("127.0.0.1:8080"), "http://127.0.0.1:8080/#")
	if !ok || len(key) != 64 {
		p.t.Fatalf("key %q", key)
	}
	return key
}

func (p *page) signIn() {
	p.t.Helper()
	w := p.ask("POST", "/session", `{"key":"`+p.key()+`"}`)
	p.want(w, 200, "")
	var got struct{ Token string }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Token) != 64 {
		p.t.Fatalf("%v %s", err, w.Body)
	}
	p.token = got.Token
}

func TestAnAddressWorksOnce(t *testing.T) {
	p := open(t, nil)
	session := func(key string) *httptest.ResponseRecorder { return p.ask("POST", "/session", `{"key":"`+key+`"}`) }
	p.want(session(""), 401, "session") // no address was given out yet
	first, second := p.key(), p.key()
	p.want(session(first), 401, "session") // the second made it void
	p.want(session("x"), 401, "session")
	p.want(session(second), 200, "")
	p.want(session(second), 401, "session")
	p.want(session(""), 401, "session")
	p.want(p.ask("POST", "/session", "{"), 400, api.ErrCodeBadRequest)
}

func TestTheNetworkNeedsTheToken(t *testing.T) {
	managed := 0
	p := open(t, func(context.Context) { managed++ })
	requests := [][2]string{{"GET", "/info"}, {"GET", "/v1/devices"}, {"POST", "/v1/invitations"}, {"DELETE", "/v1/devices/pc"}, {"GET", "/v1/audit"}}
	for _, r := range requests {
		p.want(p.ask(r[0], r[1], "{}"), 401, "session")
		p.want(p.ask(r[0], r[1], "{}", "Authorization", "Bearer "), 401, "session")
	}
	if managed != 0 {
		t.Fatal("asked for a certificate for a stranger")
	}

	p.signIn()
	if w := p.ask("GET", "/info", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"device":"mac"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if w := p.ask("GET", "/v1/devices", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"mac"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	// Only what the pages use is passed on.
	if w := p.ask("GET", "/v1/audit", ""); w.Code != 404 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if managed != 0 {
		t.Fatal("reading is not managing")
	}
	if w := p.ask("POST", "/v1/invitations", `{"roles":["client"]}`); w.Code >= 300 || !strings.Contains(w.Body.String(), `"code"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	p.want(p.ask("DELETE", "/v1/devices/pc", ""), 404, api.ErrCodeNotFound)
	if managed != 2 {
		t.Fatalf("ran %d times before managing", managed)
	}
}

func TestOtherPagesGetNothing(t *testing.T) {
	p := open(t, nil)
	p.signIn()
	for _, header := range [][]string{
		{"Host", "evil.example:8080"},        // a name that was pointed at this machine
		{"Origin", "http://evil.example"},    // another site
		{"Origin", "http://127.0.0.1:3000"},  // another server on this machine
		{"Origin", "https://127.0.0.1:8080"}, // not this server either
		{"Origin", "null"},                   // a file, or a frame without an address
	} {
		for _, path := range []string{"/", "/info", "/v1/devices"} {
			p.want(p.ask("GET", path, "", header...), 403, api.ErrCodeForbidden)
		}
	}
	p.want(p.ask("GET", "/info", "", "Origin", "http://127.0.0.1:8080"), 200, "")
	p.want(p.ask("GET", "/info", "", "Host", "localhost:8080", "Origin", "http://localhost:8080"), 200, "")
}

func TestThePagesLoadNothingFromElsewhere(t *testing.T) {
	p := open(t, nil)
	files, err := filepath.Glob("web/*")
	if err != nil || len(files) < 10 {
		t.Fatal(err, files)
	}
	kinds := map[string]string{".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml"}
	for ext := range kinds {
		mime.AddExtensionType(ext, "text/plain") // as some programs leave it on Windows
	}
	for _, f := range files {
		name := filepath.Base(f)
		if name == "index.html" {
			name = ""
		}
		w := p.ask("GET", "/"+name, "")
		body, h := w.Body.String(), w.Header()
		if w.Code != 200 || !strings.HasPrefix(h.Get("Content-Type"), kinds[filepath.Ext(f)]) {
			t.Errorf("%s: %d %s", f, w.Code, h.Get("Content-Type"))
		}
		policy := h.Get("Content-Security-Policy")
		for _, part := range []string{"default-src 'none'", "script-src 'self';", "connect-src 'self';", "frame-ancestors 'none'", "require-trusted-types-for 'script'"} {
			if !strings.Contains(policy, part) {
				t.Errorf("%s: no %s in %q", f, part, policy)
			}
		}
		for _, bad := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "eval(", "document.write", "<script>", " style=\""} {
			if strings.Contains(body, bad) {
				t.Errorf("%s has %s", f, bad)
			}
		}
	}
}

// node runs test files of the pages. A machine without Node skips them; the tests at GitHub do not.
func node(t *testing.T, env []string, files ...string) {
	t.Helper()
	bin, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal(err)
		}
		t.Skip("no node")
	}
	cmd := exec.CommandContext(t.Context(), bin, append([]string{"--test", "--test-force-exit", "--test-reporter=spec"}, files...)...)
	cmd.Dir = "test"
	cmd.Env = append(append(os.Environ(), "TZ=Europe/Berlin"), env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestScripts(t *testing.T) {
	node(t, nil, "dom.test.js", "read.test.js", "model.test.js", "control.test.js", "forecast.test.js", "net.test.js")
}

// afternoon is a time zone where it is past two now, so that there is always something from today to show.
func afternoon() string {
	return fmt.Sprintf("Etc/GMT%+d", time.Now().UTC().Hour()-14)
}

func TestPages(t *testing.T) {
	for _, language := range []string{"en-US", "de-DE"} {
		t.Run(language, func(t *testing.T) {
			n, err := demo.Start(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer n.Close()
			hub := n.Client.URL()
			pages := ui.New(n.Client, ui.Info{Device: n.Device, Hub: hub, HubForNew: hub, Demo: true}, nil)
			s := httptest.NewServer(pages)
			defer s.Close()
			defer s.CloseClientConnections()
			node(t, []string{"PCN_UI=" + pages.Address(strings.TrimPrefix(s.URL, "http://")), "PCN_UI_LANGUAGE=" + language, "TZ=" + afternoon()}, "pages.test.js")
		})
	}
}
