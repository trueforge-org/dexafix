package models

import (
	"reflect"
	"testing"
)

func TestADeviceIsShownByModelAndNumberWithoutTrustingTheNumberAlone(t *testing.T) {
	thirteen := 13
	for _, tc := range []struct {
		name    string
		model   string
		modelID *int
		want    string
	}{
		{"nothing is known", "", nil, "unknown device"},
		{"only the name", "Body Scan", nil, "Body Scan"},
		{"only the number", "", &thirteen, "model 13"},
		{"both", "Body+", &thirteen, "Body+ (13)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := DeviceName(tc.model, tc.modelID); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if got := (DeviceRef{Model: tc.model, ModelID: tc.modelID}).Name(); got != tc.want {
				t.Fatalf("DeviceRef: got %q, want %q", got, tc.want)
			}
			if got := (DeviceVersions{Model: tc.model, ModelID: tc.modelID}).Name(); got != tc.want {
				t.Fatalf("DeviceVersions: got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAlgorithmVersionsAreReadPerFamilyFromTheFirstKeyThatHasOne(t *testing.T) {
	v := func(n int64) ValueMeta { return ValueMeta{Algo: &n} }
	one, two := int64(1<<24|3<<16|1<<8), int64(2<<24)
	heart := int64(1<<24 | 6<<16 | 3<<8)
	for _, tc := range []struct {
		name string
		meta map[string]ValueMeta
		want map[string]string
	}{
		{"no metadata", nil, nil},
		{"a key without a version is skipped", map[string]ValueMeta{"fat_free_mass_kg": {}, "weight_kg": v(0)}, nil},
		{"the fat-free mass wins over the weight in one family", map[string]ValueMeta{"fat_free_mass_kg": v(one), "weight_kg": v(two)},
			map[string]string{FamilyBodyComposition: "1.3.1.0"}},
		{"the weight is used when the fat-free mass has none", map[string]ValueMeta{"fat_free_mass_kg": {}, "weight_kg": v(two)},
			map[string]string{FamilyBodyComposition: "2.0.0.0"}},
		{"every family is reported", map[string]ValueMeta{"weight_kg": v(one), "afib_result": v(heart), "vo2_max_ml_min_kg": v(two)},
			map[string]string{FamilyBodyComposition: "1.3.1.0", FamilyHeartRate: "1.6.3.0", FamilyVO2Max: "2.0.0.0"}},
		{"the first heart rate key wins", map[string]ValueMeta{"heart_pulse_bpm": v(heart), "afib_result": v(two)},
			map[string]string{FamilyHeartRate: "1.6.3.0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := AlgoVersions(Measurement{Meta: tc.meta}); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
