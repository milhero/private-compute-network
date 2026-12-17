// Package redact removes secret values from job output before it leaves the device. Besides the raw
// value it catches each line of multi-line secrets and common encodings (base64, hex, URL escaping).
package redact

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/url"
	"sort"
	"strings"
)

// Replacement is written in place of a secret.
const Replacement = "[redacted]"

// MinLength is the shortest value that is redacted; shorter values would mangle ordinary output.
const MinLength = 4

// Redactor knows the patterns of a set of secrets.
type Redactor struct {
	patterns [][]byte
	maxLen   int
	// Skipped lists secrets too short to redact safely, so the caller can warn once.
	Skipped []string
}

// New builds the pattern set.
func New(secrets map[string]string) *Redactor {
	r := &Redactor{}
	set := map[string]bool{}
	add := func(p string) {
		if len(p) >= MinLength {
			set[p] = true
		}
	}
	for name, v := range secrets {
		if len(strings.TrimSpace(v)) < MinLength {
			if v != "" {
				r.Skipped = append(r.Skipped, name)
			}
			continue
		}
		for _, form := range forms(v) {
			add(form)
		}
		if strings.Contains(v, "\n") {
			for _, line := range strings.Split(v, "\n") {
				line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
				if len(line) >= 8 {
					for _, form := range forms(line) {
						add(form)
					}
				}
			}
		}
	}
	for p := range set {
		r.patterns = append(r.patterns, []byte(p))
		r.maxLen = max(r.maxLen, len(p))
	}
	// Longest first, so a longer encoding is not cut in half by a shorter overlapping one.
	sort.Slice(r.patterns, func(i, j int) bool { return len(r.patterns[i]) > len(r.patterns[j]) })
	sort.Strings(r.Skipped)
	return r
}

func forms(v string) []string {
	b := []byte(v)
	out := []string{
		v,
		base64.StdEncoding.EncodeToString(b),
		base64.RawStdEncoding.EncodeToString(b),
		base64.URLEncoding.EncodeToString(b),
		base64.RawURLEncoding.EncodeToString(b),
		hex.EncodeToString(b),
		strings.ToUpper(hex.EncodeToString(b)),
		url.QueryEscape(v),
		url.PathEscape(v),
	}
	return append(out, base64Cores(b)...)
}

// base64Cores covers a secret base64-encoded inside a longer value, such as user:secret in an HTTP
// Basic header. Its encoding then depends on how many bytes come before it, so for each of the three
// offsets this returns the characters that depend on the secret alone.
func base64Cores(b []byte) []string {
	var out []string
	for k := 0; k < 3; k++ {
		in := append(make([]byte, k), b...)
		full := len(in) / 3
		first := 0
		if k > 0 {
			first = 1
		}
		if full-first < 3 {
			continue // too short to be told apart from ordinary text
		}
		for _, enc := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
			out = append(out, enc.EncodeToString(in)[first*4:full*4])
		}
	}
	return out
}

// Bytes redacts a complete buffer.
func (r *Redactor) Bytes(b []byte) []byte {
	for _, p := range r.patterns {
		b = bytes.ReplaceAll(b, p, []byte(Replacement))
	}
	return b
}

// Writer returns a streaming redactor. It holds back the tail of each write that could be the start
// of a secret continuing in the next write; Close flushes it.
func (r *Redactor) Writer(w io.Writer) io.WriteCloser {
	return &writer{r: r, w: w}
}

type writer struct {
	r   *Redactor
	w   io.Writer
	buf []byte
}

func (wr *writer) Write(p []byte) (int, error) {
	if len(wr.r.patterns) == 0 {
		return wr.w.Write(p)
	}
	wr.buf = append(wr.buf, p...)
	wr.buf = wr.r.Bytes(wr.buf)
	keep := wr.r.maxLen - 1
	if len(wr.buf) <= keep {
		return len(p), nil
	}
	cut := len(wr.buf) - keep
	// Do not split inside a replacement that was just written.
	if i := bytes.LastIndex(wr.buf[:cut], []byte("[")); i >= 0 && i+len(Replacement) > cut && bytes.HasPrefix(wr.buf[i:], []byte(Replacement)) {
		cut = i + len(Replacement)
	}
	if _, err := wr.w.Write(wr.buf[:cut]); err != nil {
		return 0, err
	}
	wr.buf = append(wr.buf[:0], wr.buf[cut:]...)
	return len(p), nil
}

func (wr *writer) Close() error {
	if len(wr.buf) == 0 {
		return nil
	}
	_, err := wr.w.Write(wr.r.Bytes(wr.buf))
	wr.buf = nil
	return err
}
