package scalesim

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeServer is a small scale server written from YOW's scale_api.ts for these tests only. It
// shares no code with the production implementation or with the simulator.
type fakeServer struct {
	mu       sync.Mutex
	model    Model
	mac      string // canonical: no separators, upper case
	secret   string
	clock    *FakeClock
	roster   []map[string]any
	tz       bool // the scale has a time zone (WS-30 and WS-50 only get ctp then)
	counter  int
	once     map[string]bool
	sessions map[string]bool
	hits     []string // "path action", in order
	uploads  []url.Values
	reqs     []seen
	override map[string]func(w http.ResponseWriter, f url.Values) bool
}

type seen struct {
	Query       url.Values
	Proto       string
	TE          []string
	Accept      []string
	Trailer     http.Header
	ContentLen  int64
	TLS         *tls.ConnectionState
	RawBody     string
	HashMethod  string
	ContentType string
}

var testEpoch = time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)

func newFake(model Model, mac, secret string) *fakeServer {
	return &fakeServer{
		model: model, mac: strings.ToUpper(strings.NewReplacer(":", "", "-", "").Replace(mac)), secret: secret,
		clock: NewFakeClock(testEpoch), tz: true,
		once: map[string]bool{}, sessions: map[string]bool{}, override: map[string]func(http.ResponseWriter, url.Values) bool{},
		roster: []map[string]any{{"id": 17, "sn": "ALX", "fn": "Alex", "ht": 1.8, "agt": 40.2, "sx": 0, "wt": 73.0,
			"fm": 3, "cr": testEpoch.Unix() - 100, "att": 0, "cs": "2,1,3"}},
	}
}

func (f *fakeServer) next() string {
	f.counter++
	return fmt.Sprintf("%024x", 0xabc000+f.counter)
}

func (f *fakeServer) ws() bool { return f.model == WS30 || f.model == WS50 }

func (f *fakeServer) write(w http.ResponseWriter, code int, v any) {
	b, _ := json.Marshal(v)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if f.ws() {
		w.Header().Set("Connection", "close")
	}
	w.WriteHeader(code)
	_, _ = w.Write(b)
}

func (f *fakeServer) fail(w http.ResponseWriter, code int, msg string) {
	f.write(w, code, map[string]any{"status": code, "error": msg})
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := r.ParseForm(); err != nil {
		f.fail(w, 400, err.Error())
		return
	}
	body := r.PostForm.Encode()
	f.reqs = append(f.reqs, seen{Query: r.URL.Query(), Proto: r.Proto, TE: r.TransferEncoding, Accept: r.Header.Values("Accept"),
		Trailer: r.Trailer, ContentLen: r.ContentLength, TLS: r.TLS, RawBody: body, HashMethod: r.Form.Get("hashmethod"),
		ContentType: r.Header.Get("Content-Type")})
	form := r.Form
	key := r.URL.Path + " " + form.Get("action")
	f.hits = append(f.hits, key)
	if h, ok := f.override[key]; ok && h(w, form) {
		return
	}
	switch key {
	case "/once get":
		c := f.next()
		f.once[c] = true
		f.write(w, 200, map[string]any{"status": 0, "body": map[string]any{"once": c}})
	case "/session new":
		f.newSession(w, form)
		return
	}
	if r.URL.Path == "/once" || r.URL.Path == "/session" && form.Get("action") == "new" {
		return
	}
	if !f.sessions[form.Get("sessionid")] {
		f.fail(w, 403, "invalid session")
		return
	}
	switch key {
	case "/session delete":
		delete(f.sessions, form.Get("sessionid"))
		f.write(w, 200, map[string]any{"status": 0})
	case "/measure batchstore":
		f.measure(w, form)
	case "/v2/event fire":
		f.write(w, 200, map[string]any{"status": 0})
	case "/v2/summary getforscale":
		f.write(w, 200, map[string]any{"status": 0, "body": []any{}})
	case "/v2/screen getbydeviceid":
		f.write(w, 200, map[string]any{"status": 0, "body": map[string]any{"device": []any{}, "user": []any{}}})
	case "/v2/screen getcontentbydeviceid":
		f.write(w, 200, map[string]any{"status": 0, "body": map[string]any{"user_screens": []any{}}})
	case "/v2/weather getforecast":
		f.write(w, 200, map[string]any{"status": 0, "body": map[string]any{"series": []any{}}})
	case "/v2/measure getlastupdate":
		f.write(w, 200, map[string]any{"status": 0, "body": map[string]any{"devices": []any{}}})
	case "/v2/feature getbydevice":
		f.write(w, 200, map[string]any{"status": 0, "body": map[string]any{"device_features": []any{}, "user_features": []any{}}})
	default:
		f.fail(w, 404, "Not Found")
	}
}

