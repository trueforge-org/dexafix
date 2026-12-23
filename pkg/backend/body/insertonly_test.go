package bodybackend

import (
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
)

func TestKeepStoredProtectsWhatIsStored(t *testing.T) {
	three, four := 3, 4
	ext := func(id string, fm *int, w float64) models.ScaleReading {
		r := rcFetch(id, "2026-03-01T07:00", w)
		if fm != nil {
			r.Meta = &models.ValueMeta{FM: fm}
		}
		return r
	}
	stored := []models.ScaleReading{ext("a", &three, 70), ext("b", &three, 70), rcStored(1, "", "2026-03-01T06:00", 1)}

	got := keepStored(stored, []models.ScaleReading{ext("a", &four, 90), ext("new", nil, 80)}, rcSource, true)
	if *got[0].WeightKg != 70 || *got[0].Meta.FM != 3 || *got[1].WeightKg != 80 {
		t.Errorf("insert only: %+v", got)
	}
	noMeta := ext("a", nil, 71)
	noFM := ext("b", nil, 71)
	noFM.Meta = &models.ValueMeta{}
	got = keepStored(stored, []models.ScaleReading{noMeta, noFM, ext("a", &four, 71)}, rcSource, false)
	if *got[0].Meta.FM != 3 || *got[1].Meta.FM != 3 || *got[2].Meta.FM != 4 || *got[0].WeightKg != 71 {
		t.Errorf("a stored fm stays unless another is named: %+v", got)
	}
}

func TestKeepFMPutsTheStoredFMBackOnEachValue(t *testing.T) {
	three, four := 3, 4
	old := models.Measurement{Meta: map[string]models.ValueMeta{"a": {FM: &three}, "b": {FM: &three}, "gone": {FM: &three}, "c": {}}}
	f := keepFM(old, models.Measurement{Values: map[string]float64{"a": 1, "b": 2, "c": 3}, Meta: map[string]models.ValueMeta{"b": {FM: &four}}})
	if *f.Meta["a"].FM != 3 || *f.Meta["b"].FM != 4 || len(f.Meta) != 2 {
		t.Errorf("%+v", f.Meta)
	}
	f = keepFM(old, models.Measurement{Values: map[string]float64{"a": 1}})
	if *f.Meta["a"].FM != 3 {
		t.Errorf("%+v", f.Meta)
	}
}
