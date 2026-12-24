package api

import "time"

// Extension lets a device compute until a time although something pauses it meanwhile, such as a
// home automation that pauses it every night. The hub keeps it, so it holds for every session, app and
// automation alike.
//
// While it lasts, Device.Paused is empty. "Pause after the job" asked for meanwhile takes effect when
// the time is up: Then names it. "Pause now" ends the extension at once.
type Extension struct {
	Until time.Time `json:"until"`
	// By is the device that asked for it.
	By string `json:"by,omitempty"`
	// Then is the pause that takes over at Until; empty when the device just carries on.
	Then PauseMode `json:"then,omitempty"`
}

// ExtensionRequest sets how long a device may compute.
type ExtensionRequest struct {
	Until time.Time `json:"until"`
}

// MaxExtension is how far ahead an extension may end. It is an exception for a night; whoever wants more
// ends the pause.
const MaxExtension = 24 * time.Hour

// Extended reports whether the device computes by an exception at that time.
func (d Device) Extended(now time.Time) bool {
	return d.Extension != nil && now.Before(d.Extension.Until)
}

// Placement is what a person decided about where and when a queued job runs, against or beside the
// forecast. The zero value leaves everything to the hub.
type Placement struct {
	// Device is the only device the job may run on; empty leaves the choice to the hub.
	Device string `json:"device,omitempty"`
	// Force starts the job on Device although the hub would not: while the device is paused, in use, on
	// battery or full. What cannot work at all still keeps it from starting, see CanForce.
	Force bool `json:"force,omitempty"`
	// First puts the job before all others in the queue. The device it waits for takes no other job
	// meanwhile.
	First bool `json:"first,omitempty"`
	// By is the device the decision came from; the hub fills it in. Empty when the job was submitted for
	// that device.
	By string `json:"by,omitempty"`
}

// Set reports whether anything was decided by hand.
func (p Placement) Set() bool { return p.Device != "" || p.Force || p.First }

// Preferred reports whether the job goes before the others on its device as well: it gets a larger share of
// the processor where the engine can tell containers apart.
func (p *Placement) Preferred() bool { return p != nil && (p.Force || p.First) }

// CappedTo is the job with no more cores and memory than a device gives to jobs. A job a person starts
// on a small device gets what there is.
func (s JobSpec) CappedTo(l Limits) JobSpec {
	if l.CPUs > 0 {
		s.Resources.CPUs = min(s.Resources.CPUs, l.CPUs)
	}
	if l.Memory > 0 {
		s.Resources.Memory = min(s.Resources.Memory, max(l.Memory-s.ServiceMemory(), minDefaultMemory))
	}
	return s
}

// MayWake says whether the hub may wake a sleeping device for a job: its automatic waking is on and not
// paused, and the job does not ask otherwise. While the device has an Extension neither a pause of the
// waking nor the hour counts.
func (d Device) MayWake(s JobSpec, now time.Time) bool {
	extended := d.Extended(now)
	allowed := d.Wake.AutoAt(now) || d.Wake != nil && d.Wake.Auto && extended
	return allowed && (!s.NoWake || s.WakeExtended && extended)
}
