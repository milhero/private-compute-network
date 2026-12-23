package main

import (
	"log"
	"log/slog"
	"strings"
)

// connLog passes on what net/http reports, except for connections that ended before they began. Programs
// try all addresses of the hub at the same time and drop every connection but the first that answers.
type connLog struct{ log *slog.Logger }

func newConnLog(l *slog.Logger) *log.Logger { return log.New(connLog{l}, "", 0) }

func (c connLog) Write(p []byte) (int, error) {
	msg := strings.TrimSpace(string(p))
	if strings.Contains(msg, "TLS handshake error") || strings.Contains(msg, "error reading preface") {
		for _, end := range []string{": EOF", "connection reset by peer", "forcibly closed by the remote host."} {
			if strings.HasSuffix(msg, end) {
				return len(p), nil
			}
		}
	}
	c.log.Warn(msg)
	return len(p), nil
}
