package api

import "time"

// StatementVersion is the format of Statement.
const StatementVersion = 1

// Statement is what the hub vouches for when a job's result comes back: which files, from which
// commit, built where and in which toolbox or image. It is signed exactly as encoded.
type Statement struct {
	Version int    `json:"v"`
	Job     string `json:"job"`
	Project string `json:"project"`
	Name    string `json:"name"`
	Shard   int    `json:"shard,omitempty"`
	Shards  int    `json:"shards,omitempty"`
	Commit  string `json:"commit,omitempty"`
	Dirty   bool   `json:"dirty,omitempty"`
	Device  string `json:"device"`
	Toolbox string `json:"toolbox"`
	// Image is set instead of Toolbox for a job with a public image.
	Image string `json:"image,omitempty"`
	// ToolboxVersion is the toolbox's version, or the image's digest as the device reported it.
	ToolboxVersion string         `json:"toolbox_version"`
	State          JobState       `json:"state"`
	ExitCode       *int           `json:"exit_code,omitempty"`
	Result         string         `json:"result"`
	Artifacts      []string       `json:"artifacts,omitempty"`
	Files          []AttestedFile `json:"files"`
	Signed         time.Time      `json:"signed"`
}

// AttestedFile is one regular file of a result.
type AttestedFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Attestation is a signed Statement. Signature is ECDSA P-256 (ASN.1) over the SHA-256 of
// Statement, made with the key of CertPEM, which the hub's CA issued for signing only.
type Attestation struct {
	Statement []byte `json:"statement"`
	Signature []byte `json:"signature"`
	CertPEM   string `json:"cert_pem"`
}
