package bodybackend

import (
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
)

func TestTheScaleVariantComesFromTheFatFreeMassOrElseTheWeight(t *testing.T) {
	v1, v2 := algo(13, 3, 1, 0), algo(1, 2, 3, 4)
	for _, tc := range []struct {
		name       string
		m          models.Measurement
		wantDevice string
		wantAlgo   string
		wantFM     *int
	}{
		{"no device and no metadata", models.Measurement{}, "", "", nil},
		{"the device is named with its model number", models.Measurement{Device: &models.DeviceRef{Model: "Body+", ModelID: ip(13)}}, "Body+ (13)", "", nil},
		{"the fat-free mass is used", models.Measurement{Meta: map[string]models.ValueMeta{
			"fat_free_mass_kg": {Algo: v1}, "weight_kg": {Algo: v2}}}, "", "13.3.1.0", nil},
		{"only its flag is enough to be used", models.Measurement{Meta: map[string]models.ValueMeta{
			"fat_free_mass_kg": {FM: ip(3)}, "weight_kg": {Algo: v2}}}, "", "", ip(3)},
		{"the weight is used when the fat-free mass says nothing", models.Measurement{Meta: map[string]models.ValueMeta{
			"fat_free_mass_kg": {}, "weight_kg": {Algo: v2, FM: ip(131)}}}, "", "1.2.3.4", ip(131)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, a, fm := scaleVariant(tc.m)
			if d != tc.wantDevice || a != tc.wantAlgo || (fm == nil) != (tc.wantFM == nil) || (fm != nil && *fm != *tc.wantFM) {
				t.Fatalf("got %q %q %v", d, a, fm)
			}
		})
	}
}
