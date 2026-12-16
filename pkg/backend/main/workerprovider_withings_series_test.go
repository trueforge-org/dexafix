package mainbackend

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

func TestAWithingsResultWithSeriesIsCheckedAndStoredForTheJobsUserOnly(t *testing.T) {
	f := newWorkerFixture(t)
	ctx := context.Background()
	at := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Second)
	series := func(mod func(*models.Series)) string {
		x := models.Series{Source: "withings", Kind: models.SeriesECG, ExternalID: "e1", MeasuredAt: at, SamplingHz: 500, Samples: []float64{1, 2, 3}, UserID: 99, ID: 77}
		if mod != nil {
			mod(&x)
		}
		b, _ := json.Marshal(map[string]any{"series": []models.Series{x}})
		return string(b)
	}
	apply := func(result string) error {
		_, err := applyWithingsImport(ctx, f.b, models.Job{UserID: f.user.ID, Kind: kindWithingsImport}, json.RawMessage(result))
		return err
	}
	for name, bad := range map[string]string{
		"a source that is not Withings": series(func(x *models.Series) { x.Source = "other" }),
		"no external id":                series(func(x *models.Series) { x.ExternalID = "" }),
		"a kind that is none":           series(func(x *models.Series) { x.Kind = "video" }),
		"no time":                       series(func(x *models.Series) { x.MeasuredAt = time.Time{} }),
		"a time far ahead":              series(func(x *models.Series) { x.MeasuredAt = time.Now().Add(30 * 24 * time.Hour) }),
		"a time before 1900":            series(func(x *models.Series) { x.MeasuredAt = time.Date(1850, 1, 1, 0, 0, 0, 0, time.UTC) }),
		"a family that is none":         `{"families":["nope"]}`,
		"too many series":               `{"series":[` + strings.Repeat(`{},`, maxImportSeries) + `{}]}`,
	} {
		if err := apply(bad); err != errBadResult {
			t.Errorf("%s: %v, want a bad result", name, err)
		}
	}
	if err := apply(`{"families":["ecg","meas"]}`); err != nil {
		t.Errorf("known families: %v", err)
	}
	// A signal longer than the body service takes is refused by it, and the job fails.
	if err := apply(series(func(x *models.Series) { x.Samples = make([]float64, 400000) })); err == nil || err == errBadResult {
		t.Errorf("an oversized signal: %v", err)
	}
	if err := apply(series(nil)); err != nil {
		t.Fatalf("a good recording: %v", err)
	}
	mine, _, err := f.st.ListSeriesPage(ctx, f.user.ID, models.SeriesECG, store.ListFilter{})
	if err != nil || len(mine) != 1 || mine[0].UserID != f.user.ID || mine[0].ID == 77 {
		t.Fatalf("stored for the job's user: %+v %v", mine, err)
	}
	if other, _, _ := f.st.ListSeriesPage(ctx, 99, models.SeriesECG, store.ListFilter{}); len(other) != 0 {
		t.Error("a worker chose whose recording this is")
	}
}

func TestTheWithingsImportLeaseNamesTheSignalsAlreadyHeld(t *testing.T) {
	f := newWorkerFixture(t)
	ctx := context.Background()
	setWithingsApp(t, f.st)
	if err := f.st.PutIntegration(ctx, f.user.ID, providerWithings, []byte(`{"access_token":"a"}`)); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-time.Hour)
	if _, err := f.st.UpsertSeries(ctx, f.user.ID, []models.Series{{Source: "withings", Kind: models.SeriesECG, ExternalID: "known-1", MeasuredAt: at, SamplingHz: 500, Samples: []float64{1, 2}}}); err != nil {
		t.Fatal(err)
	}
	job := models.Job{UserID: f.user.ID, Kind: kindWithingsImport}
	got, err := leaseWithingsImport(ctx, f.b, job)
	p, ok := got.(workerapi.ImportPayload)
	if err != nil || !ok || fmt.Sprint(p.KnownSeries) != "[known-1]" {
		t.Fatalf("lease: %+v %v", got, err)
	}
	// When the body service cannot say, the worker fetches the signals again.
	f.b.body = bodyService{c: bodyDown(t)}
	got, err = leaseWithingsImport(ctx, f.b, job)
	if p, ok = got.(workerapi.ImportPayload); err != nil || !ok || len(p.KnownSeries) != 0 {
		t.Fatalf("lease without the body service: %+v %v", got, err)
	}
}

func TestTheWithingsImportLeaseFailsWhenTheBodyServiceRefusesTheQuestion(t *testing.T) {
	f := newWorkerFixture(t)
	ctx := context.Background()
	setWithingsApp(t, f.st)
	if err := f.st.PutIntegration(ctx, f.user.ID, providerWithings, []byte(`{"access_token":"a"}`)); err != nil {
		t.Fatal(err)
	}
	f.b.body = bodyService{c: bodyAnswering(t, 400, bodyapi.CodeInvalid)}
	if _, err := leaseWithingsImport(ctx, f.b, models.Job{UserID: f.user.ID, Kind: kindWithingsImport}); err == nil {
		t.Fatal("a lease although the body service failed")
	}
}

func TestAWithingsConnectionIsSaidToLackTheActivityPermissionOnlyWhenItsScopeIsKnown(t *testing.T) {
	f := newWorkerFixture(t)
	ctx := context.Background()
	if f.b.withingsLacksActivity(ctx, f.user.ID) {
		t.Error("no connection lacks the permission")
	}
	for name, tc := range map[string]struct {
		data string
		want bool
	}{
		"not JSON":                       {`not json`, false},
		"a scope that is not known yet":  {`{"access_token":"a"}`, false},
		"with the permission":            {`{"scope":"user.info,user.metrics,user.activity"}`, false},
		"with the permission, by spaces": {`{"scope":"user.metrics user.activity"}`, false},
		"without the permission":         {`{"scope":"user.info,user.metrics"}`, true},
	} {
		if err := f.st.PutIntegration(ctx, f.user.ID, providerWithings, []byte(tc.data)); err != nil {
			t.Fatal(err)
		}
		if got := f.b.withingsLacksActivity(ctx, f.user.ID); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
