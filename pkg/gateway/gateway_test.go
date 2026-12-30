package gateway

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

func plainFrame(_ time.Time, status int, closeConn bool) []byte {
	c := "keep-alive"
	if closeConn {
		c = "close"
	}
	return []byte(fmt.Sprintf("HTTP/1.1 %d X\r\nContent-Length: 0\r\nConnection: %s\r\n\r\n", status, c))
}

func frame(body string, closeConn bool) Reply {
	c := "keep-alive"
	if closeConn {
		c = "close"
	}
	return Reply{Raw: []byte(fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %d\r\nConnection: %s\r\n\r\n%s", len(body), c, body)), Close: closeConn}
}

func echo(r *Request) Reply {
	switch r.URL.Path {
	case "/panic":
		panic("boom")
	case "/close":
		return frame("bye", true)
	}
	return frame(fmt.Sprintf("%s|%s|%s|%v|%s|%d|%s", r.Method, r.Body, r.ClientAddr, r.Secure, r.Host, len(r.Header.Values("X-Dup")), r.Header.Get(HeaderRequestID)), false)
}

func match(method, path string) bool {
	return method == "POST" && (path == "/once" || path == "/panic" || path == "/close")
}

func newGateway(t *testing.T, o Options) *Gateway {
	t.Helper()
	o.Match, o.Handle, o.PlainFrame = match, echo, plainFrame
	g := New(o)
	t.Cleanup(g.Close)
	return g
}

func listen(t *testing.T, g *Gateway, tlsOn bool) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go g.Serve(ln, tlsOn)
	return ln.Addr().String()
}

func cert(t *testing.T) *tls.Certificate {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "scale.test"}, DNSNames: []string{"scale.test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}
}

var on = Settings{Enabled: true}

// send writes a request and reads until the server closes (the request says Connection: close).
func send(t *testing.T, addr, req string) string {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(c, req)
	b, _ := io.ReadAll(c)
	return string(b)
}

func post(path, body, extra string) string {
	return fmt.Sprintf("POST %s HTTP/1.1\r\nHost: scale.test\r\nConnection: close\r\nContent-Length: %d\r\n%s\r\n%s", path, len(body), extra, body)
}

func TestTheRepliesAreTheExactBytesTheHandlerBuilt(t *testing.T) {
	g := newGateway(t, Options{})
	g.Apply(on)
	addr := listen(t, g, false)
	got := send(t, addr, post("/once", "a=1", "X-Dup: 1\r\nX-Dup: 2\r\n"))
	if !strings.HasPrefix(got, "HTTP/1.1 200 OK\r\nContent-Length: ") || !strings.Contains(got, "\r\nConnection: keep-alive\r\n\r\nPOST|a=1|127.0.0.1|false|scale.test|2|") {
		t.Fatalf("got %q", got)
	}
	id := got[strings.LastIndex(got, "|")+1:]
	if len(id) != 16 {
		t.Fatalf("request id %q", id)
	}
	// An id sent by the device is not believed.
	other := send(t, addr, post("/once", "", "X-Dexafix-Request-Id: mine\r\n"))
	if strings.Contains(other, "mine") || strings.HasSuffix(other, id) {
		t.Fatalf("got %q", other)
	}
}

func TestUnconfiguredAndDisabledGatewaysAnswerWithoutTheHandler(t *testing.T) {
	g := newGateway(t, Options{})
	addr := listen(t, g, false)
	if got := send(t, addr, post("/once", "", "")); !strings.HasPrefix(got, "HTTP/1.1 503 ") {
		t.Fatalf("before the first settings: %q", got)
	}
	g.Apply(Settings{})
	if got := send(t, addr, post("/once", "", "")); !strings.HasPrefix(got, "HTTP/1.1 404 ") {
		t.Fatalf("disabled: %q", got)
	}
}

func TestOnlyRoutesAreServedAndTheRestIs404(t *testing.T) {
	g := newGateway(t, Options{})
	g.Apply(on)
	addr := listen(t, g, false)
	for _, req := range []string{
		"GET /once HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n",
		post("/other", "x", ""),
		"POST /once/../x HTTP/1.1\r\nHost: x\r\nConnection: close\r\nContent-Length: 0\r\n\r\n",
	} {
		if got := send(t, addr, req); !strings.HasPrefix(got, "HTTP/1.1 404 ") || !strings.Contains(got, "Connection: close") {
			t.Errorf("%q: %q", req, got)
		}
	}
}

func TestTheHostIsCheckedWhenConfigured(t *testing.T) {
	g := newGateway(t, Options{})
	g.Apply(Settings{Enabled: true, Host: "Scale.Test:8080"})
	addr := listen(t, g, false)
	for host, want := range map[string]string{"scale.test": "200", "SCALE.test:80": "200", "other.test": "403", "": "403", "[::1]:80": "403"} {
		got := send(t, addr, fmt.Sprintf("POST /once HTTP/1.1\r\nHost: %s\r\nConnection: close\r\nContent-Length: 0\r\n\r\n", host))
		if !strings.HasPrefix(got, "HTTP/1.1 "+want) {
			t.Errorf("Host %q: %q", host, got)
		}
	}
	g.Apply(Settings{Enabled: true, Host: "[::1]"})
	if got := send(t, addr, post("/once", "", "")); !strings.HasPrefix(got, "HTTP/1.1 403") {
		t.Errorf("a new Host applies without a restart: %q", got)
	}
	if got := send(t, addr, "POST /once HTTP/1.1\r\nHost: [::1]:80\r\nConnection: close\r\nContent-Length: 0\r\n\r\n"); !strings.HasPrefix(got, "HTTP/1.1 200") {
		t.Errorf("IPv6 host: %q", got)
	}
}

func TestTheDefaultSiteAnswersTheConfiguredDeviceHostsWhenHostIsSet(t *testing.T) {
	g := newGateway(t, Options{})
	g.Apply(Settings{Enabled: true, Host: "Scale.Test:8080", Hosts: []string{"wbs13.example.com", "", "WBS04.Example.com:443"}})
	addr := listen(t, g, false)
	sendHost := func(host string) string {
		return send(t, addr, fmt.Sprintf("POST /once HTTP/1.1\r\nHost: %s\r\nConnection: close\r\nContent-Length: 0\r\n\r\n", host))
	}
	for host, want := range map[string]string{
		"scale.test": "200", "wbs13.example.com": "200", "WBS13.EXAMPLE.COM:80": "200",
		"wbs04.example.com": "200", "wbs04.example.com:443": "200",
		"other.test": "403", "": "403",
	} {
		if got := sendHost(host); !strings.HasPrefix(got, "HTTP/1.1 "+want) {
			t.Errorf("Host %q: %q", host, got)
		}
	}
	// Without Host the default site accepts any host and the device hosts are ignored.
	g.Apply(Settings{Enabled: true, Hosts: []string{"wbs13.example.com"}})
	for _, host := range []string{"anything.test", "wbs13.example.com"} {
		if got := sendHost(host); !strings.HasPrefix(got, "HTTP/1.1 200") {
			t.Errorf("Host %q without Host: %q", host, got)
		}
	}
}

func TestBodiesAreCappedAt128KiBAndChunkedBodiesAreAccepted(t *testing.T) {
	g := newGateway(t, Options{})
	g.Apply(on)
	addr := listen(t, g, false)
	if got := send(t, addr, post("/once", strings.Repeat("a", MaxBody), "")); !strings.Contains(got, "200 OK") {
		t.Errorf("a body of exactly the cap: %.80q", got)
	}
	if got := send(t, addr, post("/once", strings.Repeat("a", MaxBody+1), "")); !strings.HasPrefix(got, "HTTP/1.1 413 ") {
		t.Errorf("a long body: %.80q", got)
	}
	chunk := func(n int) string {
		return "POST /once HTTP/1.1\r\nHost: x\r\nConnection: close\r\nTransfer-Encoding: chunked\r\nTrailer: X-T\r\nX-Dup: a\r\nX-Dup: b\r\n\r\n" +
			fmt.Sprintf("%x\r\n%s\r\n0\r\nX-T: 1\r\n\r\n", n, strings.Repeat("c", n))
	}
	got := send(t, addr, chunk(5))
	if !strings.Contains(got, "|ccccc|") || !strings.Contains(got, "|2|") {
		t.Errorf("chunked with duplicate headers and a trailer: %q", got)
	}
	if got := send(t, addr, chunk(MaxBody+1)); !strings.HasPrefix(got, "HTTP/1.1 413 ") {
		t.Errorf("a long chunked body: %.80q", got)
	}
	// Both lengths: chunked wins, as net/http reads it.
	both := "POST /once HTTP/1.1\r\nHost: x\r\nConnection: close\r\nTransfer-Encoding: chunked\r\nContent-Length: 99\r\n\r\n3\r\nabc\r\n0\r\n\r\n"
	if got := send(t, addr, both); !strings.Contains(got, "|abc|") {
		t.Errorf("both: %q", got)
	}
	// Many tiny chunks use up the budget of one request.
	var sb strings.Builder
	sb.WriteString("POST /once HTTP/1.1\r\nHost: x\r\nConnection: close\r\nTransfer-Encoding: chunked\r\n\r\n")
	for i := 0; i < 20000; i++ {
		sb.WriteString("0000000001\r\nx\r\n")
	}
	if got := send(t, addr, sb.String()); !strings.HasPrefix(got, "HTTP/1.1 400 ") && !strings.HasPrefix(got, "HTTP/1.1 413 ") {
		t.Errorf("tiny chunks: %.80q", got)
	}
}

func TestABrokenOrCutOffRequestGets400(t *testing.T) {
	g := newGateway(t, Options{})
	g.Apply(on)
	addr := listen(t, g, false)
	if got := send(t, addr, "NONSENSE\r\n\r\n"); !strings.HasPrefix(got, "HTTP/1.1 400 ") {
		t.Errorf("garbage: %q", got)
	}
	c, _ := net.Dial("tcp", addr)
	defer c.Close()
	io.WriteString(c, "POST /once HTTP/1.1\r\nHost: x\r\nContent-Length: 10\r\n\r\nabc")
	c.(*net.TCPConn).CloseWrite()
	b, _ := io.ReadAll(c)
	if !strings.HasPrefix(string(b), "HTTP/1.1 400 ") {
		t.Errorf("a body cut short: %q", b)
	}
}

func TestKeepAliveServesSeveralRequestsAndCloseEndsTheConnection(t *testing.T) {
	g := newGateway(t, Options{})
	g.Apply(on)
	addr := listen(t, g, false)
	c, _ := net.Dial("tcp", addr)
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	br := bufio.NewReader(c)
	for i := 0; i < 3; i++ {
		io.WriteString(c, "POST /once HTTP/1.1\r\nHost: x\r\nContent-Length: 1\r\n\r\nz")
		resp, err := http.ReadResponse(br, nil)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("round %d: %v", i, err)
		}
		io.Copy(io.Discard, resp.Body)
	}
	io.WriteString(c, "POST /close HTTP/1.1\r\nHost: x\r\nContent-Length: 0\r\n\r\n")
	rest, _ := io.ReadAll(br)
	if !strings.HasSuffix(string(rest), "bye") {
		t.Fatalf("%q", rest)
	}
	// HTTP/1.0 closes after the reply even when the handler would keep the connection.
	if got := send(t, addr, "POST /once HTTP/1.0\r\nHost: x\r\nContent-Length: 0\r\n\r\n"); !strings.Contains(got, "200 OK") {
		t.Errorf("%q", got)
	}
}

