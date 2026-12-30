package mainbackend

import (
	"context"
	"fmt"
	"math"
	"net/http"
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

func seedMeasurements(t *testing.T, st store.BodyStore, uid int64, ms ...models.Measurement) {
	t.Helper()
	if _, err := st.UpsertMeasurements(context.Background(), uid, ms); err != nil {
		t.Fatal(err)
	}
}

func mAt(id string, at time.Time, kind string, vals map[string]float64) models.Measurement {
	return models.Measurement{MeasuredAt: at, Source: "withings", ExternalID: id, Method: models.MethodDevice, Kind: kind, Values: vals}
}

func TestTheHeartAndWellbeingPagesListAndDeleteTheirOwnersMeasurements(t *testing.T) {
	ts, alice, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, alice, "alice")
	bob := noRedirectClient()
	signup(t, ts, bob, "bob")
	at := time.Date(2026, 3, 1, 8, 30, 0, 0, time.UTC)
	seedMeasurements(t, st, 1,
		mAt("bp", at, models.KindBloodPressure, map[string]float64{"systolic_bp_mmhg": 123, "diastolic_bp_mmhg": 81, "heart_pulse_bpm": 64}),
		mAt("t", at.Add(time.Hour), models.KindTemperature, map[string]float64{"body_temperature_c": 36.6, "skin_temperature_c": 33.25}),
		mAt("w", at.Add(2*time.Hour), models.KindScale, map[string]float64{"weight_kg": 71.5, "pulse_wave_velocity_m_s": 7.7, "nerve_health_score_feet": 88}),
		mAt("ecg", at.Add(4*time.Hour), models.KindOther, map[string]float64{"qtc_interval": 412, "spo2_pct": 97}))
	typed := mAt("typed", at.Add(3*time.Hour), models.KindBloodPressure, map[string]float64{"systolic_bp_mmhg": 118})
	typed.Method = models.MethodManualEntry
	seedMeasurements(t, st, 1, typed)

	_, heart := body(t, alice, ts.URL+"/u/1/heart")
	for _, want := range []string{"Blood pressure", "Systolic", "123", "81", "64", "2026-03-01 08:30", "withings", "Device", "Typed into an app", "–",
		"Pulse wave velocity", "7.7", "ECG and atrial fibrillation", "412", "Blood oxygen", "97", `href="/u/1/sleep"`, `href="/u/1/wellbeing"`, `aria-current="page"`} {
		if !strings.Contains(heart, want) {
			t.Errorf("the heart page lacks %q", want)
		}
	}
	if strings.Contains(heart, "36.6") || strings.Contains(heart, "71.5") {
		t.Error("the heart page shows a temperature or the weight")
	}
	// the weigh-in group with the pulse wave velocity belongs to the scale page: no Delete for it
	if n := strings.Count(heart, "/delete"); n != 8 {
		t.Errorf("the heart page has %d delete addresses, want 8 (two for each deletable row: 2 blood pressure, 1 ECG, 1 blood oxygen; the pulse of a blood pressure reading is not listed again under Heart rate)", n)
	}
	_, wellbeing := body(t, alice, ts.URL+"/u/1/wellbeing")
	for _, want := range []string{"Temperature", "36.6", "33.25", "Nerve health", "88", `href="/u/1/heart"`, `action="/u/1/wellbeing/`} {
		if !strings.Contains(wellbeing, want) {
			t.Errorf("the wellbeing page lacks %q", want)
		}
	}
	if strings.Contains(wellbeing, "123") {
		t.Error("the wellbeing page shows blood pressure")
	}
	// the old addresses move to the new pages
	for old, now := range map[string]string{
		"/u/1/blood-pressure": "/u/1/heart", "/u/1/general": "/u/1/wellbeing", "/u/1/temperature": "/u/1/wellbeing",
		"/u/1/blood-pressure?range=30": "/u/1/heart?range=30", "/u/1/general?msg=Saved.&range=30": "/u/1/wellbeing?msg=Saved.&range=30",
		"/u/1/temperature?temperature-before=x": "/u/1/wellbeing?temperature-before=x",
	} {
		r := get(t, alice, ts.URL+old, nil)
		if r.StatusCode != http.StatusMovedPermanently || r.Header.Get("Location") != now {
			t.Errorf("%s: %d %q, want a move to %s", old, r.StatusCode, r.Header.Get("Location"), now)
		}
	}

	// Somebody else sees neither page, and cannot delete.
	all, _, _ := st.ListMeasurementsPage(context.Background(), 1, models.KindBloodPressure, store.ListFilter{})
	if len(all) != 2 {
		t.Fatalf("seeded %d blood pressure rows", len(all))
	}
	id := strconv.FormatInt(all[1].ID, 10)
	for _, path := range []string{"/u/1/heart", "/u/1/sleep", "/u/1/wellbeing", "/u/1/general", "/u/1/blood-pressure"} {
		if code, _ := body(t, bob, ts.URL+path); code != http.StatusNotFound {
			t.Errorf("another user reading %s: %d, want 404", path, code)
		}
	}
	for name, tc := range map[string]struct {
		c    *http.Client
		path string
	}{
		"another user":      {bob, "/u/1/heart/" + id + "/delete"},
		"an id that is not": {alice, "/u/1/heart/abc/delete"},
		"an id of nothing":  {alice, "/u/1/heart/9999/delete"},
	} {
		if r := post(t, tc.c, ts.URL+tc.path, nil); r.StatusCode != http.StatusNotFound {
			t.Errorf("deleting by %s: %d, want 404", name, r.StatusCode)
		}
	}
	if left, _, _ := st.ListMeasurementsPage(context.Background(), 1, models.KindBloodPressure, store.ListFilter{}); len(left) != 2 {
		t.Fatal("a refused delete removed a measurement")
	}

	r := post(t, alice, ts.URL+"/u/1/heart/"+id+"/delete", nil)
	if r.StatusCode != http.StatusSeeOther || r.Header.Get("Location") != "/u/1/heart" {
		t.Fatalf("deleting: %d %q", r.StatusCode, r.Header.Get("Location"))
	}
	if left, _, _ := st.ListMeasurementsPage(context.Background(), 1, models.KindBloodPressure, store.ListFilter{}); len(left) != 1 {
		t.Fatalf("%d left after a delete", len(left))
	}
	events, _ := st.ListAuditEvents(context.Background(), store.AuditFilter{UserID: 1})
	var audited bool
	for _, e := range events {
		audited = audited || e.Action == auditMeasurementDeleted
	}
	if !audited {
		t.Error("the delete is not in the audit log")
	}
}

