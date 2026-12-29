package matsim

import (
	"context"
	"errors"
	"net"
	"reflect"
	"strings"
	"testing"
)

func newTestMat(t *testing.T) *Mat {
	t.Helper()
	m, err := New("00:24:e4:aa:00:01", "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func runFake(t *testing.T, m *Mat, handler func(reqLog, int) []byte, sc Scenario) (*Result, error, []reqLog, int, *Client) {
	t.Helper()
	f := newFake(t, handler)
	c, err := m.NewClient(f.addr(), ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := m.Run(context.Background(), c, sc)
	reqs, conns := f.snapshot()
	return res, err, reqs, conns, c
}

func formValue(t *testing.T, r reqLog, key string) string {
	t.Helper()
	return r.Form.Get(key)
}

func TestRunPlaysEveryStepOverOneKeepAliveConnection(t *testing.T) {
	m := newTestMat(t)
	live := []LiveSample{{Time: 1766000000, Stage: 2, HR: 54, RR: 14, Pressure: 4080, Snoring: 100, Breathing: -1, AHI: -2, SDNN: 52, RMSSD: 41, Movement: 6, HRVQuality: 90}}
	rows := []DetailRow{{UserID: 42, StartTime: 1766000000, Stage: 2, HRTenths: -125, RRTenths: 140, MCUTenths: 291, Breathing: -1, AHI: -2, AFib: -3}}
	summary := &SummaryData{StartDate: 1766000000, EndDate: 1766003600, Awake: -1, Completed: 1, ApneaMedicalResult: -1.5}
	activityData := &ActivityData{WakeupDuration: 900, HRAverage: 58.5, ApneaActivated: true}
	sc := Scenario{Name: "all", Steps: []Step{
		{Kind: StepProbe},
		{Kind: StepLogin, Chunked: true},
		{Kind: StepLive, Live: live},
		{Kind: StepCSV, CSV: rows, Chunked: true},
		{Kind: StepSummary, Summary: summary},
		{Kind: StepActivity, Activity: &ActivityStep{Model: 63, Subcategory: 1, StartDate: 1766000000, EndDate: 1766003600,
			Completed: 1, InProgress: 0, SnoringEnabled: 1, DebugData: `{"snoringepisodecount":3}`, Data: activityData}},
		{Kind: StepActivity, Activity: &ActivityStep{Model: 63, Subcategory: 1, Completed: 1, Update: true}},
		{Kind: StepActivity, Activity: &ActivityStep{Model: 63, Subcategory: 1, Update: true, ActivityID: "7"}},
		{Kind: StepEvent, Event: &EventStep{Type: 74, Epoch: 1766000000, TTL: 180, Data: `{"startdate":1766000000}`}},
		{Kind: StepEvent, Event: &EventStep{Type: 75, Epoch: 0, UserID: 99}},
		{Kind: StepDelete},
		{Kind: StepDrop},
	}}
	res, err, reqs, conns, c := runFake(t, m, nil, sc)
	if err != nil || res.Err() != nil {
		t.Fatalf("run: %v / %v", err, res.Err())
	}
	if res.SessionID != "0123456789abcdef01234567" || res.UTC != 1766000000 || res.ActivityID != 42 ||
		res.Logins != 1 || res.Relogins != 0 {
		t.Fatalf("result %+v", res)
	}
	if c.Dials != 1 || conns != 1 {
		t.Fatalf("dials %d conns %d: the connection was not kept", c.Dials, conns)
	}
	wantCalls := []Call{
		{"/once", "probe", 200, 0}, {"/once", "get", 200, 0}, {"/session", "new", 200, 0},
		{"/v2/measure", "storewamhf", 200, 0}, {"/maint", "store", 200, 0}, {"/maint", "store", 200, 0},
		{"/v2/activity", "store", 200, 0}, {"/v2/activity", "update", 200, 0}, {"/v2/activity", "update", 200, 0},
		{"/v2/event", "fire", 200, 0}, {"/v2/event", "fire", 200, 0}, {"/session", "delete", 200, 0},
	}
	if !reflect.DeepEqual(res.Calls, wantCalls) {
		t.Fatalf("calls\n got %v\nwant %v", res.Calls, wantCalls)
	}
	if len(reqs) != len(wantCalls) {
		t.Fatalf("requests %d", len(reqs))
	}
	for _, r := range reqs {
		if r.Method != "POST" || !strings.Contains(r.Query, "appliver=129&appname=WSM02&apppfm=device") ||
			r.Header.Get("User-Agent") != "Mozilla/4.0" || r.Header.Get("Connection") != "keep-alive" {
			t.Fatalf("request %+v", r)
		}
	}
	if !reqs[1].Chunked || !reqs[2].Chunked || !reqs[4].Chunked || reqs[3].Chunked {
		t.Fatalf("chunked flags: %v %v %v %v", reqs[1].Chunked, reqs[2].Chunked, reqs[3].Chunked, reqs[4].Chunked)
	}
	login := reqs[2]
	if login.Path != "/session" || formValue(t, login, "action") != "new" || formValue(t, login, "auth") != m.MAC ||
		formValue(t, login, "hash") != loginHash(m.MAC, m.Secret, "0123456789abcdef") ||
		formValue(t, login, "hashmethod") != "sha256" || formValue(t, login, "currentfw") != "129" {
		t.Fatalf("login form %v", login.Form)
	}
	if formValue(t, reqs[3], "measuregrps") != encodeLive(live) || formValue(t, reqs[3], "userid") != "42" {
		t.Fatalf("live form %v", reqs[3].Form)
	}
	if formValue(t, reqs[4], "data") != encodeCSV(rows) || formValue(t, reqs[4], "mac") != m.MAC || formValue(t, reqs[4], "type") != "4" {
		t.Fatalf("csv form %v", reqs[4].Form)
	}
	if formValue(t, reqs[5], "data") != encodeSummary(summary) || formValue(t, reqs[5], "type") != "1" {
		t.Fatalf("summary form %v", reqs[5].Form)
	}
	if formValue(t, reqs[6], "night_events") != encodeActivityData(activityData) ||
		formValue(t, reqs[6], "debug_data") != `{"snoringepisodecount":3}` || formValue(t, reqs[6], "userid") != "42" ||
		formValue(t, reqs[6], "startdate") != "1766000000" || formValue(t, reqs[6], "enddate") != "1766003600" {
		t.Fatalf("activity store form %v", reqs[6].Form)
	}
	if formValue(t, reqs[7], "activityid") != "42" || reqs[7].Form.Has("night_events") || formValue(t, reqs[8], "activityid") != "7" {
		t.Fatalf("activity updates %v %v", reqs[7].Form, reqs[8].Form)
	}
	if formValue(t, reqs[9], "data") != `{"startdate":1766000000}` || formValue(t, reqs[9], "userid") != "42" || formValue(t, reqs[9], "ttl_app") != "180" {
		t.Fatalf("event %v", reqs[9].Form)
	}
	if formValue(t, reqs[10], "data") != "{}" || formValue(t, reqs[10], "userid") != "99" || reqs[10].Form.Has("ttl_app") {
		t.Fatalf("second event %v", reqs[10].Form)
	}
	if formValue(t, reqs[11], "action") != "delete" || formValue(t, reqs[11], "sessionid") != res.SessionID {
		t.Fatalf("delete %v", reqs[11].Form)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestMatSessionAndDropReconnect(t *testing.T) {
	m := newTestMat(t)
	res, err, reqs, conns, _ := runFake(t, m, nil, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepDelete}}})
	if err != nil || res.Err() != nil || len(reqs) != 3 || conns != 1 || res.Logins != 1 {
		t.Fatalf("%+v %v %v %d %d", res, err, reqs, conns, res.Logins)
	}
	f := newFake(t, nil)
	c, _ := m.NewClient(f.addr(), ClientOptions{})
	res, err = m.Session(context.Background(), c)
	if err != nil || res.Err() != nil || res.Logins != 1 || c.Dials != 1 || len(res.Calls) != 3 {
		t.Fatalf("%+v %v dials %d", res, err, c.Dials)
	}
	_, err, _, conns, c2 := runFake(t, m, nil, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepDrop}, {Kind: StepLogin}}})
	if err != nil || conns != 2 || c2.Dials != 2 {
		t.Fatalf("%v conns %d dials %d", err, conns, c2.Dials)
	}
}

