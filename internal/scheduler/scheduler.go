// Package scheduler runs each active Collector plugin on its own ticker and
// publishes results into a single, thread-safe snapshot store. Having one
// owner per widget's collection tick (rather than, say, computing rates like
// network throughput independently in both a background poller and inline
// inside a request handler) avoids the class of race condition the original
// Python implementation hit and fixed by centralizing collection.
package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/rangoDJ/saarthi/internal/plugin"
)

// Snapshot holds the latest collected value for every active Collector,
// keyed by widget ID. Safe for concurrent reads/writes.
type Snapshot struct {
	mu     sync.RWMutex
	values map[string]json.RawMessage
	errs   map[string]string
}

func newSnapshot() *Snapshot {
	return &Snapshot{
		values: make(map[string]json.RawMessage),
		errs:   make(map[string]string),
	}
}

func (s *Snapshot) set(id string, v json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[id] = v
	delete(s.errs, id)
}

func (s *Snapshot) setErr(id string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.errs[id] = err.Error()
}

func (s *Snapshot) clear(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.values, id)
	delete(s.errs, id)
}

// Get returns the latest value for a widget ID, or (nil, false) if nothing
// has been collected yet.
func (s *Snapshot) Get(id string) (json.RawMessage, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.values[id]
	return v, ok
}

// All returns a copy of every widget's latest value, for GET /api/metrics.
func (s *Snapshot) All() map[string]json.RawMessage {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]json.RawMessage, len(s.values))
	for k, v := range s.values {
		out[k] = v
	}
	return out
}

// Scheduler owns the snapshot store and one goroutine per active Collector.
type Scheduler struct {
	Snapshot *Snapshot
	log      *slog.Logger

	mu      sync.Mutex
	cancels map[string]context.CancelFunc
}

func New(log *slog.Logger) *Scheduler {
	return &Scheduler{Snapshot: newSnapshot(), log: log, cancels: map[string]context.CancelFunc{}}
}

// Start launches one polling goroutine per active Collector widget. It
// returns immediately; goroutines stop when ctx is cancelled.
func (s *Scheduler) Start(ctx context.Context, active []plugin.Widget) {
	for _, w := range active {
		if c, ok := w.(plugin.Collector); ok {
			s.StartOne(ctx, c)
		}
	}
}

// StartOne begins polling a single widget, e.g. when a plugin is enabled at
// runtime via the settings page after startup. If it's already running,
// this is a no-op.
func (s *Scheduler) StartOne(parent context.Context, c plugin.Collector) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, running := s.cancels[c.ID()]; running {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	s.cancels[c.ID()] = cancel
	go s.run(ctx, c)
}

// StopOne cancels a running widget's polling loop and clears its last
// snapshot value, e.g. when the user disables it from the settings page.
func (s *Scheduler) StopOne(id string) {
	s.mu.Lock()
	cancel, running := s.cancels[id]
	delete(s.cancels, id)
	s.mu.Unlock()
	if running {
		cancel()
	}
	s.Snapshot.clear(id)
}

func (s *Scheduler) run(ctx context.Context, c plugin.Collector) {
	id := c.ID()
	tick := func() {
		start := time.Now()
		v, err := s.collectSafely(ctx, c)
		if err != nil {
			s.log.Warn("collector tick failed", "widget", id, "error", err, "duration", time.Since(start))
			s.Snapshot.setErr(id, err)
			return
		}
		s.log.Debug("collector tick ok", "widget", id, "duration", time.Since(start), "bytes", len(v))
		s.Snapshot.set(id, v)
	}

	tick() // collect immediately so /api/metrics has data before the first tick
	t := time.NewTicker(c.Interval())
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			tick()
		}
	}
}

// collectSafely calls a plugin's Collect and converts a panic into an
// error instead of letting it propagate. A panic in any goroutine crashes
// the entire Go process — with third-party-writable plugin code and
// unpredictable external services, one plugin's bug (or a nil pointer from
// a widget that failed part of its own validation, as bcrypt/http-client
// setup bugs have shown is easy to introduce) must never be able to take
// down every other user's dashboard along with it.
func (s *Scheduler) collectSafely(ctx context.Context, c plugin.Collector) (v json.RawMessage, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic in Collect: %v", r)
		}
	}()
	return c.Collect(ctx)
}