func TestWellbeingShowsSegmentedImpedancePhaseAndNerveResponses(t *testing.T) {
	ts, alice, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, alice, "alice")
	at := time.Date(2026, 3, 1, 8, 30, 0, 0, time.UTC)
	unknown := 7
	m := mAt("segments", at, models.KindScale, map[string]float64{
		"weight_kg": 70, "impedance_50k_left_arm_ohm": 321.5,
		"impedance_6k_ohm": 450, "phase_250k_right_leg_mrad": -25,
		"nerve_response_score_left_foot": 12, "nerve_response_score_right_foot": 13,
	})
	m.Source = "yow"
	m.Meta = map[string]models.ValueMeta{"impedance_6k_ohm": {Position: &unknown}}
	seedMeasurements(t, st, 1, m)

	code, page := body(t, alice, ts.URL+"/u/1/wellbeing")
	if code != http.StatusOK {
		t.Fatalf("wellbeing status %d", code)
	}
	for _, want := range []string{"Impedance at 50 kHz · left arm", "321.5", "Ω", "Impedance at 6.25 kHz", "position 7", "450", "Phase at 250 kHz · right leg", "-25", "mrad", "Nerve response, left foot", "Nerve response, right foot", ">12<", ">13<"} {
		if !strings.Contains(page, want) {
			t.Errorf("wellbeing lacks %q", want)
		}
	}
	if strings.Contains(page, `<div class="chart">`) {
		t.Error("segmented measurements produced a chart")
	}
}

