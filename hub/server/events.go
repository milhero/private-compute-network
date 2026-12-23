package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// Broker fans events out to live subscribers. Slow subscribers lose events rather than block the hub.
type Broker struct {
	mu   sync.Mutex
	subs map[chan api.Event]struct{}
}

// NewBroker creates an empty broker.
func NewBroker() *Broker { return &Broker{subs: map[chan api.Event]struct{}{}} }

// Subscribe returns a channel of events and a function to stop.
func (b *Broker) Subscribe() (<-chan api.Event, func()) {
	ch := make(chan api.Event, 64)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		delete(b.subs, ch)
		b.mu.Unlock()
	}
}

// Publish sends an event to every subscriber that has room.
func (b *Broker) Publish(e api.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- e:
		default:
		}
	}
}

// events streams Server-Sent Events. A comment line every 15 s keeps idle connections open.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_ = rc.Flush()
	id := identity(r)
	ctx, cancel := s.whileAllowed(r)
	defer cancel()
	ch, stop := s.Events.Subscribe()
	defer stop()
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stopping:
			return
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
		case e := <-ch:
			if e.Job != nil {
				if !id.canSee(*e.Job) {
					continue
				}
				v := id.view(*e.Job)
				e.Job = &v
			}
			b, _ := json.Marshal(e)
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Type, b); err != nil {
				return
			}
		}
		if err := rc.Flush(); err != nil {
			return
		}
	}
}
