package matgateway_test

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scalegateway "github.com/trueforge-org/dexafix/pkg/withings/gateway"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matgateway "github.com/trueforge-org/dexafix/pkg/withings/wsm02/gateway"
	matproto "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	matsim "github.com/trueforge-org/dexafix/pkg/withings/wsm02/sim"
)

const (
	secret    = "0123456789abcdef0123456789abcdef"
	matMAC    = "00:24:e4:aa:00:01"
	matSecret = "s3cret"
	matHost   = "wsm02.test"
	scaleHost = "scale.test"
)

// fakeAPI is the api's gateway door for both sites.
type fakeAPI struct {
	mu     sync.Mutex
	cfg    scaleapi.GatewayConfig
	mats   []matapi.Request
	ids    []string
	scales []scaleapi.ScaleCallRequest
	fail   int              // status of the mat route instead of an answer
	answer *matapi.Response // instead of the protocol's answer
	fwReqs []matapi.FirmwareRequest
	fw     matapi.FirmwareResponse
	hasFW  bool
	errs   []string
	srv    *httptest.Server
}

func newFakeAPI(t *testing.T) *fakeAPI {
	f := &fakeAPI{cfg: scaleapi.GatewayConfig{Enabled: true, Host: scaleHost, WSM02: matapi.Config{Enabled: true, Host: matHost}}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(func() {
		f.srv.Close()
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(f.errs) > 0 {
			t.Error(f.errs)
		}
	})
	return f
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get(yowapi.HeaderYow) != secret {
		w.WriteHeader(401)
		return
	}
	switch r.URL.Path {
	case scaleapi.PathConfig:
		_ = json.NewEncoder(w).Encode(f.cfg)
	case scaleapi.PathHeartbeat:
		_, _ = io.WriteString(w, `{"ok":true}`)
	case scaleapi.PathScale:
		var in scaleapi.ScaleCallRequest
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.scales = append(f.scales, in)
		_ = json.NewEncoder(w).Encode(scaleapi.ScaleCallResponse{Status: 200, Body: []byte(`{"status":0}`), Model: "WBS13"})
	case matapi.PathRequest:
		var in matapi.Request
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			f.errs = append(f.errs, err.Error())
		}
		f.mats = append(f.mats, in)
		f.ids = append(f.ids, r.Header.Get(matapi.HeaderRequestID))
		if f.fail != 0 {
			w.WriteHeader(f.fail)
			return
		}
		if f.answer != nil {
			_ = json.NewEncoder(w).Encode(f.answer)
			return
		}
		_ = json.NewEncoder(w).Encode(matapi.Response{Status: 200, Body: f.reply(in)})
	case matapi.PathFirmware:
		var in matapi.FirmwareRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			f.errs = append(f.errs, err.Error())
		}
		f.fwReqs = append(f.fwReqs, in)
		if f.fail != 0 {
			w.WriteHeader(f.fail)
			return
		}
		if f.hasFW {
			_ = json.NewEncoder(w).Encode(f.fw)
			return
		}
		w.WriteHeader(404)
	}
}

// reply does what a backend does with the DTO, so that the parsers prove it carries all they need.
func (f *fakeAPI) reply(in matapi.Request) []byte {
	p, now := in.Proto(), time.Now()
	var err error
	var out []byte
	switch in.Kind {
	case matproto.KindOnce:
		out, err = matproto.OnceReply("0123456789abcdef")
	case matproto.KindSessionNew:
		if !matproto.VerifyHash(p.Login.Auth, matSecret, "0123456789abcdef", p.Login.Hash) {
			return matproto.LoginAgainReply()
		}
		out, err = matproto.SessionReply(matproto.SessionInput{SessionID: "session-1", UTC: now.Unix()})
	case matproto.KindSummary:
		_, err = matproto.ParseSummary(p.Payload, now)
	case matproto.KindDetail:
		_, err = matproto.ParseDetail(p.Payload, now)
	case matproto.KindMeasure:
		_, err = matproto.ParseGroups(p.Payload, now)
	case matproto.KindActivityStore:
		_, err = matproto.ParseActivity(p, now)
		out = matproto.ActivityReply(7)
	case matproto.KindActivityUpdate:
		_, err = matproto.ParseActivity(p, now)
	case matproto.KindEvent:
		_, err = matproto.ParseEvent(p, now)
	}
	if err != nil {
		f.errs = append(f.errs, string(in.Kind)+": "+err.Error())
	}
	if out == nil {
		out = matproto.OKReply()
	}
	return out
}

func (f *fakeAPI) set(fn func()) { f.mu.Lock(); defer f.mu.Unlock(); fn() }