func TestARateLimitPerAddressAnswers429(t *testing.T) {
	g := newGateway(t, Options{Rate: 0.001, Burst: 2})
	g.Apply(on)
	addr := listen(t, g, false)
	var codes []string
	for i := 0; i < 4; i++ {
		codes = append(codes, send(t, addr, post("/once", "", ""))[9:12])
	}
	if strings.Join(codes, " ") != "200 200 429 429" {
		t.Fatalf("%v", codes)
	}
}

func TestConnectionCapsPerAddress(t *testing.T) {
	g := newGateway(t, Options{MaxPerAddr: 1, IdleTimeout: 5 * time.Second})
	g.Apply(on)
	addr := listen(t, g, false)
	first, _ := net.Dial("tcp", addr)
	defer first.Close()
	waitFor(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.perAddr["ip:127.0.0.1"] == 1 })
	second, _ := net.Dial("tcp", addr) // the same address: refused
	defer second.Close()
	_ = second.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadAll(second); err != nil {
		t.Fatalf("the second connection from one address is closed: %v", err)
	}
	first.Close()
	waitFor(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.total == 0 && len(g.perAddr) == 0 })
}

// A reverse proxy carries every device from one address, so it is not held to the count of one.
func TestATrustedProxyIsNotHeldToTheCapPerAddress(t *testing.T) {
	g := newGateway(t, Options{MaxPerAddr: 1, IdleTimeout: 5 * time.Second})
	g.Apply(Settings{Enabled: true, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}})
	addr := listen(t, g, false)
	first, _ := net.Dial("tcp", addr)
	defer first.Close()
	waitFor(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.total == 1 })
	if got := send(t, addr, post("/once", "", "")); !strings.Contains(got, "200 OK") {
		t.Fatalf("%q", got)
	}
}

