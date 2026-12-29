package matproto

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
)

func TestParseSummaryReadsKnownFieldsAndKeepsRaw(t *testing.T) {
	data := `{"startdate":1766000000,"enddate":1766003600,"awake":-1,"sleep_light":100,"sleep_deep":200,
		"sleep_rem":300,"durationtobedout":400,"completed":1,"mic_muted":0,"in_progress":0,"snoring_episodes":9,
		"sdann":11,"sdnn":12,"sdnn_1":13,"sdnn_5":14,"rmssd":15,"apnea_medical_result":-1.5,
		"apnea_medical_status":2,"ahi_asleep_sum":3,"ahi_awake_sum":4,"extra":{"a":[1,2]}}`
	// Encoders from a mat are compact, but the parser keeps the text as sent.
	s, err := ParseSummary(data, testNow)
	if err != nil {
		t.Fatal(err)
	}
	ints := []struct {
		name string
		got  *int64
		want int64
	}{
		{"startdate", s.StartDate, 1766000000}, {"enddate", s.EndDate, 1766003600}, {"awake", s.Awake, -1},
		{"sleep_light", s.SleepLight, 100}, {"sleep_deep", s.SleepDeep, 200}, {"sleep_rem", s.SleepREM, 300},
		{"durationtobedout", s.DurationToBedOut, 400}, {"completed", s.Completed, 1}, {"mic_muted", s.MicMuted, 0},
		{"in_progress", s.InProgress, 0}, {"snoring_episodes", s.SnoringEpisodes, 9}, {"sdann", s.SDANN, 11},
		{"sdnn", s.SDNN, 12}, {"sdnn_1", s.SDNN1, 13}, {"sdnn_5", s.SDNN5, 14}, {"rmssd", s.RMSSD, 15},
		{"apnea_medical_status", s.ApneaMedicalStatus, 2}, {"ahi_asleep_sum", s.AHIAsleepSum, 3}, {"ahi_awake_sum", s.AHIAwakeSum, 4},
	}
	for _, f := range ints {
		if f.got == nil || *f.got != f.want {
			t.Errorf("%s = %v, want %d", f.name, f.got, f.want)
		}
	}
	if s.ApneaMedicalResult == nil || *s.ApneaMedicalResult != -1.5 || !s.Trusted || string(s.Raw) != data {
		t.Fatalf("%+v raw %s", s, s.Raw)
	}
	// null and absent members are nil
	s, err = ParseSummary(`{"startdate":null,"completed":null}`, testNow)
	if err != nil || s.StartDate != nil || s.Completed != nil || s.Raw == nil || s.Trusted {
		t.Fatalf("%+v %v", s, err)
	}
	// whitespace around the object is fine, and the raw text is still exact
	raw := ` { "startdate" : 1766000000 } `
	if s, err = ParseSummary(raw, testNow); err != nil || string(s.Raw) != raw || !s.Trusted || *s.StartDate != 1766000000 {
		t.Fatalf("%+v %v", s, err)
	}
	// the time marker says whether the times can be believed
	for _, c := range []struct {
		data    string
		trusted bool
	}{
		{`{}`, false},
		{`{"startdate":1766000000}`, true},
		{`{"enddate":1766000000}`, true},
		{`{"startdate":946684799}`, false},
		{`{"startdate":1766000000,"enddate":1766086401}`, false},
	} {
		if s, err := ParseSummary(c.data, testNow); err != nil || s.Trusted != c.trusted {
			t.Errorf("%s: %v %v", c.data, s.Trusted, err)
		}
	}
}

func TestParseSummaryRefusesBadObjects(t *testing.T) {
	for _, data := range []string{
		"", "null", "[]", "42", `"x"`, `{`, `{"startdate":"x"}`, `{"completed":true}`,
		`{"awake":1.5}`, `{"awake":1e20}`, `{"apnea_medical_result":"x"}`, `{"apnea_medical_result":{}}`,
	} {
		if _, err := ParseSummary(data, testNow); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", data, err)
		}
	}
	if _, err := ParseSummary(strings.Repeat(" ", MaxBody+1), testNow); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("%v", err)
	}
}