func (f *fakeAPI) counts() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.mats), len(f.scales)
}

func start(t *testing.T, f *fakeAPI) string {
	t.Helper()
	oc := scalegateway.ConfigEvery
	scalegateway.ConfigEvery = 10 * time.Millisecond
	t.Cleanup(func() { scalegateway.ConfigEvery = oc })
	sc, err := scaleapi.New(f.srv.URL, nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	mc, err := matapi.New(f.srv.URL, nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	s, err := scalegateway.Start(context.Background(), sc, scalegateway.StartOptions{Listen: "127.0.0.1:0", Version: "v",
		Sites: []scalegateway.Site{matgateway.Mount(mc)}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	for end := time.Now().Add(5 * time.Second); s.G.Ready(context.Background()) != nil; time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no settings")
		}
	}
	return s.Addrs()[0].String()
}

func newMat(t *testing.T, addr, host string) (*matsim.Mat, *matsim.Client) {
	t.Helper()
	m, err := matsim.New(matMAC, matSecret)
	if err != nil {
		t.Fatal(err)
	}
	c, err := m.NewClient(addr, matsim.ClientOptions{Host: host})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return m, c
}

func ctx5(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return c
}

func everything() matsim.Scenario {
	now := time.Now().Unix()
	return matsim.Scenario{Name: "all", Steps: []matsim.Step{
		{Kind: matsim.StepProbe},
		{Kind: matsim.StepLogin},
		{Kind: matsim.StepLive, Live: []matsim.LiveSample{{Time: now, Stage: 1, HR: 60, RR: 14}}},
		{Kind: matsim.StepCSV, CSV: []matsim.DetailRow{{UserID: 1, StartTime: now, Stage: 1}}, Chunked: true},
		{Kind: matsim.StepSummary, Summary: &matsim.SummaryData{StartDate: now - 3600, EndDate: now}},
		{Kind: matsim.StepActivity, Activity: &matsim.ActivityStep{StartDate: now - 3600, EndDate: now, Data: &matsim.ActivityData{HRAverage: 60}}},
		{Kind: matsim.StepActivity, Activity: &matsim.ActivityStep{Update: true, StartDate: now - 3600, EndDate: now}},
		{Kind: matsim.StepEvent, Event: &matsim.EventStep{Type: 76, Epoch: now, Data: `{"a":"b c&d"}`}},
		{Kind: matsim.StepDelete},
	}}
}

func TestAMatLogsInAndUploadsOnOneConnection(t *testing.T) {
	f := newFakeAPI(t)
	addr := start(t, f)
	m, c := newMat(t, addr, matHost)
	res, err := m.Run(ctx5(t), c, everything())
	if err != nil || res.Err() != nil {
		t.Fatalf("%v %v", err, res.Err())
	}
	if c.Dials != 1 || res.SessionID != "session-1" || res.ActivityID != 7 {
		t.Fatalf("dials %d, %+v", c.Dials, res)
	}
	f.set(func() {
		first := f.mats[0]
		if first.Host != matHost || first.ClientAddr != "127.0.0.1" || first.TLS || first.Route != "/once" || len(f.ids[0]) != 16 {
			t.Errorf("%+v %q", first, f.ids[0])
		}
		if len(f.scales) != 0 {
			t.Errorf("a mat request reached the scale route")
		}
	})
}

func TestAWrongSecretGetsTheApisRefusalAndCommandHeadersArePassedOn(t *testing.T) {
	f := newFakeAPI(t)
	addr := start(t, f)
	m, c := newMat(t, addr, matHost)
	res, err := m.Run(ctx5(t), c, matsim.Scenario{Steps: []matsim.Step{{Kind: matsim.StepLogin, WrongSecret: true}}})
	if err != nil || res.Err() != nil || res.SessionID != "" {
		t.Fatalf("%v %+v", err, res)
	}
	f.set(func() {
		f.answer = &matapi.Response{Status: 200, Body: matproto.ProbeReply(), Headers: []matproto.Header{{Name: "X-Yow-Cmd", Value: "reboot"}}}
	})
	if out := raw(t, addr, matHost, "/once", "action=probe"); !strings.Contains(out, "\r\nX-Yow-Cmd: reboot\r\n") {
		t.Fatalf("%q", out)
	}
}

// raw sends one request on a connection of its own and returns all that came back until the gateway
// closed it or it went quiet.
func raw(t *testing.T, addr, host, path, body string) string {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	req, _ := http.NewRequest("POST", "http://"+host+path, strings.NewReader(body))
	req.Close = true // the gateway closes after the reply
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	go func() { _ = req.Write(conn) }()
	out, _ := io.ReadAll(conn)
	return string(out)
}

// rawMethod sends one GET or HEAD to the gateway and returns all that came back.
func rawMethod(t *testing.T, addr, host, method, path string, headers map[string]string) string {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	req, _ := http.NewRequest(method, "http://"+host+path, nil)
	req.Host = host
	req.Close = true
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	go func() { _ = req.Write(conn) }()
	out, _ := io.ReadAll(conn)
	return string(out)
}

func splitReply(t *testing.T, out string) (string, string) {
	t.Helper()
	head, body, ok := strings.Cut(out, "\r\n\r\n")
	if !ok {
		t.Fatalf("no reply head: %q", out)
	}
	return head, body
}

func (f *fakeAPI) fwCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.fwReqs)
}