func TestLoginRefusalsAndSessionShapes(t *testing.T) {
	m := newTestMat(t)
	login := Scenario{Steps: []Step{{Kind: StepLogin, WrongSecret: true}}}

	// a wrong secret is refused with 2555, which is expected for that step
	res, err, _, _, _ := runFake(t, m, func(r reqLog, n int) []byte {
		if r.Path == "/session" && r.Action == "new" {
			return statusFrame(StatusLoginAgain)
		}
		return defaultReply(r)
	}, login)
	if err != nil || res.Err() != nil || res.Logins != 1 || res.SessionID != "" {
		t.Fatalf("%+v %v", res, err)
	}
	// a server that accepts the wrong secret is a problem
	res, err, _, _, _ = runFake(t, m, nil, login)
	if err != nil || res.Err() == nil || !strings.Contains(res.Err().Error(), "wrong secret was accepted") || res.SessionID == "" {
		t.Fatalf("%+v %v", res, err)
	}
	// a normal login answered 2555 is a problem, and later steps cannot run
	res, err, _, _, _ = runFake(t, m, func(r reqLog, n int) []byte {
		if r.Path == "/session" && r.Action == "new" {
			return statusFrame(StatusLoginAgain)
		}
		return defaultReply(r)
	}, Scenario{Steps: []Step{{Kind: StepLogin}}})
	if err != nil || res.Err() == nil || !strings.Contains(res.Err().Error(), "login refused with 2555") || res.SessionID != "" {
		t.Fatalf("%+v %v", res, err)
	}
	_, err, _, _, _ = runFake(t, m, func(r reqLog, n int) []byte {
		if r.Path == "/session" && r.Action == "new" {
			return statusFrame(StatusLoginAgain)
		}
		return defaultReply(r)
	}, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepLive}}})
	if err == nil || !strings.Contains(err.Error(), "request before a successful login") {
		t.Fatalf("%v", err)
	}
	// other login statuses are problems too
	res, _, _, _, _ = runFake(t, m, func(r reqLog, n int) []byte {
		if r.Path == "/session" && r.Action == "new" {
			return statusFrame(7)
		}
		return defaultReply(r)
	}, Scenario{Steps: []Step{{Kind: StepLogin}}})
	if res.Err() == nil || !strings.Contains(res.Err().Error(), "status 7") {
		t.Fatalf("%+v", res)
	}

	for name, tc := range map[string]struct {
		reply string
		want  string
	}{
		"not json":        {`not json`, "not a {status"},
		"not object":      {`[]`, "not a {status"},
		"body not object": {`{"status":0,"body":[]}`, "no sessionid"},
		"no sessionid":    {`{"status":0,"body":{}}`, "no sessionid"},
		"empty id":        {`{"status":0,"body":{"sessionid":""}}`, "not 1 to 31"},
		"long id":         {`{"status":0,"body":{"sessionid":"` + strings.Repeat("a", 32) + `"}}`, "not 1 to 31"},
	} {
		t.Run(name, func(t *testing.T) {
			res, err, _, _, _ := runFake(t, m, func(r reqLog, n int) []byte {
				if r.Path == "/session" && r.Action == "new" {
					return okFrame(tc.reply)
				}
				return defaultReply(r)
			}, Scenario{Steps: []Step{{Kind: StepLogin}}})
			if err == nil || !strings.Contains(err.Error(), "no session") || res.Err() == nil || !strings.Contains(res.Err().Error(), tc.want) {
				t.Fatalf("%+v %v", res, err)
			}
		})
	}
	// 31 characters fit the simulator's limit; a missing syp and sp leave the mat defaults.
	res, err, reqs, _, _ := runFake(t, m, func(r reqLog, n int) []byte {
		if r.Path == "/session" && r.Action == "new" {
			return okFrame(`{"status":0,"body":{"sessionid":"` + strings.Repeat("a", 31) + `"}}`)
		}
		return defaultReply(r)
	}, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepEvent, Event: &EventStep{Type: 74, Epoch: 1}}}})
	if err != nil || res.Err() != nil || len(res.SessionID) != 31 || res.UTC != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if len(reqs) != 3 || reqs[2].Form.Get("userid") != "" {
		t.Fatalf("event without a user: %v", reqs)
	}
	m.UserID = 7
	res, err, reqs, _, _ = runFake(t, m, func(r reqLog, n int) []byte {
		if r.Path == "/session" && r.Action == "new" {
			return okFrame(`{"status":0,"body":{"sessionid":"abc","syp":{}}}`)
		}
		return defaultReply(r)
	}, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepEvent, Event: &EventStep{Type: 74, Epoch: 1}}}})
	if err != nil || res.Err() != nil || reqs[2].Form.Get("userid") != "7" {
		t.Fatalf("%+v %v %v", res, err, reqs)
	}
}