func TestParseActivityReadsJsonDirectFieldsAndControls(t *testing.T) {
	jsonData := `{"wakeupduration":900,"lightsleepduration":14400,"remsleepduration":6300,"deepsleepduration":6300,` +
		`"wakeupcount":3,"durationtowakeup":300,"durationtosleep":600,"snoring":120,"snoringepisodecount":2,` +
		`"mvt_active_duration":45,"hr_average":58.5,"hr_min":50,"hr_max":72,"rr_average":14.5,"rr_min":12,"rr_max":18,` +
		`"breathing_event_probability":12.5,"apnea_hypopnea_index":1.25,"mvt_score_avg":4.5,"rmssd_start_avg":34,` +
		`"rmssd_end_avg":46,"apnea_activated":true,"unknown":1}`
	body := enc("action", "update", "activityid", "42", "sessionid", "s", "userid", "7", "model", "63",
		"subcategory", "1", "startdate", "1766000000", "enddate", "1766003600", "completed", "1",
		"inprogress", "0", "snoring_enabled", "1", "debug_data", `{"snoringepisodecount":3}`, "night_events", jsonData)
	a, err := ParseActivity(parse(t, PathActivity, "", "", body), testNow)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Update || a.ActivityID != "42" || !a.Trusted || string(a.DebugData) != `{"snoringepisodecount":3}` {
		t.Fatalf("activity %+v", a)
	}
	if *a.UserID != 7 || *a.Model != 63 || *a.Subcategory != 1 || *a.StartDate != 1766000000 || *a.EndDate != 1766003600 ||
		*a.Completed != 1 || *a.InProgress != 0 || *a.SnoringEnabled != 1 {
		t.Fatalf("controls %+v", a)
	}
	d := a.Data
	if d == nil || string(d.Raw) != jsonData {
		t.Fatalf("data %+v", d)
	}
	ints := []struct {
		name string
		got  *int64
		want int64
	}{
		{"wakeupduration", d.WakeupDuration, 900}, {"lightsleepduration", d.LightSleepDuration, 14400},
		{"remsleepduration", d.REMSleepDuration, 6300}, {"deepsleepduration", d.DeepSleepDuration, 6300},
		{"wakeupcount", d.WakeupCount, 3}, {"durationtowakeup", d.DurationToWakeup, 300},
		{"durationtosleep", d.DurationToSleep, 600}, {"snoring", d.Snoring, 120},
		{"snoringepisodecount", d.SnoringEpisodeCount, 2}, {"mvt_active_duration", d.MvtActiveDuration, 45},
	}
	for _, f := range ints {
		if f.got == nil || *f.got != f.want {
			t.Errorf("%s = %v want %d", f.name, f.got, f.want)
		}
	}
	floats := []struct {
		name string
		got  *float64
		want float64
	}{
		{"hr_average", d.HRAverage, 58.5}, {"hr_min", d.HRMin, 50}, {"hr_max", d.HRMax, 72},
		{"rr_average", d.RRAverage, 14.5}, {"rr_min", d.RRMin, 12}, {"rr_max", d.RRMax, 18},
		{"breathing_event_probability", d.BreathingEventProbability, 12.5},
		{"apnea_hypopnea_index", d.ApneaHypopneaIndex, 1.25}, {"mvt_score_avg", d.MvtScoreAvg, 4.5},
		{"rmssd_start_avg", d.RMSSDStartAvg, 34}, {"rmssd_end_avg", d.RMSSDEndAvg, 46},
	}
	for _, f := range floats {
		if f.got == nil || *f.got != f.want {
			t.Errorf("%s = %v want %v", f.name, f.got, f.want)
		}
	}
	if d.ApneaActivated == nil || !*d.ApneaActivated {
		t.Fatal("apnea_activated")
	}
	// The object may travel in data or another form value that looks like one.
	for _, key := range []string{"data", "night_events", "night_events_full"} {
		a, err = ParseActivity(parse(t, PathActivity, "", "", enc("action", "store", key, `{"wakeupduration":1}`)), testNow)
		if err != nil || a.Update || a.Data == nil || *a.Data.WakeupDuration != 1 || a.Trusted {
			t.Fatalf("%s: %+v %v", key, a, err)
		}
	}
	// Several object-like values: data comes first, then night_events.
	a, err = ParseActivity(parse(t, PathActivity, "", "", enc("action", "store", "night_events", `{"wakeupduration":2}`, "data", `{"wakeupduration":3}`)), testNow)
	if err != nil || *a.Data.WakeupDuration != 3 {
		t.Fatalf("order %+v %v", a, err)
	}
	// Booleans and numbers both work for apnea_activated; 0 and 1 are the only numbers.
	for in, want := range map[string]bool{"true": true, "false": false, "1": true, "0": false} {
		a, err = ParseActivity(parse(t, PathActivity, "", "", enc("action", "store", "data", `{"apnea_activated":`+in+`}`)), testNow)
		if err != nil || a.Data.ApneaActivated == nil || *a.Data.ApneaActivated != want {
			t.Errorf("%s: %+v %v", in, a, err)
		}
	}
	a, err = ParseActivity(parse(t, PathActivity, "", "", enc("action", "store", "data", `{"apnea_activated":null}`)), testNow)
	if err != nil || a.Data.ApneaActivated != nil {
		t.Fatalf("null flag %+v %v", a, err)
	}
	// The same fields sent directly as form values.
	pairs := []string{"action", "store"}
	for _, key := range activityWhole {
		pairs = append(pairs, key, "1")
	}
	for _, key := range activityNumbers {
		pairs = append(pairs, key, "2.5")
	}
	pairs = append(pairs, "apnea_activated", "true")
	a, err = ParseActivity(parse(t, PathActivity, "", "", enc(pairs...)), testNow)
	if err != nil || a.Data == nil || a.Data.Raw != nil || *a.Data.WakeupDuration != 1 || *a.Data.MvtActiveDuration != 1 ||
		*a.Data.HRAverage != 2.5 || *a.Data.RMSSDEndAvg != 2.5 || a.Data.ApneaActivated == nil || !*a.Data.ApneaActivated {
		t.Fatalf("form activity %+v %v", a, err)
	}
	for in, want := range map[string]bool{"true": true, "1": true, "false": false, "0": false} {
		a, err = ParseActivity(parse(t, PathActivity, "", "", enc("action", "store", "apnea_activated", in)), testNow)
		if err != nil || a.Data == nil || a.Data.ApneaActivated == nil || *a.Data.ApneaActivated != want {
			t.Errorf("form flag %s: %+v %v", in, a, err)
		}
	}
	// No activity field at all leaves Data nil; debug_data is only kept when valid JSON.
	a, err = ParseActivity(parse(t, PathActivity, "", "", enc("action", "store", "debug_data", "not json", "wakeupduration", "")), testNow)
	if err != nil || a.Data != nil || a.DebugData != nil {
		t.Fatalf("empty %+v %v", a, err)
	}
	a, err = ParseActivity(parse(t, PathActivity, "", "", enc("action", "store", "debug_data", "123", "model", "63")), testNow)
	if err != nil || string(a.DebugData) != "123" || a.Data != nil {
		t.Fatalf("scalar debug %+v %v", a, err)
	}
}

