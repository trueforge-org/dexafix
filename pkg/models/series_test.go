package models

import (
	"math"
	"testing"
)

func TestFamiliesFollowTheIdBeforeTheColon(t *testing.T) {
	for id, want := range map[string]string{
		"123": FamilyMeas, "": FamilyMeas, "ecg:9": FamilyECG, "activity:2026-01-01": FamilyActivity, "sleep:x:y": FamilySleep, "other:1": "other",
	} {
		if got := MeasurementFamily(id); got != want {
			t.Errorf("MeasurementFamily(%q) = %q, want %q", id, got, want)
		}
	}
	for _, f := range []string{FamilyMeas, FamilyECG, FamilyActivity, FamilySleep} {
		if !ValidFamily(f) {
			t.Errorf("%q is a family", f)
		}
	}
	for _, f := range []string{"", "other", "ECG"} {
		if ValidFamily(f) {
			t.Errorf("%q is no family", f)
		}
	}
}

func TestSeriesKindsSamplesAndSampleRange(t *testing.T) {
	if !ValidSeriesKind(SeriesECG) || !ValidSeriesKind(SeriesHRIntraday) || ValidSeriesKind("") || ValidSeriesKind("x") {
		t.Error("the kinds are ecg and hr_intraday")
	}
	ecg := Series{Kind: SeriesECG, Samples: []float64{1, 2, 3}, Points: []SeriesPoint{{T: 1}}}
	hr := Series{Kind: SeriesHRIntraday, Samples: []float64{1, 2, 3}, Points: []SeriesPoint{{T: 1}, {T: 2}}}
	if ecg.SeriesSamples() != 3 || hr.SeriesSamples() != 2 {
		t.Errorf("samples: %d, %d", ecg.SeriesSamples(), hr.SeriesSamples())
	}
	for v, want := range map[float64]bool{0: true, 1e7: true, -1e7: true, 1e7 + 1: false, -1e7 - 1: false, math.NaN(): false, math.Inf(1): false, math.Inf(-1): false} {
		if SeriesSampleOK(v) != want {
			t.Errorf("SeriesSampleOK(%v) = %v", v, !want)
		}
	}
}

func TestPositionLabelNamesKnownAndUnknownPositions(t *testing.T) {
	if got := PositionLabel(987654); got != "position 987654" {
		t.Errorf("unknown position: %q", got)
	}
	for code := range positionByCode {
		if got := PositionLabel(code); got != positionByCode[code].Label {
			t.Errorf("position %d: %q", code, got)
		}
	}
}