func (f *fakeServer) newSession(w http.ResponseWriter, form url.Values) {
	canon := strings.ToUpper(strings.NewReplacer(":", "", "-", "").Replace(form.Get("auth")))
	ok := canon == f.mac
	h := form.Get("hash")
	var want string
	material := form.Get("auth") + ":" + f.secret + ":"
	found := ""
	for c := range f.once {
		if f.model == WS30 || f.model == WS50 {
			s := md5.Sum([]byte(material + c))
			want = hex.EncodeToString(s[:])
			ok = ok && form.Get("hashmethod") == ""
		} else {
			s := sha256.Sum256([]byte(material + c))
			want = hex.EncodeToString(s[:])
			ok = ok && form.Get("hashmethod") == "sha256"
		}
		if want == h {
			found = c
		}
	}
	if !ok || found == "" {
		f.fail(w, 403, "authentication failed")
		return
	}
	delete(f.once, found)
	sid := f.next()
	f.sessions[sid] = true
	body := map[string]any{"sessionid": sid, "syp": map[string]any{"utc": f.clock.Now().Unix()}}
	if !f.ws() || f.tz {
		body["ctp"] = map[string]any{"goff": 3600, "dst": f.clock.Now().Unix() + 86400, "ngoff": 7200}
	}
	if !f.ws() {
		body["ind"] = map[string]any{"stp": 0, "fm": 7, "ws": 0}
		body["sp"] = map[string]any{"users": f.roster}
	}
	f.write(w, 200, map[string]any{"status": 0, "body": body})
}

func (f *fakeServer) measure(w http.ResponseWriter, form url.Values) {
	if strings.ReplaceAll(strings.ToUpper(form.Get("macaddress")), ":", "") != f.mac {
		f.fail(w, 403, "wrong scale")
		return
	}
	var doc struct {
		Groups []struct {
			Meastime int64 `json:"meastime"`
			Measures []struct {
				Type, Value, Unit int
			} `json:"measures"`
		} `json:"measuregrps"`
	}
	if err := json.Unmarshal([]byte(form.Get("measuregrps")), &doc); err != nil || len(doc.Groups) == 0 {
		f.fail(w, 400, "invalid measure")
		return
	}
	f.uploads = append(f.uploads, form)
	if f.ws() {
		f.write(w, 200, map[string]any{"status": 0, "body": []any{map[string]any{"updatetime": f.clock.Now().Unix(), "measuregrps": []any{}}}})
		return
	}
	f.write(w, 200, map[string]any{"status": 0})
}

// start serves f over plain HTTP and returns its address.
func (f *fakeServer) start(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

// startTLS serves f over TLS 1.2 with a self-signed certificate.
func (f *fakeServer) startTLS(t *testing.T, cfg *tls.Config) string {
	t.Helper()
	srv := httptest.NewUnstartedServer(f)
	srv.EnableHTTP2 = true // offered, but the client must not take it
	if cfg == nil {
		cfg = &tls.Config{}
	}
	if len(cfg.Certificates) == 0 {
		cfg.Certificates = []tls.Certificate{p256Cert(t)}
	}
	srv.TLS = cfg
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "https://")
}

const testMAC = "24:E4:2F:12:34:56"
const testSecret = "private-device-secret"

// rig is a scale, its fake server and a client.
type rig struct {
	scale  *Scale
	fake   *fakeServer
	client *Client
}

func newRig(t *testing.T, model Model, o ClientOptions) *rig {
	t.Helper()
	f := newFake(model, testMAC, testSecret)
	addr := f.start(t)
	s, err := New(model, testMAC, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	s.Clock = f.clock.Now
	c, err := s.NewClient(addr, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return &rig{scale: s, fake: f, client: c}
}

// rawServer accepts connections and hands each to fn.
func rawServer(t *testing.T, fn func(net.Conn)) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); fn(c) }()
		}
	}()
	return l.Addr().String()
}

// p256Cert is a self-signed ECDSA P-256 certificate, like the YOW listener's.
func p256Cert(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "scale.test"},
		NotBefore: testEpoch.Add(-time.Hour), NotAfter: testEpoch.Add(24 * 365 * time.Hour),
		DNSNames: []string{"scale.test"}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}
