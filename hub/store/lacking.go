package store

import (
	"slices"
	"sync"
	"time"
)

// lackingFor is how long a device gets no jobs with a toolbox it could not get. After that one of them may
// try again: the registry may be back, or somebody built the toolbox there.
const lackingFor = 30 * time.Minute

// lacking remembers which toolboxes devices could not get. After a restart of the hub the next job finds out
// anew, which takes seconds.
type lacking struct {
	mu    sync.Mutex
	since map[string]map[string]time.Time // device, toolbox
}

// LacksToolbox notes that a job could not get its toolbox on a device.
func (s *Store) LacksToolbox(device, toolbox string) {
	l := &s.lacking
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.since[device] == nil {
		if l.since == nil {
			l.since = map[string]map[string]time.Time{}
		}
		l.since[device] = map[string]time.Time{}
	}
	l.since[device][toolbox] = s.Now()
}

func (l *lacking) of(device string, now time.Time) (names []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for name, since := range l.since[device] {
		if now.Sub(since) < lackingFor {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// found forgets a toolbox that was published.
func (l *lacking) found(toolbox string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, names := range l.since {
		delete(names, toolbox)
	}
}
