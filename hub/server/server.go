// Package server is the hub's HTTPS API.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/blobs"
	"github.com/milhero/private-compute-network/hub/loadhist"
	"github.com/milhero/private-compute-network/hub/sched"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/hub/surface"
	"github.com/milhero/private-compute-network/hub/wol"
	"github.com/milhero/private-compute-network/internal/pki"
)

// LeasePoll is how long a lease request waits for work.
const LeasePoll = 25 * time.Second

// Server serves the v1 API.
type Server struct {
	Store  *store.Store
	Blobs  *blobs.Store
	CA     *pki.CA
	Sched  *sched.Scheduler
	Events *Broker
	// Load keeps the last hour of CPU load per device for the apps.
	Load  *loadhist.History
	Waker *wol.Waker
	// Surface checks open ports from outside; hub.yml configures it.
	Surface *surface.Monitor
	Log     *slog.Logger
	// LeasePoll can be shortened in tests.
	LeasePoll time.Duration
	// Recheck is how often an open stream looks whether its device may still have it.
	Recheck time.Duration

	// PublicDigest asks a registry, without a login, for the digest of an image. Tests replace it.
	PublicDigest func(ctx context.Context, ref string) (string, error)

	digests     digestCache
	trees       treeCache
	enrollLimit *rateLimiter
	signers     signerCache
	stopping    chan struct{}
	stopOnce    sync.Once
}

// New wires a server; it also becomes the scheduler's notifier.
func New(st *store.Store, bl *blobs.Store, ca *pki.CA, log *slog.Logger) *Server {
	s := &Server{Store: st, Blobs: bl, CA: ca, Events: NewBroker(), Load: loadhist.New(time.Hour), Log: log, LeasePoll: LeasePoll, Recheck: 5 * time.Second, enrollLimit: newRateLimiter(20, time.Minute), stopping: make(chan struct{})}
	s.Waker = &wol.Waker{Store: st}
	s.Sched = sched.New(st, s, log)
	s.Sched.BlobSize = bl.Size
	s.Sched.WakeDevice = s.autoWake
	s.Surface = s.newSurface()
	s.recallLoad()
	return s
}

// recallLoad fills the load curves from the stored measurements, so that they do not start empty
// each time the hub does.
func (s *Server) recallLoad() {
	devices, err := s.Store.Devices()
	if err != nil {
		s.Log.Warn("cannot read the last load", "err", err)
		return
	}
	for _, d := range devices {
		points, err := s.Store.Measurements(d.Name, time.Minute, s.Store.Now().Add(-time.Hour))
		if err != nil {
			s.Log.Warn("cannot read the last load", "device", d.Name, "err", err)
			continue
		}
		for _, p := range points {
			if cpu, ok := p.Values[api.SensorCPU]; ok {
				s.Load.Add(d.Name, p.At, cpu.Mean, max(cpu.Mean, p.Values[api.SensorGPU].Mean))
			}
		}
	}
}

// Stop ends waiting lease requests, event streams and followed logs, so that a shutdown does not
// wait for them. Agents and clients reconnect on their own.
func (s *Server) Stop() { s.stopOnce.Do(func() { close(s.stopping) }) }

// JobChanged publishes a job update.
func (s *Server) JobChanged(j api.Job) {
	s.Events.Publish(api.Event{Type: api.EventJob, At: time.Now().UTC(), Job: &j})
}

func (s *Server) deviceChanged(name string) {
	if d, err := s.Store.Device(name); err == nil {
		if devs, err := s.Store.Devices(); err == nil && len(d.Running) > 0 {
			d.BusyUntil = s.Sched.BusyUntil(devs)[name]
		}
		s.Events.Publish(api.Event{Type: api.EventDevice, At: time.Now().UTC(), Device: &d})
	}
}

