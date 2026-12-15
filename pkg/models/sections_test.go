package models

import "testing"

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

func TestHasAnyKey(t *testing.T) {
	v := map[string]float64{"a": 1, "b": 2}
	if !HasAnyKey(v, []string{"x", "b"}) {
		t.Error("b is there")
	}
	if HasAnyKey(v, []string{"x", "y"}) || HasAnyKey(nil, []string{"a"}) || HasAnyKey(v, nil) {
		t.Error("nothing matches")
	}
}
