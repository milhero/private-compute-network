package server

import (
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/sched"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/internal/snapshot"
)

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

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
	if req.Spec.Shards > 1 && req.Spec.Shard == 0 {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "a split job is submitted one part at a time, with shard set")
		return
	}
	if !s.maySubmit(w, id, req.Spec.Project) {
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
	if !validTree(w, req.Tree) {
		return
	}
	if req.Spec.Reuse > 0 {
		var err error
		// Without a list of its files a snapshot equals no other, and the job runs.
		if req.Tree, err = s.treeOf(req.SnapshotBlob); err != nil && !errors.Is(err, snapshot.ErrTooManyFiles) {
			writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "snapshot: "+err.Error())
			return
		}
		// A job sent to one device is meant to run there. A repeated submit gets the job it already has.
		_, err = s.Store.SubmittedJob(id.Name, req.Key)
		if first := req.Key == "" || errors.Is(err, store.ErrNotFound); first && !req.Fresh && req.Device == "" {
			if j, ok := s.reuse(r.Context(), req, id); ok {
				_ = s.Store.Audit(id.Name, "reuse", j.ID, j.Spec.Project+"/"+j.Spec.Name+" from "+j.Reused)
				s.JobChanged(j)
				writeJSON(w, http.StatusCreated, j)
				return
			}
		}
	}
	passed := s.passed(id, req)
	j, err := s.Store.CreateJob(req, id.Name)
	if err != nil {
		s.storeError(w, err)
		return
	}
	_ = s.Store.Audit(id.Name, "submit", j.ID, j.Spec.Project+"/"+j.Spec.Name)
	s.JobChanged(j)
	s.Sched.Kick()
	j.Passed = passed
	writeJSON(w, http.StatusCreated, j)
}

func validTree(w http.ResponseWriter, tree string) bool {
	if tree != "" && !sha256Hex.MatchString(tree) {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "tree must be a SHA-256")
		return false
	}
	return true
}

// maySubmit checks that a caller without the client role submits only for its own projects.
func (s *Server) maySubmit(w http.ResponseWriter, id Identity, project string) bool {
	if id.full() {
		return true
	}
	d, err := s.Store.Device(id.Name)
	if err != nil || len(d.Projects) == 0 || !projectAllowed(d, project) {
		writeError(w, http.StatusForbidden, api.ErrCodeForbidden, "this device may not submit jobs for project "+project)
		return false
	}
	return true
}

