package scalesim

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestEveryModelPlaysItsCallOrder(t *testing.T) {
	wbs := []string{"/once get", "/session new"}
	full := []string{"/v2/summary getforscale", "/measure batchstore", "/v2/measure getlastupdate", "/v2/screen getbydeviceid", "/v2/feature getbydevice", "/session delete"}
	wsOrder := []string{"/once get", "/session new", "/v2/summary getforscale", "/v2/weather getforecast", "/measure batchstore", "/session delete"}
	want := map[Model][]string{
		WBS13: append(append(append([]string(nil), wbs...), "/v2/event fire"),
			"/v2/summary getforscale", "/measure batchstore", "/v2/measure getlastupdate", "/v2/screen getbydeviceid",
			"/v2/screen getcontentbydeviceid", "/v2/feature getbydevice", "/session delete"),
		WBS05: append(append([]string(nil), wbs...), full...), WBS05S: append(append([]string(nil), wbs...), full...),
		WBS04: append(append([]string(nil), wbs...), full...), WBS06: append(append([]string(nil), wbs...), full...),
		WS30: wsOrder, WS50: wsOrder,
	}
	for _, m := range Models() {
		t.Run(string(m), func(t *testing.T) {
			rg := newRig(t, m, ClientOptions{})
			res, err := rg.scale.Session(context.Background(), rg.client)
			if err != nil || res.Err() != nil {
				t.Fatalf("%v / %v", err, res.Err())
			}
			if !reflect.DeepEqual(rg.fake.hits, want[m]) {
				t.Fatalf("call order\n got %v\nwant %v", rg.fake.hits, want[m])
			}
			if !isHex(res.SessionID, 24) || res.UTC != testEpoch.Unix() || res.CTP == nil || res.CTP.Goff != 3600 {
				t.Fatalf("result %+v", res)
			}
			first := rg.fake.reqs[1]
			if m == WS30 || m == WS50 {
				if first.HashMethod != "" || rg.client.Dials != len(want[m]) {
					t.Fatalf("WS models hash with MD5 and close each connection: %q, %d dials", first.HashMethod, rg.client.Dials)
				}
			} else if first.HashMethod != "sha256" || rg.client.Dials != 1 {
				t.Fatalf("SHA-256 models keep the connection: %q, %d dials", first.HashMethod, rg.client.Dials)
			}
			if m == WBS13 || m == WBS08 {
				stock := map[Model]string{WBS13: "1311", WBS08: "3201"}[m]
				if q := first.Query; q.Get("appname") != string(m) || q.Get("appliver") != stock || q.Get("apppfm") != "device" {
					t.Fatalf("query %v", q)
				}
			} else if len(first.Query) != 0 {
				t.Fatalf("query %v", first.Query)
			}
			if len(res.Uploads) != 1 || res.Uploads[0].Status != 0 || res.Logins != 1 {
				t.Fatalf("uploads %+v", res.Uploads)
			}
		})
	}
}

func uploadTypes(t *testing.T, form url.Values) []int {
	t.Helper()
	var doc struct {
		G []struct {
			Meastime int64
			M        []struct{ Type int } `json:"measures"`
		} `json:"measuregrps"`
	}
	if err := json.Unmarshal([]byte(form.Get("measuregrps")), &doc); err != nil {
		t.Fatal(err)
	}
	var out []int
	for _, m := range doc.G[0].M {
		out = append(out, m.Type)
	}
	return out
}

