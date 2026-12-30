package models

import "testing"

func TestImpedanceKeysNameTheSegmentOnlyWhenAsked(t *testing.T) {
	pos := func(n int) *int { return &n }
	for _, c := range []struct {
		code  int
		pos   *int
		plain string
		seg   string
	}{
		{177, pos(3), "impedance_50k_ohm", "impedance_50k_left_arm_ohm"},
		{189, pos(6), "impedance_6k_ohm", "impedance_6k_between_legs_ohm"},
		{203, pos(10), "phase_250k_mrad", "phase_250k_left_leg_mrad"},
		{176, pos(11), "impedance_type176_ohm", "impedance_type176_right_leg_ohm"},
		{177, nil, "impedance_50k_ohm", "impedance_50k_ohm"},
		{177, pos(7), "impedance_50k_ohm", "impedance_50k_ohm_p7"},
		{177, pos(15), "impedance_50k_ohm", "impedance_50k_ohm_p15"},
		{203, pos(7), "phase_250k_mrad", "phase_250k_mrad_p7"},
		{203, pos(15), "phase_250k_mrad", "phase_250k_mrad_p15"},
		{174, pos(12), "fat_mass_trunk_kg", "fat_mass_trunk_kg"},
		{1, pos(3), "weight_kg", "weight_kg"},
	} {
		if got, ok := MeasureKey(c.code, c.pos); !ok || got != c.plain {
			t.Errorf("MeasureKey(%d): %s, want %s", c.code, got, c.plain)
		}
		if got, ok := SegmentMeasureKey(c.code, c.pos); !ok || got != c.seg {
			t.Errorf("SegmentMeasureKey(%d): %s, want %s", c.code, got, c.seg)
		}
		if !ValidMeasureValue(c.seg, 1) {
			t.Errorf("%s has no range", c.seg)
		}
	}
	key := "impedance_50k_left_arm_ohm"
	if MeasureUnit(key) != "Ω" || MeasureLabel(key) != "Impedance at 50 kHz · left arm" {
		t.Errorf("%q %q", MeasureUnit(key), MeasureLabel(key))
	}
	if _, renamed := CanonicalMeasureKey(key); renamed {
		t.Error("a segment key is renamed")
	}
}

func TestUnnamedImpedancePositionsHaveTheirOwnRangeUnitAndLabel(t *testing.T) {
	for _, tc := range []struct {
		key, unit, label string
		lo, hi           float64
	}{
		{"impedance_50k_ohm_p7", "Ω", "Impedance at 50 kHz · position 7", 0, 1e5},
		{"impedance_50k_ohm_p15", "Ω", "Impedance at 50 kHz · position 15", 0, 1e5},
		{"phase_250k_mrad_p7", "mrad", "Phase at 250 kHz · position 7", -1e4, 1e4},
		{"phase_250k_mrad_p15", "mrad", "Phase at 250 kHz · position 15", -1e4, 1e4},
	} {
		t.Run(tc.key, func(t *testing.T) {
			lo, hi, ok := MeasureRange(tc.key)
			if !ok || lo != tc.lo || hi != tc.hi || MeasureUnit(tc.key) != tc.unit || MeasureLabel(tc.key) != tc.label {
				t.Errorf("%q: range %v %v %v, unit %q, label %q", tc.key, lo, hi, ok, MeasureUnit(tc.key), MeasureLabel(tc.key))
			}
			if _, renamed := CanonicalMeasureKey(tc.key); renamed {
				t.Errorf("%q is renamed", tc.key)
			}
		})
	}
	for _, key := range []string{"impedance_50k_ohm_p3", "impedance_50k_ohm_p07", "phase_250k_mrad_px", "weight_kg_p15"} {
		if _, _, ok := MeasureRange(key); ok || MeasureUnit(key) != "" || MeasureLabel(key) != key {
			t.Errorf("%q unexpectedly accepted", key)
		}
	}
	if got, ok := CanonicalMeasureKey("withings_type_177_p7"); !ok || got != "impedance_50k_ohm" {
		t.Errorf("canonical cloud key = %q, %v", got, ok)
	}
}