// ownJob loads a job the caller may see in full; observers and strangers get 403.
func (s *Server) ownJob(w http.ResponseWriter, r *http.Request) (api.Job, bool) {
	j, err := s.Store.Job(r.PathValue("id"))
	if err != nil {
		s.storeError(w, err)
		return j, false
	}
	if !identity(r).owns(j) {
		writeError(w, http.StatusForbidden, api.ErrCodeForbidden, "not your job")
		return j, false
	}
	return j, true
}

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	id := identity(r)
	q := r.URL.Query()
	f := store.JobFilter{Project: q.Get("project"), Name: q.Get("name"), Device: q.Get("device")}
	if !id.operates() && !id.Has(api.RoleObserver) {
		f.Owner = id.Name
	}
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	f.Before = q.Get("before")
	for name, t := range map[string]*time.Time{"since": &f.Since, "until": &f.Until} {
		if v := q.Get(name); v != "" {
			var err error
			if *t, err = time.Parse(time.RFC3339, v); err != nil {
				writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, name+" must be a time like 2026-12-18T10:00:00+01:00")
				return
			}
		}
	}
	for _, st := range strings.Split(q.Get("state"), ",") {
		if st != "" {
			f.States = append(f.States, api.JobState(st))
		}
	}
	jobs, err := s.Store.Jobs(f)
	if errors.Is(err, store.ErrUnknownCursor) {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, err.Error())
		return
	}
	if err != nil {
		s.storeError(w, err)
		return
	}
	out := make([]api.Job, 0, len(jobs))
	var outlook func(store.JobRow) sched.Outlook
	for _, j := range jobs {
		if !id.canSee(j) {
			continue
		}
		v := id.view(j)
		if !v.State.Terminal() {
			if outlook == nil {
				outlook = s.Sched.Outlook()
			}
			v = withOutlook(v, s.Store, outlook)
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	id := identity(r)
	j, err := s.Store.Job(r.PathValue("id"))
	if err != nil {
		s.storeError(w, err)
		return
	}
	if !id.canSee(j) {
		writeError(w, http.StatusForbidden, api.ErrCodeForbidden, "not your job")
		return
	}
	v := id.view(j)
	if !v.State.Terminal() {
		v = withOutlook(v, s.Store, s.Sched.Outlook())
	}
	// What was measured is a bonus; without it the job still shows.
	v.Measured, _ = s.Store.Measured(v.ID)
	writeJSON(w, http.StatusOK, v)
}

// withOutlook adds why a queued job waits and when an open job would be done on each device.
func withOutlook(v api.Job, st *store.Store, outlook func(store.JobRow) sched.Outlook) api.Job {
	if row, err := st.JobRow(v.ID); err == nil {
		o := outlook(row)
		v.Waiting, v.WaitingReason, v.WaitingDevice, v.Estimates = o.Waiting.Text(), o.Waiting, o.Device, o.Estimates
		v.Uses, v.Ends, v.EndsLate = o.Uses, o.Ends, o.EndsLate
	}
	return v
}

// getLogs returns the log from an offset; with follow=1 it keeps streaming until the job ends.
func (s *Server) getLogs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	offset, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	follow := r.URL.Query().Get("follow") == "1"
	j, ok := s.ownJob(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	rc := http.NewResponseController(w)
	ctx, cancel := s.whileAllowed(r)
	defer cancel()
	if follow {
		// Answer at once, before the job prints anything: a client that waits for the stream
		// learns that the hub is reachable again after a restart.
		w.WriteHeader(http.StatusOK)
		_ = rc.Flush()
	}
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
		case <-ctx.Done():
			return
		case <-s.stopping:
			return
		case <-time.After(400 * time.Millisecond):
		}
		if j, err = s.Store.Job(id); err != nil {
			return
		}
	}
}

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.ownJob(w, r); !ok {
		return
	}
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
	if !s.maySubmit(w, id, rep.Spec.Project) || !validTree(w, rep.Tree) {
		return
	}
	if rep.Replaces != "" {
		// The submit timed out on the client after the hub had taken it: end that job.
		if jid, err := s.Store.SubmittedJob(id.Name, rep.Replaces); err == nil {
			if cj, err := s.Store.Cancel(jid); err == nil {
				_ = s.Store.Audit(id.Name, "cancel", cj.ID, "ran locally instead")
				s.JobChanged(cj)
			}
		}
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
	rep.Attestation = nil
	row, err := s.Store.JobRow(r.PathValue("id"))
	if err != nil {
		s.storeError(w, err)
		return
	}
	if row.Device == id.Name && row.LeaseGen == rep.LeaseGen {
		if why, needs := s.again(row, rep); why != "" {
			j, err := s.Store.HandBack(row.ID, id.Name, rep.LeaseGen, needs, why)
			if err != nil {
				s.storeError(w, err)
				return
			}
			_ = s.Store.Audit("hub", "requeue", j.ID, why)
			s.JobChanged(j)
			s.deviceChanged(id.Name)
			s.Sched.Kick()
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	// A job without outputs has nothing to sign for but its success, which only a later run needs that
	// wants to reuse it.
	if rep.ResultBlob != "" || (row.Spec.Reuse > 0 && rep.State == api.JobSucceeded) {
		// A stale lease is refused by Finish below; only sign for the device that holds the job.
		if row.Device == id.Name && row.LeaseGen == rep.LeaseGen {
			if rep.Attestation, err = s.signResult(row, id.Name, rep); err != nil {
				s.Log.Error("sign result", "job", row.ID, "err", err)
				_ = s.Store.Audit("hub", "sign-failed", row.ID, err.Error())
			}
		}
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
	// How long the jobs of a project take is part of what others do not see.
	if id := identity(r); !id.operates() && !id.Has(api.RoleObserver) && !s.maySubmit(w, id, req.Spec.Project) {
		return
	}
	est, err := s.Sched.Estimate(req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, api.ErrCodeInternal, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, est)
}
