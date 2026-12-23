package pki

import (
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
)

// ServerTLS builds the hub's TLS config. Client certificates are verified when presented; routes that
// require one (everything except enrollment) check for it themselves.
func ServerTLS(certPEM, keyPEM, caPEM []byte) (*tls.Config, error) {
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("invalid CA certificate")
	}
	// The CA travels in the chain so that enrolling devices can pin it by fingerprint.
	if b, _ := pem.Decode(caPEM); b != nil {
		cert.Certificate = append(cert.Certificate, b.Bytes)
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{cert},
		ClientCAs:    pool,
		ClientAuth:   tls.VerifyClientCertIfGiven,
	}, nil
}

// ClientTLS builds a device's TLS config. With empty certPEM it only verifies the hub (used for enrollment).
func ClientTLS(certPEM, keyPEM, caPEM []byte) (*tls.Config, error) {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("invalid CA certificate")
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: pool}
	if len(certPEM) > 0 {
		cert, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			return nil, err
		}
		cfg.Certificates = []tls.Certificate{cert}
	}
	return cfg, nil
}

// Fingerprint returns "sha256:<hex>" of the first certificate in certPEM.
func Fingerprint(certPEM []byte) (string, error) {
	b, _ := pem.Decode(certPEM)
	if b == nil {
		return "", errors.New("no certificate")
	}
	return fingerprintDER(b.Bytes), nil
}

func fingerprintDER(der []byte) string {
	sum := sha256.Sum256(der)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// FirstContactTLS accepts any hub that presents its own CA, for a device that has no fingerprint yet. It
// protects from nobody: the hub has to prove itself afterwards, see package join.
func FirstContactTLS() *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			_, err := PresentedCA(cs)
			return err
		},
	}
}

// PresentedCA returns the fingerprint of the CA that a hub presented and that signed its certificate.
func PresentedCA(cs tls.ConnectionState) (string, error) {
	for i, c := range cs.PeerCertificates {
		if i == 0 || !c.IsCA {
			continue
		}
		pool := x509.NewCertPool()
		pool.AddCert(c)
		_, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: pool, DNSName: cs.ServerName})
		if err == nil {
			return fingerprintDER(c.Raw), nil
		}
		if errors.As(err, &x509.HostnameError{}) {
			return "", err
		}
	}
	return "", errors.New("this is no pcn hub")
}

// EnrollTLS verifies the hub before a device has its CA: the hub must present a CA certificate with
// the given fingerprint (printed by "pcn-hub code") that signed its server certificate.
func EnrollTLS(fingerprint string) (*tls.Config, error) {
	want := strings.ToLower(strings.TrimSpace(fingerprint))
	if !strings.HasPrefix(want, "sha256:") || len(want) != len("sha256:")+64 {
		return nil, fmt.Errorf("CA fingerprint must look like sha256:<64 hex characters>")
	}
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		// Standard verification needs a root we do not have yet; VerifyConnection does it instead.
		InsecureSkipVerify: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("hub sent no certificate")
			}
			var ca *x509.Certificate
			for _, c := range cs.PeerCertificates[1:] {
				if subtle.ConstantTimeCompare([]byte(fingerprintDER(c.Raw)), []byte(want)) == 1 && c.IsCA {
					ca = c
				}
			}
			if ca == nil {
				return errors.New("hub CA does not match the expected fingerprint")
			}
			pool := x509.NewCertPool()
			pool.AddCert(ca)
			_, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: pool, DNSName: cs.ServerName})
			return err
		},
	}, nil
}
