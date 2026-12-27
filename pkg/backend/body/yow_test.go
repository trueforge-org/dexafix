package bodybackend

import (
	"context"
	"reflect"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
)

func TestTheWithingsModelAndTheVersionGuessAcceptAYOWReading(t *testing.T) {
	r := newRig(t)
	var ms []models.Measurement
	for i := 0; i < 12; i++ {
		w := 70 + float64(i%4)*0.3
		ms = append(ms, withingsGroup("y"+string(rune('a'+i)), day(i), models.MethodDevice, models.SourceYOW, w, 0.6*w))
	}
	if _, err := r.svc.store.UpsertMeasurements(context.Background(), r.users[0].ID, ms); err != nil {
		t.Fatal(err)
	}
	got, err := r.client.WithingsModel(context.Background(), bodyapi.WithingsModelRequest{Users: []bodyapi.WithingsModelUser{{ID: r.users[0].ID}}})
	if err != nil || len(got.Users) != 1 || got.Users[0].Model.Readings != 12 {
		t.Fatalf("got %+v, %v", got, err)
	}
	dev := &models.DeviceRef{ID: "yow-1", Model: "Body Scan", ModelID: ip(16)}
	if runs := deviceRuns([]models.Measurement{weighIn(hours(0), dev, algo(13, 3, 1, 0), nil)}); len(runs) != 1 {
		t.Fatalf("a Withings reading gives one run: %+v", runs)
	}
	y := weighIn(hours(0), dev, algo(13, 3, 1, 0), nil)
	y.Source = models.SourceYOW
	if runs := deviceRuns([]models.Measurement{y}); len(runs) != 1 || runs["yow-1"] == nil {
		t.Fatalf("a YOW reading gives one run: %+v", runs)
	}
}

func TestTheSameReadingsGiveTheSameEstimatesWhateverTheSource(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	for i, source := range []string{"withings", models.SourceYOW} {
		sub := r.sub(i)
		scan := models.DexaScan{MeasuredAt: day(0), WeightKg: fl(80), FatRatioPct: fl(20), FatMassKg: fl(16), FatFreeMassKg: fl(64), LeanMassKg: fl(60)}
		if err := r.client.CreateScan(ctx, sub, &scan); err != nil {
			t.Fatal(err)
		}
		var rs []models.ScaleReading
		for d := 0; d < 12; d++ {
			rs = append(rs, models.ScaleReading{MeasuredAt: day(d), WeightKg: fl(80 + float64(d%4)), FatRatioPct: fl(21), Source: source, ExternalID: extID(d)})
		}
		if _, err := r.client.UpsertReadings(ctx, sub, rs); err != nil {
			t.Fatal(err)
		}
	}
	a, err := r.client.Estimates(ctx, r.sub(0), "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.client.Estimates(ctx, r.sub(1), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Result.Days) == 0 || !reflect.DeepEqual(a.Result.Days, b.Result.Days) {
		t.Fatalf("estimates differ:\n%+v\n%+v", a.Result.Days, b.Result.Days)
	}
}

func extID(d int) *string { s := "x" + string(rune('a'+d)); return &s }
