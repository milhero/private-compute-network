package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestConnLog(t *testing.T) {
	var out bytes.Buffer
	l := newConnLog(slog.New(slog.NewTextHandler(&out, nil)))
	for _, dropped := range []string{
		"http: TLS handshake error from 10.1.0.2:59708: EOF",
		"http: TLS handshake error from 10.1.0.2:34530: read tcp 10.1.0.2:7443->10.1.0.2:34530: read: connection reset by peer",
		"http2: server: error reading preface from client 10.1.0.2:45330: read tcp 10.1.0.2:7443->10.1.0.2:45330: read: connection reset by peer",
		"http: TLS handshake error from 10.1.0.2:59708: read tcp 10.1.0.2:7443->10.1.0.2:59708: wsarecv: An existing connection was forcibly closed by the remote host.",
	} {
		if l.Print(dropped); out.Len() > 0 {
			t.Errorf("%q is in the log", dropped)
			out.Reset()
		}
	}
	for _, kept := range []string{
		"http: TLS handshake error from 10.1.0.2:59708: tls: client didn't provide a certificate",
		"http: panic serving 10.1.0.2:59708: EOF",
	} {
		out.Reset()
		if l.Print(kept); !strings.Contains(out.String(), "10.1.0.2:59708") {
			t.Errorf("%q is not in the log", kept)
		}
	}
}
