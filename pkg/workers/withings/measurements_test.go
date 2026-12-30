package withings

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
)

func pos(n int) *int { return &n }

func TestMapMeasurementsKeepsEveryFetchedValueUnderItsKey(t *testing.T) {
	at := ts("2026-03-01T07:00").Unix()
	groups := []measureGroup{
		{GrpID: 1, Category: 1, Date: at, Raw: json.RawMessage(`{"grpid":1}`), Measures: []measure{
			{Value: 12050, Type: 10, Unit: -2}, {Value: 80, Type: 9, Unit: 0}, {Value: 61, Type: 11, Unit: 0},
			{Value: 99, Type: 54, Unit: 0}}}, // SpO2 is kept too
		{GrpID: 2, Category: 1, Date: at + 60, Measures: []measure{
			{Value: 4125, Type: 174, Unit: -3, Position: pos(3)}, {Value: 8, Type: 91, Unit: 0}}},
		{GrpID: 3, Category: 1, Attrib: 2, Date: at + 120, Measures: []measure{{Value: 3660, Type: 71, Unit: -2}}}, // typed in
		{GrpID: 4, Category: 1, Attrib: 1, Date: at + 180, Measures: []measure{{Value: 8, Type: 91, Unit: 0}}},     // guest
		{GrpID: 5, Category: 2, Date: at + 240, Measures: []measure{{Value: 8, Type: 91, Unit: 0}}},                // goal
		{GrpID: 6, Category: 1, Date: at + 300, Measures: []measure{{Value: 4321, Type: 999, Unit: -1}}},           // a type without a name
		{GrpID: 8, Category: 1, Date: at + 360},                                              // no values at all
		{GrpID: 7, Category: 1, Date: 0, Measures: []measure{{Value: 8, Type: 91, Unit: 0}}}, // no time
	}
	got := mapMeasurements(groups)
	if len(got) != 4 {
		t.Fatalf("got %d measurements: %+v", len(got), got)
	}
	want := []struct {
		id     string
		method string
		values map[string]float64
	}{
		{"1", models.MethodDevice, map[string]float64{"systolic_bp_mmhg": 120.5, "diastolic_bp_mmhg": 80, "heart_pulse_bpm": 61, "spo2_pct": 99}},
		{"2", models.MethodDevice, map[string]float64{"fat_mass_left_arm_kg": 4.125, "pulse_wave_velocity_m_s": 8}},
		{"3", models.MethodManualEntry, map[string]float64{"body_temperature_c": 36.6}},
		{"6", models.MethodDevice, map[string]float64{"withings_type_999": 432.1}},
	}
	for i, w := range want {
		m := got[i]
		if m.ExternalID != w.id || m.Method != w.method || m.Source != Provider || !reflect.DeepEqual(m.Values, w.values) {
			t.Errorf("measurement %d = %+v, want %+v", i, m, w)
		}
	}
	if string(got[0].Raw) != `{"grpid":1}` || !got[0].MeasuredAt.Equal(ts("2026-03-01T07:00")) {
		t.Errorf("raw or time: %+v", got[0])
	}
}

func TestMapMeasurementsKeepsEachSegmentsImpedanceUnderItsOwnKey(t *testing.T) {
	at := ts("2026-03-01T07:00").Unix()
	groups := []measureGroup{
		{GrpID: 1, Category: 1, Date: at, Measures: []measure{
			{Value: 500, Type: 177, Unit: 0, Position: pos(3)},  // left arm
			{Value: 600, Type: 177, Unit: 0, Position: pos(10)}, // left leg
			{Value: 700, Type: 177, Unit: 0, Position: pos(50)}, // a position without a name
			{Value: 800, Type: 177, Unit: 0},                    // no position: the whole body
		}},
	}
	got := mapMeasurements(groups)
	if len(got) != 1 {
		t.Fatalf("got %d measurements: %+v", len(got), got)
	}
	want := map[string]float64{
		"impedance_50k_left_arm_ohm": 500,
		"impedance_50k_left_leg_ohm": 600,
		"impedance_50k_ohm_p50":      700,
		"impedance_50k_ohm":          800,
	}
	if !reflect.DeepEqual(got[0].Values, want) {
		t.Errorf("values = %+v, want %+v", got[0].Values, want)
	}
}

