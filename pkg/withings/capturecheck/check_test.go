package capturecheck

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
)

// yowFixture is YOW's sanitised WS-30 exchange (contracts/withings/ws30-baseline.sanitized.json).
func yowFixture(t *testing.T) scaleapi.CaptureResult {
	t.Helper()
	data, err := os.ReadFile("testdata/ws30-baseline.sanitized.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Ctp, Ind json.RawMessage
		SP       struct{ Users json.RawMessage }
		Screen   json.RawMessage `json:"screen_response"`
		Summary  json.RawMessage `json:"summary_response"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return scaleapi.CaptureResult{Ctp: doc.Ctp, Ind: doc.Ind, Users: doc.SP.Users, Screen: doc.Screen, Summary: doc.Summary}
}

func model(name string) devicemodel.Model {
	m, _ := devicemodel.Lookup(name)
	return m
}

func TestYOWsFixtureIsAcceptedPerModel(t *testing.T) {
	r := yowFixture(t)
	for _, name := range []string{"WS30", "WS50"} {
		c, err := Check(model(name), r)
		if err != nil || len(c.Users) != 4 || c.CTP != nil || c.Ind != nil || c.Screen != nil || c.Summary != nil {
			t.Fatalf("%s: %v %+v", name, err, c)
		}
	}
	for _, name := range []string{"WBS06", "WBS04"} {
		c, err := Check(model(name), r)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if c.CTP.Ngoff != 3600 || c.CTP.Dst != 1743296400 || c.Ind.TMP != 11 || c.Ind.W != 1 || len(c.Screen) == 0 || len(c.Summary) == 0 {
			t.Fatalf("%s: %+v", name, c)
		}
		u := c.Users[0]
		if u.ID != 101 || u.ShortName != "ALX" || u.Name != "Alex" || u.Sex != 1 || u.HeightM != 1.6 || u.Age != 30.25 || u.WeightKg != 65.25 || u.CS != "11,2,10,6" {
			t.Fatalf("user: %+v", u)
		}
		if !strings.Contains(string(c.Roster), `"cr":1704067200`) || strings.ContainsAny(string(c.Roster), "\n") {
			t.Fatalf("roster: %s", c.Roster)
		}
	}
}

func TestCheckRefusesWhatYOWRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		model  string
		change func(*scaleapi.CaptureResult)
		want   string
	}{
		"local roster model": {"WBS13", func(*scaleapi.CaptureResult) {}, "local users only"},
		"too large":          {"WBS06", func(r *scaleapi.CaptureResult) { r.Summary = []byte(strings.Repeat(" ", maxCapture)) }, "128 KB"},
		"no people":          {"WS30", func(r *scaleapi.CaptureResult) { r.Users = nil }, "no valid roster"},
		"no screen list": {"WBS04", func(r *scaleapi.CaptureResult) {
			r.Users = []byte(`[{"id":1,"sn":"A","sx":0,"ht":1.7,"agt":30,"wt":70}]`)
		}, "screen IDs"},
		"bad screen list": {"WBS04", func(r *scaleapi.CaptureResult) {
			r.Users = []byte(`[{"id":1,"sn":"A","sx":0,"ht":1.7,"agt":30,"wt":70,"cs":"x"}]`)
		}, "screen IDs"},
		"no settings":  {"WBS04", func(r *scaleapi.CaptureResult) { r.Ind = nil }, "no time or device settings"},
		"no screen":    {"WBS06", func(r *scaleapi.CaptureResult) { r.Screen = nil }, "lacks display"},
		"null summary": {"WBS06", func(r *scaleapi.CaptureResult) { r.Summary = []byte("null") }, "lacks display"},
		"bad screen":   {"WBS06", func(r *scaleapi.CaptureResult) { r.Screen = []byte(`{"status":1,"body":{}}`) }, "status 0"},
		"bad summary":  {"WBS04", func(r *scaleapi.CaptureResult) { r.Summary = []byte(`{"status":0,"body":{}}`) }, "must be a list"},
	} {
		r := yowFixture(t)
		c.change(&r)
		if _, err := Check(model(c.model), r); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The Body Cardio may have no display replies.
	r := yowFixture(t)
	r.Screen, r.Summary = nil, nil
	if c, err := Check(model("WBS04"), r); err != nil || c.Screen != nil || c.Summary != nil {
		t.Fatalf("%v", err)
	}
}

func TestUsers(t *testing.T) {
	good := map[string]any{"id": 1, "sn": "AB1", "sx": 0, "ht": 1.7, "agt": 30, "wt": 70}
	list := func(users ...map[string]any) []byte {
		data, _ := json.Marshal(users)
		return data
	}
	with := func(key string, value any) map[string]any {
		out := map[string]any{}
		for k, v := range good {
			out[k] = v
		}
		out[key] = value
		return out
	}
	if _, err := Users(list(good, with("id", 2))); err != nil {
		t.Fatal(err)
	}
	var nine []map[string]any
	for i := 1; i <= 9; i++ {
		nine = append(nine, with("id", i))
	}
	for name, raw := range map[string][]byte{
		"not a list": []byte(`{}`), "empty": []byte(`[]`), "nine": list(nine...), "null entry": []byte(`[null]`),
		"same id twice": list(good, good), "id 0": list(with("id", 0)), "id fraction": list(with("id", 1.5)), "id too big": list(with("id", 1<<31)),
		"long short name": list(with("sn", "ABCD")), "short name a number": list(with("sn", 1)), "sex": list(with("sx", 2)),
		"height": list(with("ht", 2.6)), "age": list(with("agt", 0)), "weight": list(with("wt", 501)), "weight a text": list(with("wt", "70")),
	} {
		if _, err := Users(raw); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestRoster(t *testing.T) {
	record := `{"id":1,"sn":"A","ht":1,"agt":1,"sx":0,"wt":1,"cr":1,"fm":3,"att":0,"cs":"2","ptf":0,"bd":0}`
	if out, err := Roster([]byte("  ")); out != nil || err != nil {
		t.Fatal(out, err)
	}
	if out, err := Roster([]byte("[ " + record + " ]")); err != nil || string(out) != "["+record+"]" {
		t.Fatal(string(out), err)
	}
	for name, raw := range map[string]string{
		"not a list": "x", "twice": "[" + record + "," + record + "]", "a member missing": "[" + strings.Replace(record, `,"ptf":0`, "", 1) + "]",
		"cs a number": "[" + strings.Replace(record, `"cs":"2"`, `"cs":2`, 1) + "]",
		"cs too long": "[" + strings.Replace(record, `"cs":"2"`, `"cs":"`+strings.Repeat("1", 32)+`"`, 1) + "]",
	} {
		if _, err := Roster([]byte(raw)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestFixture(t *testing.T) {
	if out, err := Fixture(nil, Screen); out != nil || err != nil {
		t.Fatal(out, err)
	}
	for name, c := range map[string]struct{ endpoint, raw, want string }{
		"compacted":       {Screen, `{ "status": 0, "body": {} }`, ""},
		"summary":         {Summary, `{"status":0,"body":[1,{"t36":{"d":"2024-1-1"}},{"t36":5},{"t36":{}}]}`, ""},
		"weather":         {Weather, `{"status":0,"body":{"series":[1]}}`, ""},
		"not an object":   {Screen, `[]`, "status 0"},
		"no body":         {Screen, `{"status":0}`, "status 0"},
		"no status":       {Screen, `{"body":{}}`, "status 0"},
		"bad date":        {Summary, `{"status":0,"body":[{"t36":{"d":"yesterday"}}]}`, "summary date"},
		"date a number":   {Summary, `{"status":0,"body":[{"t36":{"d":1}}]}`, "summary date"},
		"no series":       {Weather, `{"status":0,"body":{}}`, "weather series"},
		"too many series": {Weather, `{"status":0,"body":{"series":[1,2,3,4,5,6,7,8,9]}}`, "weather series"},
		"too large":       {Screen, `{"status":0,"body":"` + strings.Repeat("a", maxFixture) + `"}`, "16 KB"},
	} {
		out, err := Fixture([]byte(c.raw), c.endpoint)
		if c.want == "" && (err != nil || strings.Contains(string(out), " ")) {
			t.Errorf("%s: %s %v", name, out, err)
		}
		if c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSettings(t *testing.T) {
	ctp, ind := `{"goff":-3600,"dst":5,"ngoff":0}`, `{"fm":3,"ws":0,"tmp":11,"w":1}`
	zone, set, err := Settings([]byte(ctp), []byte(ind))
	if err != nil || zone.Goff != -3600 || zone.Dst != 5 || set.FM != 3 || set.TMP != 11 || set.W != 1 {
		t.Fatal(zone, set, err)
	}
	// The setup settings are taken together or not at all.
	if _, set, err = Settings([]byte(ctp), []byte(`{"fm":3,"ws":0,"tmp":11,"w":1,"imt":1,"f":0,"g":98067}`)); err != nil || *set.IMT != 1 || *set.F != 0 || *set.G != 98067 {
		t.Fatal(set, err)
	}
	for _, partial := range []string{`"imt":1,"f":0`, `"imt":1,"f":0,"g":1`, `"imt":-1,"f":0,"g":98067`, `"imt":1,"f":0.5,"g":98067`} {
		if _, set, err = Settings([]byte(ctp), []byte(`{"fm":3,"ws":0,"tmp":11,"w":1,`+partial+`}`)); err != nil || set.IMT != nil || set.F != nil || set.G != nil {
			t.Fatal(partial, set, err)
		}
	}
	for name, c := range map[string]struct{ ctp, ind, want string }{
		"null":     {"null", ind, "no time or device settings"},
		"no ind":   {ctp, "", "no time or device settings"},
		"goff":     {`{"goff":90000,"dst":1,"ngoff":0}`, ind, "invalid ctp.goff"},
		"fraction": {ctp, `{"fm":1.5,"ws":0,"tmp":1,"w":1}`, "invalid ind.fm"},
		"missing":  {ctp, `{"fm":1,"ws":0,"tmp":1}`, "invalid ind.w"},
		"beta":     {ctp, `{"fm":1,"ws":1,"tmp":1,"w":1}`, "beta host"},
	} {
		if _, _, err := Settings([]byte(c.ctp), []byte(c.ind)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
