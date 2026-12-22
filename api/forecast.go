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
	Busy        bool     `json:"busy,omitempty"`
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
	Shards   int              `json:"shards,omitempty"`
	Best     string           `json:"best,omitempty"`
	Devices  []DeviceEstimate `json:"devices"`
	Accuracy *Accuracy        `json:"accuracy,omitempty"`
}