func TestConnectionCapTotal(t *testing.T) {
	g := newGateway(t, Options{MaxConns: 1, IdleTimeout: 5 * time.Second})
	g.Apply(on)
	addr := listen(t, g, false)
	first, _ := net.Dial("tcp", addr)
	defer first.Close()
	waitFor(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.total == 1 })
	second, _ := net.Dial("tcp", addr)
	defer second.Close()
	_ = second.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadAll(second); err != nil {
		t.Fatalf("the connection over the total is closed: %v", err)
	}
}

func waitFor(t *testing.T, f func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatal("condition not reached")
}

func TestAHandlerThatPanicsDropsOnlyItsConnection(t *testing.T) {
	g := newGateway(t, Options{})
	g.Apply(on)
	addr := listen(t, g, false)
	if got := send(t, addr, post("/panic", "", "")); got != "" {
		t.Fatalf("got %q", got)
	}
	if got := send(t, addr, post("/once", "", "")); !strings.Contains(got, "200 OK") {
		t.Fatalf("the gateway lives on: %q", got)
	}
}

func TestTrustedProxiesSettleTheClientAddressAndTheScheme(t *testing.T) {
	g := newGateway(t, Options{})
	prefixes := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	g.Apply(Settings{Enabled: true, TrustedProxies: prefixes})
	addr := listen(t, g, false)
	hdr := "X-Forwarded-For: 203.0.113.9\r\nX-Forwarded-Proto: https\r\nX-Forwarded-Host: scale.example\r\n"
	if got := send(t, addr, post("/once", "", hdr)); !strings.Contains(got, "|203.0.113.9|true|scale.example|") {
		t.Errorf("trusted: %q", got)
	}
	g.Apply(on)
	if got := send(t, addr, post("/once", "", hdr)); !strings.Contains(got, "|127.0.0.1|false|scale.test|") {
		t.Errorf("untrusted: %q", got)
	}
}

