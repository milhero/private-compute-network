// Package client talks to the hub API over mutual TLS. It is used by the agent, the CLI and the
// local API that desktop apps reach.
package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/lan"
	"github.com/milhero/private-compute-network/internal/pki"
)

// Timeouts.
const (
	ConnectTimeout = 5 * time.Second
	CallTimeout    = 30 * time.Second
	LeaseTimeout   = 40 * time.Second
)

// Error is a non-2xx answer from the hub.
type Error struct {
	Status int
	api.APIError
}

func (e *Error) Error() string { return fmt.Sprintf("hub: %s (%d)", e.APIError.Error(), e.Status) }

// IsCode reports whether err is a hub error with the given code.
func IsCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

// IsUnreachable reports whether err means the hub could not be reached at all (as opposed to the
// hub answering with an error).
func IsUnreachable(err error) bool {
	if err == nil {
		return false
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Status == http.StatusBadGateway || e.Status == http.StatusServiceUnavailable || e.Status == http.StatusGatewayTimeout
	}
	return !errors.Is(err, context.Canceled)
}

// Client is a hub connection.
type Client struct {
	base *url.URL
	tls  *tls.Config
	// http is replaced when the certificate changes: a connection keeps the certificate it was
	// opened with, and one kept busy by a long poll is never idle long enough to be closed.
	http atomic.Pointer[http.Client]
	cert atomic.Pointer[tls.Certificate]
	// lastIP is where a hub on the local network last answered.
	lastIP atomic.Pointer[netip.Addr]
}

// New connects with an enrolled identity.
func New(id config.Identity) (*Client, error) {
	caPEM, err := os.ReadFile(id.CAPath())
	if err != nil {
		return nil, fmt.Errorf("read hub CA: %w", err)
	}
	certPEM, err := os.ReadFile(id.CertPath())
	if err != nil {
		return nil, err
	}
	keyPEM, err := os.ReadFile(id.KeyPath())
	if err != nil {
		return nil, err
	}
	cfg, err := pki.ClientTLS(nil, nil, caPEM)
	if err != nil {
		return nil, err
	}
	c, err := newClient(id.Hub, cfg)
	if err != nil {
		return nil, err
	}
	cfg.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return c.cert.Load(), nil }
	if err := c.SetCertificate(certPEM, keyPEM); err != nil {
		return nil, err
	}
	return c, nil
}

// SetCertificate swaps the client certificate, e.g. after renewal, without reconnecting by hand.
func (c *Client) SetCertificate(certPEM, keyPEM []byte) error {
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return err
	}
	c.cert.Store(&cert)
	// Requests from now on open new connections with the new certificate; requests under way
	// finish on the old ones, which close once idle.
	if old := c.http.Swap(c.newHTTP()); old != nil {
		old.CloseIdleConnections()
	}
	return nil
}

func newClient(hub string, cfg *tls.Config) (*Client, error) {
	u, err := url.Parse(hub)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("hub must be an https URL, got %q", hub)
	}
	c := &Client{base: u, tls: cfg}
	c.http.Store(c.newHTTP())
	return c, nil
}

func (c *Client) newHTTP() *http.Client {
	tr := &http.Transport{
		DialContext:           c.dial,
		TLSClientConfig:       c.tls,
		TLSHandshakeTimeout:   10 * time.Second,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
		ExpectContinueTimeout: time.Second,
	}
	// The hub never redirects; following one would send the request somewhere it was not meant for.
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &http.Client{Transport: tr, CheckRedirect: noRedirect}
}

// lookupTimeout is how long a hub on the local network may take to answer to its name.
const lookupTimeout = 1500 * time.Millisecond

