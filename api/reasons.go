package api

import (
	"fmt"
	"strconv"
)

// Reason says why something does not happen, as a code apps can translate and arguments that
// fill in the details. Every field that carries a Reason sits next to a text field with the
// English wording, for readers that know no codes.
type Reason struct {
	Code string            `json:"code"`
	Args map[string]string `json:"args,omitempty"`
}

// Codes for a device that takes no work.
const (
	ReasonCodeGaming      = "gaming"
	ReasonCodeProcess     = "process"
	ReasonCodeGPUBusy     = "gpu_busy"
	ReasonCodeCPUBusy     = "cpu_busy" // set by the hub, not by the device
	ReasonCodeDiskLow     = "disk_low"
	ReasonCodeRuntimeDown = "runtime_down"
	ReasonCodeInUse       = "in_use"
	ReasonCodeOnBattery   = "on_battery"
	// ReasonCodeOther carries a text the sender gave without a code, from an older agent.
	ReasonCodeOther = "other"
)

// Codes for a job that no device takes yet, and for a device left out of an estimate. A device
// that is blocked passes on its own code.
const (
	ReasonCodePinnedElsewhere = "pinned_elsewhere"
	ReasonCodeWrongProject    = "wrong_project"
	ReasonCodeAvoided         = "avoided"
	ReasonCodeOffline         = "offline"
	ReasonCodePaused          = "paused"
	ReasonCodeShuttingDown    = "shutting_down"
	ReasonCodeArch            = "arch"
	ReasonCodeVPSOnly         = "vps_only"
	ReasonCodeAwayFromHome    = "away_from_home"
	ReasonCodeNotIsolated     = "not_isolated"
	ReasonCodeNoGPU           = "no_gpu"
	ReasonCodeBusy            = "busy"
	ReasonCodeTooFewCPUs      = "too_few_cpus"
	ReasonCodeTooLittleMemory = "too_little_memory"
	// ReasonCodeTooSlow: the job would run into its timeout there, and another device is quick enough.
	ReasonCodeTooSlow = "too_slow"
	// ReasonCodeNoToolbox: neither the hub nor the device has the job's toolbox for its kind of processor.
	ReasonCodeNoToolbox     = "no_toolbox" // toolbox
	ReasonCodeAgentOutdated = "agent_outdated"
	ReasonCodeNoDevice      = "no_device"
	// ReasonCodeHeld: a device is free, but the job waits for a busy one that still finishes it sooner.
	ReasonCodeHeld = "held" // device: the one it waits for, instead: the free one
	// ReasonCodeWaking: the hub wakes a sleeping device for the job.
	ReasonCodeWaking = "waking" // device
)

// Codes for what a forecast's run time is based on. Each may carry busy_percent when the run
// time was stretched because the device is already busy, and passed: 0 when none of the runs succeeded.
const (
	ReasonCodeRunsHere      = "runs_here"      // runs: how many runs on this device
	ReasonCodeRunsElsewhere = "runs_elsewhere" // runs: how many runs on others, scaled by benchmark
	ReasonCodeNoHistory     = "no_history"     // kind: the job kind whose default is used
)

var plainTexts = map[string]string{
	ReasonCodePinnedElsewhere: "pinned elsewhere",
	ReasonCodeWrongProject:    "not for this project",
	ReasonCodeShuttingDown:    "shutting down",
	ReasonCodeArch:            "architecture",
	ReasonCodeVPSOnly:         "vps-only",
	ReasonCodeAwayFromHome:    "away from home",
	ReasonCodeNotIsolated:     "isolation not verified",
	ReasonCodeNoGPU:           "no GPU",
	ReasonCodeTooFewCPUs:      "too few CPUs",
	ReasonCodeTooLittleMemory: "too little memory",
	ReasonCodeTooSlow:         "too slow for its time limit",
	ReasonCodeAgentOutdated:   "pcn-agent needs an update",
	ReasonCodeNoDevice:        "no device runs jobs yet",
	ReasonCodeInUse:           "in use",
	ReasonCodeOnBattery:       "on battery",
}

