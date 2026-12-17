package redact

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"strings"
	"testing"
)

const token = "ghp_S3cr3tT0kenValue42"

func stream(r *Redactor, chunks ...string) string {
	var out bytes.Buffer
	w := r.Writer(&out)
	for _, c := range chunks {
		w.Write([]byte(c))
	}
	w.Close()
	return out.String()
}

func TestSplitAcrossWrites(t *testing.T) {
	r := New(map[string]string{"TOKEN": token})
	got := stream(r, "auth with ghp_S3cr3", "tT0kenValue42 done\n")
	if strings.Contains(got, "S3cr3t") || !strings.Contains(got, "auth with [redacted] done") {
		t.Fatalf("got %q", got)
	}
}

func TestEncodings(t *testing.T) {
	r := New(map[string]string{"TOKEN": token})
	for _, enc := range []string{
		base64.StdEncoding.EncodeToString([]byte(token)),
		base64.RawURLEncoding.EncodeToString([]byte(token)),
		hex.EncodeToString([]byte(token)),
		strings.ToUpper(hex.EncodeToString([]byte(token))),
		url.QueryEscape(token + "&x"),
	} {
		got := stream(r, "value="+enc+"\n")
		if strings.Contains(got, enc[:10]) && !strings.Contains(got, "[redacted]") {
			t.Errorf("encoding leaked: %q", got)
		}
	}
}

func TestMultilineSecretPrintedLineByLine(t *testing.T) {
	key := "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASC\nBKcwggSjAgEAAoIBAQDJ5cR1nFw3ZqHk\n-----END PRIVATE KEY-----"
	r := New(map[string]string{"KEY": key})
	got := stream(r, "> MIIEvQIBADANBgkqhkiG9w0BAQEFAASC\n", "> BKcwggSjAgEAAoIBAQDJ5cR1nFw3ZqHk\n")
	if strings.Contains(got, "MIIEvQ") || strings.Contains(got, "BKcwgg") {
		t.Fatalf("key line leaked: %q", got)
	}
}

func TestShortSecretsSkipped(t *testing.T) {
	r := New(map[string]string{"PIN": "12", "TOKEN": token})
	if len(r.Skipped) != 1 || r.Skipped[0] != "PIN" {
		t.Fatalf("skipped %v", r.Skipped)
	}
	if got := stream(r, "build 12 of 120\n"); got != "build 12 of 120\n" {
		t.Fatalf("ordinary output changed: %q", got)
	}
}

func TestNoSecretsPassThrough(t *testing.T) {
	r := New(nil)
	if got := stream(r, "a", "b"); got != "ab" {
		t.Fatalf("got %q", got)
	}
}

func TestRedactsSecretInsideBasicAuth(t *testing.T) {
	secret := "glpat-Zx81kQm2Rv7pT0aa"
	r := New(map[string]string{"TOKEN": secret})
	for _, prefix := range []string{"oauth2:", "x:", "ab:", ""} {
		header := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(prefix+secret)) + "\n"
		out := string(r.Bytes([]byte(header)))
		if !strings.Contains(out, Replacement) {
			t.Errorf("prefix %q not redacted: %s", prefix, out)
		}
	}
}