func TestProxyProtocolGivesTheRealAddressFromATrustedProxy(t *testing.T) {
	g := newGateway(t, Options{})
	g.Apply(Settings{Enabled: true, ProxyProtocol: true, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}})
	addr := listen(t, g, false)
	got := send(t, addr, "PROXY TCP4 198.51.100.7 10.0.0.1 4000 80\r\n"+post("/once", "", ""))
	if !strings.Contains(got, "|198.51.100.7|") {
		t.Errorf("%q", got)
	}
	g.Apply(Settings{Enabled: true, ProxyProtocol: true, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}})
	if got := send(t, addr, "PROXY TCP4 198.51.100.7 10.0.0.1 4000 80\r\n"+post("/once", "", "")); strings.Contains(got, "200 OK") {
		t.Errorf("an untrusted peer may not send the header: %q", got)
	}
}

func tlsClient(addr string, cfg *tls.Config) (*tls.Conn, error) {
	c, err := tls.Dial("tcp", addr, cfg)
	return c, err
}

func TestTheTLSListenerOffersOnlyTheFixedFirmwareSettings(t *testing.T) {
	g := newGateway(t, Options{})
	addr := listen(t, g, true)
	base := func() *tls.Config {
		return &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS12,
			CipherSuites: []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256}, NextProtos: []string{"h2", "http/1.1"}}
	}
	// Before the first settings there is no certificate: no handshake.
	if c, err := tlsClient(addr, base()); err == nil {
		c.Close()
		t.Fatal("handshake without a certificate")
	}
	g.Apply(Settings{Enabled: true})
	if c, err := tlsClient(addr, base()); err == nil {
		c.Close()
		t.Fatal("handshake without a certificate in the settings")
	}
	c1 := cert(t)
	g.Apply(Settings{Enabled: true, Cert: c1})
	conn, err := tlsClient(addr, base())
	if err != nil {
		t.Fatal(err)
	}
	st := conn.ConnectionState()
	if st.Version != tls.VersionTLS12 || st.NegotiatedProtocol != "http/1.1" || st.CipherSuite != tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256 {
		t.Errorf("state %+v", st)
	}
	io.WriteString(conn, post("/once", "t", ""))
	b, _ := io.ReadAll(conn)
	conn.Close()
	if !strings.Contains(string(b), "|t|127.0.0.1|true|") {
		t.Errorf("%q", b)
	}
	if string(st.PeerCertificates[0].Raw) != string(c1.Certificate[0]) {
		t.Error("the certificate in the settings is served")
	}
	// A new certificate applies to the next handshake.
	c2 := cert(t)
	g.Apply(Settings{Enabled: true, Cert: c2})
	conn, err = tlsClient(addr, base())
	if err != nil {
		t.Fatal(err)
	}
	if string(conn.ConnectionState().PeerCertificates[0].Raw) != string(c2.Certificate[0]) {
		t.Error("the swapped certificate is served")
	}
	conn.Close()
	// What the firmware cannot do is refused: TLS 1.3 only, other suites, other curves.
	for name, cfg := range map[string]*tls.Config{
		"tls13":  {InsecureSkipVerify: true, MinVersion: tls.VersionTLS13},
		"suite":  {InsecureSkipVerify: true, MaxVersion: tls.VersionTLS12, CipherSuites: []uint16{tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256}},
		"curve":  {InsecureSkipVerify: true, MaxVersion: tls.VersionTLS12, CurvePreferences: []tls.CurveID{tls.CurveP384}},
		"h2only": {InsecureSkipVerify: true, MaxVersion: tls.VersionTLS12, NextProtos: []string{"h2"}},
	} {
		if c, err := tlsClient(addr, cfg); err == nil {
			c.Close()
			t.Errorf("%s was accepted", name)
		}
	}
	// A session ticket is never issued.
	if c, err := tlsClient(addr, &tls.Config{InsecureSkipVerify: true, MaxVersion: tls.VersionTLS12, ClientSessionCache: tls.NewLRUClientSessionCache(4)}); err == nil {
		io.WriteString(c, post("/once", "", ""))
		io.Copy(io.Discard, c)
		if c.ConnectionState().DidResume {
			t.Error("resumed")
		}
		c.Close()
	}
	if cfg := TLSConfig(func() *tls.Certificate { return nil }); !cfg.SessionTicketsDisabled || len(cfg.CurvePreferences) != 1 {
		t.Error("the fixed configuration")
	}
}