func TestParseActivityRefusesBadFields(t *testing.T) {
	cases := map[string]string{
		"update without id":   enc("action", "update"),
		"id too long":         enc("action", "update", "activityid", strings.Repeat("a", 65)),
		"bad userid":          enc("action", "store", "userid", "x"),
		"bad model":           enc("action", "store", "model", "x"),
		"bad subcategory":     enc("action", "store", "subcategory", "x"),
		"bad startdate":       enc("action", "store", "startdate", "x"),
		"bad enddate":         enc("action", "store", "enddate", "x"),
		"bad completed":       enc("action", "store", "completed", "x"),
		"bad inprogress":      enc("action", "store", "inprogress", "x"),
		"bad snoring_enabled": enc("action", "store", "snoring_enabled", "x"),
		"bad json":            enc("action", "store", "data", `{"wakeupduration":`),
		"bad json member":     enc("action", "store", "data", `{"wakeupduration":"x"}`),
		"bad float member":    enc("action", "store", "data", `{"hr_average":"x"}`),
		"bad flag":            enc("action", "store", "data", `{"apnea_activated":2}`),
		"bad flag type":       enc("action", "store", "data", `{"apnea_activated":"true"}`),
		"bad form whole":      enc("action", "store", "wakeupduration", "x"),
		"bad form number":     enc("action", "store", "hr_average", "x"),
		"bad form nan":        enc("action", "store", "hr_average", "NaN"),
		"bad form inf":        enc("action", "store", "hr_average", "Inf"),
		"bad form flag":       enc("action", "store", "apnea_activated", "yes"),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseActivity(parse(t, PathActivity, "", "", body), testNow); !errors.Is(err, ErrInvalid) {
				t.Fatalf("%v", err)
			}
		})
	}
	// an array-looking value is not taken for the object; no activity fields then
	a, err := ParseActivity(parse(t, PathActivity, "", "", enc("action", "store", "data", `[1,2]`)), testNow)
	if err != nil || a.Data != nil {
		t.Fatalf("%+v %v", a, err)
	}
	// 64 characters is the longest activity id
	if _, err := ParseActivity(parse(t, PathActivity, "", "", enc("action", "update", "activityid", strings.Repeat("a", 64))), testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := parseActivityData("null"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("%v", err)
	}
	if _, err := parseActivityData(strings.Repeat(" ", MaxBody+1)); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("%v", err)
	}
}

