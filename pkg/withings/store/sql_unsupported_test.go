package yowstore

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

func forEachDriver(t *testing.T, f func(t *testing.T, s *sqlstore.Store, y *SQL)) {
	t.Helper()
	t.Run("sqlite", func(t *testing.T) {
		s, y := open(t)
		f(t, s, y)
	})
	t.Run("postgres", func(t *testing.T) {
		s, y := openPostgres(t)
		f(t, s, y)
	})
}

func TestUnsupportedCallsMigrationUpDownAndUpgradeKeepsRows(t *testing.T) {
	forEachDriver(t, func(t *testing.T, s *sqlstore.Store, y *SQL) {
		if err := y.UpsertScale(ctx, scale(7, macA)); err != nil {
			t.Fatal(err)
		}
		if err := y.AddScaleObservation(ctx, ScaleObservation{ObservedAt: t0, Model: "WBS13", Name: "scale", MAC: macA, Transport: "ble"}); err != nil {
			t.Fatal(err)
		}
		stored, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{{Path: "/x", Verified: true}}, t0, 2, 2)
		if err != nil || stored != 1 {
			t.Fatalf("fresh record: %d %v", stored, err)
		}
		// Down removes the table; going up again keeps the tables and rows of earlier migrations and
		// leaves a usable, empty table.
		if _, err := s.MigrateDomainTo(ctx, DomainName, 5); err != nil {
			t.Fatal(err)
		}
		if err := s.ExecForTests(ctx, "SELECT 1 FROM yow_unsupported_calls"); err == nil {
			t.Fatal("the table survived its Down migration")
		}
		if _, err := s.MigrateDomainTo(ctx, DomainName, 1<<30); err != nil {
			t.Fatal(err)
		}
		if got, err := y.ScaleByDevice(ctx, 7); err != nil || got.MAC != macA {
			t.Fatalf("scale lost on upgrade: %+v %v", got, err)
		}
		if rows, cursor, err := y.ScaleObservations(ctx, 0); err != nil || len(rows) != 1 || cursor != 0 {
			t.Fatalf("observations lost on upgrade: %+v %d %v", rows, cursor, err)
		}
		if rows, err := y.ListUnsupportedCalls(ctx); err != nil || len(rows) != 0 {
			t.Fatalf("after up: %+v %v", rows, err)
		}
		if stored, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{{Path: "/x", Verified: true}}, t0, 2, 2); err != nil || stored != 1 {
			t.Fatalf("record after up: %d %v", stored, err)
		}
	})
}

