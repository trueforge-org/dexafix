package scalegateway

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/gateway"
	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
)

func postRaw(t *testing.T, addr, path, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func waitReports(t *testing.T, f *fakeAPI, n int) []scaleapi.UnsupportedCallsReport {
	t.Helper()
	var out []scaleapi.UnsupportedCallsReport
	wait(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		out = append(out[:0], f.reports...)
		return len(out) >= n
	})
	return out
}

func TestUnsupportedCallsAreObservedAsynchronouslyAndKeepThe404(t *testing.T) {
	f := newFakeAPI(t)
	f.cfg.ObserveUnsupported = true
	s := start(t, f)
	addr := s.Addrs()[0].String()
	status, _ := postRaw(t, addr, "/v2/ghost", "action=teleport&sessionid=secret-session&appname=WBS13&currentfw=999")
	if status != http.StatusNotFound {
		t.Fatalf("status %d", status)
	}
	reports := waitReports(t, f, 1)
	got := reports[len(reports)-1].Calls
	if len(got) != 1 {
		t.Fatalf("reports %+v", reports)
	}
	if got[0].SessionID != "secret-session" || got[0].ClientAddr == "" || bytes.Contains(got[0].Detail, []byte("secret-session")) {
		t.Fatalf("call %+v detail %s", got[0], got[0].Detail)
	}
	obs, err := scaleproto.DecodeUnsupportedRequest(got[0].Detail)
	if err != nil || obs.Path != "/v2/ghost" || obs.Action != "teleport" || obs.Reason != "unknown-path" || obs.Status != 404 {
		t.Fatalf("detail %+v err %v", obs, err)
	}
	if obs.Claims.Model != "WBS13" || obs.Claims.Firmware != "999" {
		t.Fatalf("claims %+v", obs.Claims)
	}
}

func TestUnverifiedCallsWaitForTheSecondSwitch(t *testing.T) {
	f := newFakeAPI(t)
	f.cfg.ObserveUnsupported = true
	s := start(t, f)
	addr := s.Addrs()[0].String()
	if status, _ := postRaw(t, addr, "/v2/ghost", "action=one"); status != http.StatusNotFound {
		t.Fatalf("status %d", status)
	}
	// The next request has a session and is sent; if the first had been sent too there would be 2 calls.
	if status, _ := postRaw(t, addr, "/v2/ghost", "action=two&sessionid=sess"); status != http.StatusNotFound {
		t.Fatalf("status %d", status)
	}
	reports := waitReports(t, f, 1)
	if n := len(reports[len(reports)-1].Calls); n != 1 {
		t.Fatalf("got %d calls, want only the session-bearing one", n)
	}
	f.set(func(f *fakeAPI) { f.cfg.IncludeUnverified = true })
	// Wait for the poll to apply the setting by repeating until one report has two calls (batches may split).
	var calls int
	wait(t, func() bool {
		_, _ = postRaw(t, addr, "/v2/ghost", "action=three")
		f.mu.Lock()
		defer f.mu.Unlock()
		calls = 0
		for _, r := range f.reports {
			calls += len(r.Calls)
		}
		return calls >= 2
	})
}

func TestMatchedUnsupportedActionsAreObservedAfterTheReply(t *testing.T) {
	f := newFakeAPI(t)
	f.cfg.ObserveUnsupported = true
	f.resp = scaleapi.ScaleCallResponse{Status: 400, Body: []byte("{\"status\":400,\"error\":\"unsupported action\"}\n"), UnsupportedReason: "unsupported-action"}
	s := start(t, f)
	addr := s.Addrs()[0].String()
	status, _ := postRaw(t, addr, "/session", "action=invented&sessionid=sess")
	if status != http.StatusBadRequest {
		t.Fatalf("status %d", status)
	}
	reports := waitReports(t, f, 1)
	obs, err := scaleproto.DecodeUnsupportedRequest(reports[len(reports)-1].Calls[0].Detail)
	if err != nil || obs.Reason != "unsupported-action" || obs.Status != 400 {
		t.Fatalf("obs %+v err %v", obs, err)
	}
}

func TestObservationIsOffByDefault(t *testing.T) {
	f := newFakeAPI(t)
	s := start(t, f)
	addr := s.Addrs()[0].String()
	if status, _ := postRaw(t, addr, "/v2/ghost", "action=one&sessionid=sess"); status != http.StatusNotFound {
		t.Fatalf("status %d", status)
	}
	// A supported call, then an unsupported one, with observation still off: no report may appear.
	if status, _ := postRaw(t, addr, "/once", "action=get"); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	time.Sleep(50 * time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.reports) != 0 {
		t.Fatalf("reports while off: %+v", f.reports)
	}
}

