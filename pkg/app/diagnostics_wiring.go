package app

import (
	"context"
	"sync"

	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
)

// diagnosticsGroup runs the periodic reporters of the combined process's components until stop is
// called. Each buffer keeps its own source (web, api, yow, and one per worker provider; the body is
// pulled by the api), so combining them into one process does not merge their labels.
type diagnosticsGroup struct {
	mu      sync.Mutex
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	items   []diagnosticsItem
	stopped bool
}

type diagnosticsItem struct {
	buf  *diagnostics.Buffer
	send func(context.Context, []diagnostics.Event) error
}

func newDiagnosticsGroup() *diagnosticsGroup {
	ctx, cancel := context.WithCancel(context.Background())
	return &diagnosticsGroup{ctx: ctx, cancel: cancel}
}

// add starts a reporter for buf. Reporters are not started after stop; the buffer then stays local.
func (g *diagnosticsGroup) add(buf *diagnostics.Buffer, send func(context.Context, []diagnostics.Event) error) {
	g.mu.Lock()
	if g.stopped {
		g.mu.Unlock()
		return
	}
	g.items = append(g.items, diagnosticsItem{buf: buf, send: send})
	g.wg.Add(1)
	g.mu.Unlock()
	go func() {
		defer g.wg.Done()
		buf.RunReporter(g.ctx, send)
	}()
}

// stop cancels every reporter, waits for them, and makes one bounded best-effort flush of the
// events recorded just before shutdown (RunReporter does not flush on cancellation). It is
// idempotent.
func (g *diagnosticsGroup) stop() {
	g.mu.Lock()
	if g.stopped {
		g.mu.Unlock()
		return
	}
	g.stopped = true
	items := append([]diagnosticsItem(nil), g.items...)
	g.mu.Unlock()
	g.cancel()
	g.wg.Wait()
	for _, it := range items {
		flushDiagnostics(it.buf, it.send)
	}
}

// flushDiagnostics sends what is still in buf after the periodic reporter stopped, in bounded
// batches and with a fresh deadline; a failure is dropped (best effort).
func flushDiagnostics(buf *diagnostics.Buffer, send func(context.Context, []diagnostics.Event) error) {
	events := buf.Snapshot()
	for len(events) > 0 {
		n := min(len(events), diagnostics.MaxBatch)
		batch := events[:n]
		events = events[n:]
		ctx, cancel := context.WithTimeout(context.Background(), diagnostics.ReportTimeout)
		err := send(ctx, batch)
		cancel()
		if err != nil {
			return
		}
	}
}
