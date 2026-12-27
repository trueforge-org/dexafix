package models

import (
	"math"
	"strings"
	"testing"
)

func TestEveryDocumentedSingleValueTypeHasAName(t *testing.T) {
	for _, code := range []int{1, 9, 10, 54, 91, 147, 148, 151, 173, 182, 204, 205, 229, 248, 249, 251, 302, 303} {
		if _, ok := MeasureTypeByCode(code); !ok {
			t.Errorf("type %d has no name", code)
		}
	}
	seen := map[string]bool{}
	for _, mt := range measureTypes {
		if seen[mt.Key] || strings.HasPrefix(mt.Key, unknownTypePrefix) {
			t.Errorf("key %q is used twice or looks unknown", mt.Key)
		}
		seen[mt.Key] = true
	}
}

func TestATypeWithoutANameIsKeptUnderAGenericKey(t *testing.T) {
	two := 2
	for _, c := range []struct {
		code int
		pos  *int
		key  string
	}{{999, nil, "withings_type_999"}, {999, &two, "withings_type_999_p2"}, {0, nil, "withings_type_0"}} {
		key, ok := MeasureKey(c.code, c.pos)
		if !ok || key != c.key {
			t.Errorf("MeasureKey(%d) = %q %v, want %q", c.code, key, ok, c.key)
		}
		if lo, hi, ok := MeasureRange(key); !ok || lo != -unknownTypeBound || hi != unknownTypeBound {
			t.Errorf("range of %q: %v %v %v", key, lo, hi, ok)
		}
		if !ValidMeasureValue(key, -12345.678) || ValidMeasureValue(key, 2*unknownTypeBound) {
			t.Errorf("value check of %q", key)
		}
	}
	if _, ok := MeasureKey(-1, nil); ok {
		t.Error("a negative code is a type")
	}
	for _, bad := range []string{"withings_type_", "withings_type_x", "withings_type_01", "withings_type_-1", "withings_type_9_p", "withings_type_9_px", "withings_type_9_p01", "withings_type__p1"} {
		if _, _, ok := MeasureRange(bad); ok {
			t.Errorf("%q has a range", bad)
		}
	}
}

