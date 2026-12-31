// Package runtime adapts container engines (Docker on Linux and WSL2, Apple container on macOS) to
// what the agent needs: per-job networks, helper services, one main container, and thorough cleanup.
package runtime

import (
	"context"
	"io"
	"net/netip"
	"strconv"
)

// Labels set on every object the agent creates. Nothing without LabelManaged is ever touched.
const (
	LabelManaged = "pcn.managed"
	LabelJob     = "pcn.job"
	// LabelCPUs keeps a container's CPU limit (0 for none), to restore it after throttling.
	LabelCPUs = "pcn.cpus"
	// LabelShares keeps a container's CPU weight for the same reason.
	LabelShares = "pcn.shares"
)

// CPU weights: what a container gets of a full processor, relative to the others beside it.
const (
	sharesNormal    = 1024
	sharesPreferred = 4096
	sharesThrottled = 2 // the lowest Docker allows
)

func shares(preferred bool) string {
	if preferred {
		return strconv.Itoa(sharesPreferred)
	}
	return strconv.Itoa(sharesNormal)
}

// Throttler is implemented by engines that can change the CPU share of running containers.
type Throttler interface {
	// Throttle limits every container of a job to cpus at the lowest CPU weight, or restores
	// their own limits when cpus is 0.
	Throttle(ctx context.Context, jobID string, cpus float64) error
}

// Addresser is implemented by engines that give a job's services no names. The job then finds them
// through a hosts file of its own.
type Addresser interface {
	// Address is where a running container answers in network.
	Address(ctx context.Context, id, network string) (netip.Addr, error)
}

// Mount binds a host directory into a container.
type Mount struct {
	Source   string
	Target   string
	ReadOnly bool
}

// Image is a local image.
type Image struct {
	// ID is what to run: it stays the same image when a tag moves on. An engine without such names
	// gives the reference.
	ID string
	// Digests (sha256:...) are the names this version may have in the registry of the reference. That
	// the engine lists one does not mean the registry knows it.
	Digests []string
}

// RunSpec describes the main job container.
type RunSpec struct {
	JobID string
	// Project and Job only make the container's name readable.
	Project string
	Job     string
	Image   string
	// Entrypoint replaces the image's own; empty keeps it.
	Entrypoint string
	Command    []string
	WorkDir    string
	// EnvFile holds KEY=VALUE lines; a file keeps secrets out of process listings.
	EnvFile string
	Mounts  []Mount
	User    string
	CPUs    float64
	// Preferred gives the job a larger share of a full processor than the containers beside it. Engines
	// that run each container in a machine of its own leave that to the system.
	Preferred bool
	Memory    int64
	Pids      int
	GPU       bool
	Network   string
	Tmpfs     []string
	// DNS replaces the engine's resolvers, for devices whose own resolver is on a blocked network.
	DNS []string
	// NoIPv6 turns IPv6 off inside the container. The isolation rules filter IPv4 by address;
	// without IPv6 a job cannot reach the host over link-local addresses either.
	NoIPv6 bool
}

// ServiceSpec describes a helper container next to the job.
type ServiceSpec struct {
	JobID string
	// Project and Job only make the container's name readable; Name is the service's.
	Project string
	Job     string
	Name    string
	Image   string
	Command []string
	EnvFile string
	Tmpfs   []string
	Memory  int64
	CPUs    float64
	// Preferred is that of the job.
	Preferred bool
	Network   string
	DNS       []string
	NoIPv6    bool
}

func (s RunSpec) container() string {
	return ContainerName(JobRef{ID: s.JobID, Project: s.Project, Name: s.Job}, "")
}

func (s ServiceSpec) container() string {
	return ContainerName(JobRef{ID: s.JobID, Project: s.Project, Name: s.Job}, "svc-"+s.Name)
}

// Network is a private per-job network.
type Network struct {
	Name   string
	Subnet string
}

// Starter is an engine the agent can start itself. Apple container does not come back on its own
// after a reboot.
type Starter interface {
	Start(ctx context.Context) error
}

// Runtime is a container engine.
type Runtime interface {
	// Name identifies the engine, e.g. "docker".
	Name() string
	// Ready checks that the engine answers.
	Ready(ctx context.Context) error
	// HasImage reports whether an image reference exists locally.
	HasImage(ctx context.Context, ref string) bool
	// PullImage fetches a public image.
	PullImage(ctx context.Context, ref string) error
	// InspectImage returns a local image.
	InspectImage(ctx context.Context, ref string) (Image, error)
	// LoadImage imports an uncompressed image archive.
	LoadImage(ctx context.Context, r io.Reader) error
	// CreateNetwork creates the job's network; internal networks have no route outside.
	CreateNetwork(ctx context.Context, job JobRef, internal bool) (Network, error)
	// StartService starts a helper container and returns its ID.
	StartService(ctx context.Context, s ServiceSpec) (string, error)
	// Exec runs a command in a running container and returns its exit code.
	Exec(ctx context.Context, id string, cmd []string) (int, error)
	// Run runs the main container to completion, streaming its output. When ctx ends the
	// container is killed.
	Run(ctx context.Context, s RunSpec, out io.Writer) (int, error)
	// RemoveJob deletes every container and network of a job.
	RemoveJob(ctx context.Context, jobID string) error
	// Sweep deletes every object created by pcn (after a crash or power loss).
	Sweep(ctx context.Context) (int, error)
	// ToolboxImages lists local toolbox image references.
	ToolboxImages(ctx context.Context) ([]string, error)
	// RemoveImage deletes a local image.
	RemoveImage(ctx context.Context, ref string) error
}
