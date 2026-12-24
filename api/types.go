// Package api holds the wire types of the pcn v1 API and the .pcn.yml project file format.
// Every component (hub, agent, CLI, apps, Home Assistant) speaks this contract.
package api

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"
)

// Version is the API version prefix of every route.
const Version = "v1"

// Role is a permission carried in a device certificate.
type Role string

const (
	// RoleAgent may lease jobs and report their progress.
	RoleAgent Role = "agent"
	// RoleClient may submit, cancel and control everything.
	RoleClient Role = "client"
	// RoleObserver may read device and job state, without logs, and pause or wake devices (Home Assistant).
	RoleObserver Role = "observer"
	// RoleOperator may do what an observer may, and read every job in full, log included, and
	// cancel any job (a computer with the desktop app). It may not submit jobs or change secrets,
	// toolboxes or the network.
	RoleOperator Role = "operator"
	// RoleSubmit may submit jobs for the projects its device is enrolled for and read only those
	// jobs. It is meant for a machine that faces the internet, such as a web server.
	RoleSubmit Role = "submit"
	// RoleAdmin may let devices in and remove them.
	RoleAdmin Role = "admin"
)

// Kind groups jobs for forecasts and defaults.
type Kind string

const (
	KindTest  Kind = "test"
	KindBuild Kind = "build"
	KindVideo Kind = "video"
)

// Locality restricts where a job may run.
type Locality string

const (
	LocalityAnywhere Locality = "anywhere"
	// LocalityHome keeps a job off devices tagged "vps" or "away".
	LocalityHome Locality = "home"
	// LocalityVPSOnly pins a job to devices tagged "vps".
	LocalityVPSOnly Locality = "vps-only"
)

// NetworkMode controls what a job container can reach.
type NetworkMode string

const (
	// NetworkInternet allows public internet only; private ranges stay blocked.
	NetworkInternet NetworkMode = "internet"
	// NetworkNone gives the job a network for its services only.
	NetworkNone NetworkMode = "none"
)

// PauseMode stops a device from taking new jobs.
type PauseMode string

const (
	PauseOff      PauseMode = ""
	PauseNow      PauseMode = "now"
	PauseAfterJob PauseMode = "after-job"
)

// Device tags with a meaning for scheduling.
const (
	TagVPS  = "vps"
	TagAway = "away"
)

// Resources is what a job asks for.
type Resources struct {
	CPUs   float64 `json:"cpus" yaml:"cpus"`
	Memory Bytes   `json:"memory" yaml:"memory"`
	GPU    bool    `json:"gpu,omitempty" yaml:"gpu"`
	// MemoryDefault says that the project file leaves the memory open, so a network of small devices may
	// run the job with less.
	MemoryDefault bool `json:"memory_default,omitempty" yaml:"-"`
}

// ServiceMemory is what the services may use on top of the job.
func (s JobSpec) ServiceMemory() (total Bytes) {
	for _, svc := range s.Services {
		if svc.Memory > 0 {
			total += svc.Memory
		} else {
			total += DefaultServiceMemory
		}
	}
	return total
}

// Within is the job as it runs where jobs may use that much memory and not more; 0 is no limit. Only the
// default gives way, never what a project asks for.
func (s JobSpec) Within(memory Bytes) JobSpec {
	if s.Resources.MemoryDefault && s.Resources.Memory == DefaultMemory && memory > 0 {
		s.Resources.Memory = min(s.Resources.Memory, max(memory-s.ServiceMemory(), minDefaultMemory))
	}
	return s
}

// Service is a helper container that runs next to the job on its private network.
type Service struct {
	Image        string            `json:"image" yaml:"image"`
	Env          map[string]string `json:"env,omitempty" yaml:"env"`
	Tmpfs        []string          `json:"tmpfs,omitempty" yaml:"tmpfs"`
	Command      []string          `json:"command,omitempty" yaml:"command"`
	Ready        string            `json:"ready,omitempty" yaml:"ready"`
	ReadyTimeout Duration          `json:"ready_timeout,omitempty" yaml:"ready_timeout"`
	Memory       Bytes             `json:"memory,omitempty" yaml:"memory"`
	CPUs         float64           `json:"cpus,omitempty" yaml:"cpus"`
}

