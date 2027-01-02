package cmd

import (
	"context"
	"strings"
	"sync"

	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
)

// startDiagnosticsReporter runs buf's periodic reporter in the background until the returned stop
// function is called. The stop function is idempotent: it cancels the reporter, waits for it, and
// makes one bounded best-effort flush of events recorded just before shutdown (such as the
// component's "stopped" event, which RunReporter itself does not flush on cancellation).
func startDiagnosticsReporter(buf *diagnostics.Buffer, send func(context.Context, []diagnostics.Event) error) func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf.RunReporter(ctx, send)
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			<-done
			flushDiagnostics(buf, send)
		})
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

// workerDiagnosticsSender chooses how a worker process reports its buffer. A worker that runs one
// provider names it explicitly, so the backend accepts the report when the worker secret opens
// more than one provider; a worker that runs several keeps the plain report, which the backend
// accepts only when its secret opens exactly one of them.
func workerDiagnosticsSender(c *workerapi.Client, providers []string) func(context.Context, []diagnostics.Event) error {
	if len(providers) == 1 {
		if provider := strings.TrimSpace(providers[0]); provider != "" {
			return func(ctx context.Context, events []diagnostics.Event) error {
				return c.ReportDiagnosticsFor(ctx, provider, events)
			}
		}
	}
	return c.ReportDiagnostics
}
