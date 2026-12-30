package scalegateway

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
)

const secret = "0123456789abcdef0123456789abcdef"

// fakeAPI is the api's gateway door: it records what the gateway sent and answers what the test says.
type fakeAPI struct {
	mu      sync.Mutex
	calls   []scaleapi.ScaleCallRequest
	ids     []string
	hbs     []scaleapi.Heartbeat
	reports []scaleapi.UnsupportedCallsReport
	cfg     scaleapi.GatewayConfig
	resp    scaleapi.ScaleCallResponse
	status  int // 0: 200
	srv     *httptest.Server
}

func newFakeAPI(t *testing.T) *fakeAPI {
	f := &fakeAPI{cfg: scaleapi.GatewayConfig{Enabled: true}, resp: scaleapi.ScaleCallResponse{Status: 200, Body: []byte("{\"status\":0,\"body\":{\"once\":\"abc\"}}\n"), Model: "WBS13"}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get(yowapi.HeaderYow) != secret {
			w.WriteHeader(401)
			return
		}
		if f.status != 0 {
			w.WriteHeader(f.status)
			return
		}
		switch r.URL.Path {
		case scaleapi.PathScale:
			var in scaleapi.ScaleCallRequest
			_ = json.NewDecoder(r.Body).Decode(&in)
			f.calls = append(f.calls, in)
			f.ids = append(f.ids, r.Header.Get(scaleapi.HeaderRequestID))
			_ = json.NewEncoder(w).Encode(f.resp)
		case scaleapi.PathConfig:
			_ = json.NewEncoder(w).Encode(f.cfg)
		case scaleapi.PathHeartbeat:
			var hb scaleapi.Heartbeat
			_ = json.NewDecoder(r.Body).Decode(&hb)
			f.hbs = append(f.hbs, hb)
			io.WriteString(w, `{"ok":true}`)
		case scaleapi.PathUnsupported:
			var rep scaleapi.UnsupportedCallsReport
			_ = json.NewDecoder(r.Body).Decode(&rep)
			f.reports = append(f.reports, rep)
			io.WriteString(w, `{"ok":true}`)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAPI) set(fn func(f *fakeAPI)) { f.mu.Lock(); defer f.mu.Unlock(); fn(f) }
func (f *fakeAPI) last() scaleapi.ScaleCallRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[len(f.calls)-1]
}

func certPEM(t *testing.T, name string) (string, string) {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	kb, _ := x509.MarshalPKCS8PrivateKey(k)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kb}))
}

