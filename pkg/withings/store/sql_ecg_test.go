package yowstore

import (
	"encoding/json"
	"errors"
	"math"
	"testing"
)

func TestStageECGResultFreezesAttributionAndIsIdempotent(t *testing.T) {
	_, y := open(t)
	in := ECGResult{DeviceID: 1, ClaimedUserID: 17, MeasTime: 1766000000, ResolvedUserID: 100,
		Values: map[string]float64{"afib_result": 1}, Raw: json.RawMessage(`{"measures":[{"type":130,"value":1,"unit":0}]}`)}
	first, created, err := y.StageECGResult(ctx, in)
	if err != nil || !created || first.ID == 0 {
		t.Fatalf("%+v %v %v", first, created, err)
	}
	// A different roster decision (as if the slots changed) must not move an already-staged result.
	again := in
	again.ResolvedUserID = 0
	again.Reason = "unsure_user"
	second, created, err := y.StageECGResult(ctx, again)
	if err != nil || created || second.ID != first.ID || second.ResolvedUserID != 100 || second.Reason != "" {
		t.Fatalf("the frozen attribution changed: %+v %v %v", second, created, err)
	}
	if len(second.Values) != 1 || second.Values["afib_result"] != 1 || string(second.Raw) != string(in.Raw) {
		t.Fatalf("the classification was not kept as given: %+v", second)
	}
	// A different measurement time is a different recording.
	in2 := in
	in2.MeasTime = 1766000001
	third, created, err := y.StageECGResult(ctx, in2)
	if err != nil || !created || third.ID == first.ID {
		t.Fatalf("%+v %v %v", third, created, err)
	}
}

func TestStageECGResultCandidatesAndUnattributedRoundTrip(t *testing.T) {
	_, y := open(t)
	in := ECGResult{DeviceID: 1, ClaimedUserID: 42, MeasTime: 1766000000, UntrustedTime: true,
		Reason: "untrusted_time", Candidates: []int64{100, 200},
		Values: map[string]float64{"afib_result": 0}, Raw: json.RawMessage(`{}`)}
	staged, created, err := y.StageECGResult(ctx, in)
	if err != nil || !created {
		t.Fatalf("%+v %v %v", staged, created, err)
	}
	if staged.ResolvedUserID != 0 || staged.Reason != "untrusted_time" || !staged.UntrustedTime ||
		len(staged.Candidates) != 2 || staged.Candidates[0] != 100 || staged.Candidates[1] != 200 {
		t.Fatalf("%+v", staged)
	}
}

