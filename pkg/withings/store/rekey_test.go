package yowstore

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

// The sealed columns are registered with the main store, so `db rekey` moves them to a new key, and
// the contexts it passes are the ones the store seals with.
func TestSealedColumnsAreRekeyed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rk.db")
	s, y := openAt(t, path, cipherOf(t, 1))
	if err := y.UpsertScale(ctx, scale(7, macA)); err != nil {
		t.Fatal(err)
	}
	if err := y.SetCaptured(ctx, 7, `{"ctp":1}`, t0); err != nil {
		t.Fatal(err)
	}
	if err := y.ReplaceSlots(ctx, 7, []Slot{{YOWUserID: 1, UserID: 5, Reference: `{"kg":70}`}, {YOWUserID: 2, UserID: 6}}); err != nil {
		t.Fatal(err)
	}
	ecg, _, err := y.StageECGResult(ctx, ECGResult{DeviceID: 7, ClaimedUserID: 1, MeasTime: t0.Unix(),
		Values: map[string]float64{"afib_result": 1}, Raw: json.RawMessage(`{"measures":[]}`)})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()

	s, _ = openAt(t, path, cipherOf(t, 2, 1))
	dry, err := s.Rekey(ctx, true)
	if err != nil || dry.Domains != 5 { // secret, captured, one reference (the other is empty), values and raw
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if done, err := s.Rekey(ctx, false); err != nil || done.Domains != 5 {
		t.Fatalf("rekey: %+v %v", done, err)
	}
	s.Close()

	_, y = openAt(t, path, cipherOf(t, 2))
	got, err := y.ScaleByDevice(ctx, 7)
	if err != nil || got.Secret != "s3cret" || got.Captured != `{"ctp":1}` {
		t.Fatalf("after rekey: %+v %v", got, err)
	}
	if sl, err := y.ListSlots(ctx, 7); err != nil || sl[0].Reference != `{"kg":70}` {
		t.Fatalf("slots after rekey: %+v %v", sl, err)
	}
	if got, err := y.ECGResultByGrpID(ctx, 7, ecg.ID); err != nil || got.Values["afib_result"] != 1 || string(got.Raw) != `{"measures":[]}` {
		t.Fatalf("ecg result after rekey: %+v %v", got, err)
	}
}

func TestDomainTablesNameEveryTableOfTheMigration(t *testing.T) {
	s, _ := open(t)
	for _, tb := range DomainTables() {
		if err := s.ExecForTests(ctx, "SELECT 1 FROM "+tb.Name); err != nil {
			t.Errorf("%s: %v", tb.Name, err)
		}
	}
	if len(DomainTables()) != 10 {
		t.Fatal("a table of the migration is not copied")
	}
}