func TestDeletingOnTheSleepAndWellbeingPagesLandsOnThem(t *testing.T) {
	ts, alice, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, alice, "alice")
	bob := noRedirectClient()
	signup(t, ts, bob, "bob")
	at := time.Date(2026, 3, 1, 8, 30, 0, 0, time.UTC)
	seedMeasurements(t, st, 1,
		mAt("s", at, models.KindOther, map[string]float64{"sleep_hr_min_bpm": 47}),
		mAt("t1", at.Add(time.Hour), models.KindTemperature, map[string]float64{"body_temperature_c": 36.6}),
		mAt("t2", at.Add(2*time.Hour), models.KindTemperature, map[string]float64{"body_temperature_c": 36.7}))
	ids := func(kind string) (out []string) {
		t.Helper()
		ms, _, err := st.ListMeasurementsPage(context.Background(), 1, kind, store.ListFilter{})
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ms {
			out = append(out, strconv.FormatInt(m.ID, 10))
		}
		return out
	}
	night, temps := ids(models.KindOther), ids(models.KindTemperature)
	if len(night) != 1 || len(temps) != 2 {
		t.Fatalf("seeded %v and %v", night, temps)
	}
	if _, page := body(t, alice, ts.URL+"/u/1/sleep"); !strings.Contains(page, `action="/u/1/sleep/`+night[0]+`/delete"`) {
		t.Errorf("the sleep page has no delete for the night:\n%s", page)
	}
	if r := post(t, bob, ts.URL+"/u/1/sleep/"+night[0]+"/delete", nil); r.StatusCode != http.StatusNotFound || len(ids(models.KindOther)) != 1 {
		t.Errorf("deleting by another user: %d", r.StatusCode)
	}
	for _, c := range []struct{ path, to string }{
		{"/u/1/sleep/" + night[0] + "/delete", "/u/1/sleep"},
		{"/u/1/wellbeing/" + temps[0] + "/delete", "/u/1/wellbeing"},
		{"/u/1/general/" + temps[1] + "/delete", "/u/1/wellbeing"},
	} {
		if r := post(t, alice, ts.URL+c.path, nil); r.StatusCode != http.StatusSeeOther || r.Header.Get("Location") != c.to {
			t.Errorf("%s: %d %q, want %s", c.path, r.StatusCode, r.Header.Get("Location"), c.to)
		}
	}
	if left := append(ids(models.KindOther), ids(models.KindTemperature)...); len(left) != 0 {
		t.Errorf("still there: %v", left)
	}
}

func TestTheSectionsPageThroughOlderMeasurementsAndSayWhenThereAreNone(t *testing.T) {
	ts, alice, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, alice, "alice")
	if _, page := body(t, alice, ts.URL+"/u/1/sleep"); !strings.Contains(page, "arrive with an import from Withings") || !strings.Contains(page, `href="/u/1/add">Connect or import under Add data`) || strings.Contains(page, `class="pills"`) {
		t.Errorf("the empty sleep page:\n%s", page)
	}
	if _, page := body(t, alice, ts.URL+"/u/1/wellbeing"); !strings.Contains(page, "arrive with an import from Withings") || strings.Contains(page, "Older measurements") {
		t.Errorf("the empty page:\n%s", page)
	}
	if _, page := body(t, alice, ts.URL+"/u/1/heart"); !strings.Contains(page, "arrive with an import from Withings") {
		t.Errorf("the empty heart page:\n%s", page)
	}
	base := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	ms := make([]models.Measurement, 0, scalePageSize+1)
	for i := 0; i <= scalePageSize; i++ {
		ms = append(ms, mAt(fmt.Sprintf("m%03d", i), base.Add(time.Duration(i)*time.Hour), models.KindTemperature, map[string]float64{"body_temperature_c": 36 + float64(i)/100}))
	}
	seedMeasurements(t, st, 1, ms...)
	_, first := body(t, alice, ts.URL+"/u/1/wellbeing")
	if !strings.Contains(first, "Older measurements") || strings.Contains(first, "Newest measurements") || !strings.Contains(first, "37") || strings.Contains(first, ">36<") {
		t.Fatalf("the first page:\n%s", first)
	}
	const link = `href="?range=90&amp;temperature-before=`
	i := strings.Index(first, link)
	cursor := first[i+len(link) : i+strings.Index(first[i:], `">`)]
	_, second := body(t, alice, ts.URL+"/u/1/wellbeing?temperature-before="+cursor)
	if !strings.Contains(second, "Newest measurements") || strings.Contains(second, "Older measurements") || !strings.Contains(second, "2026-01-01 08:00") {
		t.Fatalf("the second page:\n%s", second)
	}
	if code, _ := body(t, alice, ts.URL+"/u/1/wellbeing?temperature-before=nonsense"); code != http.StatusBadRequest {
		t.Errorf("a cursor that is not one: %d, want 400", code)
	}
}

