package matsim_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	matproto "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	matsim "github.com/trueforge-org/dexafix/pkg/withings/wsm02/sim"
)

type seen struct {
	path    string
	query   string
	action  string
	chunked bool
	req     *matproto.Request
}

type server struct {
	t         *testing.T
	ln        net.Listener
	now       time.Time
	mac       string
	secret    string
	mu        sync.Mutex
	conns     int
	active    map[net.Conn]bool
	requests  []seen
	errors    []string
	nonce     string
	sessionID string
	expire    bool
	activity  int64
	summary   matproto.Summary
	detail    []matproto.Minute
	live      []matproto.Minute
	events    []matproto.Event
	acts      []matproto.Activity
}

func newServer(t *testing.T, now time.Time) *server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &server{t: t, ln: ln, now: now, mac: "00:24:e4:aa:00:01", secret: "s3cret", active: map[net.Conn]bool{}}
	go s.serve()
	t.Cleanup(func() {
		_ = ln.Close()
		s.mu.Lock()
		for c := range s.active {
			_ = c.Close()
		}
		s.mu.Unlock()
	})
	return s
}

func (s *server) addr() string { return s.ln.Addr().String() }

func (s *server) fail(format string, a ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.errors = append(s.errors, fmt.Sprintf(format, a...))
}

func (s *server) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.conns++
		s.active[conn] = true
		s.mu.Unlock()
		go s.connLoop(conn)
	}
}

func (s *server) connLoop(conn net.Conn) {
	defer func() {
		_ = conn.Close()
		s.mu.Lock()
		delete(s.active, conn)
		s.mu.Unlock()
	}()
	br := bufio.NewReader(conn)
	for {
		hreq, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		body, err := io.ReadAll(hreq.Body)
		_ = hreq.Body.Close()
		if err != nil {
			return
		}
		s.handle(conn, hreq, body)
	}
}

func (s *server) handle(conn net.Conn, hreq *http.Request, body []byte) {
	req, err := matproto.Parse(hreq.Method, hreq.URL.Path, hreq.URL.RawQuery, hreq.Header.Get("Session-Id"), body)
	if err != nil {
		s.fail("%s %s: %v", hreq.Method, hreq.URL.Path, err)
		return
	}
	action := req.Form.Get("action")
	if req.Login != nil {
		action = "new"
	}
	if req.Kind == matproto.KindEvent {
		action = "fire"
	}
	s.mu.Lock()
	s.requests = append(s.requests, seen{path: hreq.URL.Path, query: hreq.URL.RawQuery, action: action, chunked: len(hreq.TransferEncoding) > 0, req: req})
	expire := s.expire
	s.mu.Unlock()

	var reply []byte
	switch req.Kind {
	case matproto.KindProbe:
		reply = matproto.ProbeReply()
	case matproto.KindOnce:
		s.mu.Lock()
		s.nonce = fmt.Sprintf("%016x", len(s.requests))
		once := s.nonce
		s.mu.Unlock()
		b, err := matproto.OnceReply(once)
		if err != nil {
			s.fail("once: %v", err)
			return
		}
		reply = b
	case matproto.KindSessionNew:
		s.mu.Lock()
		once, sid := s.nonce, s.sessionID
		if req.Login.MAC != "0024E4AA0001" || !matproto.VerifyHash(req.Login.Auth, s.secret, once, req.Login.Hash) {
			s.mu.Unlock()
			reply = matproto.LoginAgainReply()
			break
		}
		sid = fmt.Sprintf("session%08d", len(s.requests))
		s.sessionID = sid
		s.mu.Unlock()
		ctp, err := scaleproto.ZoneTriplet("Europe/Amsterdam", s.now.Unix())
		if err != nil {
			s.fail("ctp: %v", err)
			return
		}
		b, err := matproto.SessionReply(matproto.SessionInput{
			SessionID: sid, UTC: s.now.Unix(), CTP: &ctp,
			Ind: matproto.Ind{LG: "en_US", STP: new(0), TMP: new(0), MuteMic: new(false), Presence: new(false),
				Apnea: new(true), HighFreqSync: new(true)},
			Person: &matproto.Person{ID: 42, FirstName: "Sleeper", HeightM: new(1.75), Sex: new(0), WeightKg: new(75.0)},
		})
		if err != nil {
			s.fail("session reply: %v", err)
			return
		}
		reply = b
	case matproto.KindSessionDelete:
		s.mu.Lock()
		ok := req.SessionID != "" && req.SessionID == s.sessionID
		s.sessionID = ""
		s.mu.Unlock()
		if !ok {
			s.fail("delete of unknown session %q", req.SessionID)
		}
		reply = matproto.OKReply()
	case matproto.KindSummary:
		sum, err := matproto.ParseSummary(req.Payload, s.now)
		if err != nil {
			s.fail("summary: %v", err)
			return
		}
		s.mu.Lock()
		s.summary = sum
		s.mu.Unlock()
		reply = matproto.OKReply()
	case matproto.KindDetail:
		ms, err := matproto.ParseDetail(req.Payload, s.now)
		if err != nil {
			s.fail("detail: %v", err)
			return
		}
		s.mu.Lock()
		s.detail = ms
		s.mu.Unlock()
		reply = matproto.OKReply()
	case matproto.KindMeasure:
		ms, err := matproto.ParseGroups(req.Payload, s.now)
		if err != nil {
			s.fail("measure: %v", err)
			return
		}
		if expire {
			s.mu.Lock()
			s.expire = false
			s.mu.Unlock()
			reply = matproto.LoginAgainReply()
			break
		}
		s.mu.Lock()
		live := req.SessionID == s.sessionID
		if live {
			s.live = ms
		}
		s.mu.Unlock()
		if !live {
			s.fail("measure with session %q, current %q", req.SessionID, s.sessionID)
		}
		reply = matproto.OKReply()
	case matproto.KindActivityStore, matproto.KindActivityUpdate:
		a, err := matproto.ParseActivity(req, s.now)
		if err != nil {
			s.fail("activity: %v", err)
			return
		}
		s.mu.Lock()
		s.acts = append(s.acts, a)
		s.mu.Unlock()
		if req.Kind == matproto.KindActivityStore {
			reply = matproto.ActivityReply(42)
		} else {
			if a.ActivityID != "42" {
				s.fail("activity update id %q", a.ActivityID)
			}
			reply = matproto.OKReply()
		}
	case matproto.KindEvent:
		ev, err := matproto.ParseEvent(req, s.now)
		if err != nil {
			s.fail("event: %v", err)
			return
		}
		s.mu.Lock()
		s.events = append(s.events, ev)
		s.mu.Unlock()
		reply = matproto.OKReply()
	default:
		s.fail("unexpected kind %q on %s", req.Kind, hreq.URL.Path)
		return
	}
	out, err := matproto.Frame(s.now, 200, reply, matproto.Header{Name: "X-Yow-Test", Value: "1"})
	if err != nil {
		s.fail("frame: %v", err)
		return
	}
	if _, err := conn.Write(out); err != nil {
		return
	}
}

