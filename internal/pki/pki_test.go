package pki

import (
	"crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"runtime"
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
	const day = 24 * time.Hour
	now := time.Now()
	for _, x := range []struct {
		age, left time.Duration
		want      bool
	}{
		{0, 90 * day, false},
		{6 * day, 84 * day, false},
		{8 * day, 82 * day, true}, // so a device that is then off for weeks still gets back in
		{0, 29 * day, true},
	} {
		c := &x509.Certificate{NotBefore: now.Add(-x.age), NotAfter: now.Add(x.left)}
		if got := NeedsRenewal(c, now); got != x.want {
			t.Errorf("%s old, %s left: %v", x.age, x.left, got)
		}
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

func TestEnrollTLSPinsCA(t *testing.T) {
	ca, err := NewCA("test", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := ca.IssueServer([]string{"127.0.0.1"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	srvCfg, err := ServerTLS(certPEM, keyPEM, ca.CertPEM)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", srvCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.(*tls.Conn).Handshake()
			c.Close()
		}
	}()
	fp, _ := Fingerprint(ca.CertPEM)
	dial := func(fp string) error {
		cfg, err := EnrollTLS(fp)
		if err != nil {
			return err
		}
		cfg.ServerName = "127.0.0.1"
		c, err := tls.Dial("tcp", ln.Addr().String(), cfg)
		if err == nil {
			c.Close()
		}
		return err
	}
	if err := dial(fp); err != nil {
		t.Fatalf("right fingerprint refused: %v", err)
	}
	other, _ := NewCA("other", time.Hour)
	ofp, _ := Fingerprint(other.CertPEM)
	if err := dial(ofp); err == nil {
		t.Fatal("wrong fingerprint accepted")
	}
	if err := dial("sha256:abc"); err == nil {
		t.Fatal("malformed fingerprint accepted")
	}
}

func TestWriteFileAtomicModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("has no modes; the access list of the user's profile keeps others out")
	}
	dir := t.TempDir()
	for _, perm := range []os.FileMode{0o600, 0o644} {
		path := filepath.Join(dir, "f"+perm.String())
		if err := WriteFileAtomic(path, []byte("x"), perm); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Stat(path)
		if err != nil || fi.Mode().Perm() != perm {
			t.Fatalf("%s: %v %v", path, fi.Mode(), err)
		}
	}
}