type failingListener struct{ net.Listener }

func (failingListener) Accept() (net.Conn, error) { return nil, errors.New("accept failed") }
func (failingListener) Close() error              { return nil }

func TestServeEndsWhenTheListenerFailsOrTheGatewayIsClosed(t *testing.T) {
	g := newGateway(t, Options{})
	if err := g.Serve(failingListener{}, false); err == nil || err.Error() != "accept failed" {
		t.Fatalf("got %v", err)
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	done := make(chan error, 1)
	go func() { done <- g.Serve(ln, false) }()
	waitFor(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return len(g.listeners) == 2 })
	g.Close()
	if err := <-done; err != nil {
		t.Fatalf("a closed listener is not an error: %v", err)
	}
	ln2, _ := net.Listen("tcp", "127.0.0.1:0")
	if err := g.Serve(ln2, false); err != nil {
		t.Fatalf("serving after Close: %v", err)
	}
	if _, err := net.Dial("tcp", ln2.Addr().String()); err == nil {
		t.Error("the listener of a closed gateway is closed")
	}
}

func TestCloseDropsOpenConnections(t *testing.T) {
	g := newGateway(t, Options{IdleTimeout: time.Minute})
	g.Apply(on)
	addr := listen(t, g, false)
	c, _ := net.Dial("tcp", addr)
	defer c.Close()
	waitFor(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return len(g.conns) == 1 })
	g.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("got %v", err)
	}
}

func TestASlowHeaderIsCutAfterTheHeaderTimeout(t *testing.T) {
	g := newGateway(t, Options{HeaderTimeout: 100 * time.Millisecond})
	g.Apply(on)
	addr := listen(t, g, false)
	c, _ := net.Dial("tcp", addr)
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(c, "POST /once HTTP/1.1\r\nHost: x\r\n") // and then nothing
	b, _ := io.ReadAll(c)
	if !strings.HasPrefix(string(b), "HTTP/1.1 400 ") {
		t.Fatalf("got %q", b)
	}
}

func TestReadyNeedsRecentSettings(t *testing.T) {
	g := newGateway(t, Options{ReadyAge: 50 * time.Millisecond})
	if err := g.Ready(context.Background()); err == nil {
		t.Fatal("ready before any settings")
	}
	g.Apply(on)
	if err := g.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	if err := g.Ready(context.Background()); err == nil {
		t.Fatal("ready with stale settings")
	}
}

