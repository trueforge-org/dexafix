package scalegateway

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/gateway"
	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
)

func gatewayDiagnosticCodes(b *diagnostics.Buffer) []diagnostics.Code {
	events := b.Snapshot()
	out := make([]diagnostics.Code, len(events))
	for i, e := range events {
		out[i] = e.Code
	}
	return out
}

func heartbeatCount(f *fakeAPI) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.hbs)
}

func startGatewayWithDiagnostics(t *testing.T, c *scaleapi.Client, b *diagnostics.Buffer) *Service {
	t.Helper()
	oc, oh := ConfigEvery, HeartbeatEvery
	ConfigEvery, HeartbeatEvery = 10*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { ConfigEvery, HeartbeatEvery = oc, oh })
	s, err := Start(context.Background(), c, StartOptions{
		Listen: "127.0.0.1:0", TLSListen: "127.0.0.1:0", Version: "v9", Diagnostics: b,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	wait(t, func() bool { return s.G.Ready(context.Background()) == nil })
	return s
}

func TestGatewayRecordsLifecycleOnceAndNoPerPollNoise(t *testing.T) {
	f := newFakeAPI(t)
	c, err := scaleapi.New(f.srv.URL, nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	b := diagnostics.NewBuffer()
	s := startGatewayWithDiagnostics(t, c, b)
	wait(t, func() bool { return heartbeatCount(f) >= 2 })
	if got := gatewayDiagnosticCodes(b); !slices.Equal(got, []diagnostics.Code{diagnostics.CodeStarted}) {
		t.Fatalf("events before close: %v", got)
	}
	for _, e := range b.Snapshot() {
		if !e.ValidFor(diagnostics.ServiceYOW) {
			t.Errorf("invalid yow event: %+v", e)
		}
	}

	s.Close()
	s.Close()
	want := []diagnostics.Code{diagnostics.CodeStopped, diagnostics.CodeStarted}
	if got := gatewayDiagnosticCodes(b); !slices.Equal(got, want) {
		t.Fatalf("events after close: %v, want %v", got, want)
	}
}

type requestCounter struct {
	next  http.RoundTripper
	count atomic.Int64
}

func (c *requestCounter) RoundTrip(r *http.Request) (*http.Response, error) {
	c.count.Add(1)
	return c.next.RoundTrip(r)
}

func TestGatewayStartRecordsUnavailableOnceWhenTheApiStaysDown(t *testing.T) {
	f := newFakeAPI(t)
	f.set(func(f *fakeAPI) { f.status = 502 })
	counter := &requestCounter{next: http.DefaultTransport}
	c, err := scaleapi.New(f.srv.URL, &http.Client{Transport: counter}, secret)
	if err != nil {
		t.Fatal(err)
	}
	oc, oh := ConfigEvery, HeartbeatEvery
	ConfigEvery, HeartbeatEvery = 10*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { ConfigEvery, HeartbeatEvery = oc, oh })
	b := diagnostics.NewBuffer()
	s, err := Start(context.Background(), c, StartOptions{
		Listen: "127.0.0.1:0", TLSListen: "127.0.0.1:0", Version: "v9", Diagnostics: b,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	wait(t, func() bool {
		return slices.Contains(gatewayDiagnosticCodes(b), diagnostics.CodeDependencyUnavailable)
	})
	n := counter.count.Load()
	wait(t, func() bool { return counter.count.Load() >= n+3 })
	counts := map[diagnostics.Code]int{}
	for _, e := range b.Snapshot() {
		counts[e.Code]++
	}
	if len(b.Snapshot()) != 2 || counts[diagnostics.CodeStarted] != 1 || counts[diagnostics.CodeDependencyUnavailable] != 1 {
		t.Fatalf("events while the api is down: %v", gatewayDiagnosticCodes(b))
	}

	s.Close()
	counts = map[diagnostics.Code]int{}
	for _, e := range b.Snapshot() {
		counts[e.Code]++
	}
	if len(b.Snapshot()) != 3 || counts[diagnostics.CodeStarted] != 1 || counts[diagnostics.CodeDependencyUnavailable] != 1 || counts[diagnostics.CodeStopped] != 1 {
		t.Fatalf("events after close: %v", gatewayDiagnosticCodes(b))
	}
}

func TestHandlersRecordApiAvailabilityTransitionsWithoutPerRequestNoise(t *testing.T) {
	f := newFakeAPI(t)
	c, err := scaleapi.New(f.srv.URL, nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandlers(c)
	b := diagnostics.NewBuffer()
	h.SetDiagnostics(b)

	request := func() *gateway.Request {
		r := httptest.NewRequest("POST", "/once", strings.NewReader("a=b"))
		return &gateway.Request{Request: r, Body: []byte("a=b"), ClientAddr: "127.0.0.1", ID: "req"}
	}
	for range 3 {
		if rep := h.Handle(request()); !bytes.Contains(rep.Raw, []byte("HTTP/1.1 200")) {
			t.Fatalf("healthy reply: %q", rep.Raw)
		}
	}
	if got := gatewayDiagnosticCodes(b); len(got) != 0 {
		t.Fatalf("healthy requests recorded %v", got)
	}

	f.set(func(f *fakeAPI) { f.status = 502 })
	for range 3 {
		if rep := h.Handle(request()); !bytes.Contains(rep.Raw, []byte("HTTP/1.1 503")) {
			t.Fatalf("unavailable reply: %q", rep.Raw)
		}
	}
	if got := gatewayDiagnosticCodes(b); !slices.Equal(got, []diagnostics.Code{diagnostics.CodeDependencyUnavailable}) {
		t.Fatalf("events while unavailable: %v", got)
	}

	f.set(func(f *fakeAPI) { f.status = 0 })
	for range 3 {
		if rep := h.Handle(request()); !bytes.Contains(rep.Raw, []byte("HTTP/1.1 200")) {
			t.Fatalf("recovered reply: %q", rep.Raw)
		}
	}
	want := []diagnostics.Code{diagnostics.CodeDependencyRecovered, diagnostics.CodeDependencyUnavailable}
	if got := gatewayDiagnosticCodes(b); !slices.Equal(got, want) {
		t.Fatalf("events after recovery: %v, want %v", got, want)
	}
}

func TestFetchRecordsApiTransitionsAndIgnoresCancelledCalls(t *testing.T) {
	f := newFakeAPI(t)
	c, err := scaleapi.New(f.srv.URL, nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandlers(c)
	b := diagnostics.NewBuffer()
	h.SetDiagnostics(b)
	ctx := ctx5(t)

	if _, err := h.Fetch(ctx); err != nil {
		t.Fatal(err)
	}
	if got := gatewayDiagnosticCodes(b); len(got) != 0 {
		t.Fatalf("a healthy fetch recorded %v", got)
	}

	f.set(func(f *fakeAPI) { f.status = 502 })
	for range 2 {
		if _, err := h.Fetch(ctx); err == nil {
			t.Fatal("an unavailable api was accepted")
		}
	}
	if got := gatewayDiagnosticCodes(b); !slices.Equal(got, []diagnostics.Code{diagnostics.CodeDependencyUnavailable}) {
		t.Fatalf("events while unavailable: %v", got)
	}

	// A refusal proves the api answered, so it clears the unavailable state.
	f.set(func(f *fakeAPI) { f.status = 401 })
	if _, err := h.Fetch(ctx); err == nil {
		t.Fatal("a refused api was accepted")
	}
	want := []diagnostics.Code{diagnostics.CodeDependencyRecovered, diagnostics.CodeDependencyUnavailable}
	if got := gatewayDiagnosticCodes(b); !slices.Equal(got, want) {
		t.Fatalf("events after a refusal: %v, want %v", got, want)
	}

	// Cancelled calls are not availability observations and record nothing.
	f.set(func(f *fakeAPI) { f.status = 502 })
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := h.Fetch(canceled); err == nil {
		t.Fatal("a cancelled fetch succeeded")
	}
	if got := gatewayDiagnosticCodes(b); !slices.Equal(got, want) {
		t.Fatalf("a cancelled fetch recorded %v", got)
	}

	f.set(func(f *fakeAPI) { f.status = 0 })
	if _, err := h.Fetch(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if got := gatewayDiagnosticCodes(b); !slices.Equal(got, want) {
		t.Fatalf("a healthy fetch after cancellation recorded %v", got)
	}
}

func TestGatewayDiagnosticsAreSafeWithoutABufferAndWhenStartFails(t *testing.T) {
	f := newFakeAPI(t)
	c, err := scaleapi.New(f.srv.URL, nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	b := diagnostics.NewBuffer()
	if _, err := Start(context.Background(), c, StartOptions{
		Listen: "127.0.0.1:0", TLSListen: "not an address", Diagnostics: b,
	}); err == nil {
		t.Fatal("started on a bad address")
	}
	if got := b.Snapshot(); len(got) != 0 {
		t.Fatalf("a failed start recorded %+v", got)
	}

	h := NewHandlers(c)
	h.SetDiagnostics(nil)
	h.record(diagnostics.CodeStarted)
	h.SetDiagnostics(b)
	h.record(diagnostics.CodeStopped)
	if got := gatewayDiagnosticCodes(b); !slices.Equal(got, []diagnostics.Code{diagnostics.CodeStopped}) {
		t.Fatalf("events after attaching a buffer: %v", got)
	}
}
