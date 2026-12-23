package invite

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/join"
	"github.com/milhero/private-compute-network/internal/lan"
	"github.com/milhero/private-compute-network/internal/prompt"
	"github.com/milhero/private-compute-network/internal/testhub"
)

func init() { lookEvery = 20 * time.Millisecond }

// person answers questions with what the functions return.
type person struct {
	t      *testing.T
	choose func(title string) string
	ask    func(q prompt.Question) (string, error)
}

func (p person) Choose(_ context.Context, title string, options []prompt.Option) (string, error) {
	v := p.choose(title)
	if !slices.ContainsFunc(options, func(o prompt.Option) bool { return o.Value == v }) {
		p.t.Errorf("%s: %q cannot be chosen", title, v)
	}
	return v, nil
}

func (p person) Ask(_ context.Context, q prompt.Question) (string, error) {
	v, err := p.ask(q)
	if v == "" {
		v = q.Default
	}
	if err == nil && q.Check != nil && q.Check(v) != nil {
		p.t.Errorf("%s: %q refused: %v", q.Label, v, q.Check(v))
	}
	return v, err
}

func adminDesk(t *testing.T, h *testhub.Hub, out io.Writer, p prompt.Prompter) Desk {
	t.Helper()
	c, err := client.New(h.Enroll(t, t.TempDir(), "mac", h.URL, api.RoleClient, api.RoleAdmin))
	if err != nil {
		t.Fatal(err)
	}
	return Desk{Host: c, Out: out, Prompt: p, Hub: h.URL, Command: "pcn"}
}

var (
	codeShown   = regexp.MustCompile(`(pcn|pcn-agent) join ([A-Z2-7-]{19}) --hub (\S+)`)
	numberShown = regexp.MustCompile(`(?m)^  (\d{3} \d{3})$`)
)

// lookFor reads out until re matches.
func lookFor(t *testing.T, out io.Reader, re *regexp.Regexp) []string {
	t.Helper()
	found := make(chan []string, 1)
	go func() {
		var all bytes.Buffer
		buf := make([]byte, 1024)
		sent := false
		for {
			n, err := out.Read(buf)
			all.Write(buf[:n])
			if m := re.FindStringSubmatch(all.String()); m != nil && !sent {
				found <- m
				sent = true
			}
			if err != nil {
				return
			}
		}
	}()
	select {
	case m := <-found:
		return m
	case <-time.After(10 * time.Second):
		t.Fatalf("nothing like %s", re)
	}
	return nil
}