func TestMeasureKeyAddsThePositionOfSegmentalTypesOnly(t *testing.T) {
	three, seven := 3, 7
	tests := []struct {
		name string
		code int
		pos  *int
		key  string
		ok   bool
	}{
		{"plain", 1, nil, "weight_kg", true},
		{"position of a plain type is ignored", 1, &three, "weight_kg", true},
		{"segmental with a named position", 174, &three, "fat_mass_left_arm_kg", true},
		{"segmental with an unnamed position", 174, &seven, "fat_mass_segment_p7", true},
		{"segmental without position", 175, nil, "muscle_mass_segment", true},
		{"nerve health of the left foot", 158, nil, "nerve_health_score_left_foot", true},
		{"unknown code", 9999, nil, "withings_type_9999", true},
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
	if _, ok := MeasureTypeByCode(9999); ok {
		t.Fatal("type 9999 must not be known")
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
		{"unknown key", "mood_score", 98, false},
		{"segmental with a named position", "fat_mass_trunk_kg", 3, true},
		{"segmental with an unnamed position", "fat_mass_segment_p7", 3, true},
		{"segmental by the number of a named position", "fat_mass_segment_p2", 3, false},
		{"unnamed type 158 is now named", "withings_type_158", 3, true},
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

func TestMeasureUnitFollowsTheKeyOfTheValue(t *testing.T) {
	for key, want := range map[string]string{
		"weight_kg": "kg", "spo2_pct": "%", "fat_mass_segment_p7": "kg", "fat_mass_trunk_kg": "kg", "fat_mass_segment_p2": "", "afib_result": "",
		"withings_type_999": "", "withings_type_999_p1": "", "nothing": "", "nothing_p1": "", "weight_kg_p1": "",
	} {
		if got := MeasureUnit(key); got != want {
			t.Errorf("MeasureUnit(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestMeasureLabelNamesEveryKeyForPeople(t *testing.T) {
	for key, want := range map[string]string{
		"weight_kg":                     "Weight",
		"fat_mass_trunk_kg":             "Fat mass · trunk",
		"muscle_mass_left_leg_kg":       "Muscle mass · left leg",
		"fat_mass_segment":              "Fat mass · segment",
		"fat_mass_segment_p7":           "Fat mass · position 7",
		"nerve_health_score_right_foot": "Nerve health score, right foot",
		"withings_type_999":             "Withings type 999",
		"withings_type_999_p4":          "Withings type 999 · position 4",
		"withings_type_x":               "withings_type_x",
		"something_else":                "something_else",
		"fat_mass_segment_p2":           "fat_mass_segment_p2",
		"weight_kg_p1":                  "weight_kg_p1",
	} {
		if got := MeasureLabel(key); got != want {
			t.Errorf("MeasureLabel(%q) = %q, want %q", key, got, want)
		}
	}
	for _, mt := range measureTypes {
		if mt.Label == "" {
			t.Errorf("type %d has no label", mt.Code)
		}
	}
}

func TestCanonicalMeasureKeyMapsWhatEarlierVersionsStored(t *testing.T) {
	for _, c := range []struct {
		old, now string
		ok       bool
	}{
		{"withings_type_158", "nerve_health_score_left_foot", true},
		{"withings_type_159", "nerve_health_score_right_foot", true},
		{"withings_type_173_p12", "fat_free_mass_trunk_kg", true},
		{"fat_free_mass_segment_p2", "fat_free_mass_right_arm_kg", true},
		{"fat_mass_segment_p3", "fat_mass_left_arm_kg", true},
		{"muscle_mass_segment_p10", "muscle_mass_left_leg_kg", true},
		{"muscle_mass_segment_p11", "muscle_mass_right_leg_kg", true},
		{"fat_mass_segment_p12", "fat_mass_trunk_kg", true},
		{"fat_mass_segment_p7", "", false}, // no name for position 7: already current
		{"withings_type_999", "", false},   // still without a name
		{"withings_type_x", "", false},     // not a type
		{"withings_type_9_px", "", false},  // not a position
		{"weight_kg_p1", "", false},        // not segmental
		{"nothing_p1", "", false},          // not a type
		{"weight_kg", "", false},           // current
		{"fat_mass_trunk_kg", "", false},   // current
	} {
		now, ok := CanonicalMeasureKey(c.old)
		if now != c.now || ok != c.ok {
			t.Errorf("CanonicalMeasureKey(%q) = %q, %v; want %q, %v", c.old, now, ok, c.now, c.ok)
		}
	}
}

func TestEveryNamedPositionGivesOneKey(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range segmentPositions {
		code := p.Code
		for _, typ := range []int{173, 174, 175} {
			key, ok := MeasureKey(typ, &code)
			if !ok || seen[key] || !ValidMeasureValue(key, 1) {
				t.Errorf("key %q for type %d position %d: ok=%v seen=%v", key, typ, code, ok, seen[key])
			}
			seen[key] = true
		}
	}
}

func TestKeysFromOtherCallsAreNamedAndCheckedLikeTheRest(t *testing.T) {
	for _, mt := range derivedTypes {
		if mt.Code != 0 || mt.Label == "" || strings.HasPrefix(mt.Key, unknownTypePrefix) {
			t.Errorf("derived type %q: %+v", mt.Key, mt)
		}
		if _, ok := MeasureTypeByCode(mt.Code); ok {
			t.Errorf("%q has a getmeas code", mt.Key)
		}
		lo, hi, ok := MeasureRange(mt.Key)
		if !ok || lo != mt.Min || hi != mt.Max || MeasureUnit(mt.Key) != mt.Unit || MeasureLabel(mt.Key) != mt.Label {
			t.Errorf("%q: range %v %v %v, unit %q, label %q", mt.Key, lo, hi, ok, MeasureUnit(mt.Key), MeasureLabel(mt.Key))
		}
	}
	if !ValidMeasureValue("sleep_hr_min_bpm", 48) || ValidMeasureValue("sleep_hr_min_bpm", 500) || ValidMeasureValue("activity_hr_zone_0_s", 90000) {
		t.Error("the range of a derived key is not applied")
	}
	if MeasurementKind(map[string]float64{"sleep_hr_min_bpm": 48}) != KindOther {
		t.Error("a derived value must not make a measurement a scale one")
	}
}

func TestAfibLabelNamesTheCodesOfTheAfibKeysOnly(t *testing.T) {
	for _, c := range []struct {
		key  string
		v    float64
		want string
	}{
		{"afib_result", 0, "Negative"}, {"afib_ppg_result", 1, "Positive"}, {"ecg_afib_class", 2, "Inconclusive"},
		{"afib_result", 7, "7"}, {"qrs_interval", 1, "1"}, {"ecg_afib_class", 0.5, "0.5"},
	} {
		if got := AfibLabel(c.key, c.v); got != c.want {
			t.Errorf("AfibLabel(%q, %v) = %q, want %q", c.key, c.v, got, c.want)
		}
	}
}

func TestTheImpedanceTypesOfAYOWScaleRoundTripBetweenCodeAndKey(t *testing.T) {
	for code, key := range map[int]string{
		177: "impedance_50k_ohm", 178: "impedance_250k_ohm", 189: "impedance_6k_ohm",
		201: "phase_6k_mrad", 202: "phase_50k_mrad", 203: "phase_250k_mrad", 207: "bodycomp_status",
	} {
		if got, ok := MeasureKey(code, nil); !ok || got != key {
			t.Errorf("MeasureKey(%d) = %q, %v, want %q", code, got, ok, key)
		}
		if mt, ok := MeasureTypeByCode(code); !ok || mt.Key != key || mt.Code != code {
			t.Errorf("MeasureTypeByCode(%d) = %+v, %v", code, mt, ok)
		}
		if lo, hi, ok := MeasureRange(key); !ok || lo >= hi {
			t.Errorf("MeasureRange(%q) = %v %v %v", key, lo, hi, ok)
		}
		if !ValidMeasureValue(key, 1) {
			t.Errorf("%q refuses 1", key)
		}
	}
	// Impedance alone is no weigh-in.
	if k := MeasurementKind(map[string]float64{"impedance_50k_ohm": 500}); k != KindOther {
		t.Errorf("kind %q", k)
	}
	if MeasureUnit("phase_50k_mrad") != "mrad" || MeasureUnit("impedance_6k_ohm") != "Ω" {
		t.Error("units")
	}
}
