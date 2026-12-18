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
	ReasonCodeDiskLow     = "disk_low"
	ReasonCodeRuntimeDown = "runtime_down"
	ReasonCodeInUse       = "in_use"
	// ReasonCodeOther carries a text the sender gave without a code, from an older agent.
	ReasonCodeOther = "other"
)

func reason(code string, kv ...string) *Reason {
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
func ReasonGaming() *Reason { return reason(ReasonCodeGaming) }

// ReasonProcess: a program named in presence.processes runs.
func ReasonProcess(name string) *Reason { return reason(ReasonCodeProcess, "name", name) }

// ReasonGPUBusy: the GPU is busier than presence.gpu_percent.
func ReasonGPUBusy(percent int) *Reason {
	return reason(ReasonCodeGPUBusy, "percent", strconv.Itoa(percent))
}

// ReasonDiskLow: the disk that holds the job folders is almost full.
func ReasonDiskLow(free, need Bytes) *Reason {
	return reason(ReasonCodeDiskLow, "free", free.Human(), "need", need.Human())
}

// ReasonRuntimeDown: the container engine does not answer.
func ReasonRuntimeDown(runtime string) *Reason {
	return reason(ReasonCodeRuntimeDown, "runtime", runtime)
}

// ReasonInUse: someone works at the device and it runs jobs only while nobody does.
func ReasonInUse() *Reason { return reason(ReasonCodeInUse) }

// ReasonOther wraps a text that came without a code.
func ReasonOther(text string) *Reason { return reason(ReasonCodeOther, "text", text) }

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
	case ReasonCodeDiskLow:
		return fmt.Sprintf("disk almost full (%s free, needs %s)", a["free"], a["need"])
	case ReasonCodeRuntimeDown:
		return a["runtime"] + " is not running"
	case ReasonCodeInUse:
		return "in use"
	case ReasonCodeOther:
		return a["text"]
	}
	return r.Code
}
