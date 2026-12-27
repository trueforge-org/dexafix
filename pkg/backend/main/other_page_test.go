package mainbackend

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/workers/builtin"
)

// The page of the other measurements exists only for a user who has the Withings details allowed
// and switched on: until then the page and the tab are not found.
func TestTheOtherMeasurementsPageNeedsTheWithingsDetails(t *testing.T) {
	ts, c, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, c, "alice")
	ctx := context.Background()
	at := time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC)
	seedMeasurements(t, st, 1,
		mAt("o1", at, models.KindOther, map[string]float64{"spo2_pct": 97, "withings_type_999": 4}),
		mAt("t1", at.Add(time.Hour), models.KindTemperature, map[string]float64{"body_temperature_c": 36.6}))

	notFound := func(when string) {
		t.Helper()
		if code, _ := body(t, c, ts.URL+"/u/1/other"); code != 404 {
			t.Fatalf("%s: the page answers %d, want 404", when, code)
		}
		if _, b := body(t, c, ts.URL+"/u/1/wellbeing"); strings.Contains(b, `href="/u/1/other"`) {
			t.Fatalf("%s: the tab is shown", when)
		}
	}
	notFound("before anything")
	if err := st.SetUserWithingsVerboseAllowed(ctx, 1, true); err != nil {
		t.Fatal(err)
	}
	notFound("allowed but not switched on")
	if r := post(t, c, ts.URL+"/u/1/withings/verbose", url.Values{"enabled": {"1"}}); r.StatusCode != 303 {
		t.Fatalf("switching on: %d", r.StatusCode)
	}

	code, b := body(t, c, ts.URL+"/u/1/other")
	if code != 200 {
		t.Fatalf("the page: %d", code)
	}
	for _, want := range []string{"Other measurements", "2026-03-01 07:00", "spo2_pct", "97", "<small>%</small>", "withings_type_999", `aria-current="page"`} {
		if !strings.Contains(b, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(b, "36.6") {
		t.Error("the page shows a temperature")
	}
	if _, b := body(t, c, ts.URL+"/u/1/wellbeing"); !strings.Contains(b, `href="/u/1/other"`) {
		t.Error("the tab is not shown")
	}
	if code, _ := body(t, c, ts.URL+"/u/1/other?before=garbage"); code != 400 {
		t.Errorf("a bad cursor: %d", code)
	}

	rows, _, _ := st.ListMeasurementsPage(ctx, 1, models.KindOther, store.ListFilter{})
	if len(rows) != 1 {
		t.Fatalf("seeded %d other rows", len(rows))
	}
	if r := post(t, c, ts.URL+"/u/1/other/"+strconv.FormatInt(rows[0].ID, 10)+"/delete", nil); r.StatusCode != 303 || r.Header.Get("Location") != "/u/1/other" {
		t.Fatalf("deleting: %d %q", r.StatusCode, r.Header.Get("Location"))
	}
	if _, b := body(t, c, ts.URL+"/u/1/other"); !strings.Contains(b, "No other measurements yet") {
		t.Error("the page still lists the deleted measurement")
	}

	// Switched off again: gone.
	post(t, c, ts.URL+"/u/1/withings/verbose", url.Values{"enabled": {"0"}})
	notFound("switched off")
}

// The backend refuses the kind itself, whatever the web does, and fails cleanly.
func TestTheOtherMeasurementsAreOnlyListedForTheWithingsDetails(t *testing.T) {
	ctx := context.Background()
	r := newJobRig(t)
	if _, err := r.api.MeasurementPage(r.alice, 2, models.KindOther, ""); !apiclient.IsCode(err, apiclient.CodeNotFound) {
		t.Fatalf("without the permission: %v", err)
	}
	if err := r.st.SetUserWithingsVerboseAllowed(ctx, 2, true); err != nil {
		t.Fatal(err)
	}
	if _, err := r.api.MeasurementPage(r.alice, 2, models.KindOther, ""); !apiclient.IsCode(err, apiclient.CodeNotFound) {
		t.Fatalf("allowed but not switched on: %v", err)
	}
	if err := r.st.SetUserWithingsVerbose(ctx, 2, true); err != nil {
		t.Fatal(err)
	}
	if _, err := r.api.MeasurementPage(r.alice, 2, models.KindOther, ""); err != nil {
		t.Fatalf("switched on: %v", err)
	}
	r.b.body = bodyService{c: bodyDown(t)}
	if _, err := r.api.MeasurementPage(r.alice, 2, models.KindOther, ""); err == nil {
		t.Fatal("a page from a body service that is down")
	}
}

// Other is for what no other page shows: a measurement whose values are all in a section of the
// Heart, Sleep or Wellbeing page is left out, one with a value of its own stays.
func TestTheOtherPageLeavesOutWhatTheHeartSleepAndWellbeingPagesShow(t *testing.T) {
	ts, c, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, c, "alice")
	at := time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC)
	seedMeasurements(t, st, 1,
		mAt("pwv", at, models.KindOther, map[string]float64{"pulse_wave_velocity_m_s": 7.3125}),
		mAt("ecg", at.Add(time.Hour), models.KindOther, map[string]float64{"qtc_interval": 412}),
		mAt("spo2", at.Add(2*time.Hour), models.KindOther, map[string]float64{"spo2_pct": 96}),
		mAt("nerve", at.Add(3*time.Hour), models.KindOther, map[string]float64{"nerve_health_score_feet": 88}),
		mAt("glucose", at.Add(4*time.Hour), models.KindOther, map[string]float64{"blood_glucose_mg_dl": 91}),
		mAt("mixed", at.Add(5*time.Hour), models.KindOther, map[string]float64{"pulse_wave_velocity_m_s": 7.55, "blood_glucose_mg_dl": 92}))
	if err := st.SetUserWithingsVerboseAllowed(context.Background(), 1, true); err != nil {
		t.Fatal(err)
	}
	if r := post(t, c, ts.URL+"/u/1/withings/verbose", url.Values{"enabled": {"1"}}); r.StatusCode != 303 {
		t.Fatalf("switching on: %d", r.StatusCode)
	}
	_, other := body(t, c, ts.URL+"/u/1/other")
	for _, want := range []string{"blood_glucose_mg_dl", "91", "92", "7.55"} {
		if !strings.Contains(other, want) {
			t.Errorf("the other page lacks %q", want)
		}
	}
	for _, not := range []string{"7.3125", "412", "96", "88"} {
		if strings.Contains(other, not) {
			t.Errorf("the other page shows %q, which another page has", not)
		}
	}
	_, heart := body(t, c, ts.URL+"/u/1/heart")
	for _, want := range []string{"7.3125", "412", "96"} {
		if !strings.Contains(heart, want) {
			t.Errorf("the heart page lacks %q", want)
		}
	}
	if _, wellbeing := body(t, c, ts.URL+"/u/1/wellbeing"); !strings.Contains(wellbeing, "88") {
		t.Error("the wellbeing page lacks the nerve health score")
	}
}