func TestParseActivityTrustsTimesOnlyWhenThereAreTrustedOnes(t *testing.T) {
	for body, want := range map[string]bool{
		enc("action", "store"):                                               false,
		enc("action", "store", "startdate", "1766000000"):                    true,
		enc("action", "store", "enddate", "1766000000"):                      true,
		enc("action", "store", "startdate", "946684799"):                     false,
		enc("action", "store", "startdate", "1766000000", "enddate", "9999"): false,
	} {
		a, err := ParseActivity(parse(t, PathActivity, "", "", body), testNow)
		if err != nil || a.Trusted != want {
			t.Errorf("%s: %v %v", body, a.Trusted, err)
		}
	}
	a, err := ParseActivity(parse(t, PathActivity, "", "", enc("action", "store", "startdate", "0")), testNow)
	if err != nil || a.StartDate == nil || *a.StartDate != 0 || a.Trusted {
		t.Fatal(a, err)
	}
}

func TestParseEvent(t *testing.T) {
	body := enc("action", "fire", "sessionid", "s", "type", "76", "epoch", "1766000000", "userid", "42", "ttl_app", "180",
		"data", `{"a":744,"w":301}`)
	r := parse(t, PathEvent, "", "", body)
	ev, err := ParseEvent(r, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Type != EventAsleep || ev.Time != 1766000000 || !ev.Trusted || *ev.UserID != 42 || *ev.TTL != 180 ||
		string(ev.Data) != `{"a":744,"w":301}` {
		t.Fatalf("event %+v", ev)
	}
	// absent data is an empty object; absent optional fields are nil
	ev, err = ParseEvent(parse(t, PathEvent, "", "", enc("action", "fire", "type", "74", "epoch", "1")), testNow)
	if err != nil || string(ev.Data) != "{}" || ev.UserID != nil || ev.TTL != nil || ev.Trusted {
		t.Fatalf("event %+v %v", ev, err)
	}
	// an untrusted epoch is flagged, not refused
	for at, trusted := range map[string]bool{"0": false, "946684799": false, "946684800": true, "1766000000": true, "1766086401": false} {
		ev, err = ParseEvent(parse(t, PathEvent, "", "", enc("action", "fire", "type", "77", "epoch", at)), testNow)
		if err != nil || ev.Trusted != trusted {
			t.Errorf("epoch %s: %v %v", at, ev.Trusted, err)
		}
	}
	// every bad event
	cases := map[string]string{
		"no type":        enc("action", "fire", "epoch", "1766000000"),
		"no epoch":       enc("action", "fire", "type", "74"),
		"type text":      enc("action", "fire", "type", "x", "epoch", "1"),
		"type negative":  enc("action", "fire", "type", "-1", "epoch", "1"),
		"type too big":   enc("action", "fire", "type", "256", "epoch", "1"),
		"epoch text":     enc("action", "fire", "type", "74", "epoch", "x"),
		"epoch negative": enc("action", "fire", "type", "74", "epoch", "-1"),
		"epoch too big":  enc("action", "fire", "type", "74", "epoch", "4294967296"),
		"bad userid":     enc("action", "fire", "type", "74", "epoch", "1", "userid", "x"),
		"bad ttl":        enc("action", "fire", "type", "74", "epoch", "1", "ttl_app", "x"),
		"bad data":       enc("action", "fire", "type", "74", "epoch", "1", "data", "{"),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseEvent(parse(t, PathEvent, "", "", body), testNow); !errors.Is(err, ErrInvalid) {
				t.Fatalf("%v", err)
			}
		})
	}
	// The body limit of the route makes the data-length branch reachable only through a direct Form.
	f, _ := scaleproto.ParseForm(enc("type", "1", "epoch", "1", "data", `"`+strings.Repeat("a", MaxBody)+`"`), nil)
	if _, err := ParseEvent(&Request{Form: f}, testNow); !errors.Is(err, ErrInvalid) {
		t.Fatalf("%v", err)
	}
}

