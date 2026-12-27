package socketproxy

import (
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOnlyTheHandshakeAndWhatPrepareAddsReachTheApi(t *testing.T) {
	var got *http.Request
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		w.Write([]byte("seen"))
	}))
	defer api.Close()
	base, _ := url.Parse(api.URL)
	o := Options{Base: base, Path: "/internal/socket", Transport: http.DefaultTransport.(*http.Transport).Clone(),
		Prepare: func(_, out *http.Request) { out.Header.Set("X-Link", "secret") }}
	for name, direct := range map[string]http.Handler{"proxy": nil, "direct": api.Config.Handler} {
		o.Direct, got = direct, nil
		r := httptest.NewRequest("GET", "/public?x=1", nil)
		r.TLS = &tls.ConnectionState{}
		for k, v := range map[string]string{"Origin": "https://a.example", "X-Dexafix-Client-Ip": "1.2.3.4", "Cookie": "c=1"} {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		Handler(o).ServeHTTP(w, r)
		if w.Body.String() != "seen" || got.URL.Path != "/internal/socket" || got.URL.RawQuery != "" || got.Header.Get("X-Link") != "secret" ||
			got.Header.Get("Origin") != "https://a.example" || got.Header.Get("Cookie") != "" || got.Header.Get("X-Dexafix-Client-Ip") != "" {
			t.Errorf("%s: %v %v", name, got.URL, got.Header)
		}
	}
}

func TestAnApiThatDoesNotAnswerIsABadGateway(t *testing.T) {
	base, _ := url.Parse("http://api.invalid")
	w := httptest.NewRecorder()
	Handler(Options{Base: base, Path: "/s", Prepare: func(_, _ *http.Request) {},
		Transport: roundTrip(func(*http.Request) (*http.Response, error) { return nil, io.EOF })}).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != http.StatusBadGateway {
		t.Error(w.Code)
	}
}

// proxied is a front with a proxy to an api that takes the upgrade and then runs serve. The peer asks
// for the socket and neither reads nor closes; done closes when the proxy has let go of it.
func proxied(t *testing.T, serve func(net.Conn)) (peer net.Conn, done chan struct{}) {
	t.Helper()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		if _, err := io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n"); err == nil {
			serve(conn)
		}
	}))
	t.Cleanup(api.Close)
	base, _ := url.Parse(api.URL)
	h := Handler(Options{Base: base, Path: "/s", Transport: http.DefaultTransport, Prepare: func(_, _ *http.Request) {}})
	done = make(chan struct{})
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	peer, err := net.Dial("tcp", front.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { peer.Close() })
	if _, err := io.WriteString(peer, "GET / HTTP/1.1\r\nHost: a\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	return peer, done
}

func TestAPeerThatIgnoresTheCloseIsLetGo(t *testing.T) {
	old := writeTimeout
	writeTimeout = 100 * time.Millisecond
	t.Cleanup(func() { writeTimeout = old })
	for name, serve := range map[string]func(net.Conn){
		"the api closes": func(net.Conn) {},
		"the peer reads nothing": func(c net.Conn) {
			for block := make([]byte, 1<<16); ; {
				if _, err := c.Write(block); err != nil {
					return
				}
			}
		},
	} {
		_, done := proxied(t, serve)
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal(name, ": still open")
		}
	}
}

func TestAWriterThatCannotBeHijackedSaysSo(t *testing.T) {
	w := httptest.NewRecorder()
	if _, _, err := (closing{w}).Hijack(); err == nil {
		t.Error("hijacked")
	}
	if err := http.NewResponseController(closing{w}).Flush(); err != nil || !w.Flushed {
		t.Error(err)
	}
}

func TestOnlyHTTP1IsSpoken(t *testing.T) {
	rt := &http.Transport{ForceAttemptHTTP2: true, TLSClientConfig: &tls.Config{NextProtos: []string{"h2"}}}
	first := HTTP1(rt).(*http.Transport)
	if first.ForceAttemptHTTP2 || first.TLSNextProto == nil || first.TLSClientConfig.NextProtos[0] != "http/1.1" || rt.TLSClientConfig.NextProtos[0] != "h2" {
		t.Error("not limited")
	}
	if HTTP1(rt) != http.RoundTripper(first) {
		t.Error("a second copy")
	}
	if HTTP1(nil) != nil {
		t.Error("nil")
	}
}

func TestUpgradeRecognisesAWebSocketRequest(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	if Upgrade(r) {
		t.Error("plain")
	}
	r.Header.Set("Upgrade", "WebSocket")
	r.Header.Set("Connection", "keep-alive, Upgrade")
	if !Upgrade(r) {
		t.Error("not seen")
	}
	r.Method = "POST"
	if Upgrade(r) {
		t.Error("a POST")
	}
}