// Outputs are paths, relative to the project root, that come back after a run.
type Outputs struct {
	Artifacts []string `json:"artifacts,omitempty" yaml:"artifacts"`
	Reports   []string `json:"reports,omitempty" yaml:"reports"`
}

// JobSpec describes one job as declared in .pcn.yml, after defaults are applied.
type JobSpec struct {
	Project string `json:"project" yaml:"-"`
	Name    string `json:"name" yaml:"-"`
	Kind    Kind   `json:"kind" yaml:"kind"`
	Toolbox string `json:"toolbox" yaml:"toolbox"`
	// Image is a public image the job runs in instead of a toolbox, such as node:22.
	Image      string             `json:"image,omitempty" yaml:"image"`
	Run        string             `json:"run" yaml:"run"`
	Timeout    Duration           `json:"timeout" yaml:"timeout"`
	Resources  Resources          `json:"resources" yaml:"resources"`
	Services   map[string]Service `json:"services,omitempty" yaml:"services"`
	Outputs    Outputs            `json:"outputs" yaml:"outputs"`
	Env        map[string]string  `json:"env,omitempty" yaml:"env"`
	Secrets    []string           `json:"secrets,omitempty" yaml:"secrets"`
	Locality   Locality           `json:"locality" yaml:"locality"`
	Network    NetworkMode        `json:"network" yaml:"network"`
	Arch       []string           `json:"arch,omitempty" yaml:"arch"`
	TargetArch string             `json:"target_arch" yaml:"target_arch"`
	Cache      []string           `json:"cache,omitempty" yaml:"cache"`
	// TimeZone is the job's local time zone, an IANA name such as Europe/Berlin. Unset in the
	// project file, pcn run fills in the zone of the machine it runs on.
	TimeZone string `json:"time_zone,omitempty" yaml:"time_zone"`
	// Shards splits the job into this many parts that run as separate jobs, on one device or
	// several. Each part sees PCN_SHARD (1..Shards) and PCN_SHARDS.
	Shards int `json:"shards,omitempty" yaml:"shards"`
	// Shard is the part this job runs, 1..Shards. It is set by the submitter, not in the file.
	Shard int `json:"shard,omitempty" yaml:"-"`
	// AvoidTags keeps the job off devices with any of these tags. It is set by the submitter
	// (pcn run --offload), not in the project file.
	AvoidTags []string `json:"avoid_tags,omitempty" yaml:"-"`
	// NoWake keeps the hub from waking a device for this job; one that is up or already booting may
	// still take it. It is set by the submitter, not in the project file.
	NoWake bool `json:"no_wake,omitempty" yaml:"-"`
	// WakeExtended makes an exception from NoWake for devices with an Extension: the submitter leaves
	// sleeping devices alone at this hour, unless their owner said that they may compute.
	WakeExtended bool `json:"wake_extended,omitempty" yaml:"-"`
	// Reuse lets a run take the result of an earlier one instead, for this long after it: the same
	// files, job and images, on a device of the same architecture. 0 means every run runs.
	Reuse Duration `json:"reuse,omitempty" yaml:"reuse"`
	// Replaces lists the commands this job stands for, written as at the project root, such as
	// "cd apps/web && npx vitest run". pcn mcp hook points coding agents from them to the job. It
	// stays on the submitting machine.
	Replaces []string `json:"-" yaml:"replaces"`
}