func wants(t *testing.T, out string, status, reason string) {
	t.Helper()
	if !strings.HasPrefix(out, "HTTP/1.1 "+status+" "+reason+"\r\n") || !strings.Contains(out, "Content-Type: application/json\r\n") ||
		!strings.Contains(out, "Connection: keep-alive\r\n") || !strings.HasSuffix(out, "\r\n\r\n"+`{"status":`+status+`}`) {
		t.Fatalf("got %q, want %s", out, status)
	}
}

func TestAMatIsToldToRetryWhenTheApiGivesNoAnswer(t *testing.T) {
	f := newFakeAPI(t)
	addr := start(t, f)
	for name, set := range map[string]func(){
		"the api fails":     func() { f.fail = 500 },
		"the api refuses":   func() { f.fail = 401 },
		"no body":           func() { f.answer = &matapi.Response{Status: 200} },
		"an unknown status": func() { f.answer = &matapi.Response{Status: 999, Body: []byte("{}")} },
		"a forbidden header": func() {
			f.answer = &matapi.Response{Status: 200, Body: []byte("{}"), Headers: []matproto.Header{{Name: "Connection", Value: "close"}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f.set(func() { f.fail, f.answer = 0, nil; set() })
			wants(t, raw(t, addr, matHost, "/once", "action=get"), "503", "Service Unavailable")
		})
	}
	t.Run("the api is gone", func(t *testing.T) {
		f.srv.Close()
		m, c := newMat(t, addr, matHost)
		res, err := m.Run(ctx5(t), c, matsim.Scenario{Steps: []matsim.Step{{Kind: matsim.StepProbe}}})
		if err != nil || res.Err() == nil || res.Calls[0].HTTP != 503 || res.Calls[0].Status != 503 {
			t.Fatalf("%v %+v", err, res)
		}
	})
}

func TestWhatTheGatewayAnswersItselfOnTheMatsHostIsJSON(t *testing.T) {
	f := newFakeAPI(t)
	addr := start(t, f)
	wants(t, raw(t, addr, matHost, "/cgi-bin/once", "action=get"), "404", "Not Found")
	wants(t, raw(t, addr, matHost, "/", ""), "404", "Not Found")
	wants(t, raw(t, addr, matHost, "/once", "action=nope"), "400", "Bad Request")
	wants(t, raw(t, addr, matHost, "/once", "action=get&action=get"), "400", "Bad Request")
	wants(t, raw(t, addr, matHost, "/once", strings.Repeat("a", matproto.MaxBody+1)), "413", "Payload Too Large")
	wants(t, raw(t, addr, matHost, "/maint", strings.Repeat("a", matproto.MaxCSVBody+1)), "413", "Payload Too Large")
	// Within the route's cap, but too large for this kind of upload: matproto says so.
	wants(t, raw(t, addr, matHost, "/maint", "action=store&source=1&type=1&data="+strings.Repeat("a", matproto.MaxBody)), "413", "Payload Too Large")
	if n, _ := f.counts(); n != 0 {
		t.Fatalf("%d requests reached the api", n)
	}
	big := "action=store&sessionid=s&source=1&type=4&data=" + matproto.CSVHeader + strings.Repeat("%0A", 100000)
	f.set(func() { f.answer = &matapi.Response{Status: 200, Body: matproto.OKReply()} })
	if out := raw(t, addr, matHost, "/maint", big); !strings.HasPrefix(out, "HTTP/1.1 200 ") {
		t.Fatalf("a large CSV upload: %q", out)
	}
}

func TestTheMatsHaveARateOfTheirOwn(t *testing.T) {
	f := newFakeAPI(t)
	addr := start(t, f)
	m, c := newMat(t, addr, matHost)
	var limited string
	for range 100 {
		res, err := m.Run(ctx5(t), c, matsim.Scenario{Steps: []matsim.Step{{Kind: matsim.StepProbe}}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Calls[0].HTTP == 429 {
			limited = "yes"
			break
		}
	}
	if limited == "" {
		t.Fatal("never limited")
	}
	if out := raw(t, addr, scaleHost, "/once", "action=get"); !strings.HasPrefix(out, "HTTP/1.1 200 ") {
		t.Fatalf("the scales are limited by the mats' rate: %q", out)
	}
}

func TestADisabledSiteAnswersNothingAndAnOlderApiMeansNoSite(t *testing.T) {
	t.Run("disabled", func(t *testing.T) {
		f := newFakeAPI(t)
		f.cfg.WSM02.Enabled = false
		addr := start(t, f)
		wants(t, raw(t, addr, matHost, "/once", "action=get"), "404", "Not Found")
		if mats, scales := f.counts(); mats+scales != 0 {
			t.Fatal(mats, scales)
		}
	})
	t.Run("an older api", func(t *testing.T) {
		f := newFakeAPI(t)
		f.cfg.WSM02 = matapi.Config{}
		addr := start(t, f)
		if out := raw(t, addr, matHost, "/once", "action=get"); !strings.HasPrefix(out, "HTTP/1.1 403 ") {
			t.Fatalf("%q", out)
		}
		if mats, _ := f.counts(); mats != 0 {
			t.Fatal(mats)
		}
	})
}

func TestTheScaleRoutesStayOnTheirOwnHost(t *testing.T) {
	f := newFakeAPI(t)
	addr := start(t, f)
	for _, path := range []string{"/once", "/cgi-bin/once"} {
		if out := raw(t, addr, scaleHost, path, "action=get"); !strings.HasPrefix(out, "HTTP/1.1 200 ") {
			t.Fatalf("%s: %q", path, out)
		}
	}
	if out := raw(t, addr, scaleHost, "/maint", "action=store"); !strings.HasPrefix(out, "HTTP/1.1 404 ") || !strings.Contains(out, "text/plain") {
		t.Fatalf("a mat route on the scale host: %q", out)
	}
	if out := raw(t, addr, "other.test", "/once", "action=get"); !strings.HasPrefix(out, "HTTP/1.1 403 ") {
		t.Fatalf("another host: %q", out)
	}
	if mats, scales := f.counts(); mats != 0 || scales != 2 {
		t.Fatal(mats, scales)
	}
	f.set(func() { f.cfg.Enabled = false })
	m, c := newMat(t, addr, matHost)
	for end := time.Now().Add(5 * time.Second); !strings.HasPrefix(raw(t, addr, scaleHost, "/once", "action=get"), "HTTP/1.1 404 "); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the scales stay on")
		}
	}
	if res, err := m.Session(ctx5(t), c); err != nil || res.Err() != nil {
		t.Fatalf("mats with the scales off: %v %v", err, res.Err())
	}
}

func TestFirmwareRouteServesBinaryRepliesOnTheMatHost(t *testing.T) {
	f := newFakeAPI(t)
	addr := start(t, f)
	tokenPath := "/fw/0123456789abcdef"
	f.set(func() {
		f.hasFW = true
		f.fw = matapi.FirmwareResponse{Status: 206, Header: map[string]string{
			"Accept-Ranges": "bytes", "Connection": "keep-alive", "Content-Length": "4",
			"Content-Range": "bytes 0-3/10", "Content-Type": "application/octet-stream",
		}, Body: []byte{0, 1, 2, 3}}
	})
	out := rawMethod(t, addr, matHost, "GET", tokenPath, map[string]string{"Range": "bytes=0-3"})
	head, body := splitReply(t, out)
	if !strings.HasPrefix(head, "HTTP/1.1 206 Partial Content\r\n") || !strings.Contains(head, "Content-Range: bytes 0-3/10\r\n") ||
		!strings.Contains(head, "Content-Length: 4\r\n") || body != string([]byte{0, 1, 2, 3}) {
		t.Fatalf("GET reply %q", out)
	}
	if f.fwCount() != 1 || f.fwReqs[0].Method != "GET" || f.fwReqs[0].Path != tokenPath || f.fwReqs[0].Range != "bytes=0-3" || f.fwReqs[0].Host != matHost {
		t.Fatalf("request %+v", f.fwReqs)
	}
	f.set(func() {
		f.fw = matapi.FirmwareResponse{Status: 200, Header: map[string]string{
			"Accept-Ranges": "bytes", "Connection": "keep-alive", "Content-Length": "10",
			"Content-Type": "application/octet-stream",
		}}
	})
	out = rawMethod(t, addr, matHost, "HEAD", tokenPath, nil)
	head, body = splitReply(t, out)
	if !strings.HasPrefix(head, "HTTP/1.1 200 OK\r\n") || !strings.Contains(head, "Content-Length: 10\r\n") || body != "" {
		t.Fatalf("HEAD reply %q", out)
	}
	if f.fwReqs[1].Method != "HEAD" || f.fwReqs[1].Range != "" {
		t.Fatalf("HEAD request %+v", f.fwReqs[1])
	}
	f.set(func() {
		f.fw = matapi.FirmwareResponse{Status: 416, Header: map[string]string{
			"Connection": "keep-alive", "Content-Length": "0", "Content-Range": "bytes */10",
		}}
	})
	out = rawMethod(t, addr, matHost, "GET", tokenPath, map[string]string{"Range": "bytes=-3"})
	head, body = splitReply(t, out)
	if !strings.HasPrefix(head, "HTTP/1.1 416 Range Not Satisfiable\r\n") || !strings.Contains(head, "Content-Range: bytes */10") || body != "" {
		t.Fatalf("416 reply %q", out)
	}
	// The scale host keeps its own 404 and the API is not called for the image route.
	before := f.fwCount()
	if out := rawMethod(t, addr, scaleHost, "GET", tokenPath, nil); !strings.HasPrefix(out, "HTTP/1.1 404 ") || !strings.Contains(out, "text/plain") {
		t.Fatalf("scale host: %q", out)
	}
	if f.fwCount() != before {
		t.Fatal("a scale request reached the firmware route")
	}
	if out := rawMethod(t, addr, "other.test", "GET", tokenPath, nil); !strings.HasPrefix(out, "HTTP/1.1 403 ") {
		t.Fatalf("other host: %q", out)
	}
	// A POST to an image path is not a mat route.
	wants(t, raw(t, addr, matHost, tokenPath, ""), "404", "Not Found")
}

func TestFirmwareRouteFailsClosedWhenTheApiIsUnavailableOrUnusable(t *testing.T) {
	f := newFakeAPI(t)
	addr := start(t, f)
	path := "/fw/0123456789abcdef"
	check503 := func(t *testing.T, method string) {
		t.Helper()
		out := rawMethod(t, addr, matHost, method, path, nil)
		head, body := splitReply(t, out)
		if !strings.HasPrefix(head, "HTTP/1.1 503 Service Unavailable\r\n") || !strings.Contains(head, "Connection: keep-alive\r\n") ||
			!strings.Contains(head, "Content-Length: 0\r\n") || body != "" {
			t.Fatalf("%s: %q", method, out)
		}
	}
	for name, setup := range map[string]func(){
		"api fails":   func() { f.fail = 500 },
		"api refused": func() { f.fail = 401 },
		"no connection": func() {
			f.hasFW = true
			f.fw = matapi.FirmwareResponse{Status: 200, Header: map[string]string{"Content-Length": "0"}}
		},
		"unknown status": func() {
			f.hasFW = true
			f.fw = matapi.FirmwareResponse{Status: 999, Header: map[string]string{"Connection": "keep-alive", "Content-Length": "0"}}
		},
		"forbidden header": func() {
			f.hasFW = true
			f.fw = matapi.FirmwareResponse{Status: 200, Header: map[string]string{"Connection": "close", "Content-Length": "0"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f.set(func() { f.fail, f.hasFW = 0, false; f.fw = matapi.FirmwareResponse{}; setup() })
			check503(t, "GET")
			check503(t, "HEAD")
		})
	}
	t.Run("api gone", func(t *testing.T) {
		f.srv.Close()
		check503(t, "GET")
	})
}

func TestFirmwareRangeRequestsAreExemptFromTheMatSiteRate(t *testing.T) {
	f := newFakeAPI(t)
	addr := start(t, f)
	f.set(func() {
		f.hasFW = true
		f.fw = matapi.FirmwareResponse{Status: 404, Header: map[string]string{
			"Connection": "keep-alive", "Content-Length": "0",
		}}
	})
	for i := 0; i < 45; i++ {
		out := rawMethod(t, addr, matHost, "GET", "/fw/0123456789abcdef", map[string]string{"Range": "bytes=0-3"})
		if !strings.HasPrefix(out, "HTTP/1.1 404 Not Found\r\n") {
			t.Fatalf("range %d: %q", i, out)
		}
	}
	// The mat sync routes still have their own small bucket.
	m, c := newMat(t, addr, matHost)
	limited := false
	for range 100 {
		res, err := m.Run(ctx5(t), c, matsim.Scenario{Steps: []matsim.Step{{Kind: matsim.StepProbe}}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Calls[0].HTTP == 429 {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("the mat sync rate was lost")
	}
}
