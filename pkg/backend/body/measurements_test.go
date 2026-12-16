package bodybackend

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
)

func meas(id string, d int, vals map[string]float64) models.Measurement {
	return models.Measurement{MeasuredAt: day(d), Source: "demo", ExternalID: id, Method: models.MethodDevice, Values: vals,
		Raw: []byte(`{"grpid": "` + id + `"}`)}
}

func TestMeasurementsThroughTheClientAreKindedStoredAndRemoved(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	alice := r.sub(0)
	req := bodyapi.ReconcileRequest{
		Source: "demo",
		Measurements: []models.Measurement{
			meas("bp", 0, map[string]float64{"systolic_bp_mmhg": 120, "diastolic_bp_mmhg": 80, "heart_pulse_bpm": 60}),
			meas("t", 1, map[string]float64{"body_temperature_c": 36.6}),
			meas("w", 2, map[string]float64{"weight_kg": 70, "pulse_wave_velocity_m_s": 7.5}),
			meas("o", 3, map[string]float64{"pulse_wave_velocity_m_s": 7.1}),
		},
		Seen: []string{"bp", "t", "w", "o"},
	}
	// whatever kind the source claims is ignored
	req.Measurements[1].Kind = models.KindBloodPressure
	res, err := r.client.Reconcile(ctx, alice, req)
	if err != nil || res.MeasurementsImported != 4 || res.MeasurementsUpdated != 0 || res.MeasurementsRemoved != 0 {
		t.Fatalf("first import: %+v, %v", res, err)
	}
	for kind, want := range map[string]string{models.KindBloodPressure: "bp", models.KindTemperature: "t", models.KindScale: "w", models.KindOther: "o"} {
		got, next, err := r.client.Measurements(ctx, alice, bodyapi.Page{Kind: kind})
		if err != nil || next != "" || len(got) != 1 || got[0].ExternalID != want || got[0].Kind != kind {
			t.Fatalf("kind %s: %+v, %q, %v", kind, got, next, err)
		}
	}
	if all, _, _ := r.client.Measurements(ctx, alice, bodyapi.Page{Limit: 3}); len(all) != 3 {
		t.Fatalf("a page of 3 holds %d", len(all))
	}
	if other, _, _ := r.client.Measurements(ctx, r.sub(1), bodyapi.Page{}); len(other) != 0 {
		t.Fatalf("another user sees %+v", other)
	}

	// the same request again changes nothing (also with a raw document that is spaced differently)
	req.Measurements[0].Raw = []byte(`{"grpid":"bp"}`)
	res, err = r.client.Reconcile(ctx, alice, req)
	if err != nil || res.MeasurementsImported != 0 || res.MeasurementsUpdated != 0 {
		t.Fatalf("repeated import: %+v, %v", res, err)
	}
	// a changed value, time, method and raw document each count as an update
	for name, change := range map[string]func(*models.Measurement){
		"a value":  func(m *models.Measurement) { m.Values["systolic_bp_mmhg"] = 125 },
		"a key":    func(m *models.Measurement) { delete(m.Values, "heart_pulse_bpm"); m.Values["heart_pulse_bpm"] = 61 },
		"an added": func(m *models.Measurement) { m.Values["pulse_wave_velocity_m_s"] = 8 },
		"a time":   func(m *models.Measurement) { m.MeasuredAt = m.MeasuredAt.Add(time.Minute) },
		"a method": func(m *models.Measurement) { m.Method = models.MethodManualEntry },
		"raw":      func(m *models.Measurement) { m.Raw = []byte(`{"grpid":"bp","x":1}`) },
	} {
		again := req
		again.Measurements = []models.Measurement{meas("bp", 0, map[string]float64{"systolic_bp_mmhg": 120, "diastolic_bp_mmhg": 80, "heart_pulse_bpm": 60})}
		again.Measurements[0].Raw = []byte(`{"grpid":"bp"}`)
		change(&again.Measurements[0])
		res, err := r.client.Reconcile(ctx, alice, again)
		if err != nil || res.MeasurementsUpdated != 1 || res.MeasurementsImported != 0 {
			t.Fatalf("changing %s: %+v, %v", name, res, err)
		}
		// restore it for the next change
		if _, err := r.client.Reconcile(ctx, alice, bodyapi.ReconcileRequest{Source: "demo", Measurements: []models.Measurement{
			meas("bp", 0, map[string]float64{"systolic_bp_mmhg": 120, "diastolic_bp_mmhg": 80, "heart_pulse_bpm": 60})}}); err != nil {
			t.Fatal(err)
		}
	}

	// A day re-import removes the source's measurements of that day that it no longer returns, and
	// only those: other days and other sources stay.
	other := meas("other-source", 0, map[string]float64{"systolic_bp_mmhg": 110})
	other.Source = "other"
	if _, err := r.client.Reconcile(ctx, alice, bodyapi.ReconcileRequest{Source: "other", Measurements: []models.Measurement{other}}); err != nil {
		t.Fatal(err)
	}
	res, err = r.client.Reconcile(ctx, alice, bodyapi.ReconcileRequest{Source: "demo", DayMode: true, Day: day(0).Format("2006-01-02"), Seen: []string{"bp-new"},
		Measurements: []models.Measurement{meas("bp-new", 0, map[string]float64{"systolic_bp_mmhg": 119})}})
	if err != nil || res.MeasurementsRemoved != 1 || res.MeasurementsImported != 1 {
		t.Fatalf("day re-import: %+v, %v", res, err)
	}
	bps, _, _ := r.client.Measurements(ctx, alice, bodyapi.Page{Kind: models.KindBloodPressure})
	if len(bps) != 2 {
		t.Fatalf("blood pressure left: %+v", bps)
	}
	// a day with nothing to remove removes nothing; a group seen but dropped is kept
	res, err = r.client.Reconcile(ctx, alice, bodyapi.ReconcileRequest{Source: "demo", DayMode: true, Day: day(1).Format("2006-01-02"), Seen: []string{"t"}})
	if err != nil || res.MeasurementsRemoved != 0 {
		t.Fatalf("day re-import with a seen group: %+v, %v", res, err)
	}

	// delete one, and not another user's
	id := bps[0].ID
	if err := r.client.DeleteMeasurement(ctx, r.sub(1), id); !errors.Is(err, bodyapi.ErrNotFound) {
		t.Fatalf("another user deleted it: %v", err)
	}
	if err := r.client.DeleteMeasurement(ctx, alice, id); err != nil {
		t.Fatal(err)
	}
	if exp, err := r.client.Export(ctx, alice); err != nil || len(exp.Measurements) != 4 {
		t.Fatalf("export: %d measurements, %v", len(exp.Measurements), err)
	}
}