// Key stands for everything that decides what a job does. Two specs with the same key run the same
// commands in the same surroundings; what only decides where or whether the job runs is left out.
func (s JobSpec) Key() string {
	s.AvoidTags, s.NoWake, s.WakeExtended, s.Reuse = nil, false, false, 0
	b, err := json.Marshal(s)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// Label names the job for people: the job name, with the part for a sharded job ("api 2/4").
func (s JobSpec) Label() string {
	if s.Shards > 1 && s.Shard > 0 {
		return fmt.Sprintf("%s %d/%d", s.Name, s.Shard, s.Shards)
	}
	return s.Name
}

// RunsIn names what the job runs in for people: "node toolbox" or an image such as "node:22".
func (s JobSpec) RunsIn() string {
	if s.Image != "" {
		return s.Image
	}
	return s.Toolbox + " toolbox"
}

// MaxShards is the most parts a job may be split into.
const MaxShards = 64

// Job is a submitted job and its current state.
type Job struct {
	ID           string   `json:"id"`
	Spec         JobSpec  `json:"spec"`
	State        JobState `json:"state"`
	Device       string   `json:"device,omitempty"`
	Attempt      int      `json:"attempt"`
	LeaseGen     int64    `json:"lease_gen"`
	SnapshotBlob string   `json:"snapshot_blob,omitempty"`
	ResultBlob   string   `json:"result_blob,omitempty"`
	Commit       string   `json:"commit,omitempty"`
	Dirty        bool     `json:"dirty,omitempty"`
	SubmittedBy  string   `json:"submitted_by"`
	ExitCode     *int     `json:"exit_code,omitempty"`
	Error        string   `json:"error,omitempty"`
	Local        bool     `json:"local,omitempty"`
	// Tree stands for the files of the snapshot without their times. The submitter says it; for a job
	// with Reuse the hub has worked it out itself.
	Tree string `json:"tree,omitempty"`
	// Reused is the job whose result this one took instead of running.
	Reused string `json:"reused,omitempty"`
	// Passed is an earlier run that succeeded with the same files and the same job. Only the answer
	// to a submit carries it.
	Passed *PassedRun `json:"passed,omitempty"`
	// Waiting says why a queued job has no device yet, e.g. "too little memory" or "offline".
	Waiting string `json:"waiting,omitempty"`
	// WaitingReason is Waiting as a code.
	WaitingReason *Reason `json:"waiting_reason,omitempty"`
	// WaitingDevice is the device Waiting is about: the one that would finish the job first once that is
	// over. Empty when it holds for all of them.
	WaitingDevice string `json:"waiting_device,omitempty"`
	// Ends says for a job that runs when it will likely be done, going by earlier runs that took at least
	// as long as this one already does, and EndsLate when at the latest in nine of ten cases. Like
	// Estimates the hub fills them in when the job is read.
	Ends     time.Time `json:"ends,omitzero"`
	EndsLate time.Time `json:"ends_late,omitzero"`
	// Uses is what the hub plans with instead of what the job asks for, once earlier runs show it.
	Uses *Uses `json:"uses,omitempty"`
	// Placement is what a person decided about where and when the job runs; nil when the hub decides.
	Placement *Placement `json:"placement,omitempty"`
	// Estimates says, for a job that has not finished, when it would be done on each device that
	// runs jobs, best first, as if it started there now. The hub fills it in when the job is
	// read; it is not stored, and job events do not carry it.
	Estimates []DeviceEstimate `json:"estimates,omitempty"`
	// Forecast is the run time expected when the job was assigned.
	Forecast Duration `json:"forecast,omitempty"`
	// Comparison is what the scheduler expected of every device when it assigned the job: the run
	// time where there was a basis for one, and why a device was left out. It is stored with the
	// job, so a finished job keeps the figures its device was chosen on. Empty before that, for
	// local runs, and for jobs assigned by older hubs.
	Comparison []DeviceEstimate `json:"comparison,omitempty"`
	// Measured is what the run used and what its device was like. Like Estimates only a single job
	// that is read carries it.
	Measured *JobMeasured `json:"measured,omitempty"`
	Timings  *Timings     `json:"timings,omitempty"`
	Created  time.Time    `json:"created"`
	Started  time.Time    `json:"started,omitzero"`
	Finished time.Time    `json:"finished,omitzero"`
}

// PassedRun is an earlier successful run.
type PassedRun struct {
	Job      string    `json:"job"`
	Device   string    `json:"device"`
	Finished time.Time `json:"finished"`
}

// Limits caps what a device accepts at once.
type Limits struct {
	// MaxJobs is how many jobs run at the same time. In agent.yml 0 means automatic; the agent then
	// reports the most its cores could hold and sets AutoJobs.
	MaxJobs int `json:"max_jobs" yaml:"max_jobs"`
	// AutoJobs tells the hub to add a job only while cores and memory are really free.
	AutoJobs bool    `json:"auto_jobs,omitempty" yaml:"-"`
	CPUs     float64 `json:"cpus" yaml:"cpus"`
	Memory   Bytes   `json:"memory" yaml:"memory"`
	GPU      bool    `json:"gpu" yaml:"gpu"`
}

// Load is a device's current utilisation.
type Load struct {
	CPUPercent float64 `json:"cpu_percent"`
	// Cores is what CPUPercent is a share of; 0 from older agents.
	Cores    int   `json:"cores,omitempty"`
	MemFree  Bytes `json:"mem_free"`
	MemTotal Bytes `json:"mem_total"`
	// HostMemFree and HostMemTotal are the memory of Windows around an agent in WSL, as the desktop
	// app reports it; 0 when unknown.
	HostMemFree  Bytes `json:"host_mem_free,omitempty"`
	HostMemTotal Bytes `json:"host_mem_total,omitempty"`
	DiskFree     Bytes `json:"disk_free"`
	CacheUsed    Bytes `json:"cache_used"`
	// Jobs maps each running job to what its containers use right now. Agents before this field
	// send none.
	Jobs map[string]JobUsage `json:"jobs,omitempty"`
	// Sensors holds whatever else the device can measure, see the Sensor names.
	Sensors map[string]float64 `json:"sensors,omitempty"`
}

// JobUsage is what one job's containers use right now.
type JobUsage struct {
	// CPUs is in cores: 2.5 means two and a half cores are busy.
	CPUs   float64 `json:"cpus"`
	Memory Bytes   `json:"memory"`
	// CPULimit and MemoryLimit are what the job may use at most, its services included.
	CPULimit    float64 `json:"cpu_limit,omitempty"`
	MemoryLimit Bytes   `json:"memory_limit,omitempty"`
	Processes   int     `json:"processes,omitempty"`
	// What the job moved since it started, where the container engine counts it.
	NetIn     Bytes `json:"net_in,omitempty"`
	NetOut    Bytes `json:"net_out,omitempty"`
	DiskRead  Bytes `json:"disk_read,omitempty"`
	DiskWrite Bytes `json:"disk_write,omitempty"`
}

// Device is a registered machine.
type Device struct {
	Name  string `json:"name"`
	Roles []Role `json:"roles"`
	// Projects, when set, limits the device to these projects: it runs and submits only their
	// jobs and receives only their secrets. Set at enrollment, not by the device.
	Projects []string `json:"projects,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	// Color is the device's color in the apps, one of DeviceColors.
	Color   string `json:"color,omitempty"`
	OS      string `json:"os,omitempty"`
	Arch    string `json:"arch,omitempty"`
	Runtime string `json:"runtime,omitempty"`
	Online  bool   `json:"online"`
	// Paused is the pause in effect; an Extension lifts it for a while.
	Paused   PauseMode `json:"paused,omitempty"`
	Isolated bool      `json:"isolated"`
	// Extension is set while the device may compute although it would be paused.
	Extension *Extension `json:"extension,omitempty"`
	// Blocked explains why the device takes no work right now, e.g. "gaming" or "on battery".
	Blocked string `json:"blocked,omitempty"`
	// BlockedReason is Blocked as a code.
	BlockedReason *Reason  `json:"blocked_reason,omitempty"`
	Limits        Limits   `json:"limits"`
	Load          Load     `json:"load"`
	Running       []string `json:"running,omitempty"`
	// BusyUntil is set while the device has no room for another job: when it will likely take one again.
	BusyUntil time.Time `json:"busy_until,omitzero"`
	Version   string    `json:"version,omitempty"`
	// Features is what the agent can do, see AgentFeatures.
	Features []string `json:"features,omitempty"`
	// LacksToolboxes are the toolboxes a job lately could not get on the device, by name.
	LacksToolboxes []string `json:"lacks_toolboxes,omitempty"`
	// Score is the device's benchmark (SHA-256 MB/s on one core), used to convert run times.
	Score    float64   `json:"score,omitempty"`
	LastSeen time.Time `json:"last_seen,omitzero"`
	// Wake is set for a device the hub can wake with Wake-on-LAN.
	Wake *Wake `json:"wake,omitempty"`
}

// Wake says how the hub wakes a device and puts it back to sleep.
type Wake struct {
	// Auto lets the hub wake the device on its own when queued work finishes clearly sooner
	// there, counting the boot time. Off unless switched on.
	Auto bool `json:"auto"`
	// PausedUntil suspends Auto until then; zero when it is not paused. Waking by hand still works.
	PausedUntil time.Time `json:"paused_until,omitzero"`
	// BootTime is how long the device took from the wake signal to its first heartbeat.
	BootTime Duration `json:"boot_time,omitempty"`
	// ByHub is set while the device is up because the hub woke it. Only such a device is shut
	// down again, once it has had nothing to do for IdleOff.
	ByHub    bool      `json:"by_hub,omitempty"`
	IdleOff  Duration  `json:"idle_off"`
	LastWake time.Time `json:"last_wake,omitzero"`
	// BusyAt is when the device last ran a job.
	BusyAt time.Time `json:"busy_at,omitzero"`
	// ShutdownAt is when the hub asked the device to power off; zero when it has not.
	ShutdownAt time.Time `json:"shutdown_at,omitzero"`
}

// AutoAt reports whether the hub may wake the device on its own at that time.
func (w *Wake) AutoAt(now time.Time) bool { return w != nil && w.Auto && !now.Before(w.PausedUntil) }

// WakeSettings changes how a device is woken; fields left out stay as they are. An empty MAC
// turns waking off. Observers may only switch Auto and pause it.
type WakeSettings struct {
	MAC       *string `json:"mac,omitempty"`
	Broadcast *string `json:"broadcast,omitempty"`
	Auto      *bool   `json:"auto,omitempty"`
	// PauseFor suspends automatic waking for that long from now; 0 ends the pause.
	PauseFor *Duration `json:"pause_for,omitempty"`
	IdleOff  *Duration `json:"idle_off,omitempty"`
}

// Defaults for waking.
const (
	DefaultBootTime = 90 * time.Second
	DefaultIdleOff  = 15 * time.Minute
)

// Heartbeat is sent by an agent every few seconds.
type Heartbeat struct {
	OS       string   `json:"os"`
	Arch     string   `json:"arch"`
	Runtime  string   `json:"runtime"`
	Tags     []string `json:"tags,omitempty"`
	Isolated bool     `json:"isolated"`
	Blocked  string   `json:"blocked,omitempty"`
	// BlockedReason is Blocked as a code; agents before codes send only the text.
	BlockedReason *Reason `json:"blocked_reason,omitempty"`
	Limits        Limits  `json:"limits"`
	Load          Load    `json:"load"`
	// Running maps job IDs to the lease generation the agent holds.
	Running map[string]int64 `json:"running,omitempty"`
	Version string           `json:"version,omitempty"`
	Score   float64          `json:"score,omitempty"`
	// InUse is set while someone works or plays at the machine. A device the hub woke then
	// belongs to its user and is not shut down by the hub.
	InUse bool `json:"in_use,omitempty"`
	// Features lists what the agent can do that older ones cannot, see AgentFeatures.
	Features []string `json:"features,omitempty"`
}

// FeatureImages: the agent runs jobs in a public image. An older one would ignore the field and run
// them in a toolbox.
const FeatureImages = "images"

// FeatureForced: the agent takes a job that a person starts there although the device is paused, in use or
// full. An older one would not ask for it.
const FeatureForced = "forced"

// AgentFeatures is what agents of this version report.
func AgentFeatures() []string { return []string{FeatureImages, FeatureForced} }

// Features lists what an agent must be able to do to run the job.
func (s JobSpec) Features() []string {
	if s.Image != "" {
		return []string{FeatureImages}
	}
	return nil
}

// HeartbeatResponse tells the agent what to do besides leasing.
type HeartbeatResponse struct {
	Paused PauseMode `json:"paused,omitempty"`
	// Cancel lists running jobs the agent must stop.
	Cancel []string `json:"cancel,omitempty"`
	// Shutdown asks the agent to power the machine off: the hub woke it and it has been idle.
	// The agent refuses while someone uses the machine.
	Shutdown bool `json:"shutdown,omitempty"`
	// Probe asks the agent to check open ports from outside the home network.
	Probe *ProbeRequest `json:"probe,omitempty"`
	// Renew asks the agent to renew its certificate now: the hub granted it a role the current
	// certificate lacks.
	Renew bool `json:"renew,omitempty"`
	// Forced asks the agent to fetch work although it is paused, in use or full: a person started a job
	// on it, see Placement.
	Forced bool `json:"forced,omitempty"`
}

// ToolboxRef names a toolbox image version for one architecture.
type ToolboxRef struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Arch    string `json:"arch"`
	Blob    string `json:"blob"`
}

// LocalVersion tags a toolbox image built on the device itself instead of loaded from the hub.
const LocalVersion = "local"

// Image is the local image reference agents tag a loaded toolbox with. A toolbox the hub does not
// have yet resolves to the locally built image.
func (t ToolboxRef) Image() string {
	v := t.Version
	if v == "" {
		v = LocalVersion
	}
	return "pcn-toolbox/" + t.Name + ":" + v
}

// Lease hands a job to an agent.
type Lease struct {
	Job      Job               `json:"job"`
	LeaseGen int64             `json:"lease_gen"`
	Toolbox  ToolboxRef        `json:"toolbox"`
	Secrets  map[string]string `json:"secrets,omitempty"`
}

// Timings are measured by the agent.
type Timings struct {
	Fetch    Duration `json:"fetch"`
	Prepare  Duration `json:"prepare"`
	Run      Duration `json:"run"`
	Collect  Duration `json:"collect"`
	Snapshot Bytes    `json:"snapshot_bytes"`
	Result   Bytes    `json:"result_bytes"`
}

// FinishReport closes a lease.
type FinishReport struct {
	LeaseGen   int64    `json:"lease_gen"`
	State      JobState `json:"state"`
	ExitCode   *int     `json:"exit_code,omitempty"`
	Error      string   `json:"error,omitempty"`
	ResultBlob string   `json:"result_blob,omitempty"`
	Timings    Timings  `json:"timings"`
	// NoToolbox is set when the job could not start because the device has no way to get its toolbox.
	NoToolbox bool `json:"no_toolbox,omitempty"`
	// ImageDigest (sha256:...) is what the device's copy of the job's Image is; a tag may move.
	ImageDigest string `json:"image_digest,omitempty"`
	// ServiceDigests is the same for the images of the services, by service name.
	ServiceDigests map[string]string `json:"service_digests,omitempty"`
	// Attestation is filled in by the hub, never taken from the agent.
	Attestation []byte `json:"-"`
}

// SubmitRequest creates a job.
type SubmitRequest struct {
	Spec         JobSpec `json:"spec"`
	SnapshotBlob string  `json:"snapshot_blob"`
	Commit       string  `json:"commit,omitempty"`
	Dirty        bool    `json:"dirty,omitempty"`
	// Tree stands for the files of the snapshot, see Job.
	Tree string `json:"tree,omitempty"`
	// Fresh runs a job even if an earlier result could be reused.
	Fresh bool `json:"fresh,omitempty"`
	// Device pins the job to one device.
	Device string `json:"device,omitempty"`
	// Key is a random value the client picks for each submit. The same request sent again with
	// the same key returns the job the first one created instead of a second one.
	Key string `json:"key,omitempty"`
}

// LocalReport records a job the CLI ran locally while the hub was unreachable.
type LocalReport struct {
	Spec     JobSpec   `json:"spec"`
	Commit   string    `json:"commit,omitempty"`
	Dirty    bool      `json:"dirty,omitempty"`
	Tree     string    `json:"tree,omitempty"`
	State    JobState  `json:"state"`
	ExitCode *int      `json:"exit_code,omitempty"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished"`
	// Replaces is the key of a submit whose answer never arrived. The hub cancels the job that
	// submit created, if it did, so the job does not run a second time.
	Replaces string `json:"replaces,omitempty"`
}

// PauseRequest pauses or resumes a device.
type PauseRequest struct {
	Mode PauseMode `json:"mode"`
}

// Event is pushed on the live stream.
type Event struct {
	Type    string         `json:"type"`
	At      time.Time      `json:"at"`
	Device  *Device        `json:"device,omitempty"`
	Job     *Job           `json:"job,omitempty"`
	Surface *SurfaceReport `json:"surface,omitempty"`
}

// Event types.
const (
	EventDevice = "device.updated"
	EventJob    = "job.updated"
)

// EnrollRequest joins a device with a one-time code.
type EnrollRequest struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	CSRPEM string `json:"csr_pem"`
}

