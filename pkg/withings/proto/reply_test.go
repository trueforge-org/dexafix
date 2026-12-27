package scaleproto

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
)

func check(t *testing.T, label string, r Reply, status int, body string) {
	t.Helper()
	if r.Status != status || string(r.Body) != body {
		t.Errorf("%s:\n got %d %q\nwant %d %q", label, r.Status, r.Body, status, body)
	}
	// every reply is compact ASCII JSON (the replayed fixtures are the one exception, tested apart)
	for _, b := range r.Body {
		if b >= 0x80 {
			t.Errorf("%s: non-ASCII byte in %q", label, r.Body)
			break
		}
	}
	if !json.Valid(r.Body) {
		t.Errorf("%s: not JSON: %q", label, r.Body)
	}
}

func TestOnceAndProbeReplies(t *testing.T) {
	check(t, "once", OnceReply("0123456789abcdef01234567"), 200, `{"status":0,"body":{"once":"0123456789abcdef01234567"}}`)
	check(t, "probe", ProbeReply(), 200, `{"status":0}`)
}

func TestSessionReplyOfAWBS13MatchesTheDesign(t *testing.T) {
	user, _ := NewRosterEntry(model(t, "WBS13"), RosterUser{ID: 17, ShortName: "ALX", Name: "Alex", HeightCM: 180, AgeYears: 40.2, ReferenceKg: 73, ReferenceAt: 1765000000}, now2026)
	in := SessionInput{
		SessionID: "aabbccddeeff001122334455", UTC: 1766000000, CTP: &CTP{3600, 1774746000, 7200},
		Users: []RosterEntry{user}, FeatureMask: 5, BetaWS: 1, TempCode: 9, WeightCode: 8,
	}
	check(t, "WBS13", SessionReply(model(t, "WBS13"), in), 200,
		`{"status":0,"body":{"sessionid":"aabbccddeeff001122334455","syp":{"utc":1766000000},"ctp":{"goff":3600,"dst":1774746000,"ngoff":7200},`+
			`"ind":{"stp":0,"fm":5,"ws":1},"sp":{"users":[{"id":17,"sn":"ALX","fn":"Alex","ht":1.8,"agt":40.2,"sx":0,"wt":73,"cr":1765000000,"fm":3,"att":0,"cs":"2,1,3"}]}}}`+"\n")
}

func TestSessionReplyShapePerModel(t *testing.T) {
	in := SessionInput{SessionID: "s", UTC: 7, FeatureMask: 5, BetaWS: 1, TempCode: 9, WeightCode: 8}
	check(t, "WBS05 full ind, no ctp, no sp", SessionReply(model(t, "WBS05"), in), 200,
		`{"status":0,"body":{"sessionid":"s","syp":{"utc":7},"ind":{"stp":0,"fm":5,"ws":1,"tmp":9,"w":8}}}`+"\n")
	in.Users = []RosterEntry{}
	in.CTP = &CTP{0, 0, 0}
	check(t, "WBS06 empty roster", SessionReply(model(t, "WBS06"), in), 200,
		`{"status":0,"body":{"sessionid":"s","syp":{"utc":7},"ctp":{"goff":0,"dst":0,"ngoff":0},"ind":{"stp":0,"fm":5,"ws":1,"tmp":9,"w":8},"sp":{"users":[]}}}`+"\n")
	in.TempCode, in.WeightCode = 0, 0
	check(t, "WBS04 zero codes are sent", SessionReply(model(t, "WBS04"), in), 200,
		`{"status":0,"body":{"sessionid":"s","syp":{"utc":7},"ctp":{"goff":0,"dst":0,"ngoff":0},"ind":{"stp":0,"fm":5,"ws":1,"tmp":0,"w":0},"sp":{"users":[]}}}`+"\n")
	// the classic models: no ind, no newline
	check(t, "WS30", SessionReply(model(t, "WS30"), SessionInput{SessionID: "s", UTC: 7}), 200, `{"status":0,"body":{"sessionid":"s","syp":{"utc":7}}}`)
	check(t, "WS50 with a roster and a zone", SessionReply(model(t, "WS50"), SessionInput{SessionID: "s", UTC: 7, CTP: &CTP{-18000, 1, -14400}, Users: []RosterEntry{}}), 200,
		`{"status":0,"body":{"sessionid":"s","syp":{"utc":7},"ctp":{"goff":-18000,"dst":1,"ngoff":-14400},"sp":{"users":[]}}}`)
}

