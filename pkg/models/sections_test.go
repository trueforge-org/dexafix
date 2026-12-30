package models

import (
	"sort"
	"testing"
)

func TestEverySectionKeyIsAKnownKey(t *testing.T) {
	for name, keys := range MeasurementSections {
		if len(keys) == 0 {
			t.Errorf("section %s has no keys", name)
		}
		for _, k := range keys {
			if _, _, ok := MeasureRange(k); !ok {
				t.Errorf("section %s: %q is not a known key", name, k)
			}
		}
	}
}

func TestImpedanceSectionsIncludeWholeBodyAndNamedPositionsWithoutHidingOtherMeasurements(t *testing.T) {
	for _, c := range []struct {
		section string
		keys    []string
	}{
		{"impedance", []string{"impedance_50k_ohm", "impedance_50k_left_arm_ohm", "impedance_type176_right_leg_ohm"}},
		{"phase", []string{"phase_6k_mrad", "phase_250k_right_leg_mrad", "phase_type200_left_foot_mrad"}},
	} {
		keys := MeasurementSections[c.section]
		if len(keys) != 60 {
			t.Errorf("%s has %d keys, want 60", c.section, len(keys))
		}
		for _, key := range c.keys {
			if !HasAnyKey(map[string]float64{key: 1}, keys) {
				t.Errorf("%s lacks %s", c.section, key)
			}
			if OnlyKeys(map[string]float64{key: 1}, SectionKeys()) {
				t.Errorf("%s is hidden from other measurements", key)
			}
		}
	}
	for _, key := range []string{"nerve_response_score_left_foot", "nerve_response_score_right_foot"} {
		if !HasAnyKey(map[string]float64{key: 1}, MeasurementSections["nerve-health"]) || OnlyKeys(map[string]float64{key: 1}, SectionKeys()) {
			t.Errorf("%s should be in nerve health and remain in other measurements", key)
		}
	}
}

func TestHasAnyKey(t *testing.T) {
	v := map[string]float64{"a": 1, "b": 2}
	if !HasAnyKey(v, []string{"x", "b"}) {
		t.Error("b is there")
	}
	if HasAnyKey(v, []string{"x", "y"}) || HasAnyKey(nil, []string{"a"}) || HasAnyKey(v, nil) {
		t.Error("nothing matches")
	}
}

func TestSectionKeysAreSortedAndOnlyKeysNeedsEveryKey(t *testing.T) {
	keys := SectionKeys()
	if len(keys) != 38 || !sort.StringsAreSorted(keys) {
		t.Errorf("section keys: %v", keys)
	}
	for _, c := range []struct {
		name   string
		values map[string]float64
		want   bool
	}{
		{"pwv only", map[string]float64{"pulse_wave_velocity_m_s": 7}, true},
		{"pwv and vascular age", map[string]float64{"pulse_wave_velocity_m_s": 7, "vascular_age": 40}, true},
		{"qtc only", map[string]float64{"qtc_interval": 400}, true},
		{"spo2 only", map[string]float64{"spo2_pct": 97}, true},
		{"nerve only", map[string]float64{"nerve_health_score_feet": 80}, true},
		{"pwv and glucose", map[string]float64{"pulse_wave_velocity_m_s": 7, "blood_glucose_mg_dl": 90}, false},
		{"glucose", map[string]float64{"blood_glucose_mg_dl": 90}, false},
		{"pulse alone", map[string]float64{"heart_pulse_bpm": 60}, true},
		{"vo2 max", map[string]float64{"vo2_max_ml_min_kg": 40}, true},
		{"sleep rate and weight", map[string]float64{"sleep_rr_average": 14, "weight_kg": 80}, false},
		{"nothing", nil, false},
	} {
		if got := OnlyKeys(c.values, keys); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}
