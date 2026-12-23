package server

import (
	"net/http"
	"strings"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/pki"
	"github.com/milhero/private-compute-network/internal/version"
)

func (s *Server) enroll(w http.ResponseWriter, r *http.Request) {
	if !s.enrollLimit.allow() {
		writeError(w, http.StatusTooManyRequests, api.ErrCodeForbidden, "too many attempts, try again in a minute")
		return
	}
	var req api.EnrollRequest
	if !readJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if !api.ValidDeviceName(req.Name) {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "device name must be lowercase letters, digits and dashes")
		return
	}
	// A request that cannot succeed must not use up the code.
	if _, err := pki.CheckCSR([]byte(req.CSRPEM), req.Name); err != nil {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, err.Error())
		return
	}
	grant, err := s.Store.RedeemCode(req.Code, req.Name)
	if err != nil {
		_ = s.Store.Audit(req.Name, "enroll-denied", req.Name, r.RemoteAddr)
		s.storeError(w, err)
		return
	}
	s.issue(w, req.Name, grant.Roles, req.CSRPEM, "enroll", func() error { return s.Store.Enroll(req.Name, grant) })
}

func (s *Server) renew(w http.ResponseWriter, r *http.Request) {
	id := identity(r)
	var req api.RenewRequest
	if !readJSON(w, r, &req) {
		return
	}
	if _, err := pki.CheckCSR([]byte(req.CSRPEM), id.Name); err != nil {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, err.Error())
		return
	}
	// A renewal keeps the device's grant, with any role granted since; the old certificate stays
	// valid until it expires, so a lost answer does not lock the device out.
	roles := id.Roles
	if stored, err := s.Store.DeviceRoles(id.Name); err == nil {
		roles = stored
	}
	s.issue(w, id.Name, roles, req.CSRPEM, "renew", nil)
}

// issue signs a certificate. register, when set, records the device first (enrollment).
func (s *Server) issue(w http.ResponseWriter, name string, roles []api.Role, csr, action string, register func() error) {
	if register != nil {
		if err := register(); err != nil {
			s.storeError(w, err)
			return
		}
	}
	resp, err := s.sign(name, roles, csr)
	if err != nil {
		s.storeError(w, err)
		return
	}
	_ = s.Store.Audit(name, action, name, "roles "+joinRoles(roles))
	s.deviceChanged(name)
	writeJSON(w, http.StatusOK, resp)
}

// sign issues a certificate and remembers it, so that it can be revoked. The caller has checked csr.
func (s *Server) sign(name string, roles []api.Role, csr string) (api.EnrollResponse, error) {
	certPEM, serial, notAfter, err := s.CA.Issue([]byte(csr), name, roles, pki.ClientValidity)
	if err != nil {
		return api.EnrollResponse{}, err
	}
	if err := s.Store.RecordCert(name, serial, notAfter); err != nil {
		return api.EnrollResponse{}, err
	}
	return api.EnrollResponse{CertPEM: string(certPEM), CAPEM: string(s.CA.CertPEM), Roles: roles}, nil
}

func joinRoles(roles []api.Role) string {
	parts := make([]string, len(roles))
	for i, r := range roles {
		parts[i] = string(r)
	}
	return strings.Join(parts, ",")
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	used, quota := s.Blobs.Usage()
	h := api.Health{Version: version.Version, BlobsUsed: api.Bytes(used), BlobQuota: api.Bytes(quota)}
	if s.Blobs.DiskFree != nil {
		if free, ok := s.Blobs.DiskFree(s.Blobs.Dir()); ok {
			h.DiskFree = api.Bytes(free)
		}
	}
	if jobs, err := s.Store.ActiveJobs(); err == nil {
		for _, j := range jobs {
			if j.State == api.JobQueued {
				h.Queued++
			} else {
				h.Running++
			}
		}
	}
	writeJSON(w, http.StatusOK, h)
}