func TestECGResultByGrpIDIsScopedToTheDevice(t *testing.T) {
	_, y := open(t)
	staged, _, err := y.StageECGResult(ctx, ECGResult{DeviceID: 1, ClaimedUserID: 17, MeasTime: t0.Unix(), Values: map[string]float64{}, Raw: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := y.ECGResultByGrpID(ctx, 2, staged.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another device's id was found: %v", err)
	}
	if _, err := y.ECGResultByGrpID(ctx, 1, staged.ID+1000); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown id was found: %v", err)
	}
	got, err := y.ECGResultByGrpID(ctx, 1, staged.ID)
	if err != nil || got.ID != staged.ID {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestMarkECGSignalReceivedAndDeleteECGResult(t *testing.T) {
	_, y := open(t)
	staged, _, err := y.StageECGResult(ctx, ECGResult{DeviceID: 1, ClaimedUserID: 17, MeasTime: t0.Unix(), Values: map[string]float64{}, Raw: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if !staged.SignalReceivedAt.IsZero() {
		t.Fatal("marked before it was")
	}
	if err := y.MarkECGSignalReceived(ctx, 2, staged.ID, t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another device's id was marked: %v", err)
	}
	if err := y.MarkECGSignalReceived(ctx, 1, staged.ID, t0); err != nil {
		t.Fatal(err)
	}
	got, err := y.ECGResultByGrpID(ctx, 1, staged.ID)
	if err != nil || got.SignalReceivedAt.IsZero() {
		t.Fatalf("%+v %v", got, err)
	}
	if err := y.DeleteECGResult(ctx, 2, staged.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := y.ECGResultByGrpID(ctx, 1, staged.ID); err != nil {
		t.Fatal("deleted by the wrong device")
	}
	if err := y.DeleteECGResult(ctx, 1, staged.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := y.ECGResultByGrpID(ctx, 1, staged.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("not deleted")
	}
}

func TestStageECGResultCapsOneScalesStagedResults(t *testing.T) {
	_, y := open(t)
	for i := 0; i < MaxECGResultsPerScale+5; i++ {
		if _, _, err := y.StageECGResult(ctx, ECGResult{DeviceID: 1, ClaimedUserID: 17, MeasTime: t0.Unix() + int64(i), Values: map[string]float64{}, Raw: json.RawMessage(`{}`)}); err != nil {
			t.Fatal(err)
		}
	}
	n, err := y.db.NewSelect().Model((*ecgResultRow)(nil)).Where("device_id = ?", int64(1)).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != MaxECGResultsPerScale {
		t.Fatalf("got %d staged results, want %d", n, MaxECGResultsPerScale)
	}
}

func TestDeleteScalePurgesECGResults(t *testing.T) {
	_, y := open(t)
	if err := y.UpsertScale(ctx, scale(1, macA)); err != nil {
		t.Fatal(err)
	}
	staged, _, err := y.StageECGResult(ctx, ECGResult{DeviceID: 1, ClaimedUserID: 17, MeasTime: t0.Unix(), Values: map[string]float64{}, Raw: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if err := y.DeleteScale(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := y.ECGResultByGrpID(ctx, 1, staged.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("DeleteScale did not purge yow_ecg_results")
	}
}

func TestASealedECGValueOfAnotherRowCannotBeOpened(t *testing.T) {
	s, y := open(t)
	other := s.Sealer().Seal("elsewhere", "x")
	for i, column := range []string{"values_json", "raw_json"} {
		st, _, err := y.StageECGResult(ctx, ECGResult{DeviceID: 2, ClaimedUserID: 17, MeasTime: t0.Unix() + int64(i),
			Values: map[string]float64{"afib_result": 1}, Raw: json.RawMessage(`{"a":1}`)})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.ExecForTests(ctx, "UPDATE yow_ecg_results SET "+column+" = ? WHERE id = ?", other, st.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := y.ECGResultByGrpID(ctx, 2, st.ID); err == nil {
			t.Errorf("a foreign sealed %s was opened", column)
		}
	}
	st3, _, err := y.StageECGResult(ctx, ECGResult{DeviceID: 3, ClaimedUserID: 17, MeasTime: t0.Unix(),
		Values: map[string]float64{"afib_result": 1}, Raw: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	bad := s.Sealer().Seal(ecgValuesContext(3, 17, t0.Unix()), "not json")
	if err := s.ExecForTests(ctx, "UPDATE yow_ecg_results SET values_json = ? WHERE id = ?", bad, st3.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := y.ECGResultByGrpID(ctx, 3, st3.ID); err == nil {
		t.Error("an unreadable value was accepted")
	}
	if err := s.ExecForTests(ctx, "UPDATE yow_ecg_results SET values_json = '' WHERE id = ?", st3.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := y.ECGResultByGrpID(ctx, 3, st3.ID); err != nil || len(got.Values) != 0 {
		t.Fatalf("an empty value column: %+v %v", got, err)
	}
}

func TestStageECGResultRefusesUnencodableValues(t *testing.T) {
	_, y := open(t)
	if _, _, err := y.StageECGResult(ctx, ECGResult{DeviceID: 1, ClaimedUserID: 17, MeasTime: t0.Unix(),
		Values: map[string]float64{"x": math.NaN()}, Raw: json.RawMessage(`{}`)}); err == nil {
		t.Fatal("NaN was accepted")
	}
}

func TestECGResultToleratesAMalformedCandidateList(t *testing.T) {
	s, y := open(t)
	staged, _, err := y.StageECGResult(ctx, ECGResult{DeviceID: 1, ClaimedUserID: 17, MeasTime: t0.Unix(),
		Values: map[string]float64{}, Raw: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ExecForTests(ctx, "UPDATE yow_ecg_results SET candidates = ? WHERE id = ?", "12,x,34", staged.ID); err != nil {
		t.Fatal(err)
	}
	got, err := y.ECGResultByGrpID(ctx, 1, staged.ID)
	if err != nil || len(got.Candidates) != 2 || got.Candidates[0] != 12 || got.Candidates[1] != 34 {
		t.Fatalf("%+v %v", got, err)
	}
}