func TestMeasurementsAreValidatedAgain(t *testing.T) {
	good := func() models.Measurement {
		return models.Measurement{MeasuredAt: day(0), Source: "demo", ExternalID: "m", Method: models.MethodDevice,
			Values: map[string]float64{"systolic_bp_mmhg": 120, "fat_mass_left_arm_kg": 3}, Raw: []byte(`{"a":1}`)}
	}
	if m := good(); validMeasurement(&m) != nil {
		t.Fatalf("a good measurement was refused: %v", validMeasurement(&m))
	}
	many := map[string]float64{}
	for i := 0; i <= maxMeasurementValues; i++ {
		many["fat_mass_segment_p"+strings.Repeat("1", i%5+1)+strings.Repeat("0", i/5)] = 1
	}
	for name, tc := range map[string]struct {
		mutate func(*models.Measurement)
		want   string
	}{
		"a time in the far future": {func(m *models.Measurement) { m.MeasuredAt = time.Now().AddDate(5, 0, 0) }, "measured_at must be between"},
		"a method that is unknown": {func(m *models.Measurement) { m.Method = "magic" }, `unknown method "magic"`},
		"a key that is unknown":    {func(m *models.Measurement) { m.Values["mood_score"] = 98 }, `unknown value "mood_score"`},
		"a value out of range":     {func(m *models.Measurement) { m.Values["systolic_bp_mmhg"] = 900 }, "systolic_bp_mmhg must be between 0 and 400"},
		"too many values":          {func(m *models.Measurement) { m.Values = many }, "at most"},
		"a raw document too large": {func(m *models.Measurement) { m.Raw = []byte(`"` + strings.Repeat("x", models.MaxMeasurementRaw) + `"`) }, "raw is limited to"},
		"raw that is not JSON":     {func(m *models.Measurement) { m.Raw = []byte(`{nope`) }, "raw must be valid JSON"},
	} {
		t.Run(name, func(t *testing.T) {
			m := good()
			tc.mutate(&m)
			if err := validMeasurement(&m); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestMeasurementCallsFollowTheTokensUserAndScope(t *testing.T) {
	r := newRig(t)
	a, b := r.users[0].ID, r.users[1].ID
	hdr := func(subject int64, scope bodyapi.Scope) map[string]string {
		return map[string]string{bodyapi.HeaderSecret: testSecret, bodyapi.HeaderToken: r.token(subject, scope)}
	}
	for name, tc := range map[string]struct {
		method, path string
		header       map[string]string
		want         int
	}{
		"another user's measurements":      {"GET", "/users/" + itoa(b) + "/measurements", hdr(a, bodyapi.ScopeAdmin), 403},
		"delete with a read token":         {"DELETE", "/users/" + itoa(a) + "/measurements/1", hdr(a, bodyapi.ScopeRead), 403},
		"delete another user's":            {"DELETE", "/users/" + itoa(b) + "/measurements/1", hdr(a, bodyapi.ScopeWrite), 403},
		"no secret":                        {"GET", "/users/" + itoa(a) + "/measurements", map[string]string{bodyapi.HeaderToken: r.token(a, bodyapi.ScopeRead)}, 401},
		"own measurements with a read one": {"GET", "/users/" + itoa(a) + "/measurements", hdr(a, bodyapi.ScopeRead), 200},
	} {
		if resp := r.do(t, tc.method, tc.path, tc.header, ""); resp.StatusCode != tc.want {
			t.Errorf("%s: status %d, want %d", name, resp.StatusCode, tc.want)
		}
	}
}

func TestNormRawIsTheFormARawDocumentIsStoredIn(t *testing.T) {
	if normRaw(nil) != nil || normRaw([]byte{}) != nil {
		t.Error("an absent raw document must stay absent")
	}
	if got := string(normRaw([]byte("{ \"a\" : \"<b>\" }"))); got != `{"a":"\u003cb\u003e"}` {
		t.Errorf("normRaw = %s", got)
	}
}

func TestPulseWaveVelocityReachesTheEstimatesAndFollowsDeletes(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	alice := r.sub(0)
	req := bodyapi.ReconcileRequest{
		Source:       "demo",
		Measurements: []models.Measurement{meas("o", 0, map[string]float64{"pulse_wave_velocity_m_s": 7.1}), meas("bp", 1, map[string]float64{"systolic_bp_mmhg": 120})},
		Seen:         []string{"o", "bp"},
	}
	if _, err := r.client.Reconcile(ctx, alice, req); err != nil {
		t.Fatal(err)
	}
	est, err := r.client.Estimates(ctx, alice, "")
	if err != nil {
		t.Fatal(err)
	}
	var days int
	for _, d := range est.Result.Days {
		if v, ok := d.Values["pulse_wave_velocity_m_s"]; ok && v.V == 7.1 {
			days++
		}
	}
	if days == 0 {
		t.Fatalf("PWV is missing from the estimates: %+v", est.Result.Days)
	}
	ms, _, err := r.client.Measurements(ctx, alice, bodyapi.Page{Kind: models.KindOther})
	if err != nil || len(ms) != 1 {
		t.Fatalf("measurements: %v, %v", ms, err)
	}
	if err := r.client.DeleteMeasurement(ctx, alice, ms[0].ID); err != nil {
		t.Fatal(err)
	}
	est, err = r.client.Estimates(ctx, alice, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range est.Result.Days {
		if _, ok := d.Values["pulse_wave_velocity_m_s"]; ok {
			t.Fatalf("a deleted measurement is still estimated: %+v", d)
		}
	}
}

func TestTheMetadataOfAMeasurementIsCheckedAgain(t *testing.T) {
	i := func(n int) *int { return &n }
	l := func(n int64) *int64 { return &n }
	good := func() models.Measurement {
		return models.Measurement{MeasuredAt: day(0), Source: "demo", ExternalID: "m", Method: models.MethodDevice,
			Values: map[string]float64{"weight_kg": 75}, Timezone: "Europe/Amsterdam", Attrib: 8,
			Device: &models.DeviceRef{ID: "h1", Model: "Body Scan", ModelID: i(22)},
			Meta:   map[string]models.ValueMeta{"weight_kg": {Algo: l(218300672), FM: i(131), Position: i(7), AlgoParams: []byte(`{"1":0}`), AppPlatform: i(9), AppVersion: i(3201)}}}
	}
	if m := good(); validMeasurement(&m) != nil {
		t.Fatalf("a good measurement was refused: %v", validMeasurement(&m))
	}
	for name, tc := range map[string]struct {
		mutate func(*models.Measurement)
		want   string
	}{
		"a long time zone":         {func(m *models.Measurement) { m.Timezone = strings.Repeat("x", 65) }, "timezone is limited"},
		"an attribution too large": {func(m *models.Measurement) { m.Attrib = 1001 }, "attrib is out of range"},
		"a negative attribution":   {func(m *models.Measurement) { m.Attrib = -1 }, "attrib is out of range"},
		"a long device id":         {func(m *models.Measurement) { m.Device.ID = strings.Repeat("x", 129) }, "a device id and model are limited"},
		"a long device model":      {func(m *models.Measurement) { m.Device.Model = strings.Repeat("x", 129) }, "a device id and model are limited"},
		"a model id out of range":  {func(m *models.Measurement) { m.Device.ModelID = i(-1) }, "model_id is out of range"},
		"meta of a missing value":  {func(m *models.Measurement) { m.Meta["height_m"] = models.ValueMeta{FM: i(1)} }, `meta for "height_m", which has no value`},
		"a negative fm":            {func(m *models.Measurement) { m.Meta["weight_kg"] = models.ValueMeta{FM: i(-1)} }, "meta weight_kg fm is out of range"},
		"an app version too large": {func(m *models.Measurement) { m.Meta["weight_kg"] = models.ValueMeta{AppVersion: i(1 << 40)} }, "app_version is out of range"},
		"an algo out of range":     {func(m *models.Measurement) { m.Meta["weight_kg"] = models.ValueMeta{Algo: l(-1)} }, "meta weight_kg algo is out of range"},
		"settings too long": {func(m *models.Measurement) {
			m.Meta["weight_kg"] = models.ValueMeta{AlgoParams: []byte(`"` + strings.Repeat("x", 300) + `"`)}
		}, "algo_params must be JSON"},
		"settings that are no JSON": {func(m *models.Measurement) { m.Meta["weight_kg"] = models.ValueMeta{AlgoParams: []byte(`{nope`)} }, "algo_params must be JSON"},
	} {
		t.Run(name, func(t *testing.T) {
			m := good()
			tc.mutate(&m)
			if err := validMeasurement(&m); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestTheDeviceAndMetaOfAReadingAreCheckedAndCountAsAChange(t *testing.T) {
	w, n := 75.0, 3
	r := models.ScaleReading{MeasuredAt: day(0), WeightKg: &w, Device: &models.DeviceRef{ID: "h"}, Meta: &models.ValueMeta{FM: &n}}
	if err := validScaleReading(&r); err != nil {
		t.Fatalf("a good reading was refused: %v", err)
	}
	long := r
	long.Device = &models.DeviceRef{Model: strings.Repeat("x", 129)}
	bad := r
	bad.Meta = &models.ValueMeta{FM: new(int)}
	*bad.Meta.FM = -4
	if validScaleReading(&long) == nil || validScaleReading(&bad) == nil {
		t.Error("a reading with a bad device or meta was accepted")
	}
	same, other := r, r
	other.Meta = &models.ValueMeta{FM: new(int)}
	if !sameReading(r, same) || sameReading(r, other) {
		t.Error("a change of the algorithm metadata is a change of the reading")
	}
	m := models.Measurement{MeasuredAt: day(0), Method: models.MethodDevice, Kind: models.KindScale, Values: map[string]float64{"weight_kg": 75},
		Device: &models.DeviceRef{ID: "h"}, Timezone: "UTC", Attrib: 1, Meta: map[string]models.ValueMeta{"weight_kg": {FM: &n}}}
	for name, mutate := range map[string]func(*models.Measurement){
		"time zone": func(m *models.Measurement) { m.Timezone = "Europe/Paris" },
		"attrib":    func(m *models.Measurement) { m.Attrib = 2 },
		"device":    func(m *models.Measurement) { m.Device = nil },
		"meta":      func(m *models.Measurement) { m.Meta = nil },
	} {
		c := m
		mutate(&c)
		if sameMeasurement(m, c) {
			t.Errorf("a change of the %s is not a change", name)
		}
	}
	if !sameMeasurement(m, m) {
		t.Error("the same measurement differs from itself")
	}
}

func TestMeasurementsCanBeListedByTheValuesTheyHaveWhateverTheirKind(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	alice := r.sub(0)
	req := bodyapi.ReconcileRequest{Source: "demo", Seen: []string{"w", "bp", "o", "t"}, Measurements: []models.Measurement{
		meas("w", 0, map[string]float64{"weight_kg": 70, "pulse_wave_velocity_m_s": 7.5}),
		meas("bp", 1, map[string]float64{"systolic_bp_mmhg": 120}),
		meas("o", 2, map[string]float64{"vascular_age": 40}),
		meas("t", 3, map[string]float64{"body_temperature_c": 36.6}),
	}}
	if _, err := r.client.Reconcile(ctx, alice, req); err != nil {
		t.Fatal(err)
	}
	ids := func(ms []models.Measurement) string {
		var out []string
		for _, m := range ms {
			out = append(out, m.ExternalID)
		}
		return strings.Join(out, ",")
	}
	keys := []string{"pulse_wave_velocity_m_s", "vascular_age"}
	all, next, err := r.client.Measurements(ctx, alice, bodyapi.Page{Keys: keys})
	if err != nil || next != "" || ids(all) != "o,w" {
		t.Fatalf("all of them: %s, %q, %v", ids(all), next, err)
	}
	first, next, err := r.client.Measurements(ctx, alice, bodyapi.Page{Keys: keys, Limit: 1})
	if err != nil || next == "" || ids(first) != "o" {
		t.Fatalf("first page: %s, %q, %v", ids(first), next, err)
	}
	second, next, err := r.client.Measurements(ctx, alice, bodyapi.Page{Keys: keys, Limit: 1, Before: next})
	if err != nil || ids(second) != "w" || next != "" {
		t.Fatalf("second page: %s, %q, %v", ids(second), next, err)
	}
	none, next, err := r.client.Measurements(ctx, alice, bodyapi.Page{Keys: []string{"urine_ph"}, Limit: 2})
	if err != nil || len(none) != 0 || next != "" {
		t.Fatalf("no match: %v, %q, %v", none, next, err)
	}
	// a kind and keys together: only the weigh-in has both
	both, _, err := r.client.Measurements(ctx, alice, bodyapi.Page{Keys: keys, Kind: models.KindScale, Limit: 5})
	if err != nil || ids(both) != "w" {
		t.Fatalf("kind and keys: %s, %v", ids(both), err)
	}
}

func TestAListByKeysStopsAfterTheBudgetAndGoesOnFromTheCursor(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	alice := r.sub(0)
	req := bodyapi.ReconcileRequest{Source: "demo"}
	req.Measurements = append(req.Measurements, meas("old", 0, map[string]float64{"vascular_age": 50}))
	req.Seen = append(req.Seen, "old")
	for i := 1; i <= 12; i++ {
		id := "t" + strconv.Itoa(i)
		req.Measurements = append(req.Measurements, meas(id, i, map[string]float64{"body_temperature_c": 36.6}))
		req.Seen = append(req.Seen, id)
	}
	if _, err := r.client.Reconcile(ctx, alice, req); err != nil {
		t.Fatal(err)
	}
	page, next, err := r.client.Measurements(ctx, alice, bodyapi.Page{Keys: []string{"vascular_age"}, Limit: 1})
	if err != nil || len(page) != 0 || next == "" {
		t.Fatalf("the budget is spent: %v, %q, %v", page, next, err)
	}
	page, next, err = r.client.Measurements(ctx, alice, bodyapi.Page{Keys: []string{"vascular_age"}, Limit: 1, Before: next})
	if err != nil || len(page) != 1 || page[0].ExternalID != "old" || next != "" {
		t.Fatalf("the next call finds it: %v, %q, %v", page, next, err)
	}
}

func TestAListCanLeaveOutMeasurementsWhoseValuesAreAllListed(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	alice := r.sub(0)
	req := bodyapi.ReconcileRequest{Source: "demo", Seen: []string{"pwv", "nerve", "mixed", "glucose"}, Measurements: []models.Measurement{
		meas("pwv", 0, map[string]float64{"pulse_wave_velocity_m_s": 7.5}),
		meas("nerve", 1, map[string]float64{"nerve_health_score_feet": 80}),
		meas("mixed", 2, map[string]float64{"pulse_wave_velocity_m_s": 7.5, "blood_glucose_mg_dl": 90}),
		meas("glucose", 3, map[string]float64{"blood_glucose_mg_dl": 90}),
	}}
	if _, err := r.client.Reconcile(ctx, alice, req); err != nil {
		t.Fatal(err)
	}
	without := []string{"pulse_wave_velocity_m_s", "nerve_health_score_feet"}
	ids := func(ms []models.Measurement) string {
		var out []string
		for _, m := range ms {
			out = append(out, m.ExternalID)
		}
		return strings.Join(out, ",")
	}
	all, next, err := r.client.Measurements(ctx, alice, bodyapi.Page{Without: without})
	if err != nil || next != "" || ids(all) != "glucose,mixed" {
		t.Fatalf("all of them: %s, %q, %v", ids(all), next, err)
	}
	first, next, err := r.client.Measurements(ctx, alice, bodyapi.Page{Without: without, Limit: 1})
	if err != nil || next == "" || ids(first) != "glucose" {
		t.Fatalf("first page: %s, %q, %v", ids(first), next, err)
	}
	second, next, err := r.client.Measurements(ctx, alice, bodyapi.Page{Without: without, Limit: 1, Before: next})
	if err != nil || next != "" || ids(second) != "mixed" {
		t.Fatalf("second page: %s, %q, %v", ids(second), next, err)
	}
	// with keys too: of the measurements that have glucose, those that are not only PWV
	both, _, err := r.client.Measurements(ctx, alice, bodyapi.Page{Keys: []string{"pulse_wave_velocity_m_s"}, Without: without})
	if err != nil || ids(both) != "mixed" {
		t.Fatalf("keys and without: %s, %v", ids(both), err)
	}
}
