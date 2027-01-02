package diagnostics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDiagnosticsAllowOnlyKnownSourcesAndFixedMetadata(t *testing.T) {
	for _, source := range []Source{{Service: ServiceAPI}, {Service: ServiceWeb}, {Service: ServiceBody}, {Service: ServiceYOW}, {Service: ServiceWorker, Provider: "yow-patch"}} {
		if !source.Valid() {
			t.Errorf("unexpectedly refused %+v", source)
		}
	}
	for _, source := range []Source{{}, {Service: "custom"}, {Service: ServiceWeb, Provider: "mail"}, {Service: ServiceWorker}, {Service: ServiceWorker, Provider: "-mail"}, {Service: ServiceWorker, Provider: "mail-"}, {Service: ServiceWorker, Provider: "Mail"}, {Service: ServiceWorker, Provider: "mail/other"}, {Service: ServiceWorker, Provider: strings.Repeat("a", 65)}} {
		if source.Valid() {
			t.Errorf("unexpectedly accepted %+v", source)
		}
	}
	for _, filter := range []Filter{{}, {Service: ServiceWorker}, {Service: ServiceWorker, Provider: "mail"}, {Provider: "oidc"}, {Service: ServiceWeb, Level: LevelWarn}} {
		if !filter.Valid() {
			t.Errorf("unexpectedly refused filter %+v", filter)
		}
	}
	for _, filter := range []Filter{{Service: "custom"}, {Service: ServiceWeb, Provider: "mail"}, {Provider: "invalid_slug"}, {Level: "debug"}} {
		if filter.Valid() {
			t.Errorf("unexpectedly accepted filter %+v", filter)
		}
	}
	for _, tc := range []struct {
		code  Code
		level Level
	}{
		{CodeStarted, LevelInfo}, {CodeStopped, LevelInfo}, {CodeReady, LevelInfo}, {CodeNotReady, LevelWarn},
		{CodeDependencyUnavailable, LevelWarn}, {CodeDependencyRecovered, LevelInfo}, {CodeJobSucceeded, LevelInfo}, {CodeJobFailed, LevelError},
	} {
		if !tc.level.Valid() || tc.code.Level() != tc.level || tc.code.Message() == "" {
			t.Errorf("bad definition for %q", tc.code)
		}
	}
	b := NewBuffer()
	now := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	if b.Record(time.Time{}, CodeStarted, 0) || b.Record(now, "raw error string", 0) || b.Record(now, CodeStarted, time.Millisecond) || b.Record(now, CodeJobFailed, -time.Nanosecond) || b.Record(now, CodeJobFailed, 25*time.Hour) || !b.Record(now, CodeJobFailed, 1500*time.Millisecond) {
		t.Fatal("unexpected event acceptance")
	}
	e := b.Snapshot()[0]
	if !e.ValidFor(ServiceWorker) || e.ValidFor(ServiceWeb) || e.ValidFor("other") || e.DurationMS != 1500 {
		t.Fatalf("bad worker event: %+v", e)
	}
	encoded, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Event
	if err := json.Unmarshal(encoded, &decoded); err != nil || decoded != e || strings.Contains(string(encoded), "provider") || strings.Contains(string(encoded), "message") {
		t.Fatalf("bad wire event: %s (%v)", encoded, err)
	}
	for _, id := range []string{"password", strings.Repeat("X", 32), strings.Repeat("g", 32)} {
		forged := e
		forged.ID = id
		if forged.ValidFor(ServiceWorker) {
			t.Errorf("accepted malformed event ID %q", id)
		}
	}
	for name, forged := range map[string]Event{
		"started":          {ID: e.ID, At: e.At, Code: CodeStarted},
		"job duration":     e,
		"max job duration": {ID: e.ID, At: e.At, Code: CodeJobSucceeded, DurationMS: Retention.Milliseconds()},
	} {
		if !forged.ValidFor(ServiceWorker) {
			t.Errorf("refused valid worker event %s", name)
		}
	}
	for name, forged := range map[string]Event{
		"unknown code":      {ID: e.ID, At: e.At, Code: "raw error string"},
		"zero time":         {ID: e.ID, Code: CodeStarted},
		"non-job duration":  {ID: e.ID, At: e.At, Code: CodeStarted, DurationMS: 1},
		"too long duration": {ID: e.ID, At: e.At, Code: CodeJobFailed, DurationMS: Retention.Milliseconds() + 1},
		"negative duration": {ID: e.ID, At: e.At, Code: CodeJobFailed, DurationMS: -1},
	} {
		if forged.ValidFor(ServiceWorker) {
			t.Errorf("accepted invalid worker event %s", name)
		}
	}
	forgedBadLevel := e
	forgedBadLevel.DurationMS = 1
	if forgedBadLevel.ValidFor(ServiceWeb) {
		t.Fatal("web accepted a job duration")
	}
	if Code("raw error string").Level() != "" || Code("raw error string").Message() != "" || Level("debug").Valid() {
		t.Fatal("unknown code or level was accepted")
	}
	wantByLevel := map[Level][]string{
		LevelInfo:  {"started", "stopped", "ready", "dependency_recovered", "job_succeeded"},
		LevelWarn:  {"not_ready", "dependency_unavailable"},
		LevelError: {"job_failed"},
	}
	seen := map[string]bool{}
	for level, want := range wantByLevel {
		got := CodesForLevel(level)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("codes for %s = %v, want %v", level, got, want)
		}
		for _, code := range got {
			seen[code] = true
		}
	}
	for _, code := range []Code{CodeStarted, CodeStopped, CodeReady, CodeNotReady, CodeDependencyUnavailable, CodeDependencyRecovered, CodeJobSucceeded, CodeJobFailed} {
		if !seen[string(code)] {
			t.Errorf("code %q has no filter level", code)
		}
	}
}

