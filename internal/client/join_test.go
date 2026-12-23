package client_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/join"
	"github.com/milhero/private-compute-network/internal/pki"
	"github.com/milhero/private-compute-network/internal/testhub"
)

var both = []api.Role{api.RoleAgent, api.RoleClient}

type joiner struct {
	key    []byte
	number chan string
	done   chan error
	resp   api.JoinResponse
}

func startJoin(t *testing.T, hub, code, name string, agent bool) *joiner {
	t.Helper()
	parsed, err := join.Parse(code)
	if err != nil {
		t.Fatal(err)
	}
	key, csr, err := pki.NewKeyAndCSR(name)
	if err != nil {
		t.Fatal(err)
	}
	j := &joiner{key: key, number: make(chan string, 1), done: make(chan error, 1)}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	go func() {
		var err error
		j.resp, err = client.Join(ctx, hub, parsed, api.JoinRequest{Name: name, System: "macOS", Agent: agent, CSRPEM: string(csr)},
			func(n string, _ []api.Role) { j.number <- n })
		j.done <- err
	}()
	return j
}

func (j *joiner) shown(t *testing.T) string {
	t.Helper()
	select {
	case n := <-j.number:
		return n
	case err := <-j.done:
		t.Fatalf("gave up before showing a number: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("no number")
	}
	return ""
}

func (j *joiner) end(t *testing.T) error {
	t.Helper()
	select {
	case err := <-j.done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("still waiting")
	}
	return nil
}

func admin(t *testing.T, h *testhub.Hub) *client.Client {
	t.Helper()
	c, err := client.New(h.Enroll(t, t.TempDir(), "mac", h.URL, api.RoleAgent, api.RoleClient, api.RoleAdmin))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func invite(t *testing.T, c *client.Client, roles ...api.Role) api.Invitation {
	t.Helper()
	inv, err := c.Invite(context.Background(), api.InvitationRequest{Roles: roles})
	if err != nil || inv.Code == "" || inv.State != api.InvitationOpen {
		t.Fatalf("%+v %v", inv, err)
	}
	return inv
}

func wrong(number string) string {
	if number == "000000" {
		return "000001"
	}
	return "000000"
}

func TestNewDeviceJoins(t *testing.T) {
	ctx := context.Background()
	h := testhub.New(t)
	mac := admin(t, h)
	inv := invite(t, mac, both...)
	air := startJoin(t, h.URL, inv.Code, "air", true)
	number := air.shown(t)

	seen, err := mac.Invitation(ctx, inv.ID)
	if err != nil || seen.State != api.InvitationAnswered || seen.Device != "air" || seen.System != "macOS" || seen.Code != "" {
		t.Fatalf("%+v %v", seen, err)
	}
	if ds, _ := mac.Devices(ctx); len(ds) != 1 {
		t.Fatalf("in before it was confirmed: %+v", ds)
	}
	if _, err := mac.ConfirmInvitation(ctx, inv.ID, wrong(number)); !client.IsCode(err, api.ErrCodeWrongNumber) {
		t.Fatal(err)
	}
	if _, err := mac.ConfirmInvitation(ctx, inv.ID, number[:3]+" "+number[3:]); err != nil {
		t.Fatal(err)
	}
	if err := air.end(t); err != nil {
		t.Fatal(err)
	}
	id := saved(t, air, "air", h.URL)
	c, err := client.New(id)
	if err != nil {
		t.Fatal(err)
	}
	if ds, err := c.Devices(ctx); err != nil || len(ds) != 2 {
		t.Fatalf("%+v %v", ds, err)
	}
	// It may use the network, but not change who is in it.
	if _, err := c.Invite(ctx, api.InvitationRequest{Roles: both}); !client.IsCode(err, api.ErrCodeForbidden) {
		t.Fatal(err)
	}
	if _, err := c.RemoveDevice(ctx, "mac"); !client.IsCode(err, api.ErrCodeForbidden) {
		t.Fatal(err)
	}

	if _, err := mac.RemoveDevice(ctx, "mac"); !client.IsCode(err, api.ErrCodeConflict) {
		t.Fatalf("removed itself: %v", err)
	}
	if _, err := mac.RemoveDevice(ctx, "air"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Devices(ctx); !client.IsCode(err, api.ErrCodeUnauthorized) {
		t.Fatalf("still in after it was removed: %v", err)
	}
}

func TestThreeWrongNumbersEndAnInvitation(t *testing.T) {
	ctx := context.Background()
	h := testhub.New(t)
	mac := admin(t, h)
	inv := invite(t, mac, api.RoleClient)
	air := startJoin(t, h.URL, inv.Code, "air", false)
	number := air.shown(t)
	for range 3 {
		if _, err := mac.ConfirmInvitation(ctx, inv.ID, wrong(number)); !client.IsCode(err, api.ErrCodeWrongNumber) {
			t.Fatal(err)
		}
	}
	if _, err := mac.ConfirmInvitation(ctx, inv.ID, number); !client.IsCode(err, api.ErrCodeConflict) {
		t.Fatalf("a fourth number counted: %v", err)
	}
	if err := air.end(t); !errors.Is(err, client.ErrJoinRefused) {
		t.Fatal(err)
	}
	if ds, _ := mac.Devices(ctx); len(ds) != 1 {
		t.Fatalf("%+v", ds)
	}
}

func TestInvitationIsForOneDevice(t *testing.T) {
	ctx := context.Background()
	h := testhub.New(t)
	mac := admin(t, h)
	inv := invite(t, mac, api.RoleClient)

	// What the device can correct does not use the invitation up.
	if err := startJoin(t, h.URL, inv.Code, "mac", false).end(t); !client.IsCode(err, api.ErrCodeNameTaken) {
		t.Fatal(err)
	}
	if err := startJoin(t, h.URL, inv.Code, "air", true).end(t); !client.IsCode(err, api.ErrCodeWrongProgram) {
		t.Fatal(err)
	}
	if err := startJoin(t, h.URL, inv.Code, "Not A Name", false).end(t); !client.IsCode(err, api.ErrCodeBadRequest) {
		t.Fatal(err)
	}
	first := startJoin(t, h.URL, inv.Code, "air", false)
	number := first.shown(t)
	if err := startJoin(t, h.URL, inv.Code, "thief", false).end(t); !client.IsCode(err, api.ErrCodeConflict) {
		t.Fatal(err)
	}
	if _, err := mac.ConfirmInvitation(ctx, inv.ID, number); err != nil {
		t.Fatal(err)
	}
	if err := first.end(t); err != nil {
		t.Fatal(err)
	}

	withdrawn := invite(t, mac, api.RoleClient)
	if err := mac.WithdrawInvitation(ctx, withdrawn.ID); err != nil {
		t.Fatal(err)
	}
	late := invite(t, mac, api.RoleClient)
	h.Offset.Store(int64(16 * time.Minute))
	for _, code := range []string{withdrawn.Code, late.Code, join.New().String()} {
		if err := startJoin(t, h.URL, code, "late", false).end(t); !client.IsCode(err, api.ErrCodeForbidden) {
			t.Fatal(err)
		}
	}
}

// Somebody on the network answers in the hub's place and passes everything on to it.
func TestImpostorCannotPassAnInvitationOn(t *testing.T) {
	h := testhub.New(t)
	mac := admin(t, h)
	inv := invite(t, mac, both...)

	cfg, err := pki.EnrollTLS(h.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	toHub := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}}
	passed := make(chan int, 10)
	impostor := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		resp, err := toHub.Post(h.URL+r.URL.Path, "application/json", bytes.NewReader(b))
		if err != nil {
			t.Error(err)
			return
		}
		defer resp.Body.Close()
		passed <- resp.StatusCode
		// It may claim anything instead of the hub's refusal.
		json.NewEncoder(w).Encode(api.JoinResponse{State: api.InvitationAnswered, Proof: "0000"})
	}))
	ca, err := pki.NewCA("impostor", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := ca.IssueServer([]string{"127.0.0.1"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if impostor.TLS, err = pki.ServerTLS(certPEM, keyPEM, ca.CertPEM); err != nil {
		t.Fatal(err)
	}
	impostor.StartTLS()
	defer impostor.Close()

	if err := startJoin(t, impostor.URL, inv.Code, "air", true).end(t); !errors.Is(err, client.ErrNotYourHub) {
		t.Fatal(err)
	}
	if code := <-passed; code != http.StatusForbidden {
		t.Fatalf("the hub answered the impostor with %d", code)
	}
	if got, err := mac.Invitation(context.Background(), inv.ID); err != nil || got.State != api.InvitationOpen {
		t.Fatalf("%+v %v", got, err)
	}
}

var nonce, otherNonce = join.NewNonce(), join.NewNonce()

// answer speaks to the hub as a device that knows the code, without the client's care.
func answer(t *testing.T, h *testhub.Hub, code string, change func(*api.JoinRequest)) (int, api.JoinResponse) {
	t.Helper()
	parsed, err := join.Parse(code)
	if err != nil {
		t.Fatal(err)
	}
	_, csr, err := pki.NewKeyAndCSR("air")
	if err != nil {
		t.Fatal(err)
	}
	r := api.JoinRequest{ID: parsed.ID(), Name: "air", System: "macOS", CSRPEM: string(csr), Commitment: join.Commitment(nonce)}
	change(&r)
	r.Proof = join.DeviceProof(parsed.Key(), h.Fingerprint, r)
	cfg, err := pki.EnrollTLS(h.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(r)
	resp, err := (&http.Client{Transport: &http.Transport{TLSClientConfig: cfg}}).Post(h.URL+"/v1/join", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out api.JoinResponse
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// Whoever knows the code could try keys until the number fits, if it were known before the key is fixed.
func TestDeviceCannotChooseItsNumber(t *testing.T) {
	h := testhub.New(t)
	mac := admin(t, h)
	inv := invite(t, mac, api.RoleClient)
	var csr string
	code, first := answer(t, h, inv.Code, func(r *api.JoinRequest) { csr = r.CSRPEM })
	if code != http.StatusOK || first.State != api.InvitationOpen || first.Nonce == "" {
		t.Fatalf("%d %+v", code, first)
	}
	for what, change := range map[string]func(*api.JoinRequest){
		"another nonce":  func(r *api.JoinRequest) { r.CSRPEM, r.Nonce = csr, otherNonce },
		"a padded nonce": func(r *api.JoinRequest) { r.CSRPEM, r.Nonce = csr, nonce+"\x00" },
		"another commitment": func(r *api.JoinRequest) {
			r.CSRPEM, r.Nonce, r.Commitment = csr, otherNonce, join.Commitment(otherNonce)
		},
		"another key":     func(r *api.JoinRequest) { r.Nonce = nonce },
		"no commitment":   func(r *api.JoinRequest) { r.CSRPEM, r.Commitment = csr, "" },
		"a terminal code": func(r *api.JoinRequest) { r.CSRPEM, r.System = csr, "macOS\x1b[2J" },
	} {
		if code, _ := answer(t, h, inv.Code, change); code < 400 {
			t.Errorf("%s: accepted", what)
		}
	}
	code, second := answer(t, h, inv.Code, func(r *api.JoinRequest) { r.CSRPEM, r.Nonce = csr, nonce })
	if code != http.StatusOK || second.State != api.InvitationAnswered || second.Nonce != first.Nonce {
		t.Fatalf("%d %+v", code, second)
	}
}

// A removed device still has the code and its key. Neither may bring it back, not even when another
// one gets its name.
func TestRemovedDeviceGetsNoNewCertificate(t *testing.T) {
	ctx := context.Background()
	h := testhub.New(t)
	mac := admin(t, h)
	inv := invite(t, mac, api.RoleClient)
	air := startJoin(t, h.URL, inv.Code, "air", false)
	if _, err := mac.ConfirmInvitation(ctx, inv.ID, air.shown(t)); err != nil {
		t.Fatal(err)
	}
	if err := air.end(t); err != nil {
		t.Fatal(err)
	}
	c, err := client.New(saved(t, air, "air", h.URL))
	if err != nil {
		t.Fatal(err)
	}
	// An open connection ends as well, not only new requests.
	events, err := c.Do(ctx, http.MethodGet, "/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer events.Body.Close()
	if _, err := mac.RemoveDevice(ctx, "air"); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { io.Copy(io.Discard, events.Body); close(ended) }()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("still gets events after it was removed")
	}
	if _, err := mac.Invitation(ctx, inv.ID); !client.IsCode(err, api.ErrCodeNotFound) {
		t.Fatalf("the invitation is still there: %v", err)
	}

	again := invite(t, mac, api.RoleClient)
	next := startJoin(t, h.URL, again.Code, "air", false)
	number := next.shown(t)
	if seen, err := mac.Invitation(ctx, again.ID); err != nil || !seen.Replaces {
		t.Fatalf("nobody is told that the name was used before: %+v %v", seen, err)
	}
	if _, err := mac.ConfirmInvitation(ctx, again.ID, number); err != nil {
		t.Fatal(err)
	}
	if err := next.end(t); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Devices(ctx); !client.IsCode(err, api.ErrCodeUnauthorized) {
		t.Fatalf("the removed device is back: %v", err)
	}
}

// The hub's own list decides, not a certificate from before.
func TestRemovedRoleEndsAtOnce(t *testing.T) {
	ctx := context.Background()
	h := testhub.New(t)
	mac := admin(t, h)
	invite(t, mac, api.RoleClient)
	if err := h.Server.Store.RemoveRole("mac", api.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if _, err := mac.Invitations(ctx); !client.IsCode(err, api.ErrCodeForbidden) {
		t.Fatal(err)
	}
	if _, err := mac.Jobs(ctx, client.JobQuery{}); err != nil {
		t.Fatalf("lost more than the one role: %v", err)
	}
	// Granted again it counts at once, because the certificate still carries it.
	if err := h.Server.Store.GrantRole("mac", api.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if _, err := mac.Invitations(ctx); err != nil {
		t.Fatal(err)
	}
}

func saved(t *testing.T, j *joiner, name, hub string) config.Identity {
	t.Helper()
	id := config.Identity{Dir: t.TempDir(), Role: "agent", Hub: hub, Name: name}
	if err := id.SaveEnrollment(j.key, j.resp.EnrollResponse); err != nil {
		t.Fatal(err)
	}
	return id
}
