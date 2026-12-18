package server

import (
	"net/http"
	"slices"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/stats"
)

// stats serves job counts by hour or day with the time saved against the baseline devices.
func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	q, err := stats.ParseQuery(r.URL.Query(), s.Store.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, err.Error())
		return
	}
	jobs, err := s.Store.FinishedJobs(q.From, q.To)
	if err != nil {
		s.storeError(w, err)
		return
	}
	devices, err := s.Store.Devices()
	if err != nil {
		s.storeError(w, err)
		return
	}
	tag := s.Sched.BaselineTag
	have := slices.ContainsFunc(devices, func(d api.Device) bool { return slices.Contains(d.Tags, tag) })
	writeJSON(w, http.StatusOK, stats.Compute(q, jobs, tag, have))
}
