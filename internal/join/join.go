// Package join lets a new device and the hub show each other that they know the same invitation code.
// The code itself is never sent, and what is sent depends on the certificate authority the device was
// shown: a hub that only pretends to be the right one can neither pass it on nor learn the code.
package join

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/milhero/private-compute-network/api"
)

// Code is an invitation code: 16 letters and digits, 80 random bits.
type Code string

const (
	codeLength = 16
	nonceBytes = 16
)

var alphabet = base32.StdEncoding.WithPadding(base32.NoPadding)

// New returns a fresh code.
func New() Code {
	b := make([]byte, codeLength*5/8)
	rand.Read(b)
	return Code(alphabet.EncodeToString(b))
}

// Parse reads a code as somebody typed it. The digits 0, 1 and 8 are not used, so they stand for the
// letters they look like.
func Parse(s string) (Code, error) {
	s = strings.NewReplacer("-", "", " ", "", "0", "O", "1", "I", "8", "B").Replace(strings.ToUpper(strings.TrimSpace(s)))
	if b, err := alphabet.DecodeString(s); err != nil || len(b) != codeLength*5/8 || len(s) != codeLength {
		return "", errors.New("a code has 16 letters and digits, like ABCD-EFGH-IJKL-MNOP")
	}
	return Code(s), nil
}

// String is the code in groups of four.
func (c Code) String() string {
	return strings.Join([]string{string(c[0:4]), string(c[4:8]), string(c[8:12]), string(c[12:16])}, "-")
}

// ID names the invitation without giving the code away.
func (c Code) ID() string { return hex.EncodeToString(mac([]byte(c), "id")[:16]) }

// Key is what the hub keeps of the code.
func (c Code) Key() []byte { return mac([]byte(c), "key") }

// DeviceProof shows the hub that the device knows the code and saw the CA with that fingerprint.
func DeviceProof(key []byte, ca string, r api.JoinRequest) string {
	return proof(key, "device", ca, r, "")
}

// HubProof shows the device that r reached a hub that knows the code and has that CA, and that nonce is
// the hub's.
func HubProof(key []byte, ca string, r api.JoinRequest, nonce string) string {
	return proof(key, "hub", ca, r, nonce)
}

// Equal compares two proofs.
func Equal(a, b string) bool { return hmac.Equal([]byte(a), []byte(b)) }

func proof(key []byte, from, ca string, r api.JoinRequest, hubNonce string) string {
	parts := []string{from, ca, r.ID, r.Name, r.System, strconv.FormatBool(r.Agent), r.CSRPEM, r.Commitment, r.Nonce, hubNonce}
	if r.Look {
		parts = append(parts, "look")
	}
	if r.Split {
		parts = append(parts, "split")
	}
	if r.Desktop {
		parts = append(parts, "desktop")
	}
	return hex.EncodeToString(mac(key, parts...))
}

// Number is what the new device shows and somebody types where the invitation was made. It belongs to
// the key of the device and the CA of the hub, so whoever got hold of the code and answers for one of
// them causes another number.
//
// Six digits are few enough to try keys until one fits. So neither side can know the number while it
// can still choose: the device commits to its nonce, then the hub sends one, then the device reveals.
func Number(key []byte, ca string, r api.JoinRequest, hubNonce string) string {
	return fmt.Sprintf("%06d", binary.BigEndian.Uint64(mac(key, "number", ca, r.CSRPEM, r.Nonce, hubNonce))%1_000_000)
}

// NewNonce returns a fresh random value for one side of the number.
func NewNonce() string {
	b := make([]byte, nonceBytes)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// ValidNonce reports whether s has the form of a nonce, which has only one way to be written.
func ValidNonce(s string) bool {
	return len(s) == 2*nonceBytes && strings.Trim(s, "0123456789abcdef") == ""
}

// Commitment fixes a nonce without showing it. The nonce is data here, not the key: HMAC pads short
// keys, so several of those would have the same commitment.
func Commitment(nonce string) string {
	return hex.EncodeToString(mac(nil, "commitment", nonce))
}

// mac authenticates the parts; their lengths keep them apart.
func mac(key []byte, parts ...string) []byte {
	h := hmac.New(sha256.New, key)
	for _, p := range append([]string{"pcn join v1"}, parts...) {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(p)))
		h.Write(n[:])
		h.Write([]byte(p))
	}
	return h.Sum(nil)
}

// DeviceName turns a computer's own name into one the hub accepts, "" when nothing is left of it.
func DeviceName(host string) string {
	host, _, _ = strings.Cut(strings.ToLower(host), ".")
	var b strings.Builder
	for _, r := range host {
		if 'a' <= r && r <= 'z' || '0' <= r && r <= '9' {
			b.WriteRune(r)
		} else if s := b.String(); s != "" && !strings.HasSuffix(s, "-") {
			b.WriteByte('-')
		}
	}
	n := b.String()
	return strings.Trim(n[:min(len(n), 31)], "-")
}
