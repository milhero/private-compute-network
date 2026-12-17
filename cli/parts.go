package main

import (
	"bytes"
	"fmt"
	"io"
	"sync"

	"github.com/milhero/private-compute-network/api"
)

// partWriter prefixes every log line of one part, so parts running side by side stay readable.
// Lines are written whole under a shared lock; Flush writes a last line without newline.
type partWriter struct {
	w      io.Writer
	mu     *sync.Mutex
	prefix []byte
	buf    []byte
}

// partOutput returns the log writer for one part: the plain writer for a job that is not split.
func partOutput(w io.Writer, mu *sync.Mutex, spec api.JobSpec, parts int) *partWriter {
	pw := &partWriter{w: w, mu: mu}
	if parts > 1 || spec.Shards > 1 {
		pw.prefix = fmt.Appendf(nil, "[%d/%d] ", spec.Shard, spec.Shards)
	}
	return pw
}

func (p *partWriter) Write(b []byte) (int, error) {
	if p.prefix == nil {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.w.Write(b)
	}
	p.buf = append(p.buf, b...)
	i := bytes.LastIndexByte(p.buf, '\n')
	if i < 0 {
		return len(b), nil
	}
	var out []byte
	for line := range bytes.Lines(p.buf[:i+1]) {
		out = append(append(out, p.prefix...), line...)
	}
	p.buf = append(p.buf[:0], p.buf[i+1:]...)
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, err := p.w.Write(out); err != nil {
		return 0, err
	}
	return len(b), nil
}

// Flush writes what is left of an unfinished last line.
func (p *partWriter) Flush() {
	if len(p.buf) == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.w.Write(append(append(append([]byte{}, p.prefix...), p.buf...), '\n'))
	p.buf = p.buf[:0]
}
