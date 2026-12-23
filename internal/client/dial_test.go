package client

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/internal/lan"
	"github.com/milhero/private-compute-network/internal/pki"
)

// namedHub is a hub on the loopback address ip that answers with its own name, and the client for it.
func namedHub(t *testing.T, name string) (*httptest.Server, *Client) {
	t.Helper()
	ca, err := pki.NewCA(name, pki.CAValidity)
	if err != nil {
		t.Fatal(err)
	}
	fp, _ := pki.Fingerprint(ca.CertPEM)
	host := lan.HubName(fp)
	certPEM, keyPEM, err := ca.IssueServer([]string{host}, pki.ServerValidity)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"version":"` + name + " " + r.Proto + `"}`))
	}))
	if ts.TLS, err = pki.ServerTLS(certPEM, keyPEM, ca.CertPEM); err != nil {
		t.Fatal(err)
	}
	ts.EnableHTTP2 = true
	ts.StartTLS()
	t.Cleanup(ts.Close)
	u, _ := url.Parse(ts.URL)
	cfg, err := pki.ClientTLS(nil, nil, ca.CertPEM)
	if err != nil {
		t.Fatal(err)
	}
	c, err := newClient("https://"+host+":"+u.Port(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return ts, c
}

func answer(t *testing.T, ips ...string) {
	t.Helper()
	old := lookup
	lookup = func(ctx context.Context, _ string, got func(netip.Addr)) error {
		for _, ip := range ips {
			got(netip.MustParseAddr(ip))
		}
		<-ctx.Done()
		return nil
	}
	t.Cleanup(func() { lookup = old })
}

func TestHubByNameIgnoresWrongAnswers(t *testing.T) {
	// 192.0.2.1 belongs to nobody and never answers.
	answer(t, "192.0.2.1", "127.0.0.1")
	_, c := namedHub(t, "mine")
	if c.HubIP().IsValid() {
		t.Fatal("knows the hub before it was seen")
	}
	began := time.Now()
	h, err := c.Health(context.Background())
	if err != nil || h.Version != "mine HTTP/2.0" {
		t.Fatalf("%+v %v", h, err)
	}
	if took := time.Since(began); took > lookupTimeout() {
		t.Errorf("a dead address held the connection up for %v", took)
	}
	if c.HubIP() != netip.MustParseAddr("127.0.0.1") {
		t.Errorf("hub at %v", c.HubIP())
	}
}

// Another hub at the address is not this device's hub, whatever name it answers to.
func TestHubByNameNeedsItsCertificate(t *testing.T) {
	answer(t, "127.0.0.1")
	other, _ := namedHub(t, "other")
	_, c := namedHub(t, "mine")
	u, _ := url.Parse(other.URL)
	c.base.Host = c.base.Hostname() + ":" + u.Port()
	_, err := c.Health(context.Background())
	if err == nil || !strings.Contains(err.Error(), "could not be reached as the hub") || !IsUnreachable(err) {
		t.Fatal(err)
	}
	if c.HubIP().IsValid() {
		t.Error("remembers an address without the certificate")
	}
}

// Where multicast does not get through, somebody types the hub's address, which is not in its certificate.
func TestHubAtAnAddressThatChanges(t *testing.T) {
	ts, c := namedHub(t, "mine")
	u, _ := url.Parse(ts.URL)
	at := func(cfg *tls.Config) *Client {
		t.Helper()
		c, err := newClient("https://127.0.0.1:"+u.Port(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if h, err := at(c.tls).Health(context.Background()); err != nil || !strings.HasPrefix(h.Version, "mine") {
		t.Fatalf("%+v %v", h, err)
	}
	ca, err := firstContact(context.Background(), "https://127.0.0.1:"+u.Port())
	if err != nil || lan.HubName(ca) != c.base.Hostname() {
		t.Fatal(ca, err)
	}
	cfg, err := pki.EnrollTLS(ca)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := at(cfg).Health(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, other := namedHub(t, "other")
	if _, err := at(other.tls).Health(context.Background()); err == nil {
		t.Error("took another network's hub for its own")
	}
}