func TestLoginReadProblems(t *testing.T) {
	m := newTestMat(t)
	cases := map[string]struct {
		reply string
		want  string
	}{
		"status":       {`{"status":5}`, "status 5"},
		"invalid json": {`{"status":"0"}`, "not a {status"},
		"no once":      {`{"status":0,"body":{}}`, "1 to 31 characters"},
		"invalid body": {`{"status":0}`, "1 to 31 characters"},
		"long once":    {`{"status":0,"body":{"once":"` + strings.Repeat("a", 32) + `"}}`, "1 to 31 characters"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			res, err, _, _, _ := runFake(t, m, func(r reqLog, n int) []byte {
				if r.Path == "/once" {
					return okFrame(tc.reply)
				}
				return defaultReply(r)
			}, Scenario{Steps: []Step{{Kind: StepLogin}}})
			if err == nil || !strings.Contains(err.Error(), "no one-time code") || res.Err() == nil || !strings.Contains(res.Err().Error(), tc.want) {
				t.Fatalf("%+v %v", res, err)
			}
		})
	}
	// schema-valid JSON that is not an object with a once string
	res, err, _, _, _ := runFake(t, m, func(r reqLog, n int) []byte {
		if r.Path == "/once" {
			return okFrame(`{"status":0,"body":{"once":5}}`)
		}
		return defaultReply(r)
	}, Scenario{Steps: []Step{{Kind: StepLogin}}})
	if err == nil || res.Err() == nil || !strings.Contains(res.Err().Error(), "1 to 31 characters") {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestReloginOn2555(t *testing.T) {
	m := newTestMat(t)
	measureCalls := 0
	sessionCalls := 0
	handler := func(r reqLog, n int) []byte {
		switch {
		case r.Path == "/session" && r.Action == "new":
			sessionCalls++
			return okFrame(`{"status":0,"body":{"sessionid":"sid` + itoa(int64(sessionCalls)) + `","syp":{"utc":1},"sp":{"users":[{"id":42}]}}}`)
		case r.Path == "/v2/measure":
			measureCalls++
			if measureCalls == 1 {
				return statusFrame(StatusLoginAgain)
			}
			return defaultReply(r)
		}
		return defaultReply(r)
	}
	res, err, reqs, conns, c := runFake(t, m, handler, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepLive}}})
	if err != nil || res.Err() != nil || res.Relogins != 1 || res.Logins != 2 || conns != 1 || c.Dials != 1 {
		t.Fatalf("%+v %v conns=%d dials=%d", res, err, conns, c.Dials)
	}
	if len(reqs) != 6 || reqs[2].Form.Get("sessionid") != "sid1" || reqs[5].Form.Get("sessionid") != "sid2" {
		t.Fatalf("relogin requests %+v", reqs)
	}
	// a second 2555 is a problem
	res, err, _, _, _ = runFake(t, m, func(r reqLog, n int) []byte {
		if r.Path == "/v2/measure" {
			return statusFrame(StatusLoginAgain)
		}
		return defaultReply(r)
	}, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepLive}}})
	if err != nil || res.Relogins != 1 || res.Logins != 2 || res.Err() == nil ||
		!strings.Contains(res.Err().Error(), "still status 2555") || !strings.Contains(res.Err().Error(), "storewamhf: status 2555") {
		t.Fatalf("%+v %v", res, err)
	}
	// if the new login is refused, the step fails without a session
	sessionCalls = 0
	res, err, _, _, _ = runFake(t, m, func(r reqLog, n int) []byte {
		switch {
		case r.Path == "/session" && r.Action == "new":
			sessionCalls++
			if sessionCalls > 1 {
				return statusFrame(StatusLoginAgain)
			}
		case r.Path == "/v2/measure":
			return statusFrame(StatusLoginAgain)
		}
		return defaultReply(r)
	}, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepLive}}})
	if err == nil || !strings.Contains(err.Error(), "no session after logging in again") || res.Err() == nil {
		t.Fatalf("%+v %v", res, err)
	}
	// a transport error during the new login is returned
	onceCalls := 0
	res, err, _, _, _ = runFake(t, m, func(r reqLog, n int) []byte {
		switch r.Path {
		case "/once":
			onceCalls++
			if onceCalls > 1 {
				return nil
			}
		case "/v2/measure":
			return statusFrame(StatusLoginAgain)
		}
		return defaultReply(r)
	}, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepLive}}})
	if err == nil || res == nil || res.Relogins != 1 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestEveryUploadAndTheProbeReportNonZeroStatus(t *testing.T) {
	m := newTestMat(t)
	handler := func(r reqLog, n int) []byte {
		if r.Path == "/session" && r.Action == "new" || r.Path == "/once" && r.Action == "get" {
			return defaultReply(r)
		}
		return statusFrame(1)
	}
	sc := Scenario{Steps: []Step{
		{Kind: StepProbe}, {Kind: StepLogin}, {Kind: StepLive}, {Kind: StepCSV},
		{Kind: StepSummary, Summary: &SummaryData{}}, {Kind: StepActivity, Activity: &ActivityStep{}},
		{Kind: StepEvent, Event: &EventStep{Type: 74, Epoch: 1}}, {Kind: StepDelete},
	}}
	res, err, _, _, _ := runFake(t, m, handler, sc)
	if err != nil || res.Err() == nil {
		t.Fatalf("%+v %v", res, err)
	}
	for _, want := range []string{
		"/once probe: status 1", "/v2/measure storewamhf: status 1", "/maint type 4: status 1",
		"/maint type 1: status 1", "/v2/activity store: status 1", "/v2/event fire: status 1", "/session delete: status 1",
	} {
		if !strings.Contains(res.Err().Error(), want) {
			t.Errorf("missing %q in %v", want, res.Err())
		}
	}
	if len(res.Problems) != 7 {
		t.Fatalf("problems %v", res.Problems)
	}
}

