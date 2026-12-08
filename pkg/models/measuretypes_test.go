package models

import (
	"math"
	"strings"
	"testing"
)

func TestFetchedMeasureTypesLeavesOutSpO2GlucoseAndUrine(t *testing.T) {
	got := "," + FetchedMeasureTypes() + ","
	for _, want := range []string{",1,", ",9,", ",10,", ",91,", ",173,", ",229,"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is not fetched", want)
		}
	}
	for _, banned := range []string{",54,", ",147,", ",148,", ",151,", ",182,", ",204,", ",205,", ",248,", ",249,", ",251,", ",302,", ",303,"} {
		if strings.Contains(got, banned) {
			t.Errorf("%q must not be fetched", banned)
		}
	}
}

func TestMeasureKeyAddsThePositionOfSegmentalTypesOnly(t *testing.T) {
	three := 3
	tests := []struct {
		name string
		code int
		pos  *int
		key  string
		ok   bool
	}{
		{"plain", 1, nil, "weight_kg", true},
		{"position of a plain type is ignored", 1, &three, "weight_kg", true},
		{"segmental with position", 174, &three, "fat_mass_segment_p3", true},
		{"segmental without position", 175, nil, "muscle_mass_segment", true},
		{"unknown code", 54, nil, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			key, ok := MeasureKey(tc.code, tc.pos)
			if key != tc.key || ok != tc.ok {
				t.Fatalf("MeasureKey = %q, %v; want %q, %v", key, ok, tc.key, tc.ok)
			}
		})
	}
	if mt, ok := MeasureTypeByCode(10); !ok || mt.Key != "systolic_bp_mmhg" {
		t.Fatalf("MeasureTypeByCode(10) = %+v, %v", mt, ok)
	}
	if _, ok := MeasureTypeByCode(302); ok {
		t.Fatal("type 302 must not be known")
	}
}

func TestValidMeasureValueChecksKeyAndRange(t *testing.T) {
	tests := []struct {
		name string
		key  string
		v    float64
		ok   bool
	}{
		{"in range", "systolic_bp_mmhg", 120, true},
		{"too high", "systolic_bp_mmhg", 401, false},
		{"not a number", "systolic_bp_mmhg", math.NaN(), false},
		{"infinite", "systolic_bp_mmhg", math.Inf(1), false},
		{"unknown key", "spo2_pct", 98, false},
		{"segmental with position", "fat_mass_segment_p2", 3, true},
		{"segmental with a bad position", "fat_mass_segment_px", 3, false},
		{"segmental with a padded position", "fat_mass_segment_p02", 3, false},
		{"plain type with a position", "weight_kg_p1", 70, false},
		{"suffix at the start", "_p1", 1, false},
		{"unknown base with a position", "nothing_p1", 1, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ValidMeasureValue(tc.key, tc.v); got != tc.ok {
				t.Fatalf("ValidMeasureValue(%q, %v) = %v, want %v", tc.key, tc.v, got, tc.ok)
			}
		})
	}
}

func TestMeasurementKindPrefersBloodPressureThenTemperatureThenScale(t *testing.T) {
	tests := []struct {
		name string
		vals map[string]float64
		kind string
	}{
		{"systolic only", map[string]float64{"systolic_bp_mmhg": 120}, KindBloodPressure},
		{"bp with pulse and weight", map[string]float64{"diastolic_bp_mmhg": 80, "heart_pulse_bpm": 60, "weight_kg": 70}, KindBloodPressure},
		{"skin temperature", map[string]float64{"skin_temperature_c": 33}, KindTemperature},
		{"body temperature with weight", map[string]float64{"body_temperature_c": 36.6, "weight_kg": 70}, KindTemperature},
		{"weigh-in with pwv", map[string]float64{"weight_kg": 70, "pulse_wave_velocity_m_s": 7}, KindScale},
		{"pwv alone", map[string]float64{"pulse_wave_velocity_m_s": 7}, KindOther},
		{"nothing", map[string]float64{}, KindOther},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := MeasurementKind(tc.vals); got != tc.kind {
				t.Fatalf("MeasurementKind = %q, want %q", got, tc.kind)
			}
		})
	}
}