// EnrollResponse carries the new certificate and the CA to trust.
type EnrollResponse struct {
	CertPEM string `json:"cert_pem"`
	CAPEM   string `json:"ca_pem"`
	Roles   []Role `json:"roles"`
}

// RenewRequest exchanges a valid certificate for a fresh one.
type RenewRequest struct {
	CSRPEM string `json:"csr_pem"`
}

// AuditEntry records who did what.
type AuditEntry struct {
	At     time.Time `json:"at"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Target string    `json:"target"`
	Detail string    `json:"detail,omitempty"`
}

// Health is returned by GET /v1/health.
type Health struct {
	Version   string `json:"version"`
	BlobsUsed Bytes  `json:"blobs_used"`
	BlobQuota Bytes  `json:"blob_quota"`
	// DiskFree is the free space where the hub keeps its data, when known.
	DiskFree Bytes `json:"disk_free,omitempty"`
	Queued   int   `json:"queued"`
	Running  int   `json:"running"`
}

// APIError is the body of every non-2xx response.
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// Fields names what is wrong with each field of a request, by its path such as
	// limits.cpus; "" for the request as a whole.
	Fields map[string]string `json:"fields,omitempty"`
	// Reason says why a device cannot take a job, as a code.
	Reason *Reason `json:"reason,omitempty"`
}

func (e *APIError) Error() string { return e.Code + ": " + e.Message }

// Error codes.
const (
	ErrCodeBadRequest   = "bad_request"
	ErrCodeUnauthorized = "unauthorized"
	ErrCodeForbidden    = "forbidden"
	ErrCodeNotFound     = "not_found"
	ErrCodeConflict     = "conflict"
	ErrCodeStaleLease   = "stale_lease"
	ErrCodeQuota        = "quota_exceeded"
	ErrCodeInternal     = "internal"
	ErrCodeNotWakeable  = "not_wakeable"
	ErrCodeBusy         = "busy"
	ErrCodeWrongNumber  = "wrong_number"
	ErrCodeNameTaken    = "name_taken"
	ErrCodeWrongProgram = "wrong_program"
	// ErrCodeNotPossible: a job cannot run on the device it was put on; Reason says why.
	ErrCodeNotPossible = "not_possible"
)

// LocalName is the one thing the agent's local API tells without a token: which device this is.
type LocalName struct {
	Device string `json:"device"`
}

// LocalStatus is served by the agent's local API to desktop apps.
type LocalStatus struct {
	Device       string `json:"device"`
	AgentVersion string `json:"agent_version"`
	// Hub is the hub's URL from agent.yml.
	Hub          string `json:"hub"`
	HubReachable bool   `json:"hub_reachable"`
	// ConnectedSince is when the hub last became reachable; zero while it is not.
	ConnectedSince time.Time `json:"connected_since,omitzero"`
	Paused         PauseMode `json:"paused"`
	Blocked        string    `json:"blocked,omitempty"`
	// BlockedReason is Blocked as a code.
	BlockedReason *Reason `json:"blocked_reason,omitempty"`
	Power         string  `json:"power,omitempty"`
	Running       []Job   `json:"running"`
	CacheUsed     Bytes   `json:"cache_used"`
	CacheLimit    Bytes   `json:"cache_limit"`
}

// ErrCodeHubUnreachable is returned by the local API when the hub cannot be reached.
const ErrCodeHubUnreachable = "hub_unreachable"