func TestRepliesThatAreNotJsonOrNotOk(t *testing.T) {
	m := newTestMat(t)
	res, err, _, _, _ := runFake(t, m, func(r reqLog, n int) []byte {
		if r.Path == "/v2/event" {
			return rawFrame(500, "Internal Server Error", `{"status":"x"}`)
		}
		return defaultReply(r)
	}, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepEvent, Event: &EventStep{Type: 74, Epoch: 1}}}})
	if err != nil || res.Err() == nil || !strings.Contains(res.Err().Error(), "HTTP 500") ||
		!strings.Contains(res.Err().Error(), "not a {status") || res.Calls[len(res.Calls)-1].Status != -1 {
		t.Fatalf("%+v %v", res, err)
	}
	// activity store replies are read for the id to use in an update
	res, err, _, _, _ = runFake(t, m, func(r reqLog, n int) []byte {
		if r.Path == "/v2/activity" && r.Action == "store" {
			return okFrame(`{"status":0,"body":{"id":"x"}}`)
		}
		return defaultReply(r)
	}, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepActivity, Activity: &ActivityStep{}}}})
	if err != nil || res.Err() == nil || !strings.Contains(res.Err().Error(), "body is not an object with an id") {
		t.Fatalf("%+v %v", res, err)
	}
	res, err, _, _, _ = runFake(t, m, func(r reqLog, n int) []byte {
		if r.Path == "/v2/activity" && r.Action == "store" {
			return okFrame(`{"status":0}`)
		}
		return defaultReply(r)
	}, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepActivity, Activity: &ActivityStep{}}}})
	if err != nil || res.Err() != nil {
		t.Fatalf("%+v %v", res, err)
	}
	res, err, _, _, _ = runFake(t, m, func(r reqLog, n int) []byte {
		if r.Path == "/v2/activity" && r.Action == "store" {
			return okFrame(`{"status":0,"body":{}}`)
		}
		return defaultReply(r)
	}, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepActivity, Activity: &ActivityStep{}}}})
	if err != nil || res.Err() != nil || res.ActivityID != 0 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestTransportErrorsInEveryStep(t *testing.T) {
	m := newTestMat(t)
	scenario := func(steps ...Step) Scenario { return Scenario{Steps: steps} }
	cases := []struct {
		name string
		sc   Scenario
		drop func(reqLog) bool
		kind string
	}{
		{"probe", scenario(Step{Kind: StepProbe}), func(r reqLog) bool { return r.Path == "/once" }, StepProbe},
		{"login once", scenario(Step{Kind: StepLogin}), func(r reqLog) bool { return r.Path == "/once" }, StepLogin},
		{"login session", scenario(Step{Kind: StepLogin}), func(r reqLog) bool { return r.Path == "/session" }, StepLogin},
		{"live", scenario(Step{Kind: StepLogin}, Step{Kind: StepLive}), func(r reqLog) bool { return r.Path == "/v2/measure" }, StepLive},
		{"csv", scenario(Step{Kind: StepLogin}, Step{Kind: StepCSV}), func(r reqLog) bool { return r.Path == "/maint" }, StepCSV},
		{"summary", scenario(Step{Kind: StepLogin}, Step{Kind: StepSummary, Summary: &SummaryData{}}), func(r reqLog) bool { return r.Path == "/maint" }, StepSummary},
		{"activity", scenario(Step{Kind: StepLogin}, Step{Kind: StepActivity, Activity: &ActivityStep{}}), func(r reqLog) bool { return r.Path == "/v2/activity" }, StepActivity},
		{"event", scenario(Step{Kind: StepLogin}, Step{Kind: StepEvent, Event: &EventStep{Type: 74, Epoch: 1}}), func(r reqLog) bool { return r.Path == "/v2/event" }, StepEvent},
		{"delete", scenario(Step{Kind: StepLogin}, Step{Kind: StepDelete}), func(r reqLog) bool { return r.Path == "/session" && r.Action == "delete" }, StepDelete},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err, _, _, _ := runFake(t, m, func(r reqLog, n int) []byte {
				if c.drop(r) {
					return nil
				}
				return defaultReply(r)
			}, c.sc)
			if err == nil || res == nil || !strings.Contains(err.Error(), "matsim: step") || !strings.Contains(err.Error(), "("+c.kind+")") {
				t.Fatalf("%+v %v", res, err)
			}
		})
	}
}

