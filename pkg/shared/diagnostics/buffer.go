package diagnostics

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

const (
	FlushInterval = 15 * time.Second
	ReportTimeout = 5 * time.Second
)

// Intervals are variables so tests can shorten them without sleeps.
var (
	flushInterval = FlushInterval
	reportTimeout = ReportTimeout
)

// Buffer holds only a fixed number of recent events for one process. Recording never waits on
// its consumer; when the buffer is full, the oldest event is dropped.
type Buffer struct {
	mu     sync.Mutex
	events []Event
	closed bool
}

func NewBuffer() *Buffer { return &Buffer{events: make([]Event, 0, SourceLimit)} }

// Record adds a validated event and reports whether it was accepted. Invalid input is ignored.
func (b *Buffer) Record(at time.Time, code Code, duration time.Duration) bool {
	d, ok := definitions[code]
	if !ok || at.IsZero() || duration < 0 || duration > Retention || duration != 0 && !d.job {
		return false
	}
	var durationMS int64
	if duration != 0 {
		durationMS = max(1, duration.Milliseconds())
	}
	event := Event{ID: newID(), At: at.UTC(), Code: code, DurationMS: durationMS}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return false
	}
	if len(b.events) == SourceLimit {
		copy(b.events, b.events[1:])
		b.events = b.events[:SourceLimit-1]
	}
	b.events = append(b.events, event)
	return true
}

// Snapshot returns a detached newest-first copy, bounded to SourceLimit.
func (b *Buffer) Snapshot() []Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Event, len(b.events))
	for i := range b.events {
		out[len(b.events)-1-i] = b.events[i]
	}
	return out
}

// RunReporter sends batches until stopped or the buffer is closed. A failed or timed-out report
// keeps the same batch (including IDs) for retry. Reporting failures never recurse into recording.
func (b *Buffer) RunReporter(ctx context.Context, send func(context.Context, []Event) error) {
	b.runReporter(ctx, flushInterval, reportTimeout, send)
}

func (b *Buffer) runReporter(ctx context.Context, interval, timeout time.Duration, send func(context.Context, []Event) error) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			b.mu.Lock()
			b.closed = true
			b.mu.Unlock()
			return
		case <-ticker.C:
			b.flush(ctx, timeout, send)
		}
	}
}

func (b *Buffer) flush(ctx context.Context, timeout time.Duration, send func(context.Context, []Event) error) {
	snapshot := b.Snapshot()
	if len(snapshot) == 0 {
		return
	}
	// A buffer is bounded, so at most a few batches can exist even if recording keeps up.
	for len(snapshot) != 0 && ctx.Err() == nil {
		n := min(len(snapshot), MaxBatch)
		batch := snapshot[:n]
		snapshot = snapshot[n:]
		callCtx, cancel := context.WithTimeout(ctx, timeout)
		err := send(callCtx, batch)
		cancel()
		if err != nil {
			return
		}
		b.acknowledge(batch)
	}
}

func (b *Buffer) acknowledge(batch []Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	sent := make(map[string]struct{}, len(batch))
	for _, e := range batch {
		sent[e.ID] = struct{}{}
	}
	kept := b.events[:0]
	for _, e := range b.events {
		if _, ok := sent[e.ID]; !ok {
			kept = append(kept, e)
		}
	}
	clear(b.events[len(kept):]) // release references to events no longer buffered
	b.events = kept
}

func newID() string {
	var id [16]byte
	_, _ = rand.Read(id[:])
	return hex.EncodeToString(id[:])
}
