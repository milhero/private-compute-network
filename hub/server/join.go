package server

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/internal/join"
	"github.com/milhero/private-compute-network/internal/pki"
)

const (
	inviteTTL    = 15 * time.Minute
	maxInviteTTL = 24 * time.Hour
)

// CheckGrant refuses roles, projects and tags that do not go together.
func CheckGrant(roles []api.Role, projects, tags []string) error {
	known := []api.Role{api.RoleAgent, api.RoleClient, api.RoleObserver, api.RoleOperator, api.RoleSubmit, api.RoleAdmin}
	has := func(r api.Role) bool { return slices.Contains(roles, r) }
	if len(roles) == 0 {
		return errors.New("a device needs a role")
	}
	for _, r := range roles {
		if !slices.Contains(known, r) {
			return fmt.Errorf("unknown role %q", r)
		}
	}
	for _, n := range slices.Concat(projects, tags) {
		if !api.ValidName(n) {
			return fmt.Errorf("invalid project or tag %q", n)
		}
	}
	limited := len(projects) > 0
	switch {
	case has(api.RoleSubmit) && !limited:
		return errors.New("the submit role needs --projects")
	case has(api.RoleClient) && limited:
		return errors.New("--projects limits a device, but the client role may do everything; use submit")
	case has(api.RoleOperator) && limited:
		return errors.New("--projects limits a device, but the operator role sees every job")
	case has(api.RoleObserver) && limited:
		return errors.New("--projects limits a device, but the observer role (Home Assistant) sees every job")
	case has(api.RoleAdmin) && !has(api.RoleClient):
		// It can let in a device that may do everything, so it is no smaller right than that.
		return errors.New("the admin role is for your own computers and needs the client role")
	}
	return nil
}

// Invite makes an invitation in the hub's store. Its code is only in the answer.
func Invite(st *store.Store, by string, req api.InvitationRequest) (api.Invitation, error) {
	ttl := req.TTL.D()
	if ttl == 0 {
		ttl = inviteTTL
	}
	code := join.New()
	inv, err := st.Invite(code.ID(), code.Key(), store.Grant{Roles: req.Roles, Projects: req.Projects, Tags: req.Tags}, by, ttl)
	if err != nil {
		return inv, err
	}
	inv.Code = code.String()
	return inv, st.Audit(by, "invite", "", "roles "+joinRoles(req.Roles)+" projects "+strings.Join(req.Projects, ",")+" tags "+strings.Join(req.Tags, ","))
}

// Confirm lets in the device that shows number.
func Confirm(st *store.Store, by, id, number string) (api.Invitation, error) {
	inv, err := st.ConfirmInvitation(id, strings.Join(strings.Fields(number), ""))
	switch {
	case err == nil:
		_ = st.Audit(by, "confirm", inv.Device, "roles "+joinRoles(inv.Roles))
	case errors.Is(err, store.ErrWrongNumber):
		_ = st.Audit(by, "wrong-number", inv.Device, fmt.Sprintf("%d tries left", inv.TriesLeft))
	}
	return inv, err
}

func (s *Server) invite(w http.ResponseWriter, r *http.Request) {
	var req api.InvitationRequest
	if !readJSON(w, r, &req) {
		return
	}
	err := CheckGrant(req.Roles, req.Projects, req.Tags)
	if d := req.TTL.D(); err == nil && (d < 0 || d > maxInviteTTL) {
		err = fmt.Errorf("an invitation is valid for %s at most", maxInviteTTL)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, err.Error())
		return
	}
	inv, err := Invite(s.Store, identity(r).Name, req)
	if err != nil {
		s.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, inv)
}

func (s *Server) listInvitations(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.Invitations()
	if err != nil {
		s.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) getInvitation(w http.ResponseWriter, r *http.Request) {
	inv, err := s.Store.Invitation(r.PathValue("id"))
	if err != nil {
		s.invitationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, inv.Invitation)
}

func (s *Server) confirmInvitation(w http.ResponseWriter, r *http.Request) {
	var req api.ConfirmRequest
	if !readJSON(w, r, &req) {
		return
	}
	inv, err := Confirm(s.Store, identity(r).Name, r.PathValue("id"), req.Number)
	if err != nil {
		s.invitationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

func (s *Server) withdrawInvitation(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.WithdrawInvitation(r.PathValue("id")); err != nil {
		s.storeError(w, err)
		return
	}
	_ = s.Store.Audit(identity(r).Name, "withdraw", "", "")
	w.WriteHeader(http.StatusNoContent)
}

// invitationError is storeError for callers that may know that an invitation existed.
func (s *Server) invitationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrCodeInvalid):
		writeError(w, http.StatusNotFound, api.ErrCodeNotFound, "this invitation has expired or was withdrawn")
	case errors.Is(err, store.ErrWrongNumber):
		writeError(w, http.StatusConflict, api.ErrCodeWrongNumber, store.ErrWrongNumber.Error())
	case errors.Is(err, store.ErrNameTaken):
		writeError(w, http.StatusConflict, api.ErrCodeNameTaken, err.Error())
	case errors.Is(err, store.ErrInvalidState):
		writeError(w, http.StatusConflict, api.ErrCodeConflict, "no device waits for this invitation")
	case errors.Is(err, store.ErrAlreadyAnswered):
		writeError(w, http.StatusConflict, api.ErrCodeConflict, err.Error())
	default:
		s.storeError(w, err)
	}
}