func TestProtoAndSimulatorWalkASessionTogether(t *testing.T) {
	now := time.Unix(1766000000, 0)
	s := newServer(t, now)
	s.expire = true // the first live upload is refused with 2555 once
	m, err := matsim.New(s.mac, s.secret)
	if err != nil {
		t.Fatal(err)
	}
	c, err := m.NewClient(s.addr(), matsim.ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sample := matsim.LiveSample{Time: now.Unix() - 60, Stage: 2, HR: 54, RR: 14, Pressure: 4080, Snoring: 100, Breathing: -1, AHI: -2, SDNN: 52, RMSSD: 41, Movement: 6, HRVQuality: 90}
	row := matsim.DetailRow{UserID: 42, StartTime: now.Unix() - 120, Stage: 2, StageBeforeRewrite: 1, HRTenths: -125, RRTenths: 140, MCUTenths: 291, Gain: 255, Pressure: 4080, MicRMS: 710, Breathing: -1, AHI: -2, SDNN: 52, RMSSD: 41, AFib: -3, Movement: 6, HRVQuality: 90}
	summary := &matsim.SummaryData{StartDate: now.Unix(), EndDate: now.Unix() + 3600, Awake: 60, SleepLight: 1200, SleepDeep: 900, SleepRem: 600, Completed: 1, ApneaMedicalResult: 1.5, AHIAsleepSum: 3}
	act := &matsim.ActivityData{WakeupDuration: 900, LightSleepDuration: 14400, DeepSleepDuration: 6300, WakeupCount: 3,
		HRAverage: 58.5, Snoring: 120, SnoringEpisodeCount: 2, BreathingEventProbability: 12.5, ApneaActivated: true, ApneaHypopneaIndex: 1.25}
	sc := matsim.Scenario{Name: "end to end", Steps: []matsim.Step{
		{Kind: matsim.StepProbe},
		{Kind: matsim.StepLogin},
		{Kind: matsim.StepLive, Live: []matsim.LiveSample{sample}},
		{Kind: matsim.StepCSV, CSV: []matsim.DetailRow{row}, Chunked: true},
		{Kind: matsim.StepSummary, Summary: summary},
		{Kind: matsim.StepActivity, Activity: &matsim.ActivityStep{Model: 63, Subcategory: 1, StartDate: now.Unix(), EndDate: now.Unix() + 3600,
			Completed: 1, SnoringEnabled: 1, Data: act, DebugData: `{"snoringepisodecount":2}`}},
		{Kind: matsim.StepActivity, Activity: &matsim.ActivityStep{Update: true, Completed: 1}},
		{Kind: matsim.StepEvent, Event: &matsim.EventStep{Type: 74, Epoch: now.Unix(), TTL: 180, Data: `{"startdate":1766000000}`}},
		{Kind: matsim.StepEvent, Event: &matsim.EventStep{Type: 75, Epoch: now.Unix() - 30}},
		{Kind: matsim.StepDelete},
	}}
	res, err := m.Run(context.Background(), c, sc)
	reqs, conns := func() ([]seen, int) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return append([]seen(nil), s.requests...), s.conns
	}()
	s.mu.Lock()
	errs := append([]string(nil), s.errors...)
	live, detail, sum, events, acts := s.live, s.detail, s.summary, s.events, s.acts
	s.mu.Unlock()
	if err != nil || res.Err() != nil {
		t.Fatalf("run: %v / %v", err, res.Err())
	}
	if len(errs) != 0 {
		t.Fatalf("server errors: %v", errs)
	}
	if res.Logins != 2 || res.Relogins != 1 || res.ActivityID != 42 || c.Dials != 1 || conns != 1 {
		t.Fatalf("result %+v dials=%d conns=%d", res, c.Dials, conns)
	}
	// Keep-alive was used through the whole run, including the relogin.
	for _, r := range reqs {
		if !strings.Contains(r.query, "appliver=129&appname=WSM02&apppfm=device") {
			t.Errorf("query %q", r.query)
		}
		if r.req == nil {
			t.Errorf("unparsed request %s", r.path)
		}
	}
	// The live upload, refused once with 2555, was sent again after a new login.
	var measureSessions []string
	var sawChunked bool
	for _, r := range reqs {
		if r.path == "/v2/measure" {
			measureSessions = append(measureSessions, r.req.SessionID)
		}
		if r.path == "/maint" && r.req.Kind == matproto.KindDetail {
			if !r.chunked {
				t.Error("CSV upload was not chunked")
			}
			sawChunked = true
		}
	}
	if len(measureSessions) != 2 || measureSessions[0] == measureSessions[1] || measureSessions[0] == "" || measureSessions[1] == "" || !sawChunked {
		t.Fatalf("measure sessions %v chunked %v", measureSessions, sawChunked)
	}
	if len(live) != 1 || *live[0].Stage != sample.Stage || *live[0].HR != sample.HR*10 || *live[0].RR != sample.RR*10 ||
		*live[0].Pressure != sample.Pressure || *live[0].Snoring != sample.Snoring || *live[0].BreathingProbability != sample.Breathing ||
		*live[0].AHI != sample.AHI || *live[0].SDNN != sample.SDNN || *live[0].RMSSD != sample.RMSSD ||
		*live[0].Movement != sample.Movement || *live[0].HRVQuality != sample.HRVQuality || !live[0].Trusted {
		t.Fatalf("live %+v", live)
	}
	if len(detail) != 1 || *detail[0].UserID != row.UserID || *detail[0].HR != row.HRTenths || *detail[0].RR != row.RRTenths ||
		*detail[0].MCUTemp != row.MCUTenths || *detail[0].BreathingProbability != row.Breathing || *detail[0].AHI != row.AHI ||
		*detail[0].AFib != row.AFib || *detail[0].HRVQuality != row.HRVQuality || !detail[0].Detail || !detail[0].Trusted {
		t.Fatalf("detail %+v", detail)
	}
	if *sum.StartDate != summary.StartDate || *sum.SleepLight != summary.SleepLight || *sum.ApneaMedicalResult != summary.ApneaMedicalResult || !sum.Trusted {
		t.Fatalf("summary %+v", sum)
	}
	if len(acts) != 2 || !acts[0].Trusted || acts[0].Data == nil || *acts[0].Data.WakeupDuration != act.WakeupDuration ||
		*acts[0].Data.HRAverage != act.HRAverage || *acts[0].Data.ApneaActivated != act.ApneaActivated ||
		*acts[0].Data.ApneaHypopneaIndex != act.ApneaHypopneaIndex || string(acts[0].DebugData) != `{"snoringepisodecount":2}` ||
		acts[1].ActivityID != "42" || acts[1].Data != nil {
		t.Fatalf("activities %+v", acts)
	}
	if len(events) != 2 || events[0].Type != 74 || events[1].Type != 75 || events[0].UserID == nil || *events[0].UserID != 42 ||
		*events[0].TTL != 180 || string(events[0].Data) != `{"startdate":1766000000}` || string(events[1].Data) != "{}" {
		t.Fatalf("events %+v", events)
	}
	if res.SessionID == "" || len(res.SessionID) > 30 || res.UTC != now.Unix() {
		t.Fatalf("session %+v", res)
	}
}
