package api

import "time"

// Confidence says how much a forecast is based on.
type Confidence string

const (
	ConfidenceHigh   Confidence = "high"
	ConfidenceMedium Confidence = "medium"
	ConfidenceLow    Confidence = "low"
)

// EstimateRequest asks where a job would finish first.
type EstimateRequest struct {
	Spec          JobSpec `json:"spec"`
	SnapshotBytes Bytes   `json:"snapshot_bytes"`
}

// DeviceEstimate is the forecast for one device. Durations count from now.
type DeviceEstimate struct {
	Device   string `json:"device"`
	Eligible bool   `json:"eligible"`
	// Reason says why the device is left out, e.g. "offline" or "gaming".
	Reason string `json:"reason,omitempty"`
	// ReasonCode is Reason as a code.
	ReasonCode *Reason `json:"reason_code,omitempty"`
	// Busy is set when the device could take the job but has no free slot right now.
	Busy bool `json:"busy,omitempty"`
	// CanForce is set for a queued job when the device would not start it now but could if a person
	// said so, see Placement.Force.
	CanForce    bool     `json:"can_force,omitempty"`
	Finish      Duration `json:"finish,omitempty"`
	Low         Duration `json:"low,omitempty"`
	High        Duration `json:"high,omitempty"`
	Wait        Duration `json:"wait,omitempty"`
	Wake        Duration `json:"wake,omitempty"`
	TransferIn  Duration `json:"transfer_in,omitempty"`
	Run         Duration `json:"run,omitempty"`
	TransferOut Duration `json:"transfer_out,omitempty"`
	// Slows is how much longer the jobs the device already runs would take together because of this
	// one. Run already counts how much they slow this one down.
	Slows      Duration   `json:"slows,omitempty"`
	Confidence Confidence `json:"confidence,omitempty"`
	// Basis explains the run time, e.g. "8 runs here" or "no history".
	Basis string `json:"basis,omitempty"`
	// BasisCode is Basis as a code.
	BasisCode *Reason `json:"basis_code,omitempty"`
	// Usual is how long the job takes there as a rule: alone, and with the device as it mostly is. Run is
	// Usual plus what the Factors add.
	Usual   Duration    `json:"usual,omitempty"`
	Factors []RunFactor `json:"factors,omitempty"`
	// CPUs and Memory are what the job would get there when that is less than it asks for.
	CPUs   float64 `json:"cpus,omitempty"`
	Memory Bytes   `json:"memory,omitempty"`
}

// Uses is what the hub plans with for a job: a little more than earlier runs used at most, next to what the
// job asks for. Memory includes the services. CPUs or Memory is 0 when it still goes by what the job asks for.
type Uses struct {
	CPUs       float64 `json:"cpus,omitempty"`
	Memory     Bytes   `json:"memory,omitempty"`
	AsksCPUs   float64 `json:"asks_cpus"`
	AsksMemory Bytes   `json:"asks_memory"`
}

// RunFactor is one thing that makes a run take longer or shorter than usual.
type RunFactor struct {
	Code string            `json:"code"`
	Args map[string]string `json:"args,omitempty"`
	// Extra is the time it adds; negative when the job is done sooner because of it.
	Extra Duration `json:"extra"`
}

// Codes of RunFactor.
const (
	FactorOtherPrograms = "other_programs" // percent: what programs that are not pcn's use of the processor now
	FactorJobsBeside    = "jobs_beside"    // jobs: how many run on the device at the same time
	FactorCondition     = "condition"      // sensor: the measured value that matters most, see Influence
)

// Text is the English wording of what the factor stands for.
func (f RunFactor) Text() string {
	switch f.Code {
	case FactorOtherPrograms:
		return "other programs (" + f.Args["percent"] + " % of the processor)"
	case FactorJobsBeside:
		if f.Args["jobs"] == "1" {
			return "another job beside it"
		}
		return f.Args["jobs"] + " other jobs beside it"
	case FactorCondition:
		return "state of the device (" + f.Args["sensor"] + ")"
	}
	return f.Code
}

// Cost is what decides between devices: when the job would be done, plus what it costs the jobs it
// would run beside.
func (d DeviceEstimate) Cost() time.Duration { return d.Finish.D() + d.Slows.D() }

// WakeMinGain is the least time waking a device must save.
const WakeMinGain = 2 * time.Minute

// WorthWaking says whether a job done sooner by gain justifies starting a device that takes boot to
// come up: it must save at least as long as the boot takes, and never less than WakeMinGain.
func WorthWaking(gain, boot time.Duration) bool { return gain >= max(boot, WakeMinGain) }

// Accuracy compares past forecasts with what happened.
type Accuracy struct {
	Runs int `json:"runs"`
	// MedianError is the median of |actual - forecast| / actual, e.g. 0.12 for 12 %.
	MedianError float64 `json:"median_error"`
}

// Estimate lists every device, best first.
type Estimate struct {
	Project string `json:"project"`
	Job     string `json:"job"`
	// Shards is set for a job split into parts; the estimate is then for one part.
	Shards  int              `json:"shards,omitempty"`
	Best    string           `json:"best,omitempty"`
	Devices []DeviceEstimate `json:"devices"`
	// Uses is nil as long as no run says what the job needs; it then counts with what it asks for.
	Uses     *Uses     `json:"uses,omitempty"`
	Accuracy *Accuracy `json:"accuracy,omitempty"`
}
