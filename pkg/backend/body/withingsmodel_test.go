package bodybackend

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
)

// withingsGroup is a Withings measurement of one weigh-in; TBW and FFM follow a made-up formula.
func withingsGroup(id string, at time.Time, method, source string, weight, tbw float64) models.Measurement {
	ffm := 2 + 1.2*tbw + 0.1*weight
	return models.Measurement{
		MeasuredAt: at, Source: source, Method: method, Kind: models.KindScale, ExternalID: id,
		Values: map[string]float64{
			"weight_kg": weight, "hydration_kg": tbw, "fat_free_mass_kg": ffm, "fat_mass_kg": weight - ffm,
			"bone_mass_kg": 0.05 * ffm, "muscle_mass_kg": 0.95 * ffm, "extracellular_water_kg": 0.38 * tbw,
		},
	}
}

func seedWithings(t *testing.T, r *rig, user int64, n int, weight float64) {
	t.Helper()
	var ms []models.Measurement
	for i := 0; i < n; i++ {
		w := weight + float64(i%9)*0.3
		ms = append(ms, withingsGroup(fmt.Sprintf("g%d", i), day(i%300), models.MethodDevice, "withings", w, 0.6*w+float64(i%5)*0.2))
	}
	if _, err := r.svc.store.UpsertMeasurements(context.Background(), user, ms); err != nil {
		t.Fatal(err)
	}
}