func TestAGroupKeepsItsRawFormWithEveryFieldAndMeasure(t *testing.T) {
	const in = `{"grpid": 5, "attrib": 0, "date": 1772348400, "category": 1, "timezone": "Europe/Amsterdam",
		"deviceid": "d1", "model": "Body Scan", "modelid": 21, "modified": 1772348460, "brand_new": {"x": [1, 2]},
		"measures": [{"value": 12000, "type": 10, "unit": -2, "algo": 3, "fm": 131, "fw": 7},
		{"value": 98, "type": 54, "unit": 0}, {"value": 7, "type": 999, "unit": 0}]}`
	var g measureGroup
	if err := json.Unmarshal([]byte(in), &g); err != nil {
		t.Fatal(err)
	}
	if g.GrpID != 5 || len(g.Measures) != 3 {
		t.Fatalf("group: %+v", g)
	}
	var want bytes.Buffer
	if err := json.Compact(&want, []byte(in)); err != nil {
		t.Fatal(err)
	}
	if string(g.Raw) != want.String() {
		t.Errorf("raw is not the group as sent:\n got %s\nwant %s", g.Raw, want.String())
	}
	var bare measureGroup
	if err := json.Unmarshal([]byte(`{ "grpid": 1 }`), &bare); err != nil || string(bare.Raw) != `{"grpid":1}` {
		t.Errorf("bare group: %s, %v", bare.Raw, err)
	}
	// a group that is not a group is refused
	if err := json.Unmarshal([]byte(`{"grpid":"x"}`), &bare); err == nil {
		t.Error("a group with a text id was accepted")
	}
}

func TestAGroupTooLargeToKeepRawIsStillMapped(t *testing.T) {
	big := strings.Repeat("x", models.MaxMeasurementRaw)
	in := `{"grpid":1,"date":1772348400,"category":1,"note":"` + big + `","measures":[{"value":8,"type":91,"unit":0}]}`
	var g measureGroup
	if err := json.Unmarshal([]byte(in), &g); err != nil || g.Raw != nil {
		t.Fatalf("raw of %d bytes was kept: %v", len(g.Raw), err)
	}
	if ms := mapMeasurements([]measureGroup{g}); len(ms) != 1 || ms[0].Raw != nil || ms[0].Values["pulse_wave_velocity_m_s"] != 8 {
		t.Errorf("measurements: %+v", ms)
	}
}

func TestAnImportReturnsTheMeasurementsOfEveryGroupBesideTheReadings(t *testing.T) {
	w, f, rec := setup(t)
	f.groups = []measureGroup{
		grp(1, "2026-03-01T07:00", 80500),
		{GrpID: 2, Category: 1, Date: ts("2026-03-01T09:00").Unix(), Measures: []measure{
			{Value: 121, Type: 10, Unit: 0}, {Value: 79, Type: 9, Unit: 0}, {Value: 97, Type: 54, Unit: 0}}},
	}
	res, err := w.importReadings(context.Background(), workerapi.ImportPayload{App: app, Credentials: creds(t, fresh())}, rec.save)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Readings) != 1 || len(res.Seen) != 2 || len(res.Measurements) != 2 {
		t.Fatalf("result: %d readings, %d seen, %d measurements", len(res.Readings), len(res.Seen), len(res.Measurements))
	}
	bp := res.Measurements[1]
	if bp.ExternalID != "2" || bp.Values["systolic_bp_mmhg"] != 121 || bp.Values["diastolic_bp_mmhg"] != 79 || bp.Values["spo2_pct"] != 97 || len(bp.Values) != 3 {
		t.Errorf("blood pressure: %+v", bp)
	}
	if !strings.Contains(string(bp.Raw), `"type":54`) || !strings.Contains(string(bp.Raw), `"type":10`) {
		t.Errorf("raw: %s", bp.Raw)
	}
	if res.Measurements[0].Values["weight_kg"] != 80.5 {
		t.Errorf("the weigh-in is also a measurement: %+v", res.Measurements[0])
	}
}

