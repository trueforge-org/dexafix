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
		{177, pos(7), "impedance_50k_ohm", "impedance_50k_ohm"}, // a position without a name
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
