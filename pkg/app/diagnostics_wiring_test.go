package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
)

func TestDiagnosticsGroupFlushesEveryBufferOnStop(t *testing.T) {
	g := newDiagnosticsGroup()
	b1 := diagnostics.NewBuffer()
	b2 := diagnostics.NewBuffer()
	now := time.Now()
	total := 0
	for i := 0; i < diagnostics.MaxBatch+3; i++ {
		if b1.Record(now, diagnostics.CodeReady, 0) {
			total++
		}
	}
	if !b2.Record(now, diagnostics.CodeStarted, 0) {
		t.Fatal("second buffer refused an event")
	}
	var mu sync.Mutex
	got := 0
	send := func(_ context.Context, batch []diagnostics.Event) error {
		mu.Lock()
		got += len(batch)
		mu.Unlock()
		return nil
	}
	g.add(b1, send)
	g.add(b2, send)
	g.stop()
	g.stop()
	mu.Lock()
	defer mu.Unlock()
	if got != total+1 {
		t.Fatalf("flushed %d events, want %d", got, total+1)
	}

	// A buffer added after stop does not start a reporter.
	late := diagnostics.NewBuffer()
	g.add(late, send)
	if len(g.items) != 2 {
		t.Fatalf("buffer added after stop: %d items", len(g.items))
	}
}

func TestDiagnosticsGroupDropsABufferWhoseFlushFails(t *testing.T) {
	g := newDiagnosticsGroup()
	buf := diagnostics.NewBuffer()
	buf.Record(time.Now(), diagnostics.CodeStarted, 0)
	g.add(buf, func(context.Context, []diagnostics.Event) error {
		return errors.New("backend unavailable")
	})
	g.stop()
	if len(buf.Snapshot()) != 1 {
		t.Fatalf("events lost after a failed flush: %+v", buf.Snapshot())
	}
}
