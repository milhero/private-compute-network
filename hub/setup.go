package main

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"

	"go.yaml.in/yaml/v3"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/internal/lan"
	"github.com/milhero/private-compute-network/internal/pki"
)

type setupOptions struct {
	Hosts           []string
	Discovery       bool
	DataDir, Listen string
	BlobQuota       api.Bytes
}

// setupHub creates the CA, the server certificate, the master key and hub.yml, and returns the
// address devices use.
func setupHub(configPath string, o setupOptions) (url string, err error) {
	dir := filepath.Dir(configPath)
	if _, err := os.Stat(filepath.Join(dir, "ca", "ca.key")); err == nil {
		return "", errors.New("a CA already exists in " + dir + "; refusing to overwrite it")
	}
	if len(o.Hosts) == 0 && !o.Discovery {
		return "", errors.New("without --hosts devices can only find the hub with --discovery")
	}
	c := defaults()
	c.Hosts, c.Discovery, c.DataDir, c.Listen, c.dir = o.Hosts, o.Discovery, o.DataDir, o.Listen, dir
	if _, err := c.port(); err != nil {
		return "", err
	}
	ca, err := pki.NewCA("pcn CA", pki.CAValidity)
	if err != nil {
		return "", err
	}
	if err := ca.Save(filepath.Join(dir, "ca")); err != nil {
		return "", err
	}
	if err := writeServerCert(c, ca); err != nil {
		return "", err
	}
	if _, err := store.LoadOrCreateMasterKey(c.path("master.key")); err != nil {
		return "", err
	}
	settings := map[string]any{"listen": c.Listen, "data_dir": c.DataDir, "blob_quota": o.BlobQuota.String(),
		"snapshot_retention": "1h", "result_retention": "168h", "log_retention": "720h"}
	if len(c.Hosts) > 0 {
		settings["hosts"] = c.Hosts
	}
	if c.Discovery {
		settings["discovery"] = true
	}
	b, err := yaml.Marshal(settings)
	if err != nil {
		return "", err
	}
	if err := pki.WriteFileAtomic(configPath, b, 0o640); err != nil {
		return "", err
	}
	fp, err := pki.Fingerprint(ca.CertPEM)
	return c.url(fp), err
}

// names are what the server certificate is valid for.
func (c Config) names(caPEM []byte) ([]string, error) {
	if !c.Discovery {
		return c.Hosts, nil
	}
	fp, err := pki.Fingerprint(caPEM)
	if err != nil {
		return nil, err
	}
	return append(append([]string{}, c.Hosts...), lan.HubName(fp)), nil
}

func (c Config) port() (uint16, error) {
	_, s, err := net.SplitHostPort(c.Listen)
	if err != nil {
		return 0, fmt.Errorf("listen: %w", err)
	}
	p, err := strconv.ParseUint(s, 10, 16)
	if err != nil || p == 0 {
		return 0, fmt.Errorf("listen: %q is not a port", s)
	}
	return uint16(p), nil
}

// url is the hub's address for a new device: a fixed one when there is any.
func (c Config) url(fingerprint string) string {
	host := "<hub address>"
	switch {
	case len(c.Hosts) > 0:
		host = c.Hosts[0]
	case c.Discovery:
		host = lan.HubName(fingerprint)
	}
	_, port, _ := net.SplitHostPort(c.Listen)
	return "https://" + net.JoinHostPort(host, port)
}

func (c Config) announcer(caPEM []byte, log *slog.Logger) (*lan.Announcer, error) {
	fp, err := pki.Fingerprint(caPEM)
	if err != nil {
		return nil, err
	}
	port, err := c.port()
	if err != nil {
		return nil, err
	}
	return &lan.Announcer{Name: lan.HubName(fp), Port: port, CA: fp, Log: log}, nil
}