func TestErrorRepliesCarryTheStatus(t *testing.T) {
	check(t, "403", ErrorReply(model(t, "WS30"), 403, TextAuthFailed), 403, `{"status":403,"error":"session authentication failed"}`)
	check(t, "503", ErrorReply(model(t, "WBS13"), 503, TextNotConfigured), 503, `{"status":503,"error":"scale settings or display fixtures not configured"}`+"\n")
	check(t, "413", BareErrorReply(devicemodel.Model{}, 413, TextBodyTooLarge), 413, `{"error":"body too large"}`)
	check(t, "429", BareErrorReply(model(t, "WBS13"), 429, TextTooManyCodes), 429, `{"error":"too many challenges"}`+"\n")
	// text is escaped like JSON.stringify and json.dumps(ensure_ascii=True): no HTML escaping, \u for non-ASCII, pairs beyond the BMP
	check(t, "escape", ErrorReply(devicemodel.Model{}, 400, "<a&b> \u00e9 \U0001F600 \"q\" \\ \n"), 400,
		`{"status":400,"error":"<a&b> \u00e9 \ud83d\ude00 \"q\" \\ \n"}`)
}

func TestSessionRefusalOfAnUnconfiguredScale(t *testing.T) {
	full := SessionState{SettingsReady: true, HasScreenFixture: true, HasSummaryFixture: true}
	for _, c := range []struct {
		model   string
		state   SessionState
		refused bool
	}{
		{"WBS06", full, false},
		{"WBS06", SessionState{SettingsReady: false, HasScreenFixture: true, HasSummaryFixture: true}, true},
		{"WBS06", SessionState{SettingsReady: true, HasSummaryFixture: true}, true},
		{"WBS06", SessionState{SettingsReady: true, HasScreenFixture: true}, true},
		{"WBS13", SessionState{SettingsReady: true}, false},
		{"WBS13", SessionState{}, true},
		{"WBS04", SessionState{SettingsReady: true}, false},
		{"WBS05S", SessionState{}, true},
		{"WS30", SessionState{}, false},
		{"WS50", SessionState{}, false},
	} {
		r, refused := SessionRefusal(model(t, c.model), c.state)
		if refused != c.refused || (refused && r.Status != 503) {
			t.Errorf("%s %+v: %v", c.model, c.state, refused)
		}
	}
	r, _ := SessionRefusal(model(t, "WBS06"), SessionState{})
	check(t, "text", r, 503, `{"status":503,"error":"scale settings or display fixtures not configured"}`+"\n")
}

func TestMeasureAndSimpleReplies(t *testing.T) {
	check(t, "WBS13 measure", MeasureReply(model(t, "WBS13"), 1766000000), 200, `{"status":0}`+"\n")
	check(t, "WS30 measure", MeasureReply(model(t, "WS30"), 1766000000), 200, `{"status":0,"body":[{"updatetime":1766000000,"measuregrps":[]}]}`)
	check(t, "WS50 measure", MeasureReply(model(t, "WS50"), 5), 200, `{"status":0,"body":[{"updatetime":5,"measuregrps":[]}]}`)
	check(t, "event", EventReply(model(t, "WBS06")), 200, `{"status":0}`+"\n")
	check(t, "delete", DeleteReply(model(t, "WS30")), 200, `{"status":0}`)
}