func TestTwoPeopleAtTwoComputers(t *testing.T) {
	h := testhub.New(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	numbers := make(chan string, 2)
	deskOut, deskIn := io.Pipe()
	atMac := person{t: t, ask: func(q prompt.Question) (string, error) {
		if q.Label != "Number on air" {
			t.Errorf("asked for %q", q.Label)
		}
		return <-numbers, nil
	}}
	var said bytes.Buffer
	invited := make(chan error, 1)
	d := adminDesk(t, h, io.MultiWriter(deskIn, &said), atMac)
	go func() {
		req, err := Purpose{For: Both}.Request()
		if err == nil {
			err = d.Invite(ctx, req)
		}
		invited <- err
	}()
	m := lookFor(t, deskOut, codeShown)
	if m[1] != "pcn-agent" || m[3] != h.URL {
		t.Fatalf("told to run %q", m[0])
	}

	// The name is taken at first, so the new device asks for another one.
	names := []string{"mac", "air"}
	atAir := person{t: t, ask: func(q prompt.Question) (string, error) {
		if q.Label != "Name of this device" || len(names) == 0 {
			t.Errorf("asked for %q", q.Label)
			return "x", nil
		}
		n := names[0]
		names = names[1:]
		return n, nil
	}}
	airOut, airIn := io.Pipe()
	var done Joined
	joined := make(chan error, 1)
	go func() {
		var err error
		done, err = Joining{Code: m[2], Hub: m[3], Agent: true}.Join(ctx, airIn, atAir)
		joined <- err
	}()
	number := lookFor(t, airOut, numberShown)[1]
	numbers <- "000000" // a mistake, unless it is the one number in a million
	numbers <- number
	if err := <-invited; err != nil {
		t.Fatal(err)
	}
	if err := <-joined; err != nil {
		t.Fatal(err)
	}
	if done.Name != "air" || !slices.Equal(done.Response.Roles, []api.Role{api.RoleAgent, api.RoleClient}) {
		t.Fatalf("%+v", done)
	}
	for _, want := range []string{"2 tries left", "air is in. It may run jobs and send jobs."} {
		if !strings.Contains(said.String(), want) {
			t.Errorf("no %q in\n%s", want, said.String())
		}
	}
}

func TestLeavingWithdrawsTheInvitation(t *testing.T) {
	h := testhub.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	var out bytes.Buffer
	d := adminDesk(t, h, &out, person{t: t})
	time.AfterFunc(200*time.Millisecond, cancel)
	if err := d.Invite(ctx, api.InvitationRequest{Roles: []api.Role{api.RoleClient}}); !errors.Is(err, prompt.ErrCanceled) {
		t.Fatal(err)
	}
	if list, err := d.Host.Invitations(context.Background()); err != nil || len(list) != 0 || !strings.Contains(out.String(), "withdrawn") {
		t.Fatalf("%+v %v\n%s", list, err, out.String())
	}
}

// The hub next door answers first and does not know the code.
func TestJoinAsksEveryHubNearby(t *testing.T) {
	mine, next := testhub.New(t), testhub.New(t)
	old := browse
	defer func() { browse = old }()
	var out bytes.Buffer
	d := adminDesk(t, mine, &out, nil)
	if err := d.Invite(context.Background(), api.InvitationRequest{Roles: []api.Role{api.RoleClient}}); err != nil {
		t.Fatal(err)
	}
	m := codeShown.FindStringSubmatch(out.String())
	if m == nil || m[1] != "pcn" || !strings.Contains(out.String(), "pcn confirm NUMBER") {
		t.Fatal(out.String())
	}
	code, err := join.Parse(m[2])
	if err != nil {
		t.Fatal(err)
	}
	airOut, airIn := io.Pipe()
	joined := make(chan error, 1)
	go func() {
		_, err := Joining{Name: "air"}.try(context.Background(), airIn, code, []string{next.URL, mine.URL})
		joined <- err
	}()
	number := lookFor(t, airOut, numberShown)[1]
	if err := d.Confirm(context.Background(), number, "pc"); err == nil {
		t.Fatal("confirmed a device that does not wait")
	}
	if err := d.Confirm(context.Background(), number, ""); err != nil {
		t.Fatal(err)
	}
	if err := <-joined; err != nil {
		t.Fatal(err)
	}
	if _, err := (Joining{Name: "b"}).try(context.Background(), io.Discard, code, []string{next.URL}); err == nil || !strings.Contains(err.Error(), "does not know this code") {
		t.Fatal(err)
	}

	browse = func(context.Context) ([]lan.Found, error) { return nil, nil }
	if _, err := (Joining{Code: m[2], Name: "b"}).Join(context.Background(), io.Discard, nil); err == nil || !strings.Contains(err.Error(), "no hub answered") {
		t.Fatal(err)
	}
	browse = func(context.Context) ([]lan.Found, error) {
		return []lan.Found{{Name: "pcn-1a2b3c4d.local", Addr: netip.MustParseAddrPort("127.0.0.1:7443")}}, nil
	}
	if urls, err := nearby(context.Background()); err != nil || !slices.Equal(urls, []string{"https://pcn-1a2b3c4d.local:7443"}) {
		t.Fatal(urls, err)
	}
}

func TestHomeAssistantGetsTheCodeAlone(t *testing.T) {
	h := testhub.New(t)
	for hub, address := range map[string]bool{h.URL: true, "https://pcn-1a2b3c4d.local:7443": false} {
		var out bytes.Buffer
		d := adminDesk(t, h, &out, nil)
		d.Hub = hub
		req, err := Purpose{For: HomeAssistant}.Request()
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Invite(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		if s := out.String(); strings.Contains(s, "pcn join") || !strings.Contains(s, "add the integration") || strings.Contains(s, hub) != address {
			t.Errorf("at %s:\n%s", hub, s)
		}
	}
}

func TestPurpose(t *testing.T) {
	for _, c := range []struct {
		p    Purpose
		want string
	}{
		{Purpose{For: Run}, "[agent]"}, {Purpose{For: Run, App: true}, "[agent operator]"},
		{Purpose{For: Send}, "[client]"}, {Purpose{For: Send, Projects: []string{"web"}}, "[submit]"},
		{Purpose{For: Both, Admin: true}, "[agent client admin]"}, {Purpose{For: HomeAssistant}, "[observer]"},
	} {
		req, err := c.p.Request()
		if got := fmt.Sprint(req.Roles); err != nil || got != c.want {
			t.Errorf("%+v: %s %v, want %s", c.p, got, err, c.want)
		}
	}
	if _, err := (Purpose{For: "fun"}).Request(); err == nil {
		t.Error("accepted a purpose there is not")
	}
	u := Purpose{}
	if err := u.Ask(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "--for") {
		t.Error(err)
	}
	p := person{t: t, choose: func(title string) string {
		if strings.Contains(title, "manage devices") {
			return "yes"
		}
		return Send
	}}
	if err := u.Ask(context.Background(), p); err != nil || u.For != Send || !u.Admin {
		t.Errorf("%+v %v", u, err)
	}
}
