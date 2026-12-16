package bodybackend

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
)

func TestPointsAreTheValuesOfSomeKeysOldestFirstForOneUser(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	m := func(id string, d int, vals map[string]float64) models.Measurement { return meas(id, d, vals) }
	if _, err := r.client.Reconcile(ctx, r.sub(0), bodyapi.ReconcileRequest{Source: "demo", Measurements: []models.Measurement{
		m("a", 0, map[string]float64{"heart_pulse_bpm": 60, "systolic_bp_mmhg": 120, "diastolic_bp_mmhg": 80}),
		m("b", 1, map[string]float64{"heart_pulse_bpm": 61, "systolic_bp_mmhg": 121, "diastolic_bp_mmhg": 81}),
		m("c", 2, map[string]float64{"body_temperature_c": 36.6}),
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.client.Reconcile(ctx, r.sub(1), bodyapi.ReconcileRequest{Source: "demo", Measurements: []models.Measurement{m("a", 0, map[string]float64{"heart_pulse_bpm": 99})}}); err != nil {
		t.Fatal(err)
	}
	pts, err := r.client.Points(ctx, r.sub(0), []string{"heart_pulse_bpm", "body_temperature_c"}, time.Time{})
	if err != nil || len(pts) != 3 || pts[0].V != 60 || pts[1].V != 61 || pts[2].Key != "body_temperature_c" || !pts[0].T.Before(pts[1].T) {
		t.Fatalf("points: %+v, %v", pts, err)
	}
	if pts, err := r.client.Points(ctx, r.sub(0), []string{"heart_pulse_bpm"}, day(1)); err != nil || len(pts) != 1 || pts[0].V != 61 {
		t.Fatalf("since: %+v, %v", pts, err)
	}
	if pts, err := r.client.Points(ctx, r.sub(2), []string{"heart_pulse_bpm"}, time.Time{}); err != nil || pts == nil || len(pts) != 0 {
		t.Fatalf("nothing: %#v, %v", pts, err)
	}
}

func TestPointsAreCappedAtTheNewestAndRefuseBadParameters(t *testing.T) {
	r, fs := newFaultRig(t)
	ctx := context.Background()
	const total = bodyapi.MaxPoints + 600
	ms := make([]models.Measurement, 0, total)
	for i := range total {
		ms = append(ms, models.Measurement{MeasuredAt: day(0).Add(time.Duration(i) * time.Minute), Source: "demo", ExternalID: "m" + itoa(int64(i)),
			Method: models.MethodDevice, Kind: models.KindOther, Values: map[string]float64{"heart_pulse_bpm": float64(i % 200)}})
	}
	if _, err := fs.BodyStore.UpsertMeasurements(ctx, r.users[0].ID, ms); err != nil {
		t.Fatal(err)
	}
	pts, err := r.client.Points(ctx, bodyapi.Subject{ID: r.users[0].ID, Params: bodyapi.EstimateParams{Timezone: "UTC"}}, []string{"heart_pulse_bpm", "systolic_bp_mmhg"}, time.Time{})
	if err != nil || len(pts) != bodyapi.MaxPoints {
		t.Fatalf("got %d points, %v", len(pts), err)
	}
	if first, last := pts[0].T, pts[len(pts)-1].T; !last.Equal(day(0).Add((total-1)*time.Minute)) || !first.Equal(day(0).Add(600*time.Minute)) {
		t.Errorf("the newest were not kept: %v .. %v", first, last)
	}
	for name, path := range map[string]string{
		"no keys":        "/measurements/points",
		"an unknown key": "/measurements/points?keys=nope",
		"too many keys":  "/measurements/points?keys=" + strings.Repeat("weight_kg,", 70) + "weight_kg",
		"a bad since":    "/measurements/points?keys=weight_kg&since=yesterday",
		"a bad limit":    "/measurements/points?keys=weight_kg&limit=x",
		"a bad before":   "/measurements/points?keys=weight_kg&before=x",
	} {
		if a := r.send(t, "GET", path, bodyapi.ScopeRead, true, ""); a.status != 400 || a.code != bodyapi.CodeInvalid {
			t.Errorf("%s: %+v", name, a)
		}
	}
}

func TestPointsWaitForASlotAndGiveUpWhenTheRequestEnds(t *testing.T) {
	r, fs := newFaultRig(t)
	fs.fixedVersion = true
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for range cap(r.svc.bulkSlots) {
		r.svc.bulkSlots <- struct{}{}
	}
	req := httptest.NewRequest("GET", bodyapi.Prefix+"/users/"+itoa(r.users[0].ID)+"/measurements/points?keys=weight_kg", nil).WithContext(cancelled)
	req.Header.Set(bodyapi.HeaderSecret, testSecret)
	req.Header.Set(bodyapi.HeaderToken, r.token(r.users[0].ID, bodyapi.ScopeRead))
	rec := httptest.NewRecorder()
	r.svc.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "busy") {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
}

func TestADayImportRemovesOnlyTheFamiliesItFetched(t *testing.T) {
	ctx := context.Background()
	stored := func(id string) models.Measurement {
		return models.Measurement{MeasuredAt: day(0), Source: "demo", ExternalID: id, Method: models.MethodDevice, Kind: models.KindOther,
			Values: map[string]float64{"pulse_wave_velocity_m_s": 7}}
	}
	ids := []string{"plain", "ecg:1", "activity:1", "sleep:1"}
	for name, tc := range map[string]struct {
		families []string
		want     []string // what is left
	}{
		"no families: only the meas family": {nil, []string{"ecg:1", "activity:1", "sleep:1"}},
		"ecg listed":                        {[]string{models.FamilyECG}, []string{"plain", "activity:1", "sleep:1"}},
		"meas and sleep listed":             {[]string{models.FamilyMeas, models.FamilySleep}, []string{"ecg:1", "activity:1"}},
		"every family listed":               {[]string{"meas", "ecg", "activity", "sleep"}, nil},
		"activity listed, others survive":   {[]string{models.FamilyActivity}, []string{"plain", "ecg:1", "sleep:1"}},
	} {
		t.Run(name, func(t *testing.T) {
			r, fs := newFaultRig(t)
			var all []models.Measurement
			for _, id := range ids {
				all = append(all, stored(id))
			}
			if _, err := fs.BodyStore.UpsertMeasurements(ctx, r.users[0].ID, all); err != nil {
				t.Fatal(err)
			}
			res, err := r.client.Reconcile(ctx, r.sub(0), bodyapi.ReconcileRequest{Source: "demo", DayMode: true, Day: "2026-01-01", Families: tc.families})
			if err != nil || res.MeasurementsRemoved != len(ids)-len(tc.want) {
				t.Fatalf("result %+v, %v", res, err)
			}
			left, err := fs.BodyStore.ListMeasurements(ctx, r.users[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]bool{}
			for _, m := range left {
				got[m.ExternalID] = true
			}
			if len(got) != len(tc.want) {
				t.Fatalf("left %v, want %v", got, tc.want)
			}
			for _, id := range tc.want {
				if !got[id] {
					t.Errorf("%s was removed", id)
				}
			}
		})
	}
	t.Run("an unknown family is refused", func(t *testing.T) {
		r, _ := newFaultRig(t)
		if _, err := r.client.Reconcile(ctx, r.sub(0), bodyapi.ReconcileRequest{Source: "demo", DayMode: true, Day: "2026-01-01", Families: []string{"x"}}); err == nil {
			t.Fatal("accepted")
		}
	})
}

func TestAListWithoutKindsRefusesAnUnknownOrEmptyKind(t *testing.T) {
	r, _ := newFaultRig(t)
	for name, q := range map[string]string{"an unknown kind": "without_kinds=other,x", "an empty kind": "without_kinds=other,", "a bad kind": "kind=x", "bad keys": "keys=nope", "bad without keys": "without=nope"} {
		if a := r.send(t, "GET", "/measurements?"+q, bodyapi.ScopeRead, true, ""); a.status != 400 || a.code != bodyapi.CodeInvalid {
			t.Errorf("%s: %+v", name, a)
		}
	}
}
