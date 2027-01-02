package sqlstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
	"github.com/trueforge-org/dexafix/pkg/store"
)

var diagnosticsNow = time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)

func diagnosticEvent(id int, at time.Time, code diagnostics.Code) diagnostics.Event {
	return diagnostics.Event{ID: fmt.Sprintf("%032x", id), At: at, Code: code}
}

func TestDiagnosticsKeepsNewestPerSourceAcrossConcurrentWrites(t *testing.T) {
	ctx := context.Background()
	var s *Store
	if os.Getenv("DEXAFIX_TEST_POSTGRES_DSN") != "" {
		s = newStore(t)
	} else {
		// Use a file so SQLite can exercise multiple real connections in WAL mode.
		var err error
		s, err = Open(ctx, DriverSQLite, "file:"+filepath.Join(t.TempDir(), "concurrent.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
	}
	for _, source := range []diagnostics.Source{
		{Service: diagnostics.ServiceWeb},
		{Service: diagnostics.ServiceWorker, Provider: "mail"},
		{Service: diagnostics.ServiceWorker, Provider: "oidc"},
	} {
		var wg sync.WaitGroup
		for group := range 12 {
			wg.Go(func() {
				var batch []diagnostics.Event
				for i := range diagnostics.MaxBatch {
					id := group*diagnostics.MaxBatch + i
					batch = append(batch, diagnosticEvent(id, diagnosticsNow, diagnostics.CodeReady))
				}
				if err := s.AddDiagnostics(ctx, source, batch, diagnosticsNow); err != nil {
					t.Errorf("writing %v: %v", source, err)
				}
			})
		}
		wg.Wait()
		var count int
		if err := s.db.NewRaw(`SELECT count(*) FROM diagnostic_events WHERE service = ? AND provider = ?`, string(source.Service), source.Provider).Scan(ctx, &count); err != nil || count != diagnostics.SourceLimit {
			t.Fatalf("%v: stored %d rows: %v", source, count, err)
		}
	}
	total := 12 * diagnostics.MaxBatch
	for _, filter := range []diagnostics.Filter{
		{Service: diagnostics.ServiceWeb, Limit: diagnostics.SourceLimit + 1},
		{Service: diagnostics.ServiceWorker, Provider: "mail", Limit: diagnostics.SourceLimit},
		{Provider: "oidc", Limit: diagnostics.SourceLimit},
	} {
		got, err := s.ListDiagnostics(ctx, filter, diagnosticsNow)
		if err != nil || len(got) != diagnostics.SourceLimit {
			t.Fatalf("%+v: got %d events: %v", filter, len(got), err)
		}
		for i, event := range got {
			if want := diagnosticEvent(total-1-i, diagnosticsNow, diagnostics.CodeReady); event.Event != want {
				t.Fatalf("%+v: at %d got %+v, want %+v", filter, i, event, want)
			}
		}
	}
	got, err := s.ListDiagnostics(ctx, diagnostics.Filter{}, diagnosticsNow)
	if err != nil || len(got) != diagnostics.DefaultLimit {
		t.Fatalf("default page got %d events: %v", len(got), err)
	}
}

func TestDiagnosticsDeduplicatesAndExpiresEventsWithoutCopyingThem(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	dst, err := Open(ctx, DriverSQLite, "file:"+filepath.Join(t.TempDir(), "dst.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { dst.Close() })
	source := diagnostics.Source{Service: diagnostics.ServiceAPI}
	old := diagnosticEvent(5, diagnosticsNow.Add(-diagnostics.Retention), diagnostics.CodeReady)
	recent := diagnosticEvent(5, diagnosticsNow, diagnostics.CodeNotReady)
	another := diagnosticEvent(6, diagnosticsNow.Add(-time.Hour), diagnostics.CodeNotReady)
	for _, events := range [][]diagnostics.Event{{old, another}, {recent, another}} {
		if err := s.AddDiagnostics(ctx, source, events, diagnosticsNow); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.ListDiagnostics(ctx, diagnostics.Filter{}, diagnosticsNow); err != nil || len(got) != 2 || got[0].Event != another || got[1].Event != old || got[1].Source != source {
		t.Fatalf("expected original events in order: %+v %v", got, err)
	}
	if got, err := s.ListDiagnostics(ctx, diagnostics.Filter{Level: diagnostics.LevelWarn}, diagnosticsNow); err != nil || len(got) != 1 || got[0].Event != another {
		t.Fatalf("level filter: %+v %v", got, err)
	}
	later := diagnosticsNow.Add(time.Second)
	if got, err := s.ListDiagnostics(ctx, diagnostics.Filter{}, later); err != nil || len(got) != 1 || got[0].Event != another {
		t.Fatalf("expiry before purge: %+v %v", got, err)
	}
	if err := s.PurgeDiagnostics(ctx, later); err != nil {
		t.Fatal(err)
	}
	if err := s.AddDiagnostics(ctx, source, []diagnostics.Event{old}, later); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ListDiagnostics(ctx, diagnostics.Filter{}, diagnosticsNow); err != nil || len(got) != 1 || got[0].Event != another {
		t.Fatalf("purge did not physically remove expired event or replay resurrected it: %+v %v", got, err)
	}
	if _, err := Copy(ctx, s, dst); err != nil {
		t.Fatal(err)
	}
	if got, err := dst.ListDiagnostics(ctx, diagnostics.Filter{}, later); err != nil || len(got) != 0 {
		t.Fatalf("copy transferred ephemeral diagnostic events: %+v %v", got, err)
	}
}

func TestDiagnosticsRefusesInvalidInputsBeforeWriting(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	source := diagnostics.Source{Service: diagnostics.ServiceYOW}
	ok := diagnosticEvent(1, diagnosticsNow, diagnostics.CodeStarted)
	invalid := diagnosticEvent(2, diagnosticsNow, diagnostics.CodeJobSucceeded)
	future := diagnosticEvent(3, diagnosticsNow.Add(time.Hour), diagnostics.CodeStarted)
	for _, tc := range []struct {
		source diagnostics.Source
		events []diagnostics.Event
		now    time.Time
	}{
		{diagnostics.Source{Service: "custom"}, []diagnostics.Event{ok}, diagnosticsNow},
		{source, []diagnostics.Event{ok}, time.Time{}},
		{source, []diagnostics.Event{ok, invalid}, diagnosticsNow},
		{source, []diagnostics.Event{ok, future}, diagnosticsNow},
		{source, make([]diagnostics.Event, diagnostics.SourceLimit+1), diagnosticsNow},
	} {
		if err := s.AddDiagnostics(ctx, tc.source, tc.events, tc.now); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("wanted ErrInvalid, got %v", err)
		}
	}
	if err := s.AddDiagnostics(ctx, source, nil, diagnosticsNow); err != nil {
		t.Fatalf("empty batch: %v", err)
	}
	for _, filter := range []diagnostics.Filter{{Service: "broken"}, {Service: diagnostics.ServiceWeb, Provider: "mail"}, {Provider: " invalid"}, {Level: "debug"}} {
		if _, err := s.ListDiagnostics(ctx, filter, diagnosticsNow); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("wanted ErrInvalid for %+v, got %v", filter, err)
		}
	}
	if _, err := s.ListDiagnostics(ctx, diagnostics.Filter{}, time.Time{}); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("wanted ErrInvalid for zero list clock, got %v", err)
	}
	if err := s.PurgeDiagnostics(ctx, time.Time{}); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("wanted ErrInvalid for zero purge clock, got %v", err)
	}
	if got, err := s.ListDiagnostics(ctx, diagnostics.Filter{}, diagnosticsNow); err != nil || len(got) != 0 {
		t.Fatalf("invalid batch was persisted: %+v %v", got, err)
	}
}

func TestDiagnosticsReportStorageErrorsAndRollBackFailedCleanup(t *testing.T) {
	ctx := context.Background()
	source := diagnostics.Source{Service: diagnostics.ServiceWeb}
	t.Run("missing table", func(t *testing.T) {
		s := newStore(t)
		if err := s.ExecForTests(ctx, "DROP TABLE diagnostic_events"); err != nil {
			t.Fatal(err)
		}
		if err := s.AddDiagnostics(ctx, source, []diagnostics.Event{diagnosticEvent(1, diagnosticsNow, diagnostics.CodeStarted)}, diagnosticsNow); err == nil {
			t.Fatal("insert into missing table succeeded")
		}
		if _, err := s.ListDiagnostics(ctx, diagnostics.Filter{}, diagnosticsNow); err == nil {
			t.Fatal("list from missing table succeeded")
		}
		if err := s.PurgeDiagnostics(ctx, diagnosticsNow); err == nil {
			t.Fatal("purge missing table succeeded")
		}
	})
	t.Run("expired cleanup", func(t *testing.T) {
		if os.Getenv("DEXAFIX_TEST_POSTGRES_DSN") != "" {
			t.Skip("the trigger is SQLite syntax; the code path does not depend on the dialect")
		}
		s := newStore(t)
		old := diagnosticEvent(1, diagnosticsNow, diagnostics.CodeStarted)
		if err := s.AddDiagnostics(ctx, source, []diagnostics.Event{old}, diagnosticsNow); err != nil {
			t.Fatal(err)
		}
		if err := s.ExecForTests(ctx, fmt.Sprintf("CREATE TRIGGER no_expired BEFORE DELETE ON diagnostic_events WHEN OLD.id = '%s' BEGIN SELECT RAISE(ABORT, 'no'); END", old.ID)); err != nil {
			t.Fatal(err)
		}
		later := diagnosticsNow.Add(diagnostics.Retention + time.Second)
		fresh := diagnosticEvent(2, later, diagnostics.CodeReady)
		if err := s.AddDiagnostics(ctx, source, []diagnostics.Event{fresh}, later); err == nil {
			t.Fatal("expired cleanup failure was ignored")
		}
		if got, err := s.ListDiagnostics(ctx, diagnostics.Filter{}, diagnosticsNow); err != nil || len(got) != 1 || got[0].Event != old {
			t.Fatalf("failed batch was not rolled back: %+v %v", got, err)
		}
	})
	t.Run("capacity trim", func(t *testing.T) {
		if os.Getenv("DEXAFIX_TEST_POSTGRES_DSN") != "" {
			t.Skip("the trigger is SQLite syntax; the code path does not depend on the dialect")
		}
		s := newStore(t)
		var events []diagnostics.Event
		for i := 1; i <= diagnostics.SourceLimit; i++ {
			events = append(events, diagnosticEvent(i, diagnosticsNow, diagnostics.CodeStarted))
		}
		if err := s.AddDiagnostics(ctx, source, events, diagnosticsNow); err != nil {
			t.Fatal(err)
		}
		oldest := events[0]
		if err := s.ExecForTests(ctx, fmt.Sprintf("CREATE TRIGGER no_trim BEFORE DELETE ON diagnostic_events WHEN OLD.id = '%s' BEGIN SELECT RAISE(ABORT, 'no'); END", oldest.ID)); err != nil {
			t.Fatal(err)
		}
		newest := diagnosticEvent(diagnostics.SourceLimit+1, diagnosticsNow.Add(time.Second), diagnostics.CodeReady)
		if err := s.AddDiagnostics(ctx, source, []diagnostics.Event{newest}, diagnosticsNow.Add(time.Second)); err == nil {
			t.Fatal("capacity trim failure was ignored")
		}
		if got, err := s.ListDiagnostics(ctx, diagnostics.Filter{}, diagnosticsNow.Add(time.Second)); err != nil || len(got) != diagnostics.SourceLimit || got[len(got)-1].Event != oldest {
			t.Fatalf("failed batch was not rolled back: %d entries, %v", len(got), err)
		}
	})
}

func TestDiagnosticsMigrationPreservesExistingAccounts(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	if _, err := s.MigrateTo(ctx, 18); err != nil {
		t.Fatal(err)
	}
	u, err := s.CreateUser(ctx, "previous-schema")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetUser(ctx, u.ID); err != nil || got.Username != u.Username {
		t.Fatalf("migration lost existing user: %+v %v", got, err)
	}
	if _, err := s.ListDiagnostics(ctx, diagnostics.Filter{}, diagnosticsNow); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MigrateTo(ctx, 18); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListDiagnostics(ctx, diagnostics.Filter{}, diagnosticsNow); err == nil {
		t.Fatal("diagnostics table survived downgrade")
	}
	if got, err := s.GetUser(ctx, u.ID); err != nil || got.Username != u.Username {
		t.Fatalf("downgrade lost existing user: %+v %v", got, err)
	}
}
