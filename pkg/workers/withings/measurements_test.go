package withings

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
)

func pos(n int) *int { return &n }

func TestTheFetchedTypesAreTheCatalogueAndNoSpO2GlucoseOrUrine(t *testing.T) {
	list := "," + models.FetchedMeasureTypes() + ","
	for _, banned := range []string{",54,", ",182,", ",302,", ",147,", ",204,"} {
		if strings.Contains(list, banned) {
			t.Errorf("%s is fetched", banned)
		}
	}
	for _, want := range []string{",9,", ",10,", ",12,", ",71,", ",91,", ",155,", ",173,"} {
		if !strings.Contains(list, want) {
			t.Errorf("%s is not fetched", want)
		}
	}
}

func TestMapMeasurementsKeepsEveryFetchedValueUnderItsKey(t *testing.T) {
	at := ts("2026-03-01T07:00").Unix()
	groups := []measureGroup{
		{GrpID: 1, Category: 1, Date: at, Raw: json.RawMessage(`{"grpid":1}`), Measures: []measure{
			{Value: 12050, Type: 10, Unit: -2}, {Value: 80, Type: 9, Unit: 0}, {Value: 61, Type: 11, Unit: 0},
			{Value: 99, Type: 54, Unit: 0}}}, // SpO2 is not fetched
		{GrpID: 2, Category: 1, Date: at + 60, Measures: []measure{
			{Value: 4125, Type: 174, Unit: -3, Position: pos(3)}, {Value: 8, Type: 91, Unit: 0}}},
		{GrpID: 3, Category: 1, Attrib: 2, Date: at + 120, Measures: []measure{{Value: 3660, Type: 71, Unit: -2}}}, // typed in
		{GrpID: 4, Category: 1, Attrib: 1, Date: at + 180, Measures: []measure{{Value: 8, Type: 91, Unit: 0}}},     // guest
		{GrpID: 5, Category: 2, Date: at + 240, Measures: []measure{{Value: 8, Type: 91, Unit: 0}}},                // goal
		{GrpID: 6, Category: 1, Date: at + 300, Measures: []measure{{Value: 99, Type: 54, Unit: 0}}},               // nothing fetched
		{GrpID: 7, Category: 1, Date: 0, Measures: []measure{{Value: 8, Type: 91, Unit: 0}}},                       // no time
	}
	got := mapMeasurements(groups)
	if len(got) != 3 {
		t.Fatalf("got %d measurements: %+v", len(got), got)
	}
	want := []struct {
		id     string
		method string
		values map[string]float64
	}{
		{"1", models.MethodDevice, map[string]float64{"systolic_bp_mmhg": 120.5, "diastolic_bp_mmhg": 80, "heart_pulse_bpm": 61}},
		{"2", models.MethodDevice, map[string]float64{"fat_mass_segment_p3": 4.125, "pulse_wave_velocity_m_s": 8}},
		{"3", models.MethodManualEntry, map[string]float64{"body_temperature_c": 36.6}},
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

func TestAGroupKeepsItsRawFormWithoutTheTypesThatAreNotFetched(t *testing.T) {
	const in = `{"grpid": 5, "attrib": 0, "date": 1772348400, "category": 1, "timezone": "Europe/Amsterdam", "measures": [
		{"value": 12000, "type": 10, "unit": -2}, {"value": 98, "type": 54, "unit": 0}, {"value": 80, "type": 9, "unit": 0}]}`
	var g measureGroup
	if err := json.Unmarshal([]byte(in), &g); err != nil {
		t.Fatal(err)
	}
	if g.GrpID != 5 || len(g.Measures) != 3 {
		t.Fatalf("group: %+v", g)
	}
	var raw struct {
		Grpid    int64            `json:"grpid"`
		Timezone string           `json:"timezone"`
		Measures []map[string]int `json:"measures"`
	}
	if err := json.Unmarshal(g.Raw, &raw); err != nil {
		t.Fatalf("raw %s: %v", g.Raw, err)
	}
	if raw.Grpid != 5 || raw.Timezone != "Europe/Amsterdam" || len(raw.Measures) != 2 || raw.Measures[0]["type"] != 10 || raw.Measures[1]["type"] != 9 {
		t.Errorf("raw = %s", g.Raw)
	}
	if strings.Contains(string(g.Raw), `"type":54`) {
		t.Errorf("the SpO2 value is in raw: %s", g.Raw)
	}
	// without measures at all the raw form has an empty list
	var bare measureGroup
	if err := json.Unmarshal([]byte(`{"grpid":1}`), &bare); err != nil || string(bare.Raw) != `{"grpid":1,"measures":[]}` {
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
	if bp.ExternalID != "2" || bp.Values["systolic_bp_mmhg"] != 121 || bp.Values["diastolic_bp_mmhg"] != 79 || len(bp.Values) != 2 {
		t.Errorf("blood pressure: %+v", bp)
	}
	if strings.Contains(string(bp.Raw), `"type":54`) || !strings.Contains(string(bp.Raw), `"type":10`) {
		t.Errorf("raw: %s", bp.Raw)
	}
	if res.Measurements[0].Values["weight_kg"] != 80.5 {
		t.Errorf("the weigh-in is also a measurement: %+v", res.Measurements[0])
	}
}
