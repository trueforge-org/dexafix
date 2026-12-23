package bodybackend

import (
	"context"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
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

// A backup names its groups with the device number 0, an upload with the scale's own, so the same
// weigh-in has two external ids.
func TestAnImportSkipsAWeighInTheScaleAlreadyUploaded(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	p := bodyapi.EstimateParams{}
	at := rcTs("2026-03-01T07:00")
	group := func(id string, at time.Time, key string, v float64) models.Measurement {
		return models.Measurement{MeasuredAt: at, Source: models.SourceYOW, Method: models.MethodScale, ExternalID: id, Values: map[string]float64{key: v}}
	}
	reading := func(id string, at time.Time) models.ScaleReading {
		return models.ScaleReading{MeasuredAt: at, Source: models.SourceYOW, Method: models.MethodScale, ExternalID: &id, WeightKg: rcFl(80)}
	}
	weight, _ := models.MeasureKey(1, nil)
	pulse, _ := models.MeasureKey(11, nil)

	live := bodyapi.ReconcileRequest{Source: models.SourceYOW,
		Fetched:      []models.ScaleReading{reading("v1:7:1:w", at)},
		Measurements: []models.Measurement{group("v1:7:1:w", at, weight, 80)}}
	if _, err := r.svc.reconcile(ctx, r.users[0].ID, p, live, time.Time{}); err != nil {
		t.Fatal(err)
	}
	later := at.Add(time.Hour)
	backup := bodyapi.ReconcileRequest{Source: models.SourceYOW, InsertOnly: true,
		Fetched: []models.ScaleReading{reading("v1:0:1:w", at), reading("v1:0:2:w", later)},
		Measurements: []models.Measurement{
			group("v1:0:1:w", at, weight, 80),
			group("v1:0:1:m11", at, pulse, 60), // another group of the same time, which was not uploaded
			group("v1:0:2:w", later, weight, 80),
		}}
	res, err := r.svc.reconcile(ctx, r.users[0].ID, p, backup, time.Time{})
	if err != nil || res.Imported != 1 || res.Unchanged != 1 || res.MeasurementsImported != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	readings, err := r.svc.store.ScaleReadingsForReconcile(ctx, r.users[0].ID, store.ListFilter{Since: at.Add(-time.Hour), Until: later.Add(time.Hour)}, models.SourceYOW, nil)
	if err != nil || len(readings) != 2 {
		t.Fatalf("each weigh-in is stored once: %+v %v", readings, err)
	}
}
