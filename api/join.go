package api

import (
	"regexp"
	"time"
)

var deviceName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)

// ValidDeviceName reports whether a device may have the name.
func ValidDeviceName(n string) bool { return deviceName.MatchString(n) }

// SenderName is the name under which a computer sends jobs when its agent has an identity of its own.
func SenderName(device string) string { return device + "-cli" }

var systemName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]{0,31}$`)

// ValidSystem reports whether s can be the name of an operating system. It is shown in terminals, so
// it must not contain anything that controls them.
func ValidSystem(s string) bool { return systemName.MatchString(s) }

// InvitationState is how far a new device has come.
type InvitationState string

const (
	// InvitationOpen waits for a device.
	InvitationOpen InvitationState = "open"
	// InvitationAnswered has a device that waits and shows its number.
	InvitationAnswered InvitationState = "answered"
	// InvitationConfirmed let its device in.
	InvitationConfirmed InvitationState = "confirmed"
	// InvitationRefused ended after too many wrong numbers.
	InvitationRefused InvitationState = "refused"
)

// InvitationRequest asks for an invitation for one new device.
type InvitationRequest struct {
	Roles []Role `json:"roles"`
	// Projects and Tags are fixed by the hub, as for a join code.
	Projects []string `json:"projects,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	// TTL is how long a device may answer: 15 minutes when left out, a day at most.
	TTL Duration `json:"ttl,omitempty"`
}

// Invitation lets one new device in once somebody has typed the number it shows.
type Invitation struct {
	ID    string          `json:"id"`
	State InvitationState `json:"state"`
	// Code is what to type on the new device. Only the answer to the request has it.
	Code     string   `json:"code,omitempty"`
	Roles    []Role   `json:"roles"`
	Projects []string `json:"projects,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	// Device and System are what the device that answered says about itself.
	Device string `json:"device,omitempty"`
	System string `json:"system,omitempty"`
	// Replaces is set when a device of that name was in the network before and has been removed. The
	// new one takes its place, its jobs and history included.
	Replaces  bool      `json:"replaces,omitempty"`
	TriesLeft int       `json:"tries_left"`
	CreatedBy string    `json:"created_by"`
	Expires   time.Time `json:"expires"`
}

// ConfirmRequest carries the number the new device shows.
type ConfirmRequest struct {
	Number string `json:"number"`
}

// JoinRequest answers an invitation. A device sends it a first time with Commitment alone, then with
// Nonce, and repeats it until it is let in.
type JoinRequest struct {
	// ID stands for the code, which is never sent.
	ID     string `json:"id"`
	Name   string `json:"name"`
	System string `json:"system"`
	// Agent is set for a device that runs jobs.
	Agent  bool   `json:"agent"`
	CSRPEM string `json:"csr_pem"`
	// Look only asks what the invitation is for and leaves it open.
	Look bool `json:"look,omitempty"`
	// Split is for a computer that runs jobs and sends them while its agent belongs to another user. It
	// gets two identities: the certificate is for sending and names SenderName(Name), and with AgentCode
	// from the answer pcn-agent enrolls as Name.
	Split bool `json:"split,omitempty"`
	// Desktop goes with Split where the desktop app works through the agent, so that one may do all the
	// invitation is for.
	Desktop bool `json:"desktop,omitempty"`
	// Commitment fixes the device's Nonce before the hub has sent its own.
	Commitment string `json:"commitment"`
	Nonce      string `json:"nonce,omitempty"`
	// Proof shows that the device knows the code and which CA it was shown.
	Proof string `json:"proof"`
}

// Removed names the identities a removed computer had. One whose agent has an identity of its own has two.
type Removed struct {
	Names []string `json:"names"`
}

// JoinResponse says how far the device has come. The certificate comes once it is confirmed.
type JoinResponse struct {
	State InvitationState `json:"state"`
	// Nonce is the hub's part of the number, the same in every answer.
	Nonce string `json:"nonce"`
	// Proof shows that the hub knows the code.
	Proof string `json:"proof"`
	EnrollResponse
	AgentCode string `json:"agent_code,omitempty"`
}
