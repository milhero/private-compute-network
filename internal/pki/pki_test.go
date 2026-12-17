package pki

import (
	"crypto/x509"
	"slices"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
)

func TestIssueCarriesRolesAndVerifies(t *testing.T) {
	ca, err := NewCA("test-ca", CAValidity)
	if err != nil {
		t.Fatal(err)
	}
	_, csr, err := NewKeyAndCSR("mac")
	if err != nil {
		t.Fatal(err)
	}
	certPEM, serial, _, err := ca.Issue(csr, "mac", []api.Role{api.RoleAgent, api.RoleClient}, ClientValidity)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := ParseCert(certPEM)
	if err != nil {
		t.Fatal(err)
	}
	if SerialString(cert.SerialNumber) != serial {
		t.Fatal("serial mismatch")
	}
	roles := RolesFromCert(cert)
	if !slices.Equal(roles, []api.Role{api.RoleAgent, api.RoleClient}) {
		t.Fatalf("roles: %v", roles)
	}
	pool := x509.NewCertPool()
	pool.AddCert(ca.Cert)
	if _, err := cert.Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		t.Fatalf("verify: %v", err)
	}

	other, _ := NewCA("other", CAValidity)
	otherPool := x509.NewCertPool()
	otherPool.AddCert(other.Cert)
	if _, err := cert.Verify(x509.VerifyOptions{Roots: otherPool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err == nil {
		t.Fatal("certificate verified against a foreign CA")
	}
}

func TestIssueRejectsNameMismatch(t *testing.T) {
	ca, _ := NewCA("test-ca", CAValidity)
	_, csr, _ := NewKeyAndCSR("mac")
	if _, _, _, err := ca.Issue(csr, "vps", []api.Role{api.RoleAgent}, ClientValidity); err == nil {
		t.Fatal("expected name mismatch error")
	}
}

func TestNeedsRenewal(t *testing.T) {
	c := &x509.Certificate{NotAfter: time.Now().Add(29 * 24 * time.Hour)}
	if !NeedsRenewal(c, time.Now()) {
		t.Fatal("29 days left should renew")
	}
	c.NotAfter = time.Now().Add(31 * 24 * time.Hour)
	if NeedsRenewal(c, time.Now()) {
		t.Fatal("31 days left should not renew")
	}
}

func TestSaveLoadAndTLS(t *testing.T) {
	dir := t.TempDir()
	ca, _ := NewCA("test-ca", CAValidity)
	if err := ca.Save(dir); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadCA(dir)
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := loaded.IssueServer([]string{"pcn-hub", "10.0.0.2"}, ServerValidity)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ServerTLS(certPEM, keyPEM, loaded.CertPEM); err != nil {
		t.Fatal(err)
	}
	cert, _ := ParseCert(certPEM)
	if len(cert.IPAddresses) != 1 || len(cert.DNSNames) != 1 {
		t.Fatalf("SANs: %v %v", cert.IPAddresses, cert.DNSNames)
	}
}