func start(t *testing.T, f *fakeAPI) *Service {
	t.Helper()
	oc, oh := ConfigEvery, HeartbeatEvery
	ConfigEvery, HeartbeatEvery = 10*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { ConfigEvery, HeartbeatEvery = oc, oh })
	c, err := scaleapi.New(f.srv.URL, nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Start(context.Background(), c, StartOptions{Listen: "127.0.0.1:0", TLSListen: "127.0.0.1:0", Version: "v9"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	wait(t, func() bool { return s.G.Ready(context.Background()) == nil })
	return s
}

func wait(t *testing.T, f func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatal("condition not reached")
}

func ctx5(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return c
}

func TestAScaleRequestGoesToTheApiAndTheAnswerIsFramedLikeTheCaptureTools(t *testing.T) {
	f := newFakeAPI(t)
	s := start(t, f)
	addr := s.Addrs()[0].String()
	c := scalesim.NewClient(scalesim.ClientOptions{Addr: addr, Host: "scale.test"})
	defer c.Close()
	r, err := c.Do(ctx5(t), "/cgi-bin/once", "a=b", "action=get")
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != 200 || string(r.Body) != "{\"status\":0,\"body\":{\"once\":\"abc\"}}\n" {
		t.Fatalf("%+v", r)
	}
	got := f.last()
	if got.Path != "/cgi-bin/once" || got.Query != "a=b" || string(got.Form) != "action=get" || got.ClientAddr != "127.0.0.1" || got.Host != "scale.test" || got.TLS {
		t.Fatalf("api saw %+v", got)
	}
	if len(f.ids[0]) != 16 {
		t.Fatalf("request id %q", f.ids[0])
	}
	// The header order and spelling are the capture tools'.
	raw, err := scalesim.RecordedExchange{Name: "raw", Request: []byte("POST /once HTTP/1.1\r\nHost: scale.test\r\nContent-Length: 10\r\n\r\naction=get")}.Replay(ctx5(t), dial(t, addr))
	if err != nil {
		t.Fatal(err)
	}
	want := string(scaleproto.FrameAt(time.Time{}, 200, "", f.resp.Body, false))
	if norm(string(raw)) != norm(want) {
		t.Fatalf("raw bytes\n%q\nwant\n%q", raw, want)
	}
}

var dateLine = regexp.MustCompile(`Date: [^\r]*\r\n`)

func norm(s string) string { return dateLine.ReplaceAllString(s, "Date: X\r\n") }

func dial(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestChunkedBodiesDuplicateHeadersAndTrailersAreAccepted(t *testing.T) {
	f := newFakeAPI(t)
	s := start(t, f)
	c := scalesim.NewClient(scalesim.ClientOptions{Addr: s.Addrs()[0].String(), Chunked: true, ChunkSize: 3, DuplicateHeaders: true, Trailers: true, WriteSize: 7})
	defer c.Close()
	if r, err := c.Do(ctx5(t), "/session", "", "action=login&mac=24:E4:2F:00:00:01"); err != nil || r.Status != 200 {
		t.Fatalf("%v %+v", err, r)
	}
	if got := f.last(); string(got.Form) != "action=login&mac=24:E4:2F:00:00:01" {
		t.Fatalf("api saw %q", got.Form)
	}
	if c.Dials != 1 {
		t.Fatalf("dials %d", c.Dials)
	}
}

func TestTheClassicModelsAndTheApiCanCloseTheConnection(t *testing.T) {
	f := newFakeAPI(t)
	s := start(t, f)
	addr := s.Addrs()[0].String()
	req := []byte("POST /once HTTP/1.1\r\nHost: scale.test\r\nContent-Length: 0\r\n\r\n")
	for name, tc := range map[string]struct {
		model string
		force bool
		want  string
	}{"classic": {"WS30", false, "close"}, "forced": {"WBS13", true, "close"}, "modern": {"WBS13", false, "keep-alive"}, "unknown": {"", false, "keep-alive"}} {
		f.set(func(f *fakeAPI) { f.resp.Model, f.resp.Close = tc.model, tc.force })
		raw, err := scalesim.RecordedExchange{Name: name, Request: req}.Replay(ctx5(t), dial(t, addr))
		if err != nil || !strings.HasSuffix(strings.SplitN(string(raw), "\r\n\r\n", 2)[0], "Connection: "+tc.want) {
			t.Errorf("%s: %v %q", name, err, raw)
		}
	}
}

func TestPlainTextAnswersOfTheGateway(t *testing.T) {
	f := newFakeAPI(t)
	s := start(t, f)
	addr := s.Addrs()[0].String()
	exchange := func(req string) string {
		conn := dial(t, addr)
		defer conn.Close()
		raw, err := scalesim.RecordedExchange{Name: "x", Request: []byte(req)}.Replay(ctx5(t), conn)
		if err != nil {
			t.Fatal(req, err)
		}
		return norm(string(raw))
	}
	plain := func(status int, closeConn bool) string {
		return norm(string(scaleproto.PlainFrame(time.Time{}, status, closeConn)))
	}
	if got := exchange("GET /once HTTP/1.1\r\nHost: x\r\n\r\n"); got != plain(404, false) || !strings.HasSuffix(got, "Not Found") {
		t.Errorf("404: %q", got)
	}
	if got := exchange("POST /admin HTTP/1.1\r\nHost: x\r\nContent-Length: 0\r\n\r\n"); got != plain(404, false) {
		t.Errorf("404: %q", got)
	}
	big := "POST /once HTTP/1.1\r\nHost: x\r\nContent-Length: 200000\r\n\r\n"
	if got := exchange(big); got != plain(413, true) || !strings.HasSuffix(got, "Request too large") {
		t.Errorf("413: %q", got)
	}
	f.set(func(f *fakeAPI) { f.cfg.Host = "scale.example" })
	wait(t, func() bool {
		return exchange("POST /once HTTP/1.1\r\nHost: other\r\nContent-Length: 0\r\n\r\n") == plain(403, false)
	})
	if got := exchange("POST /once HTTP/1.1\r\nHost: other\r\nContent-Length: 0\r\n\r\n"); !strings.HasSuffix(got, "Unrecognized Host header") {
		t.Errorf("403: %q", got)
	}
	if got := exchange("POST /once HTTP/1.1\r\nHost: scale.example:80\r\nContent-Length: 0\r\n\r\n"); !strings.Contains(got, "200 OK") {
		t.Errorf("the new Host is accepted: %q", got)
	}
	f.set(func(f *fakeAPI) { f.cfg.Enabled = false })
	wait(t, func() bool {
		return exchange("POST /once HTTP/1.1\r\nHost: scale.example\r\nContent-Length: 0\r\n\r\n") == plain(404, true)
	})
}

func TestAnUnreachableApiGivesTheScaleA503WithAJSONError(t *testing.T) {
	f := newFakeAPI(t)
	s := start(t, f)
	addr := s.Addrs()[0].String()
	f.set(func(f *fakeAPI) { f.status = 502 })
	c := scalesim.NewClient(scalesim.ClientOptions{Addr: addr})
	defer c.Close()
	r, err := c.Do(ctx5(t), "/measure", "", "action=batchstore")
	if err != nil {
		t.Fatal(err)
	}
	want := scaleproto.ErrorReply(devicemodel.Model{}, 503, "service unavailable")
	if r.Status != 503 || r.Header.Get("Content-Type") != "application/json" || !bytes.Equal(r.Body, want.Body) {
		t.Fatalf("%+v %q", r, r.Body)
	}
	raw, _ := scalesim.RecordedExchange{Name: "x", Request: []byte("POST /measure HTTP/1.0\r\nContent-Length: 0\r\n\r\n")}.Replay(ctx5(t), dial(t, addr))
	if !bytes.Contains(raw, []byte("Connection: close")) {
		t.Fatalf("%q", raw)
	}
}

func TestTLSWithTheFirmwareSuiteAndACertificateThatSwapsWithoutARestart(t *testing.T) {
	f := newFakeAPI(t)
	c1, k1 := certPEM(t, "one.test")
	f.set(func(f *fakeAPI) { f.cfg.TLSCert, f.cfg.TLSKey = c1, k1 })
	s := start(t, f)
	addr := s.Addrs()[1].String()
	cl := scalesim.NewClient(scalesim.ClientOptions{Scheme: "https", Addr: addr, Host: "scale.test", Chunked: true, HandshakeLimit: 4096})
	defer cl.Close()
	if r, err := cl.Do(ctx5(t), "/once", "", "action=get"); err != nil || r.Status != 200 {
		t.Fatalf("%v %+v", err, r)
	}
	if got := f.last(); !got.TLS || got.ClientAddr != "127.0.0.1" {
		t.Fatalf("api saw %+v", got)
	}
	peer := func() string {
		conn, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true, MaxVersion: tls.VersionTLS12})
		if err != nil {
			return err.Error()
		}
		defer conn.Close()
		return conn.ConnectionState().PeerCertificates[0].Subject.CommonName
	}
	if peer() != "one.test" {
		t.Fatalf("peer %q", peer())
	}
	c2, k2 := certPEM(t, "two.test")
	f.set(func(f *fakeAPI) { f.cfg.TLSCert, f.cfg.TLSKey = c2, k2 })
	wait(t, func() bool { return peer() == "two.test" })
	// A certificate that does not parse leaves the one in force.
	f.set(func(f *fakeAPI) { f.cfg.TLSCert = "junk" })
	time.Sleep(40 * time.Millisecond)
	if peer() != "two.test" {
		t.Fatalf("peer %q", peer())
	}
}

func TestTheHeartbeatReportsTheVersionAndTheAddress(t *testing.T) {
	f := newFakeAPI(t)
	s := start(t, f)
	wait(t, func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.hbs) > 0 })
	f.mu.Lock()
	hb := f.hbs[0]
	f.mu.Unlock()
	if hb.Version != "v9" || hb.Addr != "127.0.0.1:0" {
		t.Fatalf("%+v", hb)
	}
	_ = s
}

