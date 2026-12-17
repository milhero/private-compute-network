package server

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
)

func (s *Server) submit(w http.ResponseWriter, r *http.Request) {
	id := identity(r)
	var req api.SubmitRequest
	if !readJSON(w, r, &req) {
		return
	}
	req.Spec.ApplyDefaults()
	if err := req.Spec.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, err.Error())
		return
	}
	if !s.Blobs.Has(req.SnapshotBlob) {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "snapshot blob not uploaded")
		return
	}
	if len(req.Spec.Secrets) > 0 {
		if _, err := s.Store.Secrets(req.Spec.Project, req.Spec.Secrets); err != nil {
			writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, err.Error())
			return
		}
	}
	if req.Device != "" {
		if _, err := s.Store.Device(req.Device); err != nil {
			writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "unknown device "+req.Device)
			return
		}
	}
	j, err := s.Store.CreateJob(req, id.Name)
	if err != nil {
		s.storeError(w, err)
		return
	}
	_ = s.Store.Audit(id.Name, "submit", j.ID, j.Spec.Project+"/"+j.Spec.Name)
	s.JobChanged(j)
	s.Sched.Kick()
	writeJSON(w, http.StatusCreated, j)
}

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.JobFilter{Project: q.Get("project"), Device: q.Get("device")}
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	for _, st := range strings.Split(q.Get("state"), ",") {
		if st != "" {
			f.States = append(f.States, api.JobState(st))
		}
	}
	jobs, err := s.Store.Jobs(f)
	if err != nil {
		s.storeError(w, err)
		return
	}
	if jobs == nil {
		jobs = []api.Job{}
	}
	writeJSON(w, http.StatusOK, jobs)
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	j, err := s.Store.Job(r.PathValue("id"))
	if err != nil {
		s.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, j)
}

// getLogs returns the log from an offset; with follow=1 it keeps streaming until the job ends.
func (s *Server) getLogs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	offset, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	follow := r.URL.Query().Get("follow") == "1"
	j, err := s.Store.Job(id)
	if err != nil {
		s.storeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	rc := http.NewResponseController(w)
	for {
		data, err := s.Store.Logs(id, offset)
		if err != nil {
			return
		}
		if len(data) > 0 {
			if _, err := w.Write(data); err != nil {
				return
			}
			offset += int64(len(data))
			_ = rc.Flush()
		}
		if !follow || j.State.Terminal() {
			if follow && len(data) > 0 {
				continue
			}
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(400 * time.Millisecond):
		}
		if j, err = s.Store.Job(id); err != nil {
			return
		}
	}
}

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	j, err := s.Store.Cancel(r.PathValue("id"))
	if err != nil {
		s.storeError(w, err)
		return
	}
	_ = s.Store.Audit(identity(r).Name, "cancel", j.ID, "")
	s.JobChanged(j)
	writeJSON(w, http.StatusOK, j)
}

func (s *Server) reportLocal(w http.ResponseWriter, r *http.Request) {
	id := identity(r)
	var rep api.LocalReport
	if !readJSON(w, r, &rep) {
		return
	}
	rep.Spec.ApplyDefaults()
	if err := rep.Spec.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, err.Error())
		return
	}
	j, err := s.Store.RecordLocal(rep, id.Name)
	if err != nil {
		s.storeError(w, err)
		return
	}
	_ = s.Store.Audit(id.Name, "report-local", j.ID, j.Spec.Project+"/"+j.Spec.Name+" "+string(j.State))
	s.JobChanged(j)
	writeJSON(w, http.StatusCreated, j)
}

type leaseRef struct {
	LeaseGen int64 `json:"lease_gen"`
}

func (s *Server) startJob(w http.ResponseWriter, r *http.Request) {
	var ref leaseRef
	if !readJSON(w, r, &ref) {
		return
	}
	j, err := s.Store.Start(r.PathValue("id"), identity(r).Name, ref.LeaseGen)
	if err != nil {
		s.storeError(w, err)
		return
	}
	s.JobChanged(j)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) appendLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	seq, err1 := strconv.ParseInt(q.Get("seq"), 10, 64)
	gen, err2 := strconv.ParseInt(q.Get("lease_gen"), 10, 64)
	if err1 != nil || err2 != nil || seq < 1 {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "seq and lease_gen required")
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
	if err != nil {
		return
	}
	if len(data) > 1<<20 {
		writeError(w, http.StatusRequestEntityTooLarge, api.ErrCodeBadRequest, "log chunk larger than 1 MB")
		return
	}
	if err := s.Store.AppendLog(r.PathValue("id"), identity(r).Name, gen, seq, data); err != nil {
		s.storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) finishJob(w http.ResponseWriter, r *http.Request) {
	id := identity(r)
	var rep api.FinishReport
	if !readJSON(w, r, &rep) {
		return
	}
	if rep.ResultBlob != "" && !s.Blobs.Has(rep.ResultBlob) {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "result blob not uploaded")
		return
	}
	j, err := s.Store.Finish(r.PathValue("id"), id.Name, rep)
	if err != nil {
		s.storeError(w, err)
		return
	}
	_ = s.Store.Audit(id.Name, "finish", j.ID, string(j.State))
	s.JobChanged(j)
	s.deviceChanged(id.Name)
	s.Sched.Kick()
	w.WriteHeader(http.StatusNoContent)
}

// estimate is read-only: it answers where a job would finish first without queueing it.
func (s *Server) estimate(w http.ResponseWriter, r *http.Request) {
	var req api.EstimateRequest
	if !readJSON(w, r, &req) {
		return
	}
	req.Spec.ApplyDefaults()
	if err := req.Spec.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, err.Error())
		return
	}
	est, err := s.Sched.Estimate(req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, api.ErrCodeInternal, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, est)
}
