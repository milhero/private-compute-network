package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/surface"
)

// newSurface wires the attack surface monitor to the store and the event stream. hub.yml sets
// its configuration before it runs.
func (s *Server) newSurface() *surface.Monitor {
	last, _, err := s.Store.LastSurface()
	if err != nil {
		s.Log.Error("load last surface report", "err", err)
	}
	m := surface.New(surface.Config{}, last, s.Log)
	m.Devices = s.Store.Devices
	m.Save = s.Store.SaveSurface
	m.Notify = func(r api.SurfaceReport) {
		if len(r.Changes) > 0 {
			_ = s.Store.Audit("hub", "surface", "", strings.Join(r.Changes, "; "))
			s.Log.Warn("attack surface changed", "changes", strings.Join(r.Changes, "; "))
		}
		s.Events.Publish(api.Event{Type: api.EventSurface, At: time.Now().UTC(), Surface: &r})
	}
	return m
}

func (s *Server) getSurface(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Surface.Report())
}

func (s *Server) checkSurface(w http.ResponseWriter, r *http.Request) {
	if len(s.Surface.Cfg.Targets) == 0 {
		writeError(w, http.StatusConflict, api.ErrCodeConflict, "no surface targets in hub.yml")
		return
	}
	if s.Surface.Trigger() {
		_ = s.Store.Audit(identity(r).Name, "surface-check", "", "")
	}
	writeJSON(w, http.StatusAccepted, s.Surface.Report())
}

func (s *Server) probeResult(w http.ResponseWriter, r *http.Request) {
	var res api.ProbeResult
	if !readJSON(w, r, &res) {
		return
	}
	if err := s.Surface.Deliver(identity(r).Name, r.PathValue("id"), res); errors.Is(err, surface.ErrUnknownProbe) {
		writeError(w, http.StatusNotFound, api.ErrCodeNotFound, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