// NewReason makes a reason from a code and pairs of argument names and values.
func NewReason(code string, kv ...string) *Reason {
	r := &Reason{Code: code}
	if len(kv) > 0 {
		r.Args = make(map[string]string, len(kv)/2)
		for i := 0; i+1 < len(kv); i += 2 {
			r.Args[kv[i]] = kv[i+1]
		}
	}
	return r
}

// ReasonGaming: a full-screen program is in front.
func ReasonGaming() *Reason { return NewReason(ReasonCodeGaming) }

// ReasonProcess: a program named in presence.processes runs.
func ReasonProcess(name string) *Reason { return NewReason(ReasonCodeProcess, "name", name) }

// ReasonGPUBusy: the GPU is busier than presence.gpu_percent.
func ReasonGPUBusy(percent int) *Reason {
	return NewReason(ReasonCodeGPUBusy, "percent", strconv.Itoa(percent))
}

// ReasonCPUBusy: other programs keep the processor busier than the hub's busy_percent.
func ReasonCPUBusy(percent int) *Reason {
	return NewReason(ReasonCodeCPUBusy, "percent", strconv.Itoa(percent))
}

// ReasonDiskLow: the disk that holds the job folders is almost full.
func ReasonDiskLow(free, need Bytes) *Reason {
	return NewReason(ReasonCodeDiskLow, "free", free.Human(), "need", need.Human())
}

// ReasonRuntimeDown: the container engine does not answer.
func ReasonRuntimeDown(runtime string) *Reason {
	return NewReason(ReasonCodeRuntimeDown, "runtime", runtime)
}

// ReasonInUse: someone works at the device and it runs jobs only while nobody does.
func ReasonInUse() *Reason { return NewReason(ReasonCodeInUse) }

// ReasonOther wraps a text that came without a code.
func ReasonOther(text string) *Reason { return NewReason(ReasonCodeOther, "text", text) }

// Text is the English wording, the same the text fields carried before codes existed. A nil
// reason has no text.
func (r *Reason) Text() string {
	if r == nil {
		return ""
	}
	a := r.Args
	switch r.Code {
	case ReasonCodeProcess:
		return a["name"] + " running"
	case ReasonCodeGPUBusy:
		return fmt.Sprintf("GPU busy (%s %%)", a["percent"])
	case ReasonCodeCPUBusy:
		return fmt.Sprintf("processor busy (%s %%)", a["percent"])
	case ReasonCodeDiskLow:
		return fmt.Sprintf("disk almost full (%s free, needs %s)", a["free"], a["need"])
	case ReasonCodeRuntimeDown:
		return a["runtime"] + " is not running"
	case ReasonCodeOther:
		return a["text"]
	case ReasonCodeHeld:
		return "waiting for " + a["device"] + ", which finishes it sooner than " + a["instead"]
	case ReasonCodeWaking:
		return "waking " + a["device"]
	case ReasonCodeNoToolbox:
		return "no " + a["toolbox"] + " toolbox"
	case ReasonCodeRunsHere, ReasonCodeRunsElsewhere, ReasonCodeNoHistory:
		return basisText(r)
	}
	if t, ok := plainTexts[r.Code]; ok {
		return t
	}
	return r.Code
}

func basisText(r *Reason) string {
	a := r.Args
	var t string
	switch r.Code {
	case ReasonCodeRunsHere:
		t = runs(a["runs"], "run here", "runs here")
	case ReasonCodeRunsElsewhere:
		t = runs(a["runs"], "run elsewhere, scaled by benchmark", "runs elsewhere, scaled by benchmark")
	case ReasonCodeNoHistory:
		t = "no history, default for " + a["kind"]
	}
	if a["passed"] == "0" {
		t += ", none passed"
	}
	if p, ok := a["busy_percent"]; ok {
		t += ", " + p + " % busy"
	}
	return t
}

func runs(n, one, many string) string {
	if n == "1" {
		return "1 " + one
	}
	return n + " " + many
}