func TestEveryRunsAtOnceAndOnATickUntilTheContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	n := 0
	done := make(chan struct{})
	go func() {
		Every(ctx, 5*time.Millisecond, func(context.Context) { mu.Lock(); n++; mu.Unlock() })
		close(done)
	}()
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return n >= 3 })
	cancel()
	<-done
}

// A reply sent before the body was read closes the connection: the bytes of the body must never be
// read as the next request.
func TestAnEarlyReplyWithAnUnreadBodyClosesTheConnection(t *testing.T) {
	g := newGateway(t, Options{})
	g.Apply(Settings{Enabled: true, Host: "scale.test"})
	addr := listen(t, g, false)
	smuggled := "POST /once HTTP/1.1\r\nHost: scale.test\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"
	for name, c := range map[string]struct{ line, status string }{
		"wrong host": {"POST /once HTTP/1.1\r\nHost: other\r\n", "403"},
		"no route":   {"POST /other HTTP/1.1\r\nHost: scale.test\r\n", "404"},
	} {
		for kind, rest := range map[string]string{
			"length":  fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(smuggled), smuggled),
			"chunked": fmt.Sprintf("Transfer-Encoding: chunked\r\n\r\n%x\r\n%s\r\n0\r\n\r\n", len(smuggled), smuggled),
		} {
			got := send(t, addr, c.line+rest)
			if !strings.HasPrefix(got, "HTTP/1.1 "+c.status) || !strings.Contains(got, "Connection: close") || strings.Count(got, "HTTP/1.1") != 1 {
				t.Errorf("%s, %s: %q", name, kind, got)
			}
		}
	}
	// Without a body the connection is kept.
	got := send(t, addr, "GET /none HTTP/1.1\r\nHost: scale.test\r\n\r\n"+smuggled)
	if !strings.Contains(got, "Connection: keep-alive") || !strings.Contains(got, "200 OK") {
		t.Errorf("no body: %q", got)
	}
}

func TestTheHeadIsAtMost32KiBAnd100Fields(t *testing.T) {
	g := newGateway(t, Options{})
	g.Apply(on)
	addr := listen(t, g, false)
	const start = "POST /once HTTP/1.1\r\nHost: x\r\nConnection: close\r\nContent-Length: 0\r\nX-Big: "
	ofSize := func(n int) string { return start + strings.Repeat("a", n-len(start)-4) + "\r\n\r\n" }
	if got := send(t, addr, ofSize(maxHeader)); !strings.Contains(got, "200 OK") {
		t.Errorf("a head of exactly the cap: %.80q", got)
	}
	if got := send(t, addr, ofSize(maxHeader+1)); strings.Contains(got, "200 OK") {
		t.Errorf("a head over the cap: %.80q", got)
	}
	// Connection and Content-Length are two of the fields (Host is not kept among them).
	withFields := func(n int) string {
		return "POST /once HTTP/1.1\r\nHost: x\r\nConnection: close\r\nContent-Length: 0\r\n" + strings.Repeat("X-F: 1\r\n", n-2) + "\r\n"
	}
	if got := send(t, addr, withFields(maxHeaders)); !strings.Contains(got, "200 OK") {
		t.Errorf("as many fields as allowed: %.80q", got)
	}
	if got := send(t, addr, withFields(maxHeaders+1)); !strings.HasPrefix(got, "HTTP/1.1 400 ") {
		t.Errorf("too many fields: %.80q", got)
	}
	// Trailers count with the headers.
	chunked := func(head, trailer string) string {
		return "POST /once HTTP/1.1\r\nHost: x\r\nConnection: close\r\nTransfer-Encoding: chunked\r\n" + head + "\r\n1\r\na\r\n0\r\n" + trailer + "\r\n"
	}
	if got := send(t, addr, chunked(strings.Repeat("X-F: 1\r\n", 60), strings.Repeat("X-T: 1\r\n", 60))); !strings.HasPrefix(got, "HTTP/1.1 400 ") {
		t.Errorf("too many fields with the trailers: %.80q", got)
	}
	big := "X-Big: " + strings.Repeat("a", maxHeader-1000) + "\r\n"
	if got := send(t, addr, chunked(big, "X-T: "+strings.Repeat("b", 2000)+"\r\n")); !strings.HasPrefix(got, "HTTP/1.1 400 ") {
		t.Errorf("head and trailers over the cap: %.80q", got)
	}
}
