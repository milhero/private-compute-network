package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
)

// Log shipping limits.
const (
	chunkSize    = 64 << 10
	maxQueued    = 16 << 20
	flushEvery   = 500 * time.Millisecond
	drainTimeout = 2 * time.Minute
)

// logSink is the part of the hub client the shipper needs.
type logSink interface {
	AppendLogs(ctx context.Context, id string, gen, seq int64, data []byte) error
}

// shipper streams a job's log to the hub in ordered chunks. Writes never block the job: when the
// hub is unreachable for long, output beyond maxQueued is dropped and the gap is marked.
type shipper struct {
	sink    logSink
	id      string
	gen     int64
	log     *slog.Logger
	onStale func()

	mu      sync.Mutex
	cond    *sync.Cond
	pending []byte
	queued  int
	dropped int64
	closed  bool
	// closedAt is when the job ended; after that the shipper gives up on the hub after
	// drainTimeout. While the job runs it keeps trying, within maxQueued.
	closedAt time.Time
	done     chan struct{}
}

func newShipper(sink logSink, id string, gen int64, log *slog.Logger, onStale func()) *shipper {
	s := &shipper{sink: sink, id: id, gen: gen, log: log, onStale: onStale, done: make(chan struct{})}
	s.cond = sync.NewCond(&s.mu)
	go s.loop()
	return s
}

func (s *shipper) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return len(p), nil
	}
	if s.queued+len(p) > maxQueued {
		s.dropped += int64(len(p))
		return len(p), nil
	}
	if s.dropped > 0 {
		marker := fmt.Sprintf("\n[pcn] %d bytes of output dropped while the hub was unreachable\n", s.dropped)
		s.pending = append(s.pending, marker...)
		s.queued += len(marker)
		s.dropped = 0
	}
	s.pending = append(s.pending, p...)
	s.queued += len(p)
	if len(s.pending) >= chunkSize {
		s.cond.Signal()
	}
	return len(p), nil
}

// Close sends what is left and waits until it arrived or drainTimeout passed.
func (s *shipper) Close() error {
	s.mu.Lock()
	s.closed = true
	if s.closedAt.IsZero() {
		s.closedAt = time.Now()
	}
	s.cond.Signal()
	s.mu.Unlock()
	select {
	case <-s.done:
	case <-time.After(drainTimeout):
		s.log.Warn("log shipping did not finish", "job", s.id)
	}
	return nil
}

func (s *shipper) loop() {
	defer close(s.done)
	stopTick := make(chan struct{})
	defer close(stopTick)
	go func() {
		t := time.NewTicker(flushEvery)
		defer t.Stop()
		for {
			select {
			case <-stopTick:
				return
			case <-t.C:
				s.mu.Lock()
				s.cond.Signal()
				s.mu.Unlock()
			}
		}
	}()
	var seq int64
	for {
		s.mu.Lock()
		for len(s.pending) == 0 && !s.closed {
			s.cond.Wait()
		}
		if len(s.pending) == 0 && s.closed {
			s.mu.Unlock()
			return
		}
		n := min(len(s.pending), chunkSize)
		chunk := append([]byte(nil), s.pending[:n]...)
		s.pending = s.pending[n:]
		s.mu.Unlock()

		seq++
		if !s.send(seq, chunk) {
			// The lease is gone or the hub refuses the log: stop shipping, keep draining writes.
			s.mu.Lock()
			s.closed = true
			s.pending = nil
			s.mu.Unlock()
			return
		}
		s.mu.Lock()
		s.queued -= n
		s.mu.Unlock()
	}
}

func (s *shipper) send(seq int64, chunk []byte) bool {
	backoff := min(time.Second, retryCap)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), client.CallTimeout)
		err := s.sink.AppendLogs(ctx, s.id, s.gen, seq, chunk)
		cancel()
		switch {
		case err == nil:
			return true
		case client.IsCode(err, api.ErrCodeStaleLease) || client.IsCode(err, api.ErrCodeNotFound):
			if s.onStale != nil {
				s.onStale()
			}
			return false
		case !client.IsUnreachable(err):
			s.log.Warn("hub refused log chunk", "job", s.id, "err", err)
			return false
		}
		s.mu.Lock()
		closedAt := s.closedAt
		s.mu.Unlock()
		if !closedAt.IsZero() && time.Since(closedAt) > drainTimeout {
			s.log.Warn("giving up on log chunk", "job", s.id, "err", err)
			return false
		}
		time.Sleep(backoff)
		backoff = min(backoff*2, 10*time.Second, retryCap)
	}
}