// dial opens a connection to the hub. A hub on the local network has a name instead of a fixed
// address and is looked up for every connection, because its address changes with the network.
func (c *Client) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: ConnectTimeout, KeepAlive: 30 * time.Second}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || !lan.IsHubName(host) {
		return d.DialContext(ctx, network, addr)
	}
	lctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	ip, err := lan.Lookup(lctx, host)
	cancel()
	if err == nil {
		conn, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			c.lastIP.Store(&ip)
		}
		return conn, err
	}
	// Nobody answered: multicast may be lost or blocked, or this machine is the hub and has no
	// network. Whoever answers instead still has to show the hub's certificate.
	if last := c.lastIP.Load(); last != nil {
		if conn, err := d.DialContext(ctx, network, net.JoinHostPort(last.String(), port)); err == nil {
			return conn, nil
		}
	}
	if conn, err := d.DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port)); err == nil {
		return conn, nil
	}
	conn, derr := d.DialContext(ctx, network, addr)
	if derr != nil {
		return nil, fmt.Errorf("%s: %w", host, err)
	}
	return conn, nil
}

// Enroll redeems a one-time code. The hub is trusted only if it presents the CA with fingerprint.
func Enroll(ctx context.Context, hub, fingerprint string, req api.EnrollRequest) (api.EnrollResponse, error) {
	// Written as the hub printed it or in capitals: the same fingerprint either way.
	fingerprint = strings.ToLower(strings.TrimSpace(fingerprint))
	cfg, err := pki.EnrollTLS(fingerprint)
	if err != nil {
		return api.EnrollResponse{}, err
	}
	c, err := newClient(hub, cfg)
	if err != nil {
		return api.EnrollResponse{}, err
	}
	var resp api.EnrollResponse
	err = c.call(ctx, http.MethodPost, "/v1/enroll", req, &resp)
	if err == nil {
		if fp, ferr := pki.Fingerprint([]byte(resp.CAPEM)); ferr != nil || fp != fingerprint {
			return api.EnrollResponse{}, errors.New("hub answered with a different CA than it presented")
		}
	}
	return resp, err
}

// URL returns the hub address.
func (c *Client) URL() string { return c.base.String() }

func (c *Client) request(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	u := *c.base
	if p, q, ok := strings.Cut(path, "?"); ok {
		u.Path, u.RawQuery = p, q
	} else {
		u.Path = path
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Load().Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		e := &Error{Status: resp.StatusCode}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if json.Unmarshal(b, &e.APIError) != nil || e.Code == "" {
			e.Code, e.Message = "http_"+strconv.Itoa(resp.StatusCode), string(bytes.TrimSpace(b))
		}
		return nil, e
	}
	return resp, nil
}