func TestUnsupportedCallsAggregateUpsertAndKeepDetail(t *testing.T) {
	forEachDriver(t, func(t *testing.T, s *sqlstore.Store, y *SQL) {
		call := UnsupportedCall{Verified: true, Method: "POST", Path: "/action", Action: "upload", Status: 404,
			Transport: "https", Model: "WBS13", Firmware: 4, ClaimedModel: "WS50", ClaimedFirmware: 9, Detail: "unknown path"}
		other := UnsupportedCall{Verified: false, Method: "GET", Path: "/other", Status: 400}
		stored, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{call, call, other}, t0, 10, 10)
		if err != nil || stored != 2 {
			t.Fatalf("first record: %d %v", stored, err)
		}
		rows, err := y.ListUnsupportedCalls(ctx)
		if err != nil || len(rows) != 2 {
			t.Fatalf("list: %+v %v", rows, err)
		}
		for _, row := range rows {
			if row.Path == call.Path {
				if row.Count != 2 || !row.Verified || row.Method != call.Method || row.Action != call.Action ||
					row.Status != call.Status || row.Transport != call.Transport || row.Model != call.Model ||
					row.Firmware != call.Firmware || row.ClaimedModel != call.ClaimedModel ||
					row.ClaimedFirmware != call.ClaimedFirmware || row.Detail != call.Detail ||
					!row.FirstSeen.Equal(t0) || !row.LastSeen.Equal(t0) || row.Signature == "" ||
					row.FirstSeen.Location() != time.UTC || row.LastSeen.Location() != time.UTC {
					t.Fatalf("aggregated row: %+v", row)
				}
				if err := s.ExecForTests(ctx, "UPDATE yow_unsupported_calls SET detail = 'kept' WHERE id = ?", row.ID); err != nil {
					t.Fatal(err)
				}
			}
		}
		later := t0.Add(time.Hour)
		if stored, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{call}, later, 10, 10); err != nil || stored != 1 {
			t.Fatalf("upsert: %d %v", stored, err)
		}
		rows, err = y.ListUnsupportedCalls(ctx)
		if err != nil || len(rows) != 2 {
			t.Fatalf("after upsert: %+v %v", rows, err)
		}
		for _, row := range rows {
			if row.Path != call.Path {
				continue
			}
			if row.Count != 3 || !row.FirstSeen.Equal(t0) || !row.LastSeen.Equal(later) || row.Detail != "kept" {
				t.Fatalf("updated row: %+v", row)
			}
		}
		// A backdated call neither moves first_seen nor pulls the newest time backward.
		earlier := t0.Add(-time.Hour)
		if _, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{call}, earlier, 10, 10); err != nil {
			t.Fatal(err)
		}
		rows, _ = y.ListUnsupportedCalls(ctx)
		for _, row := range rows {
			if row.Path == call.Path && (row.Count != 4 || !row.FirstSeen.Equal(t0) || !row.LastSeen.Equal(later)) {
				t.Fatalf("backdated row: %+v", row)
			}
		}
		if stored, err := y.RecordUnsupportedCalls(ctx, nil, t0, 10, 10); err != nil || stored != 0 {
			t.Fatalf("empty batch: %d %v", stored, err)
		}
	})
}

func TestUnsupportedCallsCapsPerClassNeverEvictVerified(t *testing.T) {
	forEachDriver(t, func(t *testing.T, s *sqlstore.Store, y *SQL) {
		record := func(c UnsupportedCall, now time.Time, maxVerified, maxUnverified int) int {
			t.Helper()
			stored, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{c}, now, maxVerified, maxUnverified)
			if err != nil {
				t.Fatal(err)
			}
			return stored
		}
		a := UnsupportedCall{Verified: true, Path: "/verified-a"}
		b := UnsupportedCall{Verified: true, Path: "/verified-b"}
		if n := record(a, t0, 1, 1); n != 1 {
			t.Fatalf("a stored %d", n)
		}
		if n := record(b, t0, 1, 1); n != 0 {
			t.Fatalf("b stored %d", n)
		}
		u1 := UnsupportedCall{Verified: false, Path: "/unverified-1"}
		u2 := UnsupportedCall{Verified: false, Path: "/unverified-2"}
		if n := record(u1, t0, 1, 1); n != 1 {
			t.Fatalf("u1 stored %d", n)
		}
		if n := record(u2, t0, 1, 1); n != 0 {
			t.Fatalf("u2 stored %d", n)
		}
		// Existing patterns keep counting at the cap; the verified row is still there.
		if n := record(a, t0.Add(time.Hour), 1, 1); n != 1 {
			t.Fatalf("a updated %d", n)
		}
		if n := record(u1, t0.Add(time.Hour), 1, 1); n != 1 {
			t.Fatalf("u1 updated %d", n)
		}
		if n := record(UnsupportedCall{Verified: true, Path: "/verified-c"}, t0, 0, 10); n != 0 {
			t.Fatalf("zero cap stored %d", n)
		}
		rows, err := y.ListUnsupportedCalls(ctx)
		if err != nil || len(rows) != 2 {
			t.Fatalf("list: %+v %v", rows, err)
		}
		counts := map[string]int64{}
		for _, row := range rows {
			counts[row.Path] = row.Count
		}
		if counts["/verified-a"] != 2 || counts["/unverified-1"] != 2 {
			t.Fatalf("patterns: %+v", counts)
		}
	})
}