func TestActivityUpdateWithoutIDAndRunValidation(t *testing.T) {
	m := newTestMat(t)
	_, err, _, _, _ := runFake(t, m, nil, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepActivity, Activity: &ActivityStep{Update: true}}}})
	if err == nil || !strings.Contains(err.Error(), "activity update without an activity id") {
		t.Fatalf("%v", err)
	}
	if _, err := m.Run(context.Background(), nil, Scenario{}); err == nil || !strings.Contains(err.Error(), "scenario without steps") {
		t.Fatalf("%v", err)
	}
	bad := *m
	bad.MAC = "bad"
	if _, err := bad.Run(context.Background(), nil, Scenario{Steps: []Step{{Kind: StepProbe}}}); err == nil || !strings.Contains(err.Error(), "MAC") {
		t.Fatalf("%v", err)
	}
	// a client whose dial fails makes the first request an error
	c := NewClient(ClientOptions{Addr: "x", Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("no route")
	}})
	if _, err := m.Run(context.Background(), c, Scenario{Steps: []Step{{Kind: StepProbe}}}); err == nil || !strings.Contains(err.Error(), "no route") {
		t.Fatalf("%v", err)
	}
	var res Result
	if res.Err() != nil {
		t.Fatal("no problems must be no error")
	}
	res.Problems = []string{"a", "b"}
	if res.Err() == nil || res.Err().Error() != "a; b" {
		t.Fatal(res.Err())
	}
}

func TestRunReadsTheFirmwareOfferFromTheSessionReply(t *testing.T) {
	m := newTestMat(t)
	res, err, _, _, _ := runFake(t, m, func(r reqLog, _ int) []byte {
		if r.Path == "/session" && r.Action == "new" {
			return okFrame(`{"status":0,"body":{"sessionid":"sid","syp":{"utc":7,"blc":"https://mat.example/fw/0123456789abcdef?v=1","sha1":"` + strings.Repeat("ab", 20) + `"}}}`)
		}
		return defaultReply(r)
	}, Scenario{Steps: []Step{{Kind: StepLogin}, {Kind: StepDelete}}})
	if err != nil || res.Err() != nil || res.BLC != "https://mat.example/fw/0123456789abcdef?v=1" || res.SHA1 != strings.Repeat("ab", 20) {
		t.Fatalf("%+v %v %v", res, err, res.Err())
	}
}