// Handler returns the routed API.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	any := []api.Role{api.RoleAgent, api.RoleClient, api.RoleObserver, api.RoleOperator, api.RoleSubmit}
	client := []api.Role{api.RoleClient}
	submit := []api.Role{api.RoleClient, api.RoleSubmit}
	agent := []api.Role{api.RoleAgent}
	admin := []api.Role{api.RoleAdmin}
	// watch may see the network and pause or wake devices: the owner's machines, Home Assistant
	// and computers with the desktop app.
	watch := []api.Role{api.RoleClient, api.RoleObserver, api.RoleOperator}

	mux.HandleFunc("POST /v1/enroll", s.enroll)
	mux.Handle("POST /v1/renew", s.auth(any, s.renew))
	mux.HandleFunc("POST /v1/join", s.join)
	mux.Handle("POST /v1/invitations", s.auth(admin, s.invite))
	mux.Handle("GET /v1/invitations", s.auth(admin, s.listInvitations))
	mux.Handle("GET /v1/invitations/{id}", s.auth(admin, s.getInvitation))
	mux.Handle("POST /v1/invitations/{id}/confirm", s.auth(admin, s.confirmInvitation))
	mux.Handle("DELETE /v1/invitations/{id}", s.auth(admin, s.withdrawInvitation))
	mux.Handle("DELETE /v1/devices/{name}", s.auth(admin, s.removeDevice))
	mux.Handle("GET /v1/health", s.auth(any, s.health))

	mux.Handle("GET /v1/devices", s.auth(any, s.listDevices))
	mux.Handle("POST /v1/devices/{name}/pause", s.auth(watch, s.pauseDevice))
	mux.Handle("PUT /v1/devices/{name}/extension", s.auth(watch, s.extendDevice))
	mux.Handle("DELETE /v1/devices/{name}/extension", s.auth(watch, s.endExtension))
	mux.Handle("POST /v1/devices/{name}/wake", s.auth(watch, s.wakeDevice))
	mux.Handle("PUT /v1/devices/{name}/wake", s.auth(watch, s.setWake))

	mux.Handle("GET /v1/stats", s.auth(watch, s.stats))
	mux.Handle("GET /v1/load", s.auth(watch, s.load))
	mux.Handle("GET /v1/devices/{name}/measurements", s.auth(watch, s.measurements))
	mux.Handle("PUT /v1/devices/{name}/appearance", s.auth(watch, s.setAppearance))
	mux.Handle("GET /v1/surface", s.auth(watch, s.getSurface))
	mux.Handle("POST /v1/surface/check", s.auth(watch, s.checkSurface))
	mux.Handle("POST /v1/surface/probes/{id}", s.auth(agent, s.probeResult))

	mux.Handle("POST /v1/jobs", s.auth(submit, s.submit))
	mux.Handle("GET /v1/jobs", s.auth(any, s.listJobs))
	mux.Handle("GET /v1/jobs/{id}", s.auth(any, s.getJob))
	mux.Handle("GET /v1/jobs/{id}/logs", s.auth(any, s.getLogs))
	mux.Handle("GET /v1/jobs/{id}/attestation", s.auth(submit, s.getAttestation))
	mux.Handle("POST /v1/jobs/{id}/cancel", s.auth([]api.Role{api.RoleClient, api.RoleSubmit, api.RoleOperator}, s.cancelJob))
	mux.Handle("PUT /v1/jobs/{id}/placement", s.auth([]api.Role{api.RoleClient, api.RoleOperator}, s.placeJob))
	mux.Handle("POST /v1/jobs/report-local", s.auth(submit, s.reportLocal))
	mux.Handle("POST /v1/estimate", s.auth([]api.Role{api.RoleClient, api.RoleObserver, api.RoleOperator, api.RoleSubmit}, s.estimate))

	mux.Handle("POST /v1/agent/heartbeat", s.auth(agent, s.heartbeat))
	mux.Handle("POST /v1/agent/lease", s.auth(agent, s.lease))
	mux.Handle("POST /v1/jobs/{id}/start", s.auth(agent, s.startJob))
	mux.Handle("POST /v1/jobs/{id}/logs", s.auth(agent, s.appendLogs))
	mux.Handle("POST /v1/jobs/{id}/finish", s.auth(agent, s.finishJob))

	mux.Handle("PUT /v1/blobs/{sha}", s.auth([]api.Role{api.RoleClient, api.RoleAgent, api.RoleSubmit}, s.putBlob))
	mux.Handle("GET /v1/blobs/{sha}", s.auth([]api.Role{api.RoleClient, api.RoleAgent, api.RoleSubmit}, s.getBlob))

	mux.Handle("PUT /v1/secrets/{project}/{name}", s.auth(client, s.putSecret))
	mux.Handle("GET /v1/toolboxes", s.auth(any, s.listToolboxes))
	mux.Handle("PUT /v1/toolboxes/{name}/{version}/{arch}", s.auth(client, s.putToolbox))
	mux.Handle("GET /v1/audit", s.auth(client, s.listAudit))
	mux.Handle("GET /v1/events", s.auth(any, s.events))
	return mux
}

// Maintain runs periodic cleanup of blobs and old logs until ctx ends.
func (s *Server) Maintain(ctx context.Context, snapshotKeep, resultKeep, logKeep time.Duration) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		keep, err := s.Store.ReferencedBlobs(snapshotKeep.Milliseconds(), resultKeep.Milliseconds())
		if err == nil {
			if n, err := s.Blobs.GC(func(sha string) bool { return keep[sha] }, time.Hour); err != nil {
				s.Log.Error("blob gc", "err", err)
			} else if n > 0 {
				s.Log.Info("blob gc", "removed", n)
			}
		}
		if err := s.Store.PruneLogs(time.Now().Add(-logKeep)); err != nil {
			s.Log.Error("log prune", "err", err)
		}
		if err := s.Store.PruneMeasurements(); err != nil {
			s.Log.Error("measurement prune", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, api.APIError{Code: code, Message: msg})
}

// storeError maps store errors to HTTP responses.
func (s *Server) storeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound), errors.Is(err, blobs.ErrNotFound):
		writeError(w, http.StatusNotFound, api.ErrCodeNotFound, err.Error())
	case errors.Is(err, store.ErrStaleLease):
		writeError(w, http.StatusConflict, api.ErrCodeStaleLease, err.Error())
	case errors.Is(err, store.ErrInvalidState), errors.Is(err, blobs.ErrMismatch), errors.Is(err, blobs.ErrInvalid):
		writeError(w, http.StatusConflict, api.ErrCodeConflict, err.Error())
	case errors.Is(err, store.ErrCodeInvalid):
		writeError(w, http.StatusForbidden, api.ErrCodeForbidden, err.Error())
	case errors.Is(err, blobs.ErrQuota), errors.Is(err, blobs.ErrDiskFull):
		writeError(w, http.StatusInsufficientStorage, api.ErrCodeQuota, err.Error())
	default:
		s.Log.Error("request failed", "err", err)
		writeError(w, http.StatusInternalServerError, api.ErrCodeInternal, "internal error")
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	return true
}