// call sends JSON and decodes JSON. A context without deadline gets CallTimeout.
func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, CallTimeout)
		defer cancel()
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	resp, err := c.request(ctx, method, path, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil || resp.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Do sends a raw request (used by the local API to forward calls). The caller closes the body.
func (c *Client) Do(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	return c.request(ctx, method, path, body)
}

func (c *Client) Health(ctx context.Context) (h api.Health, err error) {
	return h, c.call(ctx, http.MethodGet, "/v1/health", nil, &h)
}

func (c *Client) Devices(ctx context.Context) (d []api.Device, err error) {
	return d, c.call(ctx, http.MethodGet, "/v1/devices", nil, &d)
}

// Measurements returns what a device measured over the last hours.
func (c *Client) Measurements(ctx context.Context, device string, hours int) (m api.DeviceMeasurements, err error) {
	return m, c.call(ctx, http.MethodGet, "/v1/devices/"+url.PathEscape(device)+"/measurements?hours="+strconv.Itoa(hours), nil, &m)
}

// JobQuery filters the job list.
type JobQuery struct {
	States  []api.JobState
	Project string
	Device  string
	Limit   int
}

func (c *Client) Jobs(ctx context.Context, q JobQuery) (jobs []api.Job, err error) {
	v := url.Values{}
	if len(q.States) > 0 {
		states := make([]string, len(q.States))
		for i, st := range q.States {
			states[i] = string(st)
		}
		v.Set("state", strings.Join(states, ","))
	}
	if q.Project != "" {
		v.Set("project", q.Project)
	}
	if q.Device != "" {
		v.Set("device", q.Device)
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	return jobs, c.call(ctx, http.MethodGet, "/v1/jobs?"+v.Encode(), nil, &jobs)
}

func (c *Client) Job(ctx context.Context, id string) (j api.Job, err error) {
	return j, c.call(ctx, http.MethodGet, "/v1/jobs/"+url.PathEscape(id), nil, &j)
}

// Logs streams a job's log from offset; with follow it keeps going until the job ends.
func (c *Client) Logs(ctx context.Context, id string, offset int64, follow bool) (io.ReadCloser, error) {
	p := "/v1/jobs/" + url.PathEscape(id) + "/logs?offset=" + strconv.FormatInt(offset, 10)
	if follow {
		p += "&follow=1"
	}
	resp, err := c.request(ctx, http.MethodGet, p, nil)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

// Events opens the live event stream (server-sent events).
func (c *Client) Events(ctx context.Context) (io.ReadCloser, error) {
	resp, err := c.request(ctx, http.MethodGet, "/v1/events", nil)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

func (c *Client) Submit(ctx context.Context, req api.SubmitRequest) (j api.Job, err error) {
	return j, c.call(ctx, http.MethodPost, "/v1/jobs", req, &j)
}

// Estimate asks where a job would finish first, without submitting it.
func (c *Client) Estimate(ctx context.Context, req api.EstimateRequest) (e api.Estimate, err error) {
	return e, c.call(ctx, http.MethodPost, "/v1/estimate", req, &e)
}

func (c *Client) Cancel(ctx context.Context, id string) (j api.Job, err error) {
	return j, c.call(ctx, http.MethodPost, "/v1/jobs/"+url.PathEscape(id)+"/cancel", nil, &j)
}

func (c *Client) ReportLocal(ctx context.Context, rep api.LocalReport) (j api.Job, err error) {
	return j, c.call(ctx, http.MethodPost, "/v1/jobs/report-local", rep, &j)
}

func (c *Client) Pause(ctx context.Context, device string, mode api.PauseMode) (d api.Device, err error) {
	return d, c.call(ctx, http.MethodPost, "/v1/devices/"+url.PathEscape(device)+"/pause", api.PauseRequest{Mode: mode}, &d)
}

// Wake sends Wake-on-LAN to a device through the hub.
func (c *Client) Wake(ctx context.Context, device string) (d api.Device, err error) {
	return d, c.call(ctx, http.MethodPost, "/v1/devices/"+url.PathEscape(device)+"/wake", nil, &d)
}

// SetWake changes how the hub wakes a device.
func (c *Client) SetWake(ctx context.Context, device string, w api.WakeSettings) (d api.Device, err error) {
	return d, c.call(ctx, http.MethodPut, "/v1/devices/"+url.PathEscape(device)+"/wake", w, &d)
}

func (c *Client) PutSecret(ctx context.Context, project, name, value string) error {
	ctx, cancel := context.WithTimeout(ctx, CallTimeout)
	defer cancel()
	resp, err := c.request(ctx, http.MethodPut, "/v1/secrets/"+url.PathEscape(project)+"/"+url.PathEscape(name), bytes.NewReader([]byte(value)))
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// PutBlob uploads content whose SHA-256 is sha.
func (c *Client) PutBlob(ctx context.Context, r io.Reader, sha string, size int64) error {
	u := *c.base
	u.Path = "/v1/blobs/" + sha
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u.String(), r)
	if err != nil {
		return err
	}
	req.ContentLength = size
	resp, err := c.http.Load().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		e := &Error{Status: resp.StatusCode}
		if json.NewDecoder(resp.Body).Decode(&e.APIError) != nil {
			e.Code = "http_" + strconv.Itoa(resp.StatusCode)
		}
		return e
	}
	return nil
}

// PutFile uploads a file and returns its SHA-256.
func (c *Client) PutFile(ctx context.Context, path string) (sha string, size int64, err error) {
	sha, size, err = HashFile(path)
	if err != nil {
		return "", 0, err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	return sha, size, c.PutBlob(ctx, f, sha, size)
}

// HashFile returns the SHA-256 and size of a file.
func HashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// Blob downloads a blob. The caller closes it.
func (c *Client) Blob(ctx context.Context, sha string) (io.ReadCloser, error) {
	resp, err := c.request(ctx, http.MethodGet, "/v1/blobs/"+sha, nil)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

// ProbeResult answers the hub's request to check open ports.
func (c *Client) ProbeResult(ctx context.Context, id string, r api.ProbeResult) error {
	return c.call(ctx, http.MethodPost, "/v1/surface/probes/"+url.PathEscape(id), r, nil)
}

// Surface returns the latest attack surface report.
func (c *Client) Surface(ctx context.Context) (r api.SurfaceReport, err error) {
	return r, c.call(ctx, http.MethodGet, "/v1/surface", nil, &r)
}

// CheckSurface starts an attack surface check now.
func (c *Client) CheckSurface(ctx context.Context) (r api.SurfaceReport, err error) {
	return r, c.call(ctx, http.MethodPost, "/v1/surface/check", nil, &r)
}

// Attestation returns the hub's signature over a job's result.
func (c *Client) Attestation(ctx context.Context, job string) (a api.Attestation, err error) {
	return a, c.call(ctx, http.MethodGet, "/v1/jobs/"+url.PathEscape(job)+"/attestation", nil, &a)
}

func (c *Client) Toolboxes(ctx context.Context) (t []api.ToolboxRef, err error) {
	return t, c.call(ctx, http.MethodGet, "/v1/toolboxes", nil, &t)
}

func (c *Client) PutToolbox(ctx context.Context, name, version, arch, blob string) (t api.ToolboxRef, err error) {
	p := "/v1/toolboxes/" + url.PathEscape(name) + "/" + url.PathEscape(version) + "/" + url.PathEscape(arch)
	return t, c.call(ctx, http.MethodPut, p, map[string]string{"blob": blob}, &t)
}

func (c *Client) Audit(ctx context.Context, limit int) (a []api.AuditEntry, err error) {
	return a, c.call(ctx, http.MethodGet, "/v1/audit?limit="+strconv.Itoa(limit), nil, &a)
}

func (c *Client) Renew(ctx context.Context, csrPEM []byte) (r api.EnrollResponse, err error) {
	return r, c.call(ctx, http.MethodPost, "/v1/renew", api.RenewRequest{CSRPEM: string(csrPEM)}, &r)
}

func (c *Client) Heartbeat(ctx context.Context, hb api.Heartbeat) (r api.HeartbeatResponse, err error) {
	return r, c.call(ctx, http.MethodPost, "/v1/agent/heartbeat", hb, &r)
}

// Lease waits up to 25 s for a job. It returns nil when there is none.
func (c *Client) Lease(ctx context.Context) (*api.Lease, error) {
	ctx, cancel := context.WithTimeout(ctx, LeaseTimeout)
	defer cancel()
	resp, err := c.request(ctx, http.MethodPost, "/v1/agent/lease", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	var l api.Lease
	return &l, json.NewDecoder(resp.Body).Decode(&l)
}

func (c *Client) Start(ctx context.Context, id string, gen int64) error {
	return c.call(ctx, http.MethodPost, "/v1/jobs/"+url.PathEscape(id)+"/start", map[string]int64{"lease_gen": gen}, nil)
}

func (c *Client) AppendLogs(ctx context.Context, id string, gen, seq int64, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, CallTimeout)
	defer cancel()
	p := fmt.Sprintf("/v1/jobs/%s/logs?seq=%d&lease_gen=%d", url.PathEscape(id), seq, gen)
	resp, err := c.request(ctx, http.MethodPost, p, bytes.NewReader(data))
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func (c *Client) Finish(ctx context.Context, id string, rep api.FinishReport) error {
	return c.call(ctx, http.MethodPost, "/v1/jobs/"+url.PathEscape(id)+"/finish", rep, nil)
}
