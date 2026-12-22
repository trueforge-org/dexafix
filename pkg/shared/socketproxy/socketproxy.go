// Package socketproxy passes a WebSocket upgrade on to the api, for the processes that face a
// browser or a bridge and hold no socket themselves (the web process and the gateway). It uses no
// WebSocket library: the upgrade is proxied, and in the single process it is handed to the api's
// handler directly, because the in-process transport cannot carry an upgraded connection.
package socketproxy

import (
	"crypto/tls"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"

	"github.com/rs/zerolog/log"
)

// forwarded are the request headers of the caller that reach the api: those of the handshake only,
// so that nobody can send a header of the internal link.
var forwarded = []string{"Connection", "Upgrade", "Origin", "Sec-Websocket-Key", "Sec-Websocket-Version", "Sec-Websocket-Protocol"}

// Upgrade reports whether r asks for a WebSocket.
func Upgrade(r *http.Request) bool {
	return r.Method == http.MethodGet && strings.EqualFold(r.Header.Get("Upgrade"), "websocket") &&
		strings.Contains(strings.ToLower(strings.Join(r.Header.Values("Connection"), ",")), "upgrade")
}

// Options say where the upgrade goes.
type Options struct {
	// Base is the address of the api's internal listener and Path the route there.
	Base *url.URL
	Path string
	// Transport reaches Base; it is used with HTTP/1.1, the only version with an upgrade.
	Transport http.RoundTripper
	// Direct, when set, is the api's handler in this process, used instead of Transport.
	Direct http.Handler
	// Prepare adds the headers of the link (the secret, what is known of the caller) to out.
	Prepare func(in, out *http.Request)
}

func headers(o Options, in, out *http.Request) {
	out.Header = http.Header{}
	for _, h := range forwarded {
		if v := in.Header.Values(h); len(v) > 0 {
			out.Header[h] = v
		}
	}
	out.URL.Path, out.URL.RawPath, out.URL.RawQuery = o.Path, "", ""
	o.Prepare(in, out)
}

// limited keeps one limited copy of each transport, so that its connections are not left behind.
var limited sync.Map // *http.Transport -> *http.Transport

// HTTP1 is rt limited to HTTP/1.1. Anything but an *http.Transport is returned as it is.
func HTTP1(rt http.RoundTripper) http.RoundTripper {
	t, ok := rt.(*http.Transport)
	if !ok {
		return rt
	}
	if c, ok := limited.Load(t); ok {
		return c.(*http.Transport)
	}
	orig := t
	t = t.Clone()
	t.ForceAttemptHTTP2 = false
	t.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	if t.TLSClientConfig != nil {
		t.TLSClientConfig.NextProtos = []string{"http/1.1"}
	}
	c, _ := limited.LoadOrStore(orig, t)
	return c.(*http.Transport)
}

// Handler returns the handler that proxies an upgrade as o says.
func Handler(o Options) http.Handler {
	if o.Direct != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			out := r.Clone(r.Context())
			u := *o.Base
			out.URL, out.RequestURI, out.TLS = &u, "", nil
			headers(o, r, out)
			out.Host = o.Base.Host
			o.Direct.ServeHTTP(w, out)
		})
	}
	return &httputil.ReverseProxy{
		Transport: HTTP1(o.Transport),
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(o.Base)
			headers(o, pr.In, pr.Out)
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			log.Warn().Err(err).Msg("the api did not answer a socket")
			http.Error(w, "the backend is not available", http.StatusBadGateway)
		},
	}
}