func TestAGroupKeepsTheDeviceAndTheMetadataOfEachValueBesideTheValue(t *testing.T) {
	in := `{"grpid":7,"attrib":8,"date":1772348400,"category":1,"timezone":"Europe/Amsterdam","hash_deviceid":"h1",
		"model":"Body Scan","modelid":22,"measures":[
		{"value":75617,"type":1,"unit":-3,"algo":218300672,"fm":131},
		{"value":3680,"type":173,"unit":-3,"position":12,"algo":218300672,"fm":131},
		{"value":7000,"type":170,"unit":-3}]}`
	var g measureGroup
	if err := json.Unmarshal([]byte(in), &g); err != nil {
		t.Fatal(err)
	}
	ms := mapMeasurements([]measureGroup{g})
	if len(ms) != 1 {
		t.Fatalf("measurements: %+v", ms)
	}
	m := ms[0]
	if m.Device == nil || m.Device.ID != "h1" || m.Device.Model != "Body Scan" || *m.Device.ModelID != 22 || m.Timezone != "Europe/Amsterdam" || m.Attrib != 8 {
		t.Errorf("device, time zone and attribution: %+v", m)
	}
	if v := m.Meta["weight_kg"]; v.AlgoVersion() != "13.3.1.0" || *v.FM != 131 {
		t.Errorf("weight meta: %+v", v)
	}
	if v := m.Meta["fat_free_mass_trunk_kg"]; v.AlgoVersion() != "13.3.1.0" || *v.Position != 12 {
		t.Errorf("segment meta: %+v", v)
	}
	if _, ok := m.Meta["visceral_fat_index"]; ok {
		t.Errorf("a value without metadata has an entry: %+v", m.Meta)
	}
	// the readings carry the device and the version of the algorithm that calculated them
	rs, _ := mapGroups([]measureGroup{g})
	if len(rs) != 1 || rs[0].Device == nil || rs[0].Device.Model != "Body Scan" || rs[0].Meta == nil || rs[0].Meta.AlgoVersion() != "13.3.1.0" {
		t.Errorf("readings: %+v", rs)
	}
}

func TestAGroupWithMetadataWeDoNotUnderstandStillGivesItsValues(t *testing.T) {
	// the model is a number here: the metadata cannot be read, the values still can
	in := `{"grpid":7,"date":1772348400,"category":1,"model":5,"measures":[{"value":75617,"type":1,"unit":-3,"fm":3}]}`
	var g measureGroup
	if err := json.Unmarshal([]byte(in), &g); err != nil {
		t.Fatal(err)
	}
	ms := mapMeasurements([]measureGroup{g})
	if len(ms) != 1 || ms[0].Values["weight_kg"] != 75.617 || ms[0].Device != nil || ms[0].Meta != nil {
		t.Errorf("measurements: %+v", ms)
	}
	if rs, _ := mapGroups([]measureGroup{g}); len(rs) != 1 || rs[0].Device != nil || rs[0].Meta != nil {
		t.Errorf("readings: %+v", rs)
	}
}

func TestAGroupTooLargeToKeepRawStillKeepsItsMetadata(t *testing.T) {
	big := strings.Repeat("x", models.MaxMeasurementRaw)
	in := `{"grpid":1,"date":1772348400,"category":1,"note":"` + big + `","hash_deviceid":"h","measures":[{"value":8,"type":91,"unit":0,"algo":3}]}`
	var g measureGroup
	if err := json.Unmarshal([]byte(in), &g); err != nil {
		t.Fatal(err)
	}
	ms := mapMeasurements([]measureGroup{g})
	if len(ms) != 1 || ms[0].Raw != nil || ms[0].Device == nil || ms[0].Meta["pulse_wave_velocity_m_s"].AlgoVersion() != "0.0.0.3" {
		t.Errorf("measurements: %+v", ms)
	}
}
