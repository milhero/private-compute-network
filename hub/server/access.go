package server

import (
	"slices"

	"github.com/milhero/private-compute-network/api"
)

// Who may see what. Clients are the owner's own machines and see everything. Operators (computers
// with the desktop app) see every job in full and may cancel any. Observers (Home Assistant) see
// every job's state, but not its command, environment or log. Agents and submitters without
// those roles see only jobs they submitted or that run on them.

func (id Identity) full() bool { return id.Has(api.RoleClient) }

// operates reports whether the caller sees every job in full: a client or an operator.
func (id Identity) operates() bool { return id.full() || id.Has(api.RoleOperator) }

// owns reports whether the caller may see a job in full, log included, and cancel it.
func (id Identity) owns(j api.Job) bool {
	return id.operates() || j.SubmittedBy == id.Name || j.Device == id.Name
}

// canSee reports whether the caller may see a job at all.
func (id Identity) canSee(j api.Job) bool { return id.owns(j) || id.Has(api.RoleObserver) }

// view returns a job as the caller may see it.
func (id Identity) view(j api.Job) api.Job {
	if id.owns(j) {
		return j
	}
	j.Spec.Run = ""
	j.Spec.Env = nil
	j.Spec.Secrets = nil
	if len(j.Spec.Services) > 0 {
		svcs := make(map[string]api.Service, len(j.Spec.Services))
		for n, svc := range j.Spec.Services {
			svc.Env, svc.Command, svc.Ready = nil, nil, ""
			svcs[n] = svc
		}
		j.Spec.Services = svcs
	}
	return j
}

// projectAllowed reports whether a device limited to projects may submit or run jobs of project.
// A device enrolled without a project list is not limited.
func projectAllowed(d api.Device, project string) bool {
	return len(d.Projects) == 0 || slices.Contains(d.Projects, project)
}