// The internal endpoints over a real connection, the way the web process calls them.
func TestTheInternalMeasurementEndpointsOverARealConnection(t *testing.T) {
	r := newJobRig(t)
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	seedMeasurements(t, r.st, 2,
		mAt("bp", at, models.KindBloodPressure, map[string]float64{"systolic_bp_mmhg": 120}),
		mAt("t", at, models.KindTemperature, map[string]float64{"body_temperature_c": 36.6}))
	page, err := r.api.MeasurementPage(r.alice, 2, models.KindBloodPressure, "")
	if err != nil || len(page.Measurements) != 1 || page.Measurements[0].ExternalID != "bp" || page.Next != "" {
		t.Fatalf("page %+v, %v", page, err)
	}
	for _, kind := range []string{models.KindScale, models.KindOther, "sleep"} {
		if _, err := r.api.MeasurementPage(r.alice, 2, kind, ""); !apiclient.IsCode(err, apiclient.CodeNotFound) {
			t.Errorf("kind %q: %v, want not found", kind, err)
		}
	}
	if _, err := r.api.MeasurementPage(r.alice, 2, models.KindBloodPressure, "nonsense"); !apiclient.IsCode(err, apiclient.CodeInvalid) {
		t.Errorf("a cursor that is not one: %v", err)
	}
	// another user's id is refused, whatever the session says
	if _, err := r.api.MeasurementPage(r.alice, 1, models.KindBloodPressure, ""); err == nil {
		t.Error("alice read the administrator's measurements")
	}
	if err := r.api.DeleteMeasurement(r.alice, 1, page.Measurements[0].ID); err == nil {
		t.Error("alice deleted through the administrator's id")
	}
	if err := r.api.DeleteMeasurement(r.alice, 2, page.Measurements[0].ID); err != nil {
		t.Fatal(err)
	}
	if page, _ = r.api.MeasurementPage(r.alice, 2, models.KindBloodPressure, ""); len(page.Measurements) != 0 {
		t.Errorf("still there: %+v", page)
	}
}

// A section lists by the values a measurement has, so a weigh-in with pulse wave velocity and an
// "other" measurement with a vascular age are both in the pulse wave section.
func TestTheSectionEndpointListsByValueWhateverTheKind(t *testing.T) {
	r := newJobRig(t)
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	seedMeasurements(t, r.st, 2,
		mAt("w", at, models.KindScale, map[string]float64{"weight_kg": 70, "pulse_wave_velocity_m_s": 7.5}),
		mAt("o", at.Add(time.Minute), models.KindOther, map[string]float64{"vascular_age": 41}),
		mAt("bp", at.Add(2*time.Minute), models.KindBloodPressure, map[string]float64{"systolic_bp_mmhg": 120}))
	page, err := r.api.SectionPage(r.alice, 2, "pulse-wave", "")
	if err != nil || len(page.Measurements) != 2 || page.Measurements[0].ExternalID != "o" || page.Measurements[1].ExternalID != "w" {
		t.Fatalf("pulse wave section: %+v, %v", page, err)
	}
	if page, err = r.api.SectionPage(r.alice, 2, "nerve-health", ""); err != nil || len(page.Measurements) != 0 {
		t.Fatalf("nerve health section: %+v, %v", page, err)
	}
	if _, err = r.api.SectionPage(r.alice, 2, "sleep", ""); !apiclient.IsCode(err, apiclient.CodeNotFound) {
		t.Errorf("a section that does not exist: %v", err)
	}
	if _, err = r.api.SectionPage(r.alice, 2, "pulse-wave", "nonsense"); !apiclient.IsCode(err, apiclient.CodeInvalid) {
		t.Errorf("a cursor that is not one: %v", err)
	}
	if _, err = r.api.SectionPage(r.alice, 1, "pulse-wave", ""); err == nil {
		t.Error("alice read the administrator's measurements")
	}
}

func TestTheMeasurementEndpointsRefuseAndFailCleanly(t *testing.T) {
	for _, c := range []struct {
		name, method, path string
		bodyDown           bool
		want               int
	}{
		{"the blood pressure page without the body service", "GET", "/users/2/pages/measurements/blood_pressure", true, http.StatusServiceUnavailable},
		{"a section page without the body service", "GET", "/users/2/pages/sections/pulse-wave", true, http.StatusServiceUnavailable},
		{"a section that does not exist", "GET", "/users/2/pages/sections/sleep", false, http.StatusNotFound},
		{"a section page with a cursor that is not one", "GET", "/users/2/pages/sections/pulse-wave?before=nonsense", false, http.StatusBadRequest},
		{"a measurement id that is not a number", "DELETE", "/users/2/measurements/abc", false, http.StatusNotFound},
		{"a measurement delete without the body service", "DELETE", "/users/2/measurements/1", true, http.StatusServiceUnavailable},
		{"a measurement that does not exist", "DELETE", "/users/2/measurements/1", false, http.StatusNotFound},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newJobRig(t)
			if c.bodyDown {
				r.b.body = bodyService{c: bodyDown(t)}
			}
			if got := r.raw(c.method, c.path, ""); got != c.want {
				t.Fatalf("%s %s: status %d, want %d", c.method, c.path, got, c.want)
			}
		})
	}
}

