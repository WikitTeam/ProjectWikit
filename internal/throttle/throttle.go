// Package throttle counts recent events per key in memory.
package throttle

import (
	"sync"
	"time"
)

const sweepAbove = 4096

type Window struct {
	limit int
	span  time.Duration

	mu   sync.Mutex
	seen map[string][]time.Time
}

func New(limit int, span time.Duration) *Window {
	return &Window{limit: limit, span: span, seen: map[string][]time.Time{}}
}

func (w *Window) Full(key string, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.recent(key, now)) >= w.limit
}

func (w *Window) Add(key string, now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.seen[key] = append(w.recent(key, now), now)
	if len(w.seen) > sweepAbove {
		w.sweep(now)
	}
}

func (w *Window) Take(key string, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	kept := w.recent(key, now)
	if len(kept) >= w.limit {
		return false
	}
	w.seen[key] = append(kept, now)
	if len(w.seen) > sweepAbove {
		w.sweep(now)
	}
	return true
}

func (w *Window) recent(key string, now time.Time) []time.Time {
	times := w.seen[key]
	cut := 0
	for cut < len(times) && now.Sub(times[cut]) >= w.span {
		cut++
	}
	if cut == len(times) {
		delete(w.seen, key)
		return nil
	}
	return times[cut:]
}

func (w *Window) sweep(now time.Time) {
	for key := range w.seen {
		if kept := w.recent(key, now); kept != nil {
			w.seen[key] = kept
		}
	}
}