func TestUnsupportedCallsBoundedInputAndListLimit(t *testing.T) {
	forEachDriver(t, func(t *testing.T, s *sqlstore.Store, y *SQL) {
		long := UnsupportedCall{Verified: false, Method: strings.Repeat("M", 100),
			Path: strings.Repeat("p", 300), Action: strings.Repeat("a", 100), Status: 404,
			Transport: strings.Repeat("t", 100), Model: strings.Repeat("m", 100), Firmware: 1,
			ClaimedModel: strings.Repeat("c", 100), ClaimedFirmware: 2,
			Detail: strings.Repeat("界", 2000)}
		sameAfterBound := long
		sameAfterBound.Path += strings.Repeat("x", 100)
		if _, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{long, sameAfterBound}, t0, 10, 10); err != nil {
			t.Fatal(err)
		}
		rows, err := y.ListUnsupportedCalls(ctx)
		if err != nil || len(rows) != 1 {
			t.Fatalf("bounded row: %+v %v", rows, err)
		}
		row := rows[0]
		if len(row.Method) != maxUnsupportedMethod || len(row.Path) != 256 || len(row.Action) != 64 || len(row.Transport) != 64 ||
			len(row.Model) != 64 || len(row.ClaimedModel) != 64 || len(row.Detail) > 4096 || !utf8.ValidString(row.Detail) ||
			row.Count != 2 {
			t.Fatalf("bounds: method %d path %d action %d transport %d model %d claimed %d detail %d count %d",
				len(row.Method), len(row.Path), len(row.Action), len(row.Transport), len(row.Model), len(row.ClaimedModel), len(row.Detail), row.Count)
		}
		// Listing is bounded to the configured total maximum.
		var many []UnsupportedCall
		for i := range MaxUnsupportedCalls + 5 {
			many = append(many, UnsupportedCall{Path: fmt.Sprintf("/many/%d", i)})
		}
		if stored, err := y.RecordUnsupportedCalls(ctx, many, t0, 10000, 10000); err != nil || stored != len(many) {
			t.Fatalf("many: %d %v", stored, err)
		}
		if all, err := y.ListUnsupportedCalls(ctx); err != nil || len(all) != MaxUnsupportedCalls {
			t.Fatalf("list bound: %d %v", len(all), err)
		}
	})
}

func TestUnsupportedCallsListOrderClearAndPurge(t *testing.T) {
	forEachDriver(t, func(t *testing.T, s *sqlstore.Store, y *SQL) {
		a := UnsupportedCall{Path: "/a"}
		b := UnsupportedCall{Path: "/b"}
		c := UnsupportedCall{Path: "/c"}
		if _, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{a}, t0, 10, 10); err != nil {
			t.Fatal(err)
		}
		later := t0.Add(time.Hour)
		if _, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{b}, later, 10, 10); err != nil {
			t.Fatal(err)
		}
		if _, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{c}, later, 10, 10); err != nil {
			t.Fatal(err)
		}
		rows, err := y.ListUnsupportedCalls(ctx)
		if err != nil || len(rows) != 3 || rows[0].Path != "/c" || rows[1].Path != "/b" || rows[2].Path != "/a" ||
			rows[0].ID <= rows[1].ID {
			t.Fatalf("order: %+v %v", rows, err)
		}
		if err := y.ClearUnsupportedCalls(ctx); err != nil {
			t.Fatal(err)
		}
		if rows, err := y.ListUnsupportedCalls(ctx); err != nil || len(rows) != 0 {
			t.Fatalf("after clear: %+v %v", rows, err)
		}
		if _, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{a}, t0, 10, 10); err != nil {
			t.Fatal(err)
		}
		if _, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{b}, later, 10, 10); err != nil {
			t.Fatal(err)
		}
		if n, err := y.PurgeUnsupportedCalls(ctx, later); err != nil || n != 1 {
			t.Fatalf("purge before b: %d %v", n, err)
		}
		if rows, err := y.ListUnsupportedCalls(ctx); err != nil || len(rows) != 1 || rows[0].Path != "/b" {
			t.Fatalf("after purge: %+v %v", rows, err)
		}
		if n, err := y.PurgeUnsupportedCalls(ctx, later.Add(time.Second)); err != nil || n != 1 {
			t.Fatalf("purge cutoff: %d %v", n, err)
		}
	})
}