func TestScreenReply(t *testing.T) {
	users := []RosterEntry{{ID: 17, CS: "2,1,3"}, {ID: 18, CS: "garbage"}, {ID: 19, CS: ""}}
	want := `{"status":0,"body":{"device":[],"user":[` +
		`{"userid":17,"screens":[{"id":2,"src":1,"embid":2,"rk":1},{"id":1,"src":1,"embid":1,"rk":2},{"id":3,"src":1,"embid":3,"rk":3}]},` +
		`{"userid":18,"screens":[{"id":2,"src":1,"embid":2,"rk":1}]},` +
		`{"userid":19,"screens":[]}]}}`
	for _, name := range []string{"WBS13", "WBS05", "WBS05S", "WBS04"} {
		nl := "\n"
		check(t, name, ScreenReply(model(t, name), users, []byte(`{"ignored":1}`)), 200, want+nl)
	}
	check(t, "no users", ScreenReply(model(t, "WBS13"), nil, nil), 200, `{"status":0,"body":{"device":[],"user":[]}}`+"\n")
	// the others replay what was captured, byte for byte
	captured := []byte(`{"status":0,"body":{"device":[{"x":"é"}]}}`)
	for _, name := range []string{"WBS06", "WS30", "WS50"} {
		r := ScreenReply(model(t, name), users, captured)
		if r.Status != 200 || string(r.Body) != string(captured) {
			t.Errorf("%s: %d %q", name, r.Status, r.Body)
		}
		check(t, name+" without a fixture", ScreenReply(model(t, name), users, nil), 503, `{"status":503,"error":"screen fixture not configured"}`+strings.Repeat("\n", map[bool]int{true: 1}[!model(t, name).Classic()]))
	}
	// the replay is a copy
	r := ScreenReply(model(t, "WBS06"), nil, captured)
	r.Body[0] = 'X'
	if captured[0] != '{' {
		t.Error("the fixture was shared")
	}
}

func TestSummaryAndWeatherReplies(t *testing.T) {
	for name, want := range map[string]string{"WBS13": "\n", "WBS05": "\n", "WBS04": "\n", "WS30": "", "WS50": ""} {
		check(t, name+" summary", SummaryReply(model(t, name), []byte("ignored")), 200, `{"status":0,"body":[]}`+want)
	}
	captured := []byte(`{"status":0,"body":[{"a":1}]}`)
	if r := SummaryReply(model(t, "WBS06"), captured); r.Status != 200 || string(r.Body) != string(captured) {
		t.Errorf("WBS06 summary: %q", r.Body)
	}
	check(t, "WBS06 no summary", SummaryReply(model(t, "WBS06"), nil), 503, `{"status":503,"error":"summary fixture not configured"}`+"\n")

	for name, want := range map[string]string{
		"WBS13": `{"status":0,"body":{}}` + "\n", "WBS04": `{"status":0,"body":{}}` + "\n",
		"WBS05": `{"status":0,"body":{"series":[]}}` + "\n", "WBS05S": `{"status":0,"body":{"series":[]}}` + "\n",
		"WBS06": `{"status":0,"body":{"series":[]}}` + "\n", "WS30": `{"status":0,"body":{"series":[]}}`, "WS50": `{"status":0,"body":{"series":[]}}`,
	} {
		check(t, name+" weather", WeatherReply(model(t, name)), 200, want)
	}
}

func TestQueryReplyIsForTheWBS13Only(t *testing.T) {
	wbs13 := model(t, "WBS13")
	q := func(s string) Form { f, _ := ParseForm(s, nil); return f }
	check(t, "update", QueryReply(wbs13, EndpointUpdate, q("action=getlastupdate&objects=devices")), 200, `{"status":0,"body":{"devices":[]}}`+"\n")
	check(t, "feature", QueryReply(wbs13, EndpointFeature, q("action=getbydevice")), 200, `{"status":0,"body":{"device_features":[],"user_features":[]}}`+"\n")
	check(t, "content", QueryReply(wbs13, EndpointScreen, q("action=getcontentbydeviceid")), 200, `{"status":0,"body":{"user_screens":[]}}`+"\n")
	for label, r := range map[string]Reply{
		"objects":    QueryReply(wbs13, EndpointUpdate, q("action=getlastupdate&objects=users")),
		"no objects": QueryReply(wbs13, EndpointUpdate, q("action=getlastupdate")),
		"action":     QueryReply(wbs13, EndpointFeature, q("action=getlastupdate")),
		"endpoint":   QueryReply(wbs13, EndpointUpdate, q("action=getbydevice")),
		"screen":     QueryReply(wbs13, EndpointScreen, q("action=getbydeviceid")),
	} {
		check(t, label, r, 400, `{"status":400,"error":"unsupported action"}`+"\n")
	}
	for _, name := range []string{"WBS05", "WBS06", "WBS04", "WS30", "WS50"} {
		r := QueryReply(model(t, name), EndpointFeature, q("action=getbydevice"))
		if r.Status != 403 || !strings.Contains(string(r.Body), "invalid session") {
			t.Errorf("%s: %d %q", name, r.Status, r.Body)
		}
	}
}

