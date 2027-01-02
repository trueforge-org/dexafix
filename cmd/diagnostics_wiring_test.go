package cmd

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
)

func TestDiagnosticsReporterFlushesOnStopAndIsIdempotent(t *testing.T) {
	buf := diagnostics.NewBuffer()
	now := time.Now()
	total := 0
	for i := 0; i < diagnostics.MaxBatch+3; i++ {
		if buf.Record(now, diagnostics.CodeReady, 0) {
			total++
		}
	}
	var mu sync.Mutex
	got := 0
	stop := startDiagnosticsReporter(buf, func(_ context.Context, batch []diagnostics.Event) error {
		mu.Lock()
		got += len(batch)
		mu.Unlock()
		return nil
	})
	stop()
	stop()
	mu.Lock()
	defer mu.Unlock()
	if total != diagnostics.MaxBatch+3 || got != total {
		t.Fatalf("recorded %d events, flushed %d", total, got)
	}
}

func TestDiagnosticsReporterLeavesEventsWhenTheFinalFlushFails(t *testing.T) {
	buf := diagnostics.NewBuffer()
	buf.Record(time.Now(), diagnostics.CodeStarted, 0)
	stop := startDiagnosticsReporter(buf, func(context.Context, []diagnostics.Event) error {
		return errors.New("backend unavailable")
	})
	stop()
	if len(buf.Snapshot()) != 1 {
		t.Fatalf("events lost after a failed flush: %+v", buf.Snapshot())
	}
}

func TestWorkerDiagnosticsSenderNamesOnlyASingleProvider(t *testing.T) {
	var mu sync.Mutex
	var headers []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		headers = append(headers, r.Header.Get(workerapi.HeaderProvider))
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c, err := workerapi.New(srv.URL, nil, "worker-secret")
	if err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct {
		providers []string
		want      string
	}{
		{[]string{"withings"}, "withings"},
		{[]string{" withings "}, "withings"},
		{[]string{"withings", "mail"}, ""},
		{[]string{""}, ""},
		{nil, ""},
	} {
		if err := workerDiagnosticsSender(c, tc.providers)(context.Background(), nil); err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		mu.Lock()
		got := headers[len(headers)-1]
		mu.Unlock()
		if got != tc.want {
			t.Errorf("case %d (%v): header %q, want %q", i, tc.providers, got, tc.want)
		}
	}
}
