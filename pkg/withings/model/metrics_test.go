package devicemodel

import "testing"

func TestMeasureTypeTable(t *testing.T) {
	seen := map[int]bool{}
	keys := map[string]bool{}
	for _, mt := range MeasureTypes() {
		if seen[mt.Code] || keys[mt.Key] || mt.Key == "" {
			t.Errorf("duplicate or empty entry %+v", mt)
		}
		seen[mt.Code], keys[mt.Key] = true, true
	}
	if len(seen) != 20 {
		t.Errorf("%d types", len(seen))
	}
	mt, ok := MeasureTypeByCode(189)
	if !ok || mt.Key != "impedance_6k_ohm" || mt.YOWKey != "" {
		t.Errorf("%+v %v", mt, ok)
	}
	if _, ok := MeasureTypeByCode(9999); ok {
		t.Error("unknown type found")
	}
	table := MeasureTypes()
	table[0].Key = "x"
	if MeasureTypes()[0].Key != "weight_kg" {
		t.Error("MeasureTypes shares memory")
	}
}

func TestMetricValue(t *testing.T) {
	for _, c := range []struct {
		v    int64
		u    int
		want float64
	}{{73250, -3, 73.25}, {1850, -2, 18.5}, {72, 0, 72}, {-5, -1, -0.5}, {1, 12, 1e12}, {3, -12, 3e-12}} {
		got, err := MetricValue(c.v, c.u)
		if err != nil || got != c.want {
			t.Errorf("%d e%d: %v %v", c.v, c.u, got, err)
		}
	}
	for _, c := range []struct {
		v int64
		u int
	}{{1, 13}, {1, -13}, {1 << 53, 0}, {-(1 << 53), 0}} {
		if _, err := MetricValue(c.v, c.u); err == nil {
			t.Errorf("%d e%d accepted", c.v, c.u)
		}
	}
	if got, err := MetricValue(1<<53-1, 0); err != nil || got != 9007199254740991 {
		t.Errorf("%v %v", got, err)
	}
}

func TestHasValue(t *testing.T) {
	if HasValue(155, 0) || !HasValue(155, 40) || !HasValue(1, 0) || !HasValue(9999, 0) {
		t.Error("HasValue")
	}
}