// join is where a new device answers an invitation, and asks again until somebody has confirmed it.
func (s *Server) join(w http.ResponseWriter, r *http.Request) {
	var req api.JoinRequest
	if !readJSON(w, r, &req) {
		return
	}
	ca, err := pki.Fingerprint(s.CA.CertPEM)
	if err != nil {
		s.storeError(w, err)
		return
	}
	inv, err := s.Store.Invitation(req.ID)
	if err == nil && !join.Equal(req.Proof, join.DeviceProof(inv.Key, ca, req)) {
		err = store.ErrCodeInvalid
	}
	if err != nil {
		// Only failures count: nobody can keep a device with a valid code out by asking a lot.
		if !s.enrollLimit.allow() {
			writeError(w, http.StatusTooManyRequests, api.ErrCodeForbidden, "too many attempts, try again in a minute")
			return
		}
		_ = s.Store.Audit("", "join-denied", "", r.RemoteAddr)
		s.storeError(w, err)
		return
	}
	// From here on the device knows the code. Mistakes it can correct leave the invitation open.
	if req.Look {
		resp := api.JoinResponse{State: inv.State, Proof: join.HubProof(inv.Key, ca, req, "")}
		resp.Roles = inv.Roles
		writeJSON(w, http.StatusOK, resp)
		return
	}
	subject := req.Name
	if req.Split {
		subject = api.SenderName(req.Name)
	}
	if !api.ValidDeviceName(req.Name) || !api.ValidDeviceName(subject) || !api.ValidSystem(req.System) {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "device name must be lowercase letters, digits and dashes, and the system a plain name")
		return
	}
	if req.Commitment == "" || req.Nonce != "" && (!join.ValidNonce(req.Nonce) || join.Commitment(req.Nonce) != req.Commitment) {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, "the nonce is not the one the device committed to")
		return
	}
	if _, err := pki.CheckCSR([]byte(req.CSRPEM), subject); err != nil {
		writeError(w, http.StatusBadRequest, api.ErrCodeBadRequest, err.Error())
		return
	}
	if runs := slices.Contains(inv.Roles, api.RoleAgent); runs != req.Agent {
		msg := "this invitation is for a device that runs jobs; use it with pcn setup"
		if !runs {
			msg = "this invitation is for a device that only sends jobs; use it with pcn setup"
		}
		writeError(w, http.StatusConflict, api.ErrCodeWrongProgram, msg)
		return
	}
	if req.Split && !slices.Contains(inv.Roles, api.RoleClient) && !slices.Contains(inv.Roles, api.RoleSubmit) {
		writeError(w, http.StatusConflict, api.ErrCodeWrongProgram, "this invitation is for a device that only runs jobs; use it with pcn setup")
		return
	}
	if inv, err = s.Store.AnswerInvitation(inv.ID, req, join.NewNonce()); err != nil {
		s.invitationError(w, err)
		return
	}
	if inv.State == api.InvitationOpen && req.Nonce != "" {
		if inv, err = s.Store.ShowNumber(inv.ID, join.Number(inv.Key, ca, req, inv.Nonce)); err != nil {
			s.invitationError(w, err)
			return
		}
		_ = s.Store.Audit(req.Name, "join", req.Name, r.RemoteAddr)
	}
	resp := api.JoinResponse{State: inv.State, Nonce: inv.Nonce, Proof: join.HubProof(inv.Key, ca, req, inv.Nonce)}
	resp.Roles = inv.Roles
	if inv.State == api.InvitationConfirmed && req.Nonce != "" {
		name, roles := inv.Sender()
		if resp.EnrollResponse, err = s.sign(name, roles, req.CSRPEM); err != nil {
			s.storeError(w, err)
			return
		}
		if inv.Split {
			if resp.AgentCode, err = s.Store.AgentCode(inv); err != nil {
				s.storeError(w, err)
				return
			}
		}
		_ = s.Store.Audit(inv.Device, "joined", inv.Device, "roles "+joinRoles(inv.Roles))
		s.deviceChanged(inv.Device)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) removeDevice(w http.ResponseWriter, r *http.Request) {
	name, by := r.PathValue("name"), identity(r).Name
	names, err := s.Store.Identities(name)
	if err != nil {
		s.storeError(w, err)
		return
	}
	if slices.Contains(names, by) {
		writeError(w, http.StatusConflict, api.ErrCodeConflict, "a device cannot remove itself; do it from another one or with pcn-hub revoke on the hub")
		return
	}
	if names, err = s.Store.Revoke(name); err != nil {
		s.storeError(w, err)
		return
	}
	for _, n := range names {
		_ = s.Store.Audit(by, "revoke", n, "")
	}
	writeJSON(w, http.StatusOK, api.Removed{Names: names})
}