func TestUnsupportedCallsConcurrentRecordingIsConsistent(t *testing.T) {
	forEachDriver(t, func(t *testing.T, s *sqlstore.Store, y *SQL) {
		const workers = 16
		var wg sync.WaitGroup
		var stored atomic.Int64
		errs := make(chan error, workers)
		same := UnsupportedCall{Verified: true, Path: "/same"}
		for range workers {
			wg.Go(func() {
				n, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{same, same, same}, t0, 5, 5)
				if err != nil {
					errs <- err
					return
				}
				stored.Add(int64(n))
			})
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatal(err)
		}
		rows, err := y.ListUnsupportedCalls(ctx)
		if err != nil || len(rows) != 1 || rows[0].Count != workers*3 || stored.Load() != workers {
			t.Fatalf("same signature: %+v stored %d err %v", rows, stored.Load(), err)
		}

		if err := y.ClearUnsupportedCalls(ctx); err != nil {
			t.Fatal(err)
		}
		stored.Store(0)
		errs = make(chan error, workers)
		for i := range workers {
			wg.Go(func() {
				n, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{{Path: fmt.Sprintf("/distinct/%d", i)}}, t0, 5, 5)
				if err != nil {
					errs <- err
					return
				}
				stored.Add(int64(n))
			})
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatal(err)
		}
		rows, err = y.ListUnsupportedCalls(ctx)
		if err != nil || len(rows) != 5 || stored.Load() != 5 {
			t.Fatalf("cap race: %d rows stored %d err %v", len(rows), stored.Load(), err)
		}
	})
}

func TestUnsupportedCallsErrorsLeaveTheTableUsable(t *testing.T) {
	t.Run("count query fails", func(t *testing.T) {
		s, y := open(t)
		if err := s.ExecForTests(ctx, "ALTER TABLE yow_unsupported_calls RENAME COLUMN verified TO other"); err != nil {
			t.Fatal(err)
		}
		if _, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{{Path: "/x"}}, t0, 5, 5); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("insert refused", func(t *testing.T) {
		s, y := open(t)
		if err := s.ExecForTests(ctx, "CREATE TRIGGER refuse BEFORE INSERT ON yow_unsupported_calls BEGIN SELECT RAISE(ABORT, 'refused'); END"); err != nil {
			t.Fatal(err)
		}
		if _, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{{Path: "/x"}}, t0, 5, 5); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("partial batch rolls back", func(t *testing.T) {
		s, y := open(t)
		if err := s.ExecForTests(ctx, "CREATE TRIGGER refuse BEFORE INSERT ON yow_unsupported_calls WHEN NEW.path = '/b' BEGIN SELECT RAISE(ABORT, 'refused'); END"); err != nil {
			t.Fatal(err)
		}
		if _, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{{Path: "/a"}, {Path: "/b"}}, t0, 5, 5); err == nil {
			t.Fatal("no error")
		}
		if rows, err := y.ListUnsupportedCalls(ctx); err != nil || len(rows) != 0 {
			t.Fatalf("rows left: %+v %v", rows, err)
		}
	})
}

// Without their table both reads say so, on either database.
func TestObservationsAndUnsupportedCallsWithoutTheirTables(t *testing.T) {
	forEachDriver(t, func(t *testing.T, s *sqlstore.Store, y *SQL) {
		breakTable(t, s, "yow_scale_observations")
		if _, _, err := y.ScaleObservations(ctx, 0); err == nil {
			t.Fatal("observations without their table")
		}
		breakTable(t, s, "yow_unsupported_calls")
		if _, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{{Path: "/x"}}, t0, 1, 1); err == nil {
			t.Fatal("unsupported calls without their table")
		}
	})
}