func TestWBS08SendsSyntheticSegmentedWeighInAndResendsIt(t *testing.T) {
	rg := newRig(t, WBS08, ClientOptions{})
	sc := Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepUpload, User: 17}, {Kind: StepResend}}}
	res, err := rg.scale.Run(context.Background(), rg.client, sc)
	if err != nil || res.Err() != nil {
		t.Fatalf("%v / %v", err, res.Err())
	}
	if len(rg.fake.uploads) != 2 || rg.fake.uploads[0].Get("measuregrps") != rg.fake.uploads[1].Get("measuregrps") {
		t.Fatal("resend did not preserve the synthetic group")
	}
	var doc struct {
		Groups []struct {
			Measures []struct {
				Type     int  `json:"type"`
				Position *int `json:"position"`
			} `json:"measures"`
		} `json:"measuregrps"`
	}
	if err := json.Unmarshal([]byte(rg.fake.uploads[0].Get("measuregrps")), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Groups) != 1 || len(doc.Groups[0].Measures) != 83 {
		t.Fatalf("unexpected groups: %+v", doc.Groups)
	}
	positions := map[int]bool{}
	for _, m := range doc.Groups[0].Measures {
		if m.Type == 177 && m.Position != nil {
			positions[*m.Position] = true
		}
	}
	if len(positions) != 7 || !res.Uploads[1].Resend {
		t.Fatalf("segments %v, uploads %+v", positions, res.Uploads)
	}
	login, _ := url.ParseQuery(rg.fake.reqs[1].RawBody)
	if login.Get("redir") != "1" || login.Get("currentfw") != "3201" {
		t.Fatalf("login fields %v", login)
	}
	q := rg.fake.reqs[1].Query
	if q.Get("appname") != "WBS08" || q.Get("appliver") != "3201" || q.Get("apppfm") != "device" {
		t.Fatalf("query %v", q)
	}
}