func TestTheWithingsModelUsesOnlyReadingsAWithingsDeviceTookAndKeepsOwnRowsApart(t *testing.T) {
	r := newRig(t)
	for i := 0; i < 3; i++ {
		seedWithings(t, r, r.users[i].ID, 40, 60+10*float64(i))
	}
	// What must not count: a manual entry, another source, a reading without water.
	odd := []models.Measurement{
		withingsGroup("manual", day(1), models.MethodManualEntry, "withings", 70, 42),
		withingsGroup("other", day(2), models.MethodDevice, "other-scale", 70, 42),
		withingsGroup("dry", day(3), models.MethodDevice, "withings", 70, 0),
	}
	if _, err := r.svc.store.UpsertMeasurements(context.Background(), r.users[0].ID, odd); err != nil {
		t.Fatal(err)
	}
	born := time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC)
	got, err := r.client.WithingsModel(context.Background(), bodyapi.WithingsModelRequest{MinUsers: 3, Users: []bodyapi.WithingsModelUser{
		{ID: r.users[0].ID, HeightCm: fl(180), BirthDate: &born, Sex: models.SexMale, OwnRows: true},
		{ID: r.users[1].ID, Sex: models.SexMale},
		{ID: r.users[2].ID, Sex: models.SexFemale},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Aggregate.Readings != 120 || got.Aggregate.Users != 3 || got.Aggregate.Suppressed || got.Aggregate.Overall == nil {
		t.Fatalf("aggregate: %+v", got.Aggregate)
	}
	if len(got.Own) != 1 || got.Own[0].User != r.users[0].ID || got.Own[0].Model.Readings != 40 || got.Own[0].Model.Suppressed {
		t.Fatalf("own: %+v", got.Own)
	}
	// The height and the age reached the fit: with one user they are constant, so the fit drops them,
	// but with three users of different heights the aggregate keeps one of them as a term.
	if len(got.Aggregate.Months) == 0 || got.Aggregate.Months[0].Fit == nil {
		t.Fatalf("months: %+v", got.Aggregate.Months)
	}
}

func TestTheWithingsModelReadsEveryPageOfAUsersReadings(t *testing.T) {
	r := newRig(t)
	seedWithings(t, r, r.users[0].ID, withingsPage+150, 70)
	got, err := r.client.WithingsModel(context.Background(), bodyapi.WithingsModelRequest{MinUsers: 1, Users: []bodyapi.WithingsModelUser{{ID: r.users[0].ID}}})
	if err != nil || got.Aggregate.Readings != withingsPage+150 || got.Own == nil || len(got.Own) != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestAgeOnADayCountsYearsAndKnowsWhenItDoesNotKnow(t *testing.T) {
	born := time.Date(1990, 6, 1, 0, 0, 0, 0, time.UTC)
	if a := ageOn(&born, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)); a < 35.99 || a > 36.01 {
		t.Fatalf("age %v", a)
	}
	if ageOn(nil, day(0)) != 0 || ageOn(&born, born.AddDate(-1, 0, 0)) != 0 {
		t.Fatal("an unknown or later birth date gives no age")
	}
}

func TestTheWithingsModelIsForTheAdminScopeAndSubjectZeroOnly(t *testing.T) {
	r := newRig(t)
	hdr := func(subject int64, scope bodyapi.Scope) map[string]string {
		return map[string]string{bodyapi.HeaderSecret: testSecret, bodyapi.HeaderToken: r.token(subject, scope)}
	}
	for name, tc := range map[string]struct {
		header map[string]string
		want   int
	}{
		"a user's admin token": {hdr(r.users[0].ID, bodyapi.ScopeAdmin), 403},
		"a read token":         {hdr(0, bodyapi.ScopeRead), 403},
		"a write token":        {hdr(0, bodyapi.ScopeWrite), 403},
		"no secret":            {map[string]string{bodyapi.HeaderToken: r.token(0, bodyapi.ScopeAdmin)}, 401},
		"an admin token for 0": {hdr(0, bodyapi.ScopeAdmin), 200},
	} {
		if resp := r.do(t, "POST", "/withings-model", tc.header, `{"users":[],"min_users":3}`); resp.StatusCode != tc.want {
			t.Errorf("%s: status %d, want %d", name, resp.StatusCode, tc.want)
		}
	}
}

func TestAWithingsModelRequestThatMakesNoSenseIsRefused(t *testing.T) {
	r := newRig(t)
	h := map[string]string{bodyapi.HeaderSecret: testSecret, bodyapi.HeaderToken: r.token(0, bodyapi.ScopeAdmin)}
	tooMany := `{"min_users":3,"users":[` + strings.Repeat(`{"id":1},`, maxModelUsers) + `{"id":1}]}`
	for name, body := range map[string]string{
		"not JSON":            "x",
		"no minimum":          `{"users":[]}`,
		"a negative minimum":  `{"users":[],"min_users":-1}`,
		"more users than fit": tooMany,
	} {
		if resp := r.do(t, "POST", "/withings-model", h, body); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status %d", name, resp.StatusCode)
		}
	}
}

func TestAWithingsModelThatCannotReadTheReadingsFailsWithoutLeakingWhy(t *testing.T) {
	r, fs := newFaultRig(t)
	fs.failWith("ListMeasurementsPage", errors.New("disk on fire"))
	_, err := r.client.WithingsModel(context.Background(), bodyapi.WithingsModelRequest{MinUsers: 1, Users: []bodyapi.WithingsModelUser{{ID: r.users[0].ID}}})
	var be *bodyapi.Error
	if !errors.As(err, &be) || be.Status != http.StatusInternalServerError || strings.Contains(err.Error(), "disk") {
		t.Fatalf("got %v", err)
	}
}

func TestAWithingsModelWaitsForAnEstimateSlotAndGivesUpWhenTheCallEnds(t *testing.T) {
	r := newRig(t)
	for range cap(r.svc.estimateSlots) {
		r.svc.estimateSlots <- struct{}{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest("POST", bodyapi.Prefix+"/withings-model", strings.NewReader(`{"users":[],"min_users":3}`)).WithContext(ctx)
	req.Header.Set(bodyapi.HeaderSecret, testSecret)
	req.Header.Set(bodyapi.HeaderToken, r.token(0, bodyapi.ScopeAdmin))
	rec := httptest.NewRecorder()
	r.svc.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "the body service is busy") {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
}