func TestFetchKeepsAnErrorForEverythingThatDoesNotParse(t *testing.T) {
	f := newFakeAPI(t)
	c, _ := scaleapi.New(f.srv.URL, nil, secret)
	h := NewHandlers(c)
	set, err := h.Fetch(ctx5(t))
	if err != nil || !set.Enabled || set.Cert != nil {
		t.Fatalf("%+v %v", set, err)
	}
	f.set(func(f *fakeAPI) {
		f.cfg = scaleapi.GatewayConfig{Enabled: true, Host: "h", ProxyProtocol: true, TrustedProxies: []string{"private"}}
	})
	set, err = h.Fetch(ctx5(t))
	if err != nil || set.Host != "h" || !set.ProxyProtocol || len(set.TrustedProxies) == 0 {
		t.Fatalf("%+v %v", set, err)
	}
	for name, cfg := range map[string]scaleapi.GatewayConfig{
		"proxies": {TrustedProxies: []string{"nonsense"}},
		"cert":    {TLSCert: "x", TLSKey: "y"},
		"key":     {TLSCert: "x"},
	} {
		f.set(func(f *fakeAPI) { f.cfg = cfg })
		if _, err := h.Fetch(ctx5(t)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	f.set(func(f *fakeAPI) { f.status = 500 })
	if _, err := h.Fetch(ctx5(t)); err == nil {
		t.Error("an api that fails")
	}
}

func TestFetchMapsTheDeviceHostsIntoTheDefaultSite(t *testing.T) {
	f := newFakeAPI(t)
	f.set(func(f *fakeAPI) { f.cfg.DeviceHosts = []string{"wbs13.example.com", "wbs04.example.com"} })
	c, _ := scaleapi.New(f.srv.URL, nil, secret)
	set, err := NewHandlers(c).Fetch(ctx5(t))
	if err != nil || len(set.Hosts) != 2 || set.Hosts[0] != "wbs13.example.com" || set.Hosts[1] != "wbs04.example.com" {
		t.Fatalf("%+v %v", set, err)
	}
}

func TestStartRefusesAnAddressItCannotListenOn(t *testing.T) {
	f := newFakeAPI(t)
	c, _ := scaleapi.New(f.srv.URL, nil, secret)
	if _, err := Start(context.Background(), c, StartOptions{Listen: "127.0.0.1:0", TLSListen: "not an address"}); err == nil {
		t.Fatal("started")
	}
	s, err := Start(context.Background(), c, StartOptions{TLSListen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Addrs()) != 1 {
		t.Fatal(s.Addrs())
	}
	s.Close()
	if err := <-s.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestMatchIsAPostToAScalePath(t *testing.T) {
	for path, want := range map[string]bool{"/once": true, "/cgi-bin/session": true, "/v2/feature": true, "/api/v1/x": false, "/": false} {
		if Match("POST", path) != want || Match("GET", path) {
			t.Errorf("%s", path)
		}
	}
}