func TestThePublicAPIListsMeasurementsByKindAndExportsThem(t *testing.T) {
	r := newJobRig(t)
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	seedMeasurements(t, r.st, 2,
		mAt("bp", at, models.KindBloodPressure, map[string]float64{"systolic_bp_mmhg": 120, "diastolic_bp_mmhg": 80}),
		mAt("t", at.Add(-time.Hour), models.KindTemperature, map[string]float64{"body_temperature_c": 36.6}))
	status, out, _ := r.call("GET", "/measurements", "")
	if status != 200 || !strings.Contains(out, `"external_id":"bp"`) || !strings.Contains(out, `"external_id":"t"`) || !strings.Contains(out, `"systolic_bp_mmhg":120`) {
		t.Fatalf("all: %d %s", status, out)
	}
	status, out, _ = r.call("GET", "/measurements?kind=temperature", "")
	if status != 200 || strings.Contains(out, `"external_id":"bp"`) || !strings.Contains(out, `"kind":"temperature"`) {
		t.Fatalf("temperature: %d %s", status, out)
	}
	status, out, hdr := r.call("GET", "/measurements?limit=1", "")
	if status != 200 || hdr.Get("X-Next-Cursor") == "" || !strings.Contains(out, `"external_id":"bp"`) {
		t.Fatalf("a page of one: %d %s %v", status, out, hdr)
	}
	for _, path := range []string{"/measurements?kind=sleep", "/measurements?limit=many", "/measurements?before=nonsense"} {
		if status, _, _ := r.call("GET", path, ""); status != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", path, status)
		}
	}
	if status, out, _ := r.call("GET", "/export/data", ""); status != 200 || !strings.Contains(out, `"measurements"`) || !strings.Contains(out, `"external_id": "bp"`) {
		t.Errorf("export: %d %s", status, out)
	}
	r.b.body = bodyService{c: bodyDown(t)}
	if status, _, _ := r.call("GET", "/measurements", ""); status != http.StatusServiceUnavailable {
		t.Errorf("without the body service: %d, want 503", status)
	}
}