func TestFrameWritesTheBytesOfTheCaptureTool(t *testing.T) {
	at := time.Date(2026, 12, 16, 15, 4, 5, 0, time.UTC)
	body := []byte(`{"status":0}` + "\n")
	want := "HTTP/1.1 200 OK\r\nDate: Wed, 16 Dec 2026 15:04:05 GMT\r\nContent-Type: application/json\r\nContent-Length: 13\r\n" +
		"Cache-Control: no-store\r\nConnection: keep-alive\r\n\r\n" + string(body)
	if got := FrameAt(at, 200, "", body, false); string(got) != want {
		t.Errorf("%q", got)
	}
	closed := FrameAt(at.In(time.FixedZone("x", 7200)), 503, "", nil, true)
	if string(closed) != "HTTP/1.1 503 Service Unavailable\r\nDate: Wed, 16 Dec 2026 15:04:05 GMT\r\nContent-Type: application/json\r\nContent-Length: 0\r\n"+
		"Cache-Control: no-store\r\nConnection: close\r\n\r\n" {
		t.Errorf("%q", closed)
	}
	for status, reason := range map[int]string{400: "Bad Request", 403: "Forbidden", 404: "Not Found", 413: "Payload Too Large", 429: "Too Many Requests", 500: "Internal Server Error", 418: "Status"} {
		if got := string(FrameAt(at, status, "", nil, false)); !strings.HasPrefix(got, "HTTP/1.1 "+itoa(status)+" "+reason+"\r\n") {
			t.Errorf("%d: %q", status, got)
		}
	}
	// Frame uses the clock of now
	live := string(Frame(200, []byte("x"), true))
	if !strings.HasPrefix(live, "HTTP/1.1 200 OK\r\nDate: ") || !strings.HasSuffix(live, " GMT\r\nContent-Type: application/json\r\nContent-Length: 1\r\nCache-Control: no-store\r\nConnection: close\r\n\r\nx") {
		t.Errorf("%q", live)
	}
	if d := strings.TrimSuffix(strings.TrimPrefix(strings.Split(live, "\r\n")[1], "Date: "), " GMT"); true {
		parsed, err := time.Parse("Mon, 02 Jan 2006 15:04:05", d)
		if err != nil || time.Since(parsed) > time.Minute+2*time.Hour || time.Until(parsed) > time.Minute {
			t.Errorf("the date %q is off: %v", d, err)
		}
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestPlainFramesOfTheLocalListener(t *testing.T) {
	at := time.Date(2026, 12, 16, 15, 4, 5, 0, time.UTC)
	for status, text := range map[int]string{403: "Unrecognized Host header", 404: "Not Found", 413: "Request too large"} {
		got := string(PlainFrame(at, status, true))
		if !strings.Contains(got, "Content-Type: text/plain\r\n") || !strings.HasSuffix(got, "\r\n\r\n"+text) || !strings.Contains(got, "Content-Length: "+itoa(len(text))+"\r\n") {
			t.Errorf("%d: %q", status, got)
		}
	}
}

func TestWantsClose(t *testing.T) {
	for _, c := range []struct {
		model, proto, conn string
		want               bool
	}{
		{"WS30", "HTTP/1.1", "keep-alive", true}, {"WS50", "HTTP/1.1", "", true},
		{"WBS13", "HTTP/1.1", "", false}, {"WBS13", "HTTP/1.1", "keep-alive", false}, {"WBS13", "HTTP/1.1", "Close", true},
		{"WBS13", "HTTP/1.1", "TE, close", true}, {"WBS13", "HTTP/1.0", "", true}, {"WBS06", "HTTP/1.0", "keep-alive", true},
	} {
		if WantsClose(model(t, c.model), c.proto, c.conn) != c.want {
			t.Errorf("%+v", c)
		}
	}
}
