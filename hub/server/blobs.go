package server

import (
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/blobs"
	"github.com/milhero/private-compute-network/hub/store"
)

func (s *Server) putBlob(w http.ResponseWriter, r *http.Request) {
	sha := r.PathValue("sha")
	if !blobs.Valid(sha) {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "invalid blob id")
		return
	}
	if _, _, err := s.Blobs.Put(r.Body, sha, r.ContentLength); err != nil {
		s.storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

// getBlob serves a blob. Agents that are not also clients may only read what their leases need.
func (s *Server) getBlob(w http.ResponseWriter, r *http.Request) {
	id := identity(r)
	sha := r.PathValue("sha")
	if !id.Has(api.RoleClient) && !s.agentMayRead(id.Name, sha) && !s.submitterMayRead(id.Name, sha) {
		writeError(w, http.StatusForbidden, api.ErrCodeForbidden, "blob not part of a lease")
		return
	}
	f, err := s.Blobs.Open(sha)
	if err != nil {
		s.storeError(w, err)
		return
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil {
		w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = io.Copy(w, f)
}

// submitterMayRead lets a device fetch the snapshot and results of jobs it submitted.
func (s *Server) submitterMayRead(device, sha string) bool {
	return s.Store.SubmitterHasBlob(device, sha)
}

func (s *Server) agentMayRead(device, sha string) bool {
	jobs, err := s.Store.Jobs(store.JobFilter{Device: device, States: []api.JobState{api.JobAssigned, api.JobRunning}})
	if err != nil {
		return false
	}
	for _, j := range jobs {
		if j.SnapshotBlob == sha {
			return true
		}
	}
	tbs, err := s.Store.Toolboxes()
	if err != nil {
		return false
	}
	return slices.ContainsFunc(tbs, func(t api.ToolboxRef) bool { return t.Blob == sha })
}

var secretName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func (s *Server) putSecret(w http.ResponseWriter, r *http.Request) {
	project, name := r.PathValue("project"), r.PathValue("name")
	if !secretName.MatchString(name) || project == "" {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "invalid secret name")
		return
	}
	value, err := io.ReadAll(io.LimitReader(r.Body, 64<<10+1))
	if err != nil {
		return
	}
	if len(value) > 64<<10 || len(value) == 0 {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "secret must be 1 byte to 64 KB")
		return
	}
	if err := s.Store.PutSecret(project, name, value); err != nil {
		s.storeError(w, err)
		return
	}
	_ = s.Store.Audit(identity(r).Name, "secret-set", project+"/"+name, "")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listToolboxes(w http.ResponseWriter, r *http.Request) {
	tbs, err := s.Store.Toolboxes()
	if err != nil {
		s.storeError(w, err)
		return
	}
	if tbs == nil {
		tbs = []api.ToolboxRef{}
	}
	writeJSON(w, http.StatusOK, tbs)
}

var versionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]{0,40}$`)

func (s *Server) putToolbox(w http.ResponseWriter, r *http.Request) {
	t := api.ToolboxRef{Name: r.PathValue("name"), Version: r.PathValue("version"), Arch: r.PathValue("arch")}
	var body struct {
		Blob string `json:"blob"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	t.Blob = body.Blob
	if !versionPattern.MatchString(t.Name) || !versionPattern.MatchString(t.Version) || (t.Arch != "amd64" && t.Arch != "arm64") {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "invalid toolbox name, version or arch")
		return
	}
	if !s.Blobs.Has(t.Blob) {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "toolbox blob not uploaded")
		return
	}
	if err := s.Store.PutToolbox(t); err != nil {
		s.storeError(w, err)
		return
	}
	_ = s.Store.Audit(identity(r).Name, "toolbox", t.Name+":"+t.Version, t.Arch)
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	entries, err := s.Store.AuditEntries(limit)
	if err != nil {
		s.storeError(w, err)
		return
	}
	if entries == nil {
		entries = []api.AuditEntry{}
	}
	writeJSON(w, http.StatusOK, entries)
}