func TestScriptedWeighIns(t *testing.T) {
	sc, err := ParseScenario([]byte(`{"name":"all","steps":[
		{"kind":"login"},
		{"kind":"upload","user":17,"weightKg":80.5,"impedance":true},
		{"kind":"upload"},
		{"kind":"upload","users":[17,18]},
		{"kind":"upload","user":999},
		{"kind":"upload","rosterUser":true},
		{"kind":"bad-clock"},
		{"kind":"resend"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	rg := newRig(t, WBS13, ClientOptions{})
	res, err := rg.scale.Run(context.Background(), rg.client, sc)
	if err != nil || res.Err() != nil {
		t.Fatalf("%v / %v", err, res.Err())
	}
	ups := rg.fake.uploads
	if len(ups) != 8-1 || len(res.Uploads) != 7 {
		t.Fatalf("%d uploads", len(ups))
	}
	if !reflect.DeepEqual(ups[0]["userid"], []string{"17"}) || !strings.Contains(ups[0].Get("measuregrps"), `"value":80500,"unit":-3`) {
		t.Fatalf("known user: %v", ups[0])
	}
	if !reflect.DeepEqual(uploadTypes(t, ups[0]), []int{1, 177, 178, 189, 201, 202, 203, 207}) {
		t.Fatalf("impedance types %v", uploadTypes(t, ups[0]))
	}
	if _, has := ups[1]["userid"]; has || len(uploadTypes(t, ups[1])) != 1 {
		t.Fatalf("no user: %v", ups[1])
	}
	if !reflect.DeepEqual(ups[2]["userid"], []string{"17", "18"}) || !reflect.DeepEqual(ups[3]["userid"], []string{"999"}) || !reflect.DeepEqual(ups[4]["userid"], []string{"17"}) {
		t.Fatalf("several, unknown and roster users: %v %v %v", ups[2]["userid"], ups[3]["userid"], ups[4]["userid"])
	}
	if !strings.Contains(ups[5].Get("measuregrps"), `"meastime":946598400,`) {
		t.Fatalf("bad clock: %v", ups[5])
	}
	if ups[6].Get("measuregrps") != ups[5].Get("measuregrps") || ups[6].Get("sessionid") != ups[5].Get("sessionid") || !res.Uploads[6].Resend {
		t.Fatalf("a resend sends the same upload")
	}
}

func TestTheSameSeedGivesTheSameRun(t *testing.T) {
	run := func(seed uint64) string {
		rg := newRig(t, WBS13, ClientOptions{})
		rg.scale.Seed = seed
		sc := Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepUpload, Impedance: true}}}
		if _, err := rg.scale.Run(context.Background(), rg.client, sc); err != nil {
			t.Fatal(err)
		}
		return rg.fake.uploads[0].Get("measuregrps") + rg.fake.reqs[1].RawBody
	}
	a, b, c := run(1), run(1), run(2)
	if a != b || a == c {
		t.Fatal("the seed decides the random values")
	}
}

func TestADroppedSessionIsNotClosedAndTheScaleLogsInAgain(t *testing.T) {
	rg := newRig(t, WBS05, ClientOptions{})
	sc := Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepUpload}, {Kind: StepDrop}, {Kind: StepResend}, {Kind: StepLogin}, {Kind: StepResend}}}
	res, err := rg.scale.Run(context.Background(), rg.client, sc)
	if err != nil || res.Err() != nil {
		t.Fatalf("%v / %v", err, res.Err())
	}
	if res.Drops != 1 || res.Logins != 2 || len(res.Uploads) != 3 || res.Uploads[2].HTTP != 200 {
		t.Fatalf("%+v", res)
	}
	if n := countHits(rg.fake.hits, "/session delete"); n != 1 {
		t.Fatalf("only the second session is closed, got %d deletes", n)
	}
	// a scenario that ends with a drop closes nothing
	rg = newRig(t, WBS05, ClientOptions{})
	if _, err = rg.scale.Run(context.Background(), rg.client, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepDrop}}}); err != nil || countHits(rg.fake.hits, "/session delete") != 0 {
		t.Fatal(err, rg.fake.hits)
	}
}

func TestAnUploadTheServerRefusesIsChecked(t *testing.T) {
	rg := newRig(t, WBS13, ClientOptions{})
	rg.fake.reply("/measure batchstore", 403, "application/json", "", `{"status":403,"error":"invalid session"}`)
	sc := Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepUpload, Expect: 403}}}
	res, err := rg.scale.Run(context.Background(), rg.client, sc)
	if err != nil || res.Err() != nil || res.Uploads[0].HTTP != 403 || res.Uploads[0].Status != 403 {
		t.Fatalf("%v %v %+v", err, res.Err(), res.Uploads)
	}
	res, _ = rg.scale.Run(context.Background(), rg.client, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepUpload}}})
	if res.Err() == nil {
		t.Fatal("an unexpected refusal is a problem")
	}
}

func countHits(hits []string, h string) int {
	n := 0
	for _, x := range hits {
		if x == h {
			n++
		}
	}
	return n
}

func TestAWrongSecretIsRefusedAndNoSessionOpens(t *testing.T) {
	rg := newRig(t, WS30, ClientOptions{})
	res, err := rg.scale.Run(context.Background(), rg.client, Scenario{Steps: []Step{{Kind: StepLogin, WrongSecret: true, Expect: 403}}})
	if err != nil || res.Err() != nil || res.SessionID != "" {
		t.Fatalf("%v %v %+v", err, res.Err(), res)
	}
	// the same refusal when it was not expected is a problem
	res, err = rg.scale.Run(context.Background(), rg.client, Scenario{Steps: []Step{{Kind: StepLogin, WrongSecret: true}}})
	if err != nil || res.Err() == nil || !strings.Contains(res.Err().Error(), "HTTP 403, wanted 200") {
		t.Fatalf("%v %v", err, res.Err())
	}
}

func TestTheRosterAndTheClockAreChecked(t *testing.T) {
	user := func(k string, v any) func(*fakeServer) {
		return func(f *fakeServer) {
			u := map[string]any{}
			for a, b := range f.roster[0] {
				u[a] = b
			}
			u[k] = v
			f.roster = []map[string]any{u}
		}
	}
	cases := []struct {
		name  string
		model Model
		setup func(*fakeServer)
		tweak func(*Scale)
		want  string
	}{
		{"id", WBS13, user("id", 0), nil, "not a unique positive number"},
		{"duplicate", WBS13, func(f *fakeServer) { f.roster = append(f.roster, f.roster[0]) }, nil, "not a unique positive number"},
		{"short name", WBS13, user("sn", "ALEX"), nil, "not one to three characters"},
		{"height", WBS13, user("ht", 9.0), nil, "name, height, age or sex"},
		{"no first name", WBS13, user("fn", ""), nil, "name, height, age or sex"},
		{"age", WBS13, user("agt", 0), nil, "name, height, age or sex"},
		{"sex", WBS13, user("sx", 2), nil, "name, height, age or sex"},
		{"weight without time", WBS13, user("cr", 0), nil, "must come together"},
		{"time without weight", WBS13, user("wt", 0), nil, "must come together"},
		{"no recognition weight", WBS13, func(f *fakeServer) { user("wt", 0)(f); user("cr", 0)(f) }, func(s *Scale) { s.ExpectRecognition = true }, "no user has a recognition weight"},
		{"clock", WBS13, func(f *fakeServer) { f.clock.Advance(time.Hour) }, func(s *Scale) { s.Clock = NewFakeClock(testEpoch).Now }, "not the time of the scale's clock"},
	}
	t.Run("a two letter short name is one YOW allows", func(t *testing.T) {
		rg := newRig(t, WBS13, ClientOptions{})
		user("sn", "RT")(rg.fake)
		if res, err := rg.scale.Session(context.Background(), rg.client); err != nil || res.Err() != nil {
			t.Fatalf("%v / %v", err, res.Err())
		}
	})
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rg := newRig(t, c.model, ClientOptions{})
			c.setup(rg.fake)
			if c.tweak != nil {
				c.tweak(rg.scale)
			}
			res, err := rg.scale.Session(context.Background(), rg.client)
			if err != nil || res.Err() == nil || !strings.Contains(res.Err().Error(), c.want) {
				t.Fatalf("%v / %v", err, res.Err())
			}
		})
	}
}

func TestTheTimeZoneOfWS30OnlyMattersWhenTheScaleHasOne(t *testing.T) {
	rg := newRig(t, WS30, ClientOptions{})
	rg.fake.tz = false
	if res, err := rg.scale.Session(context.Background(), rg.client); err != nil || res.Err() != nil || res.CTP != nil {
		t.Fatalf("%v %v", err, res.Err())
	}
	rg.scale.ExpectCTP = true
	if res, err := rg.scale.Session(context.Background(), rg.client); err != nil || res.Err() == nil || !strings.Contains(res.Err().Error(), "ctp (the time zone) is missing") {
		t.Fatalf("%v %v", err, res.Err())
	}
}

// reply sets a canned reply for one call.
func (f *fakeServer) reply(key string, code int, ctype, conn, body string) {
	f.override[key] = func(w http.ResponseWriter, _ url.Values) bool {
		if ctype != "" {
			w.Header().Set("Content-Type", ctype)
		}
		if conn != "" {
			w.Header().Set("Connection", conn)
		}
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
		return true
	}
}

func TestBadRepliesAreProblems(t *testing.T) {
	const j = "application/json"
	login := `{"status":0,"body":{"sessionid":"` + strings.Repeat("a", 24) + `","syp":{"utc":1766311200},`
	cases := []struct {
		name, key, ctype, conn, body string
		model                        Model
		code                         int
		want                         string
	}{
		{"content type", "/v2/event fire", "text/plain", "", `{"status":0}`, WBS13, 200, "is not application/json"},
		{"not json", "/v2/event fire", j, "", `oops`, WBS13, 200, "not a {status,...} JSON object"},
		{"no status", "/v2/event fire", j, "", `{"body":1}`, WBS13, 200, "not a {status,...} JSON object"},
		{"http status", "/v2/event fire", j, "", `{"status":0}`, WBS13, 503, "HTTP 503, wanted 200"},
		{"status field", "/v2/event fire", j, "", `{"status":7}`, WBS13, 200, "status 7, wanted 0"},
		{"error status field", "/v2/event fire", j, "", `{"status":503,"error":"x"}`, WBS13, 503, "HTTP 503, wanted 200"},
		{"ws closes", "/v2/summary getforscale", j, "keep-alive", `{"status":0,"body":[]}`, WS30, 200, "must answer Connection: close"},
		{"summary", "/v2/summary getforscale", j, "", `{"status":0,"body":{}}`, WBS13, 200, "the body is not an array"},
		{"screen", "/v2/screen getbydeviceid", j, "", `{"status":0,"body":{"user":{}}}`, WBS13, 200, "no array user"},
		{"screen not object", "/v2/screen getbydeviceid", j, "", `{"status":0,"body":[]}`, WBS13, 200, "not an object"},
		{"content screen", "/v2/screen getcontentbydeviceid", j, "", `{"status":0,"body":{}}`, WBS13, 200, "no array user_screens"},
		{"devices", "/v2/measure getlastupdate", j, "", `{"status":0,"body":{}}`, WBS13, 200, "no array devices"},
		{"features", "/v2/feature getbydevice", j, "", `{"status":0,"body":{"device_features":[]}}`, WBS13, 200, "no array user_features"},
		{"ack", "/measure batchstore", j, "close", `{"status":0,"body":[{"updatetime":1766311200,"measuregrps":[1]}]}`, WS30, 200, "acknowledgement of WS30"},
		{"ack not array", "/measure batchstore", j, "close", `{"status":0,"body":{}}`, WS30, 200, "acknowledgement of WS30"},
		{"ack time", "/measure batchstore", j, "close", `{"status":0,"body":[{"updatetime":5,"measuregrps":[]}]}`, WS30, 200, "acknowledgement of WS30"},
		{"ack no groups", "/measure batchstore", j, "close", `{"status":0,"body":[{"updatetime":1766311200}]}`, WS30, 200, "acknowledgement of WS30"},
		{"once code", "/once get", j, "", `{"status":0,"body":{"once":"abc"}}`, WBS13, 200, "not 24 hex digits"},
		{"session body", "/session new", j, "", `{"status":0,"body":[]}`, WBS13, 200, "the body does not fit"},
		{"session id", "/session new", j, "", `{"status":0,"body":{"sessionid":"zz","syp":{"utc":1766311200},"ctp":{"goff":1,"dst":2,"ngoff":3},"ind":{"stp":0,"fm":7,"ws":0},"sp":{"users":[]}}}`, WBS13, 200, "sessionid \"zz\""},
		{"no syp", "/session new", j, "", `{"status":0,"body":{"sessionid":"` + strings.Repeat("a", 24) + `"}}`, WBS13, 200, "syp.utc 0"},
		{"partial ctp", "/session new", j, "", login + `"ctp":{"goff":1},"ind":{"stp":0},"sp":{"users":[]}}}`, WBS13, 200, "ctp.dst is missing"},
		{"no ind", "/session new", j, "", login + `"ctp":{"goff":1,"dst":2,"ngoff":3},"sp":{"users":[]}}}`, WBS13, 200, "ind.stp is missing"},
		{"no sp", "/session new", j, "", login + `"ctp":{"goff":1,"dst":2,"ngoff":3},"ind":{"stp":0,"fm":0,"ws":0}}}`, WBS13, 200, "sp (the user list) is missing"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rg := newRig(t, c.model, ClientOptions{})
			rg.fake.reply(c.key, c.code, c.ctype, c.conn, c.body)
			rg.client.opts.CloseEach = false // else the server answers close by itself
			rg.fake.clock = NewFakeClock(time.Unix(1766311200, 0))
			rg.scale.Clock = rg.fake.clock.Now
			res, err := rg.scale.Session(context.Background(), rg.client)
			if res == nil || res.Err() == nil || !strings.Contains(res.Err().Error(), c.want) {
				t.Fatalf("%v / %+v", err, res)
			}
		})
	}
}

func TestAFailedOneTimeCodeStopsTheLogin(t *testing.T) {
	rg := newRig(t, WBS13, ClientOptions{})
	rg.fake.reply("/once get", 503, "application/json", "", `{"status":503,"error":"busy"}`)
	res, err := rg.scale.Session(context.Background(), rg.client)
	if err == nil || !strings.Contains(err.Error(), "no one-time code") || res.Err() == nil {
		t.Fatalf("%v / %v", err, res.Err())
	}
}

func TestRunStopsOnATransportFailure(t *testing.T) {
	for _, failAt := range []string{"/once get", "/session new", "/measure batchstore", "/session delete"} {
		t.Run(failAt, func(t *testing.T) {
			rg := newRig(t, WBS13, ClientOptions{})
			rg.fake.override[failAt] = func(w http.ResponseWriter, _ url.Values) bool {
				c, _, _ := w.(http.Hijacker).Hijack()
				_ = c.Close()
				return true
			}
			res, err := rg.scale.Session(context.Background(), rg.client)
			if err == nil || res == nil {
				t.Fatalf("%v %v", err, res)
			}
		})
	}
}

func TestBadScenariosAreErrors(t *testing.T) {
	cases := []struct {
		name  string
		model Model
		steps []Step
		want  string
	}{
		{"upload first", WBS13, []Step{{Kind: StepUpload}}, "upload before a successful login"},
		{"resend first", WBS13, []Step{{Kind: StepResend}}, "nothing to resend"},
		{"impedance", WBS05, []Step{{Kind: StepLogin}, {Kind: StepUpload, Impedance: true}}, "sends no impedance"},
		{"no roster user", WS30, []Step{{Kind: StepLogin}, {Kind: StepUpload, RosterUser: true}}, "sent no roster user"},
		{"unknown first", WBS13, []Step{{Kind: StepUnknown}}, "unknown path before a successful login"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rg := newRig(t, c.model, ClientOptions{})
			_, err := rg.scale.Run(context.Background(), rg.client, Scenario{Steps: c.steps})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatal(err)
			}
		})
	}
	rg := newRig(t, WBS13, ClientOptions{})
	if _, err := rg.scale.Run(context.Background(), rg.client, Scenario{}); err == nil {
		t.Fatal("an empty scenario")
	}
	rg.scale.MAC = "nope"
	if _, err := rg.scale.Run(context.Background(), rg.client, DefaultScenario()); err == nil {
		t.Fatal("an invalid scale")
	}
	ws := newRig(t, WS30, ClientOptions{})
	ws.client.opts.Scheme = "https"
	if _, err := ws.scale.Session(context.Background(), ws.client); err == nil || !strings.Contains(err.Error(), "can only use http") {
		t.Fatal(err)
	}
}

func TestScaleValidation(t *testing.T) {
	if _, err := New("WBS99", testMAC, "s"); err == nil {
		t.Fatal("unknown model")
	}
	bad := []func(*Scale){
		func(s *Scale) { s.Model = "X" },
		func(s *Scale) { s.MAC = "24:E4:2F:12:34" },
		func(s *Scale) { s.MAC = "24-E4-2F-12-34-56" },
		func(s *Scale) { s.MAC = "2G:E4:2F:12:34:56" },
		func(s *Scale) { s.Secret = "" },
		func(s *Scale) { s.Transport = "ftp" },
		func(s *Scale) { s.Model, s.Transport = WS30, "https" },
		func(s *Scale) { s.Host = "" },
		func(s *Scale) { s.Host = "http://scale.test" },
		func(s *Scale) { s.Host = "scale.test:80" },
		func(s *Scale) { s.Host = strings.Repeat("a", 49) },
	}
	for i, f := range bad {
		s, _ := New(WBS13, testMAC, "s")
		f(s)
		if err := s.Validate(); err == nil {
			t.Errorf("case %d is valid", i)
		}
		if _, err := s.NewClient("x:1", ClientOptions{}); err == nil {
			t.Errorf("case %d: client", i)
		}
	}
	ws, _ := New(WS30, testMAC, "s")
	ws.Host = strings.Repeat("a", 59)
	if err := ws.Validate(); err != nil {
		t.Fatal(err)
	}
	ok, _ := New(WBS13, testMAC, "s")
	ok.Host, ok.Transport = "192.168.1.5", "https"
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	if ok.now().IsZero() {
		t.Fatal("the clock")
	}
	ok.Clock = nil
	if time.Since(ok.now()) > time.Minute {
		t.Fatal("a nil clock is the real one")
	}
}

func TestParseModelAndTheFakeClock(t *testing.T) {
	for in, want := range map[string]Model{"wbs13": WBS13, "WS-30": WS30, "ws50": WS50, "WBS05S": WBS05S} {
		if m, err := ParseModel(in); err != nil || m != want {
			t.Errorf("%s: %v %v", in, m, err)
		}
	}
	if _, err := ParseModel("WBS99"); err == nil {
		t.Fatal("unknown")
	}
	c := NewFakeClock(testEpoch)
	c.Advance(time.Minute)
	if !c.Now().Equal(testEpoch.Add(time.Minute)) {
		t.Fatal("advance")
	}
}

func TestUnknownPathScenarioSendsItAndRecordsThe404(t *testing.T) {
	rg := newRig(t, WBS13, ClientOptions{})
	sc := Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepUnknown}, {Kind: StepUnknown, Path: "/v2/future", Action: "new", Expect: 404}}}
	res, err := rg.scale.Run(context.Background(), rg.client, sc)
	if err != nil || res.Err() != nil {
		t.Fatalf("%v / %v", err, res.Err())
	}
	if countHits(rg.fake.hits, "/v2/unknown future") != 1 || countHits(rg.fake.hits, "/v2/future new") != 1 {
		t.Fatalf("hits %v", rg.fake.hits)
	}
	found := false
	for _, c := range res.Calls {
		if c.Path == "/v2/future" && c.Action == "new" && c.HTTP == 404 {
			found = true
		}
	}
	if !found {
		t.Fatalf("calls %+v", res.Calls)
	}
	// An unexpected status is a problem, as for every other step.
	rg = newRig(t, WBS13, ClientOptions{})
	res, err = rg.scale.Run(context.Background(), rg.client, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepUnknown, Expect: 200}}})
	if err != nil || res.Err() == nil || !strings.Contains(res.Err().Error(), "HTTP 404, wanted 200") {
		t.Fatalf("%v / %v", err, res.Err())
	}
	// A transport failure ends the run with the error.
	rg = newRig(t, WBS13, ClientOptions{})
	rg.fake.override["/v2/unknown future"] = func(w http.ResponseWriter, _ url.Values) bool {
		c, _, _ := w.(http.Hijacker).Hijack()
		_ = c.Close()
		return true
	}
	if _, err := rg.scale.Run(context.Background(), rg.client, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepUnknown}}}); err == nil {
		t.Fatal("a dropped connection was not an error")
	}
}

func TestScenarioParsing(t *testing.T) {
	good := `{"steps":[{"kind":"login"},{"kind":"upload","weightKg":70,"expect":403},{"kind":"drop"}]}`
	sc, err := ParseScenario([]byte(good))
	if err != nil || len(sc.Steps) != 3 || sc.Steps[1].want() != 403 || sc.Steps[0].want() != 200 {
		t.Fatalf("%+v %v", sc, err)
	}
	unknown, err := ParseScenario([]byte(`{"steps":[{"kind":"login"},{"kind":"unknown","path":"/v2/future","action":"new"}]}`))
	if err != nil || len(unknown.Steps) != 2 || unknown.Steps[1].Path != "/v2/future" || unknown.Steps[1].Action != "new" || unknown.Steps[1].want() != 404 {
		t.Fatalf("unknown step: %+v %v", unknown, err)
	}
	for _, bad := range []string{
		`not json`, `{"steps":[]}`, `{"steps":[{"kind":"jump"}]}`, `{"steps":[{"kind":"upload","weightKg":-1}]}`,
		`{"steps":[{"kind":"upload","weightKg":501}]}`, `{"steps":[{"kind":"login","expect":99}]}`,
		`{"steps":[{"kind":"login","expect":600}]}`, `{"steps":[{"kind":"login","color":1}]}`,
		`{"steps":[{"kind":"unknown","path":"no-slash"}]}`, `{"steps":[{"kind":"unknown","path":"/v2/a b"}]}`,
	} {
		if _, err := ParseScenario([]byte(bad)); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}

func TestEncoding(t *testing.T) {
	got := formEncode([]pair{{"a b", "x&y=z"}, {"userid", "17"}, {"userid", "18"}, {"k", "é~-_."}})
	if got != "a+b=x%26y%3Dz&userid=17&userid=18&k=%C3%A9~-_." {
		t.Fatal(got)
	}
	if lookup([]pair{{"a", "1"}}, "a") != "1" || lookup(nil, "a") != "" {
		t.Fatal("lookup")
	}
	// the login proofs of the capture tools and of YOW's tests
	if got := loginHash(false, "a", "b", "c"); got != "02cc8f08398a4f3113b554e8105ebe4c" {
		t.Fatal(got)
	}
	if got := loginHash(true, "a", "b", "c"); got != "b0ee04f880c4ff4261479e2e7822b7410aee4c7159f4185ad5b0d88a312b495e" {
		t.Fatal(got)
	}
	g := groupsJSON([]group{{meastime: 5, measures: []measure{{typ: 1, value: 2, unit: -3}, {typ: 189, value: 500, position: 6}}}, {meastime: 6, measures: []measure{{typ: 11, value: 72}}}})
	if g != `{"measuregrps":[{"meastime":5,"algo":0,"measures":[{"type":1,"value":2,"unit":-3},{"type":189,"value":500,"unit":0,"position":6}]},{"meastime":6,"algo":0,"measures":[{"type":11,"value":72,"unit":0}]}]}` {
		t.Fatal(g)
	}
	if isHex("abc", 24) || isHex(strings.Repeat("g", 24), 24) || !isHex(strings.Repeat("0f", 12), 24) {
		t.Fatal("isHex")
	}
}