func TestTheImportMessageCountsMeasurementsToo(t *testing.T) {
	cases := []struct {
		name string
		res  importResult
		want string
	}{
		{"only measurements", importResult{MeasurementsImported: 2}, "withings: 2 measurements imported"},
		{"all of it", importResult{Imported: 1, MeasurementsImported: 2, MeasurementsUpdated: 3, MeasurementsRemoved: 4}, "withings: 1 imported, 2 measurements imported, 3 measurements updated, 4 measurements removed"},
		{"nothing", importResult{}, "withings: nothing found"},
	}
	for _, c := range cases {
		if got := summary("withings", c.res, ""); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestTheChartRemembersItsGraphsApartFromTheColumnsAndDrawsPWV(t *testing.T) {
	ts, c, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, c, "alice")
	at := time.Date(2026, 3, 1, 7, 30, 0, 0, time.UTC)
	post(t, c, ts.URL+"/u/1/scale", url.Values{"measured_at": {"2026-03-01T07:30"}, "weight_kg": {"82"}, "fat_ratio_pct": {"20"}})
	post(t, c, ts.URL+"/u/1/scale", url.Values{"measured_at": {"2026-03-02T07:30"}, "weight_kg": {"81"}, "fat_ratio_pct": {"19"}})
	seedMeasurements(t, st, 1,
		mAt("p1", at, models.KindOther, map[string]float64{"pulse_wave_velocity_m_s": 7.5}),
		mAt("p2", at.AddDate(0, 0, 1), models.KindOther, map[string]float64{"pulse_wave_velocity_m_s": 7.7}))

	_, page := body(t, c, ts.URL+"/u/1/estimates?range=all")
	if !strings.Contains(page, `name="chart" value="weight_kg" checked`) || strings.Contains(page, `name="chart" value="pulse_wave_velocity_m_s" checked`) || !strings.Contains(page, `name="chart" value="pulse_wave_velocity_m_s"`) {
		t.Error("only weight is drawn until the user chooses, and PWV can be picked")
	}
	if !strings.Contains(page, "<th>PWV <small>m/s</small>") || !strings.Contains(page, "7.70") {
		t.Error("PWV is a column of the daily table")
	}
	if strings.Contains(page, `class="chart-warning"`) {
		t.Error("one graph needs no warning")
	}

	r := post(t, c, ts.URL+"/u/1/estimates/charts", url.Values{"chart": {"pulse_wave_velocity_m_s", "weight_kg", "fat_ratio_pct", "bogus"}, "range": {"30"}})
	if loc := r.Header.Get("Location"); r.StatusCode != 303 || loc != "/u/1/estimates?range=30" {
		t.Fatalf("save: %d %q", r.StatusCode, loc)
	}
	post(t, c, ts.URL+"/u/1/estimates/columns", url.Values{"column": {"weight_kg"}})
	_, page = body(t, c, ts.URL+"/u/1/estimates?range=all")
	for _, want := range []string{`name="chart" value="pulse_wave_velocity_m_s" checked`, `name="chart" value="fat_ratio_pct" checked`, `name="chart" value="weight_kg" checked`, `class="axis-caption"`, "PWV (m/s) ·", "3 kinds of values", `class="chart-warning"`, `class="series s2"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the chart lacks %q", want)
		}
	}
	if strings.Contains(page, "<th>Body fat") || !strings.Contains(page, "<th>Weight") {
		t.Error("the columns keep their own choice")
	}

	post(t, c, ts.URL+"/u/1/estimates/charts", url.Values{"range": {"all"}})
	_, page = body(t, c, ts.URL+"/u/1/estimates?range=all")
	if strings.Contains(page, `name="chart" value="weight_kg" checked`) || strings.Contains(page, `<div class="chart">`) || !strings.Contains(page, "No graph is selected") {
		t.Error("unchecking every graph hides the chart")
	}
	if strings.Contains(page, "<th>Body fat") || !strings.Contains(page, "<th>Weight") {
		t.Error("the chart choice leaves the columns alone")
	}
}

func TestEachNewHeartValueIsSortedToItsOwnSectionAndPage(t *testing.T) {
	ts, alice, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, alice, "alice")
	at := time.Date(2026, 3, 2, 6, 0, 0, 0, time.UTC)
	seedMeasurements(t, st, 1,
		mAt("pulse", at, models.KindOther, map[string]float64{"heart_pulse_bpm": 58.5}),
		mAt("bp", at.Add(30*time.Minute), models.KindBloodPressure, map[string]float64{"systolic_bp_mmhg": 121, "diastolic_bp_mmhg": 79, "heart_pulse_bpm": 77.3}),
		mAt("weighin", at.Add(45*time.Minute), models.KindScale, map[string]float64{"weight_kg": 80, "heart_pulse_bpm": 61.7}),
		mAt("sleep", at.Add(time.Hour), models.KindOther, map[string]float64{"sleep_hr_min_bpm": 47, "sleep_hr_average_bpm": 54, "sleep_rr_average": 14.5}),
		mAt("day", at.Add(2*time.Hour), models.KindOther, map[string]float64{"activity_hr_average_bpm": 71, "activity_hr_zone_1_s": 1830}),
		mAt("ecg", at.Add(3*time.Hour), models.KindOther, map[string]float64{"ecg_afib_class": 2, "ecg_heart_rate_bpm": 66, "afib_result": 1}),
		mAt("vo2", at.Add(4*time.Hour), models.KindOther, map[string]float64{"vo2_max_ml_min_kg": 43.5}))
	_, heart := body(t, alice, ts.URL+"/u/1/heart")
	for _, want := range []string{"Heart rate", "58.5", "61.7", "Heart rate through the day", "71", "1830",
		"ECG and atrial fibrillation", "Inconclusive", "Positive", "66", "Fitness", "43.5"} {
		if !strings.Contains(heart, want) {
			t.Errorf("the heart page lacks %q", want)
		}
	}
	if n := strings.Count(heart, "77.3"); n != 1 {
		t.Errorf("the pulse of a blood pressure reading is on the heart page %d times, want once (in the blood pressure table)", n)
	}
	if strings.Contains(heart, "14.5") || strings.Contains(heart, "Breathing") || strings.Contains(heart, "Heart rate in sleep") {
		t.Error("what is measured in sleep is on the heart page")
	}
	_, sleep := body(t, alice, ts.URL+"/u/1/sleep")
	for _, want := range []string{"Heart rate in sleep", "47", "54", "Breathing rate in sleep", "14.5"} {
		if !strings.Contains(sleep, want) {
			t.Errorf("the sleep page lacks %q", want)
		}
	}
	_, wellbeing := body(t, alice, ts.URL+"/u/1/wellbeing")
	if strings.Contains(wellbeing, "14.5") || strings.Contains(wellbeing, "Breathing") {
		t.Error("the breathing rate in sleep is on the wellbeing page")
	}
	for _, not := range []string{"58.5", "43.5", "1830", "Inconclusive"} {
		for name, page := range map[string]string{"sleep": sleep, "wellbeing": wellbeing} {
			if strings.Contains(page, not) {
				t.Errorf("the %s page shows %q, which belongs on the heart page", name, not)
			}
		}
	}
}

func TestTheSectionsPagesDrawAChartPerMetricWithDataAndLeaveOutTheRest(t *testing.T) {
	ts, alice, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, alice, "alice")
	day := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		at := day.AddDate(0, 0, i)
		seedMeasurements(t, st, 1,
			mAt("bp"+string(rune('a'+i)), at, models.KindBloodPressure, map[string]float64{"systolic_bp_mmhg": float64(118 + i), "diastolic_bp_mmhg": float64(78 + i), "heart_pulse_bpm": float64(60 + i)}),
			mAt("sl"+string(rune('a'+i)), at.Add(time.Hour), models.KindOther, map[string]float64{"sleep_hr_average_bpm": float64(52 + i), "sleep_rr_average": 14 + float64(i)/2}),
			mAt("one", at.Add(2*time.Hour), models.KindOther, map[string]float64{"vo2_max_ml_min_kg": 44}))
	}
	seedMeasurements(t, st, 1, mAt("temp", day, models.KindTemperature, map[string]float64{"body_temperature_c": 36.6}))

	_, heart := body(t, alice, ts.URL+"/u/1/heart")
	if n := strings.Count(heart, `<div class="chart">`); n != 2 {
		t.Errorf("the heart page has %d charts, want 2 (blood pressure, pulse)", n)
	}
	for _, want := range []string{"<h3>Blood pressure</h3>", "<h3>Pulse</h3>", `class="point s0"`, `class="point s1"`, "Systolic", "Diastolic", `aria-current="true"`, "?range=365"} {
		if !strings.Contains(heart, want) {
			t.Errorf("the heart page lacks %q", want)
		}
	}
	for _, not := range []string{"<h3>VO2 max</h3>", "<h3>Pulse wave velocity</h3>", "<h3>Heart rate in sleep</h3>", "<h3>Breathing rate in sleep</h3>"} {
		if strings.Contains(heart, not) {
			t.Errorf("the heart page draws %q without enough data", not)
		}
	}
	_, sleep := body(t, alice, ts.URL+"/u/1/sleep")
	if n := strings.Count(sleep, `<div class="chart">`); n != 2 || !strings.Contains(sleep, "<h3>Heart rate in sleep</h3>") || !strings.Contains(sleep, "<h3>Breathing rate in sleep</h3>") {
		t.Errorf("the sleep page has %d charts, want 2 (heart rate and breathing rate in sleep)", n)
	}
	if _, wellbeing := body(t, alice, ts.URL+"/u/1/wellbeing"); strings.Contains(wellbeing, "<h3>Temperature</h3>") || strings.Contains(wellbeing, `<div class="chart">`) {
		t.Error("the wellbeing page draws a chart of one value")
	}
	_, narrow := body(t, alice, ts.URL+"/u/1/heart?range=30")
	if !strings.Contains(narrow, `<div class="chart">`) {
		t.Error("the 30 day range draws no chart")
	}
}

func TestTheHeartPageListsEcgRecordingsDrawsTheirTraceAndTheHeartRateOfADay(t *testing.T) {
	ts, alice, st := newServerAndStore(t, builtin.Options{})
	signup(t, ts, alice, "alice")
	bob := noRedirectClient()
	signup(t, ts, bob, "bob")
	at := time.Date(2026, 3, 2, 9, 30, 0, 0, time.UTC)
	signal := make([]float64, 5000) // ten seconds at 500 Hz
	for i := range signal {
		signal[i] = 300 * math.Sin(float64(i)/20)
	}
	wear := 1
	var pts1, pts2 []models.SeriesPoint
	for i := 0; i < 300; i++ {
		pts1 = append(pts1, models.SeriesPoint{T: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * 5 * time.Minute).Unix(), V: 60 + float64(i%20)})
		pts2 = append(pts2, models.SeriesPoint{T: time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * 4 * time.Minute).Unix(), V: 55 + float64(i%30)})
	}
	if _, err := st.UpsertSeries(context.Background(), 1, []models.Series{
		{Source: "withings", Kind: models.SeriesECG, ExternalID: "77", MeasuredAt: at, SamplingHz: 500, WearPosition: &wear, Samples: signal,
			Values: map[string]float64{"ecg_afib_class": 1, "ecg_heart_rate_bpm": 72}},
		{Source: "withings", Kind: models.SeriesHRIntraday, ExternalID: "2026-03-01", MeasuredAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), Points: pts1},
		{Source: "withings", Kind: models.SeriesHRIntraday, ExternalID: "2026-03-02", MeasuredAt: time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC), Points: pts2},
	}); err != nil {
		t.Fatal(err)
	}
	list, _, err := st.ListSeriesPage(context.Background(), 1, models.SeriesECG, store.ListFilter{})
	if err != nil || len(list) != 1 {
		t.Fatalf("the stored recording: %v %v", list, err)
	}
	id := fmt.Sprint(list[0].ID)

	_, heart := body(t, alice, ts.URL+"/u/1/heart")
	for _, want := range []string{"ECG recordings", "Positive", "72 bpm", "10 s", "View trace", "/u/1/heart/ecg/" + id, "Continuous heart rate", `value="2026-03-02"`, `min="2026-03-01"`, "Previous day", "2026-03-01"} {
		if !strings.Contains(heart, want) {
			t.Errorf("the heart page lacks %q", want)
		}
	}
	if strings.Contains(heart, "Next day") {
		t.Error("the newest day has a next day")
	}
	_, earlier := body(t, alice, ts.URL+"/u/1/heart?day=2026-03-01")
	if !strings.Contains(earlier, "Next day") || strings.Contains(earlier, "Previous day") || !strings.Contains(earlier, "Heart rate on 2026-03-01") {
		t.Error("the first day: next day, no previous day, its own chart")
	}
	if _, empty := body(t, alice, ts.URL+"/u/1/heart?day=2026-02-10"); !strings.Contains(empty, "There is no heart rate on this day") || !strings.Contains(empty, "2026-03-01") {
		t.Error("a day without data says so and still offers the next one")
	}
	if code, _ := body(t, alice, ts.URL+"/u/1/heart?day=yesterday"); code != http.StatusBadRequest {
		t.Errorf("a day that is not a date: %d", code)
	}

	code, trace := body(t, alice, ts.URL+"/u/1/heart/ecg/"+id)
	if code != http.StatusOK || strings.Count(trace, `class="ecg-line"`) != 2 || !strings.Contains(trace, "left wrist") || !strings.Contains(trace, "500 Hz") || !strings.Contains(trace, "Positive") {
		t.Errorf("the trace page: %d, %d strips\n%s", code, strings.Count(trace, `class="ecg-line"`), trace)
	}
	if code, _ := body(t, bob, ts.URL+"/u/2/heart/ecg/"+id); code != http.StatusNotFound {
		t.Errorf("another user's recording by this number: %d, want 404", code)
	}
	if code, _ := body(t, alice, ts.URL+"/u/1/heart/ecg/abc"); code != http.StatusNotFound {
		t.Errorf("a recording that is not a number: %d, want 404", code)
	}
	if r := post(t, bob, ts.URL+"/u/2/heart/ecg/"+id+"/delete", nil); r.StatusCode != http.StatusNotFound {
		t.Errorf("deleting another user's recording: %d, want 404", r.StatusCode)
	}
	r := post(t, alice, ts.URL+"/u/1/heart/ecg/"+id+"/delete", nil)
	if r.StatusCode != http.StatusSeeOther {
		t.Fatalf("deleting a recording: %d", r.StatusCode)
	}
	if code, _ := body(t, alice, ts.URL+"/u/1/heart/ecg/"+id); code != http.StatusNotFound {
		t.Errorf("a deleted recording: %d, want 404", code)
	}
	if _, after := body(t, alice, ts.URL+"/u/1/heart"); !strings.Contains(after, "No ECG recordings yet") {
		t.Error("the list still shows the deleted recording")
	}
}