func TestWantedPrecheckAndDropAccounting(t *testing.T) {
	o := newObserver(nil)
	req := func(method, path, raw, ct string) *http.Request {
		u, _ := url.Parse("http://x" + path)
		u.RawQuery = raw
		r := &http.Request{Method: method, URL: u, Header: http.Header{}}
		if ct != "" {
			r.Header.Set("Content-Type", ct)
		}
		return r
	}
	if o.wanted(req("POST", "/once", "", "")) {
		t.Fatal("disabled observer wanted a request")
	}
	o.enabled.Store(true)
	for _, r := range []*http.Request{
		req("POST", "/once", "", ""),
		req("GET", "/session", "", ""),
		req("POST", "/v2/unknown", "", ""),
		req("POST", "/other", "", "application/x-www-form-urlencoded"),
		req("POST", "/other", "action=x", ""),
	} {
		if !o.wanted(r) {
			t.Fatalf("not wanted: %s %s", r.Method, r.URL)
		}
	}
	if o.wanted(req("GET", "/other", "", "")) {
		t.Fatal("random GET wanted")
	}
	for i := 0; i < observeQueue+2; i++ {
		o.note(gatewayRequestForTest(), 404)
	}
	if o.dropped.Load() < 1 {
		t.Fatal("full queue did not count drops")
	}
	var nilObserver *observer
	nilObserver.note(gatewayRequestForTest(), 404)
}

func gatewayRequestForTest() *gateway.Request {
	r, _ := http.NewRequest(http.MethodPost, "http://x/v2/x", strings.NewReader("action=a"))
	return &gateway.Request{Request: r, Body: []byte("action=a"), ClientAddr: "127.0.0.1"}
}

func TestObserverFlushSkipsSupportedAndReportsErrors(t *testing.T) {
	f := newFakeAPI(t)
	o := newObserver(mustClient(t, f))
	o.enabled.Store(true)
	o.unverified.Store(true)
	o.flush(context.Background(), []rawObservation{{method: "POST", path: "/once", body: []byte("action=get")}})
	f.mu.Lock()
	before := len(f.reports)
	f.mu.Unlock()
	if before != 0 {
		t.Fatalf("supported call reported: %d", before)
	}
	o.flush(context.Background(), []rawObservation{{method: "POST", path: "/v2/x", body: []byte("action=x"), status: 404}})
	waitReports(t, f, 1)

	bad := newFakeAPI(t)
	bad.status = 500
	o = newObserver(mustClient(t, bad))
	o.enabled.Store(true)
	o.unverified.Store(true)
	o.flush(context.Background(), []rawObservation{{method: "POST", path: "/v2/x", body: []byte("action=x"), status: 404}})
	if o.dropped.Load() != 1 {
		t.Fatalf("a failed report did not count its call as dropped: %d", o.dropped.Load())
	}
}

func TestObserverRunStopsWithContextAndBatches(t *testing.T) {
	f := newFakeAPI(t)
	o := newObserver(mustClient(t, f))
	o.enabled.Store(true)
	o.unverified.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { o.run(ctx); close(done) }()
	for i := 0; i < 3; i++ {
		o.queue <- rawObservation{method: "POST", path: "/v2/x", body: []byte("action=x"), status: 404}
	}
	reports := waitReports(t, f, 1)
	total := 0
	for _, r := range reports {
		total += len(r.Calls)
	}
	if total < 3 {
		// Later drains are batched; wait for all.
		wait(t, func() bool {
			f.mu.Lock()
			defer f.mu.Unlock()
			total = 0
			for _, r := range f.reports {
				total += len(r.Calls)
			}
			return total >= 3
		})
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("observer did not stop")
	}
}

func TestObservationAdmissionAndReportAreBounded(t *testing.T) {
	// A tiny admission budget drops excess requests before body parsing; the 404 is unaffected.
	o := newObserver(nil)
	o.enabled.Store(true)
	o.admit = &edge.Limiter{Rate: 0.001, Burst: 1}
	r, _ := http.NewRequest(http.MethodPost, "http://x/v2/ghost", nil)
	if !o.wanted(r) {
		t.Fatal("the first request was not admitted")
	}
	if o.wanted(r) || o.dropped.Load() != 1 {
		t.Fatalf("admission not bounded: dropped %d", o.dropped.Load())
	}
	disabled := newObserver(nil)
	disabled.enqueue(gatewayRequestForTest(), 404)
	if len(disabled.queue) != 0 {
		t.Fatal("a disabled observer enqueued a request")
	}
	// Matched unsupported actions go through note and use the same budget.
	o2 := newObserver(nil)
	o2.enabled.Store(true)
	o2.admit = &edge.Limiter{Rate: 0.001, Burst: 1}
	o2.note(gatewayRequestForTest(), 400)
	o2.note(gatewayRequestForTest(), 400)
	if len(o2.queue) != 1 || o2.dropped.Load() != 1 {
		t.Fatalf("note budget: queue %d dropped %d", len(o2.queue), o2.dropped.Load())
	}
	// The reporting budget drops whole batches rather than spending the YOW API budget.
	f := newFakeAPI(t)
	o3 := newObserver(mustClient(t, f))
	o3.enabled.Store(true)
	o3.unverified.Store(true)
	o3.report = &edge.Limiter{Rate: 0.001, Burst: 1}
	o3.flush(context.Background(), []rawObservation{{method: "POST", path: "/v2/x", body: []byte("action=x"), status: 404}})
	waitReports(t, f, 1)
	o3.flush(context.Background(), []rawObservation{{method: "POST", path: "/v2/x", body: []byte("action=x"), status: 404}})
	if o3.dropped.Load() != 1 {
		t.Fatalf("report budget dropped %d", o3.dropped.Load())
	}
}

func mustClient(t *testing.T, f *fakeAPI) *scaleapi.Client {
	t.Helper()
	c, err := scaleapi.New(f.srv.URL, nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