func TestDiagnosticsBufferBoundsAndIsolatesConcurrentSnapshots(t *testing.T) {
	b := NewBuffer()
	now := time.Now()
	var wg sync.WaitGroup
	for range 2 * SourceLimit {
		wg.Go(func() { b.Record(now, CodeStarted, 0) })
	}
	wg.Wait()
	if !b.Record(now, CodeReady, 0) {
		t.Fatal("record did not make room for the newest event")
	}
	events := b.Snapshot()
	if len(events) != SourceLimit || events[0].Code != CodeReady {
		t.Fatalf("expected bounded newest-first snapshot, got %d events", len(events))
	}
	seen := map[string]bool{}
	for _, e := range events {
		if seen[e.ID] || !e.ValidFor(ServiceBody) {
			t.Fatalf("repeated or invalid event: %+v", e)
		}
		seen[e.ID] = true
	}
	events[0].Code = CodeStopped
	if b.Snapshot()[0].Code != CodeReady {
		t.Fatal("snapshot can mutate buffered events")
	}
}

func TestDiagnosticsReporterRetriesWithinDeadlineAndStopsOnCancellation(t *testing.T) {
	b := NewBuffer()
	now := time.Now()
	for range MaxBatch + 1 {
		b.Record(now, CodeStarted, 0)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var attempt int
	var firstID string
	var gotErr error
	b.runReporter(ctx, time.Nanosecond, 50*time.Millisecond, func(call context.Context, batch []Event) error {
		attempt++
		if _, ok := call.Deadline(); !ok {
			gotErr = errors.New("report has no deadline")
			cancel()
			return gotErr
		}
		switch attempt {
		case 1:
			firstID = batch[0].ID
			<-call.Done()
			if !errors.Is(call.Err(), context.DeadlineExceeded) {
				gotErr = call.Err()
			}
			return call.Err()
		case 2:
			if len(batch) != MaxBatch || batch[0].ID != firstID {
				gotErr = fmt.Errorf("retry lost the batch: %d entries", len(batch))
			}
			return nil
		default:
			if len(batch) != 1 || batch[0].ID == firstID {
				gotErr = fmt.Errorf("ack did not advance to the next batch: %d entries", len(batch))
			}
			cancel()
			return call.Err()
		}
	})
	if gotErr != nil || attempt != 3 || len(b.Snapshot()) != 1 {
		t.Fatalf("reporter attempts=%d pending=%d err=%v", attempt, len(b.Snapshot()), gotErr)
	}
	if b.Record(now, CodeReady, 0) {
		t.Fatal("stopped reporter left its buffer open")
	}
	empty := NewBuffer()
	empty.flush(context.Background(), time.Second, func(context.Context, []Event) error {
		t.Error("empty buffer was reported")
		return nil
	})
}

func TestDiagnosticsRunReporterUsesConfiguredIntervalsAndStopsIdle(t *testing.T) {
	oldFlush, oldTimeout := flushInterval, reportTimeout
	flushInterval, reportTimeout = time.Hour, time.Hour
	t.Cleanup(func() { flushInterval, reportTimeout = oldFlush, oldTimeout })
	b := NewBuffer()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	b.RunReporter(ctx, func(context.Context, []Event) error {
		t.Error("idle reporter sent events")
		return nil
	})
	if b.Record(time.Now(), CodeStarted, 0) {
		t.Fatal("buffer stayed open after cancellation")
	}
}

func TestDiagnosticsReporterDoesNotRemoveEventsAddedDuringABatch(t *testing.T) {
	b := NewBuffer()
	now := time.Now()
	b.Record(now, CodeStarted, 0)
	b.flush(context.Background(), time.Second, func(_ context.Context, _ []Event) error {
		// Simulate overflow of the entire in-flight batch, then acknowledge it.
		for range SourceLimit {
			b.Record(now, CodeReady, 0)
		}
		return nil
	})
	if got := b.Snapshot(); len(got) != SourceLimit || got[len(got)-1].Code != CodeReady {
		t.Fatalf("ack discarded events other than the ones sent: %d entries", len(got))
	}
}