func FuzzParseSummary(f *testing.F) {
	f.Add(`{"startdate":1766000000,"enddate":1766003600,"awake":1,"apnea_medical_result":1.5}`)
	f.Add(`{}`)
	f.Add(`null`)
	f.Add(`[`)
	f.Fuzz(func(t *testing.T, data string) {
		s, err := ParseSummary(data, testNow)
		if err != nil {
			if s.Raw != nil {
				t.Fatalf("summary beside an error: %+v", s)
			}
			return
		}
		if !json.Valid(s.Raw) {
			t.Fatal("raw is not JSON")
		}
		again, err := ParseSummary(data, testNow)
		if err != nil || !reflect.DeepEqual(s, again) {
			t.Fatal("parsing is not deterministic")
		}
	})
}

func FuzzParseActivity(f *testing.F) {
	f.Add([]byte(enc("action", "store", "night_events", `{"wakeupduration":1,"hr_average":2.5}`)))
	f.Add([]byte(enc("action", "update", "activityid", "1", "debug_data", `{"x":1}`)))
	f.Add([]byte("action=store&wakeupduration=x"))
	f.Fuzz(func(t *testing.T, body []byte) {
		r, err := Parse("POST", PathActivity, "", "", body)
		if err != nil {
			return
		}
		a, err := ParseActivity(r, testNow)
		if err != nil {
			return
		}
		if a.Update && a.ActivityID == "" {
			t.Fatal("an update without an activity id")
		}
		if a.DebugData != nil && !json.Valid(a.DebugData) {
			t.Fatal("debug data is not JSON")
		}
		if a.Data != nil && a.Data.Raw != nil && !json.Valid(a.Data.Raw) {
			t.Fatal("activity raw is not JSON")
		}
	})
}

func FuzzParseEvent(f *testing.F) {
	f.Add([]byte(enc("action", "fire", "type", "74", "epoch", "1766000000", "data", `{"startdate":1}`)))
	f.Add([]byte("action=fire&type=255&epoch=0"))
	f.Add([]byte("action=fire"))
	f.Fuzz(func(t *testing.T, body []byte) {
		r, err := Parse("POST", PathEvent, "", "", body)
		if err != nil {
			return
		}
		ev, err := ParseEvent(r, testNow)
		if err != nil {
			return
		}
		if !json.Valid(ev.Data) {
			t.Fatal("event data is not JSON")
		}
	})
}
