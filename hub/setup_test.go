package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/lan"
	"github.com/milhero/private-compute-network/internal/pki"
)

func newHub(t *testing.T, o setupOptions) (path, url string, c Config) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "hub.yml")
	o.DataDir, o.Listen, o.BlobQuota = filepath.Join(filepath.Dir(path), "data"), ":7443", api.GiB
	url, err := setupHub(path, o)
	if err != nil {
		t.Fatal(err)
	}
	c, err = loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, url, c
}

func serverNames(t *testing.T, c Config) []string {
	t.Helper()
	b, err := os.ReadFile(c.path("server.crt"))
	if err != nil {
		t.Fatal(err)
	}
	cert, err := pki.ParseCert(b)
	if err != nil {
		t.Fatal(err)
	}
	names := cert.DNSNames
	for _, ip := range cert.IPAddresses {
		names = append(names, ip.String())
	}
	return names
}

func TestHubWithoutFixedAddressGetsAName(t *testing.T) {
	path, url, c := newHub(t, setupOptions{Discovery: true})
	host := strings.TrimSuffix(strings.TrimPrefix(url, "https://"), ":7443")
	if !lan.IsHubName(host) || !c.Discovery || !slices.Equal(serverNames(t, c), []string{host}) {
		t.Fatalf("%s %+v %v", url, c, serverNames(t, c))
	}
	if _, err := setupHub(path, setupOptions{Discovery: true, Listen: ":7443"}); err == nil {
		t.Fatal("overwrote an existing CA")
	}
}

// A hub set up with fixed addresses, as every hub before discovery existed, stays as it is.
func TestHubWithFixedAddressIsNotAnnounced(t *testing.T) {
	_, url, c := newHub(t, setupOptions{Hosts: []string{"10.86.0.1", "hub.home"}})
	if url != "https://10.86.0.1:7443" || c.Discovery || !slices.Equal(serverNames(t, c), []string{"hub.home", "10.86.0.1"}) {
		t.Fatalf("%s %+v %v", url, c, serverNames(t, c))
	}
	ca, err := pki.LoadCA(c.path("ca"))
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := os.ReadFile(c.path("server.crt"))
	names, _ := c.names(ca.CertPEM)
	if needsServerRenewal(cert, names) {
		t.Fatal("renews a certificate that fits")
	}
	c.Discovery = true
	if names, _ = c.names(ca.CertPEM); !needsServerRenewal(cert, names) {
		t.Fatal("turning discovery on needs a certificate with the name")
	}
}

func TestSetupRefusesWhatCannotWork(t *testing.T) {
	dir := t.TempDir()
	for name, o := range map[string]setupOptions{
		"no way to find it": {Listen: ":7443"},
		"no port":           {Listen: "0.0.0.0", Discovery: true},
		"named port":        {Listen: ":https", Discovery: true},
	} {
		if _, err := setupHub(filepath.Join(dir, "hub.yml"), o); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("left files behind: %v", left)
	}
}
