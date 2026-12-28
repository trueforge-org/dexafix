// Package gateway is the skeleton of a process that faces small devices and has no database and no
// keys: it accepts their HTTP/1.1 requests (plain or TLS), keeps them within hard limits, and hands
// each accepted request to a handler that returns the exact bytes of the reply. It decides nothing
// about the requests; the handler asks the api.
//
// It does not use net/http's server, because that writes response headers in sorted order and adds
// its own: a device is answered with exactly the bytes the handler built (see Reply). net/http is
// used for what it does well, parsing requests (chunked bodies, duplicate headers, trailers).
//
// What the gateway keeps, whatever the handler does: HTTP/1.1 only, TLS 1.2 with a small fixed set of
// suites and P-256 (the firmware's TLS stack is small), no session tickets, a header timeout of 10 s
// and 60 s for a whole request, a body cap of 128 KiB (413), at most 256 connections and 8 per
// address (a trusted proxy is not held to the per-address counts: it carries every device), a
// request rate per address (429), the Host check (403) and 404 for what is not a route.
// A head (request line and headers, with the trailers) is at most 32 KiB and 100 fields (400), and a
// reply sent without reading the request's body closes the connection.
// A route may also take a WebSocket upgrade (Options.Upgrade): the connection then leaves these
// limits for those of sockets (16, and 4 per address) and has no deadline.
// Its settings (the Host, the certificate, the trusted proxies) are swapped at run time with Apply.
package gateway

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	"github.com/trueforge-org/dexafix/pkg/shared/socketproxy"
)

// HeaderRequestID is the header that carries the id the gateway made for the request. It is always
// the gateway's own: an id sent by the device is overwritten.
const HeaderRequestID = "X-Dexafix-Request-Id"

// The limits of the gateway.
const (
	MaxBody        = 128 * 1024
	maxHeader      = 32 * 1024
	maxHeaders     = 100       // header and trailer fields together
	budgetSlack    = 32 * 1024 // chunk framing and trailers
	MaxConnections = 256
	MaxPerAddress  = 8
	// MaxSockets and MaxSocketsPerAddress limit the upgraded connections, which leave the limits
	// above once they are upgraded.
	MaxSockets           = 16
	MaxSocketsPerAddress = 4
)

// Settings are what the gateway applies at run time.
type Settings struct {
	// Enabled off makes every request a 404.
	Enabled bool
	// Host, when set, is the only Host header (a port is ignored) that is answered; others get 403.
	Host string
	// Cert is the certificate of the TLS listener. Without one a handshake fails.
	Cert *tls.Certificate
	// TrustedProxies and ProxyProtocol are as on the main listeners (package edge).
	TrustedProxies []netip.Prefix
	ProxyProtocol  bool
}

// Request is an accepted request: the parsed head, the whole body, and who sent it.
type Request struct {
	*http.Request
	Body       []byte // after chunking was undone, at most MaxBody
	ClientAddr string // the device's address after the trusted proxies were settled
	Secure     bool   // the device used TLS, or a trusted proxy said so
	ID         string // the request id, also in the HeaderRequestID header
}

// Reply is what a handler returns: the bytes to write, status line to last body byte, and whether
// the connection closes after them (the bytes must then say so too).
type Reply struct {
	Raw   []byte
	Close bool
}

// Options configure a Gateway. Match and Handle are required.
type Options struct {
	// Match says whether a method and path is a route; everything else gets a 404 before its body is read.
	Match func(method, path string) bool
	// Handle answers a matched request.
	Handle func(*Request) Reply
	// ObserveUnmatched, when set with UnmatchedWanted, is told about a request that matched no route
	// before its 404 is sent. UnmatchedWanted is asked first, without reading the body; a false answer,
	// a read error or a body over the limit leaves the old path untouched. The callback must not block.
	UnmatchedWanted  func(*http.Request) bool
	ObserveUnmatched func(*Request, int)
	// PlainFrame builds the bytes of a reply the gateway answers itself (403, 404, 413, 429, 503, 400).
	PlainFrame func(now time.Time, status int, closeConn bool) []byte

	// Upgrade, when set, gives the handler of a WebSocket upgrade of a matched path, or nil. The
	// handler gets the request (RemoteAddr is the settled client address) and a ResponseWriter that
	// can be hijacked; the connection is its own until it returns.
	Upgrade func(path, clientAddr string) http.Handler

	// Limits; the zero value of each is the default.
	HeaderTimeout  time.Duration // 10 s
	RequestTimeout time.Duration // 60 s
	IdleTimeout    time.Duration // 60 s
	Rate           float64       // requests per second per address, 30
	Burst          int           // 60
	MaxConns       int           // MaxConnections
	MaxPerAddr     int           // MaxPerAddress
	MaxSockets     int           // MaxSockets
	MaxSockPerAddr int           // MaxSocketsPerAddress
	// ReadyAge is how old the last Apply may be for Ready (2 minutes).
	ReadyAge time.Duration
}

// Gateway serves requests on the listeners given to Serve.
type Gateway struct {
	o        Options
	settings atomic.Pointer[Settings]
	applied  atomic.Int64 // unix nanoseconds of the last Apply
	proxy    edge.Proxy
	limiter  *edge.Limiter
	tlsCfg   *tls.Config

	mu        sync.Mutex
	total     int
	perAddr   map[string]int
	listeners map[net.Listener]bool
	conns     map[net.Conn]bool
	sockets   int
	sockAddr  map[string]int
	upgraded  map[net.Conn]bool // closed when the gateway is turned off
	closed    bool
}

// New returns a Gateway. Until the first Apply it answers 503.
func New(o Options) *Gateway {
	if o.HeaderTimeout <= 0 {
		o.HeaderTimeout = 10 * time.Second
	}
	if o.RequestTimeout <= 0 {
		o.RequestTimeout = 60 * time.Second
	}
	if o.IdleTimeout <= 0 {
		o.IdleTimeout = 60 * time.Second
	}
	if o.Rate <= 0 {
		o.Rate = 30
	}
	if o.Burst <= 0 {
		o.Burst = 60
	}
	if o.MaxConns <= 0 {
		o.MaxConns = MaxConnections
	}
	if o.MaxPerAddr <= 0 {
		o.MaxPerAddr = MaxPerAddress
	}
	if o.MaxSockets <= 0 {
		o.MaxSockets = MaxSockets
	}
	if o.MaxSockPerAddr <= 0 {
		o.MaxSockPerAddr = MaxSocketsPerAddress
	}
	if o.ReadyAge <= 0 {
		o.ReadyAge = 2 * time.Minute
	}
	g := &Gateway{o: o, limiter: &edge.Limiter{Rate: o.Rate, Burst: o.Burst},
		perAddr: map[string]int{}, sockAddr: map[string]int{}, listeners: map[net.Listener]bool{}, conns: map[net.Conn]bool{}, upgraded: map[net.Conn]bool{}}
	g.tlsCfg = TLSConfig(func() *tls.Certificate {
		if s := g.settings.Load(); s != nil {
			return s.Cert
		}
		return nil
	})
	return g
}

// TLSConfig is the fixed TLS configuration for small firmware: TLS 1.2 only, ECDHE with ECDSA and
// AEAD suites, P-256 only, no session tickets, no renegotiation, ALPN http/1.1 only. cert is asked
// on every handshake, so a new certificate applies at once.
func TLSConfig(cert func() *tls.Certificate) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		MaxVersion: tls.VersionTLS12,
		CipherSuites: []uint16{
			tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256,
			tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384,
			tls.TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256,
		},
		CurvePreferences:         []tls.CurveID{tls.CurveP256},
		SessionTicketsDisabled:   true,
		Renegotiation:            tls.RenegotiateNever,
		NextProtos:               []string{"http/1.1"},
		PreferServerCipherSuites: true,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			if c := cert(); c != nil {
				return c, nil
			}
			return nil, errors.New("no certificate set")
		},
	}
}

// Apply swaps the settings in; requests already running keep the ones they started with. Settings
// that turn the gateway off close the upgraded connections.
func (g *Gateway) Apply(s Settings) {
	g.settings.Store(&s)
	g.applied.Store(time.Now().UnixNano())
	if !s.Enabled {
		g.mu.Lock()
		defer g.mu.Unlock()
		for c := range g.upgraded {
			c.Close()
		}
	}
}

// Ready says whether settings were applied lately, for the health check.
func (g *Gateway) Ready(context.Context) error {
	at := g.applied.Load()
	if at == 0 {
		return errors.New("no settings from the api yet")
	}
	if time.Since(time.Unix(0, at)) > g.o.ReadyAge {
		return errors.New("the settings from the api are stale")
	}
	return nil
}

// Every calls f at once and then every d until ctx ends. It is the loop of the settings poll and the
// heartbeat.
func Every(ctx context.Context, d time.Duration, f func(context.Context)) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		f(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (g *Gateway) proxyPolicy() (bool, []netip.Prefix) {
	if s := g.settings.Load(); s != nil {
		return s.ProxyProtocol, s.TrustedProxies
	}
	return false, nil
}

// Serve accepts connections on ln until it is closed (nil then) or fails. tlsOn makes it a TLS
// listener.
func (g *Gateway) Serve(ln net.Listener, tlsOn bool) error {
	ln = edge.ProxyListener(ln, g.proxyPolicy)
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		ln.Close()
		return nil
	}
	g.listeners[ln] = true
	g.mu.Unlock()
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		if !g.admitTotal() {
			c.Close()
			continue
		}
		go g.serveConn(c, tlsOn)
	}
}

// Close stops the listeners and drops every connection.
func (g *Gateway) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed = true
	for ln := range g.listeners {
		ln.Close()
	}
	for c := range g.conns {
		c.Close()
	}
}

func (g *Gateway) admitTotal() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.total >= g.o.MaxConns {
		return false
	}
	g.total++
	return true
}

// fromProxy says whether the connection comes from a trusted proxy.
func (g *Gateway) fromProxy(c net.Conn) bool {
	_, trusted := g.proxyPolicy()
	a, err := netip.ParseAddrPort(c.RemoteAddr().String())
	return err == nil && edge.Trusted(trusted, a.Addr())
}

// admitAddr counts the connection of an address (an IPv6 one by its /64), or refuses it.
func (g *Gateway) admitAddr(key string, c net.Conn) bool {
	proxied := g.fromProxy(c)
	g.mu.Lock()
	defer g.mu.Unlock()
	if !proxied && g.perAddr[key] >= g.o.MaxPerAddr || g.closed {
		return false
	}
	g.perAddr[key]++
	g.conns[c] = true
	return true
}

func (g *Gateway) release(key string, counted bool, c net.Conn) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.total--
	delete(g.conns, c)
	if counted {
		if g.perAddr[key]--; g.perAddr[key] <= 0 {
			delete(g.perAddr, key)
		}
	}
}

// budgetConn ends a request that sends more bytes than a request may have.
type budgetConn struct {
	net.Conn
	left int
}

var errBudget = errors.New("request too large")

func (b *budgetConn) Read(p []byte) (int, error) {
	if b.left <= 0 {
		return 0, errBudget
	}
	if len(p) > b.left {
		p = p[:b.left]
	}
	n, err := b.Conn.Read(p)
	b.left -= n
	return n, err
}

func (g *Gateway) plain(status int, closeConn bool) []byte {
	return g.o.PlainFrame(time.Now(), status, closeConn)
}

func (g *Gateway) serveConn(raw net.Conn, tlsOn bool) {
	key := edge.IPKey(&http.Request{RemoteAddr: raw.RemoteAddr().String()})
	counted := g.admitAddr(key, raw)
	socket := false // an upgraded connection gave its place back already
	defer func() {
		if !socket {
			g.release(key, counted, raw)
		}
	}()
	defer raw.Close()
	defer func() {
		if v := recover(); v != nil {
			log.Error().Interface("panic", v).Msg("gateway handler failed")
		}
	}()
	if !counted {
		return
	}
	var conn net.Conn = raw
	var state *tls.ConnectionState
	if tlsOn {
		tc := tls.Server(raw, g.tlsCfg)
		_ = tc.SetDeadline(time.Now().Add(g.o.HeaderTimeout))
		if err := tc.Handshake(); err != nil {
			return
		}
		st := tc.ConnectionState()
		state, conn = &st, tc
	}
	bc := &budgetConn{Conn: conn}
	br := bufio.NewReaderSize(bc, 4096)
	for {
		// The head may take maxHeader bytes, those already buffered included.
		bc.left = maxHeader - br.Buffered()
		_ = conn.SetReadDeadline(time.Now().Add(g.o.IdleTimeout))
		if _, err := br.Peek(1); err != nil {
			return
		}
		start := time.Now()
		_ = conn.SetReadDeadline(start.Add(g.o.HeaderTimeout))
		req, err := http.ReadRequest(br)
		if err != nil || fields(req.Header) > maxHeaders {
			_, _ = conn.Write(g.plain(http.StatusBadRequest, true))
			return
		}
		_ = conn.SetDeadline(start.Add(g.o.RequestTimeout))
		req.TLS = state
		if h, rep := g.upgrade(req, raw); h != nil {
			if !g.admitSocket(key, raw) {
				_, _ = conn.Write(g.plain(http.StatusServiceUnavailable, true))
				return
			}
			socket = true
			defer g.releaseSocket(key, raw)
			bc.left = math.MaxInt
			serveUpgrade(h, req, conn, br)
			return
		} else if rep != nil {
			_, _ = conn.Write(rep.Raw)
			return
		}
		head := head{size: maxHeader - bc.left - br.Buffered(), fields: fields(req.Header)}
		bc.left = MaxBody + 1 + budgetSlack
		rep := g.answer(req, raw, head)
		if _, err := conn.Write(rep.Raw); err != nil || rep.Close || req.Close {
			return
		}
	}
}

// upgrade returns the handler of an upgrade request, or the refusal of one. Both are nil for a
// request that is not an upgrade of a route that has a handler.
func (g *Gateway) upgrade(req *http.Request, raw net.Conn) (http.Handler, *Reply) {
	s := g.settings.Load()
	if g.o.Upgrade == nil || s == nil || !s.Enabled || !socketproxy.Upgrade(req) || req.ContentLength != 0 || !g.o.Match(req.Method, req.URL.Path) {
		return nil, nil
	}
	addr, _, refused := g.check(s, req, raw, true)
	if refused != nil {
		return nil, refused
	}
	req.RemoteAddr = net.JoinHostPort(addr, "0")
	return g.o.Upgrade(req.URL.Path, addr), nil
}

// admitSocket moves a connection from the limits of requests to those of sockets.
func (g *Gateway) admitSocket(key string, c net.Conn) bool {
	proxied := g.fromProxy(c)
	g.mu.Lock()
	defer g.mu.Unlock()
	// Settings are read again under the lock: Apply may have turned the gateway off since the upgrade
	// was checked.
	if g.sockets >= g.o.MaxSockets || !proxied && g.sockAddr[key] >= g.o.MaxSockPerAddr || g.closed || !g.settings.Load().Enabled {
		return false
	}
	g.upgraded[c] = true
	g.sockets++
	g.sockAddr[key]++
	g.total--
	if g.perAddr[key]--; g.perAddr[key] <= 0 {
		delete(g.perAddr, key)
	}
	return true
}

func (g *Gateway) releaseSocket(key string, c net.Conn) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.conns, c)
	delete(g.upgraded, c)
	g.sockets--
	if g.sockAddr[key]--; g.sockAddr[key] <= 0 {
		delete(g.sockAddr, key)
	}
}

// upgradeWriter is the ResponseWriter of an upgrade: it hands the connection over on Hijack, and
// writes a plain answer when the handler never does.
type upgradeWriter struct {
	conn     net.Conn
	br       *bufio.Reader
	header   http.Header
	status   int
	body     bytes.Buffer
	hijacked bool
}

func (u *upgradeWriter) Header() http.Header { return u.header }

func (u *upgradeWriter) WriteHeader(status int) {
	if u.status == 0 {
		u.status = status
	}
}

func (u *upgradeWriter) Write(b []byte) (int, error) {
	u.WriteHeader(http.StatusOK)
	return u.body.Write(b)
}

func (u *upgradeWriter) head(w io.Writer) error {
	if _, err := io.WriteString(w, "HTTP/1.1 "+strconv.Itoa(u.status)+" "+http.StatusText(u.status)+"\r\n"); err != nil {
		return err
	}
	_ = u.header.Write(w)
	_, err := io.WriteString(w, "\r\n")
	return err
}

// Hijack gives the connection away, without deadlines. A status written before (101) goes first.
func (u *upgradeWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	_ = u.conn.SetDeadline(time.Time{})
	u.hijacked = true
	rw := bufio.NewReadWriter(u.br, bufio.NewWriter(u.conn))
	if u.status != 0 {
		if err := errors.Join(u.head(rw.Writer), rw.Flush()); err != nil {
			return nil, nil, err
		}
	}
	return u.conn, rw, nil
}

func serveUpgrade(h http.Handler, req *http.Request, conn net.Conn, br *bufio.Reader) {
	u := &upgradeWriter{conn: conn, br: br, header: http.Header{}}
	h.ServeHTTP(u, req)
	if u.hijacked {
		return
	}
	u.WriteHeader(http.StatusBadGateway)
	u.header.Set("Connection", "close")
	u.header.Set("Content-Length", strconv.Itoa(u.body.Len()))
	if u.head(conn) == nil {
		_, _ = conn.Write(u.body.Bytes())
	}
}

// head is what the request line and the headers took of the limits; trailers count on top of it.
type head struct{ size, fields int }

// fields counts the header lines that h was built from.
func fields(h http.Header) (n int) {
	for _, v := range h {
		n += len(v)
	}
	return n
}

// size is what h took on the wire, at the least.
func size(h http.Header) (n int) {
	for k, vs := range h {
		for _, v := range vs {
			n += len(k) + len(v) + len(":\r\n")
		}
	}
	return n
}

// answer runs one request through the checks and the handler.
func (g *Gateway) answer(req *http.Request, raw net.Conn, h head) Reply {
	// An early reply leaves a body unread (a length of -1 is a chunked one), which must not be read
	// as the next request.
	closeConn := req.Close || req.ContentLength != 0
	s := g.settings.Load()
	switch {
	case s == nil:
		return Reply{g.plain(http.StatusServiceUnavailable, true), true}
	case !s.Enabled:
		return Reply{g.plain(http.StatusNotFound, true), true}
	}
	addr, secure, refused := g.check(s, req, raw, closeConn)
	if refused != nil {
		return *refused
	}
	if !g.o.Match(req.Method, req.URL.Path) {
		return g.unmatched(req, addr, secure, closeConn)
	}
	// A request with both Transfer-Encoding: chunked and Content-Length is read as chunked: net/http
	// drops the length (RFC 9112 6.3). No proxy follows the gateway, so there is nothing to smuggle.
	if req.ContentLength > MaxBody {
		return Reply{g.plain(http.StatusRequestEntityTooLarge, true), true}
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, MaxBody+1))
	switch {
	case err != nil:
		return Reply{g.plain(http.StatusBadRequest, true), true}
	case h.fields+fields(req.Trailer) > maxHeaders, h.size+size(req.Trailer) > maxHeader:
		return Reply{g.plain(http.StatusBadRequest, true), true}
	case len(body) > MaxBody:
		return Reply{g.plain(http.StatusRequestEntityTooLarge, true), true}
	}
	id := newID()
	req.Header.Set(HeaderRequestID, id)
	rep := g.o.Handle(&Request{Request: req, Body: body, ClientAddr: addr, Secure: secure, ID: id})
	log.Debug().Str("id", id).Str("path", req.URL.Path).Str("client", addr).Bool("secure", secure).Msg("gateway request")
	return rep
}

// check settles who is asking and applies the rate, the Host and the route check.
func (g *Gateway) check(s *Settings, req *http.Request, raw net.Conn, closeConn bool) (addr string, secure bool, refused *Reply) {
	// Who is asking, behind the trusted proxies; the connection's own address is the proxy's.
	req.RemoteAddr = raw.RemoteAddr().String()
	g.proxy.Headers(func() (*url.URL, []netip.Prefix) { return nil, s.TrustedProxies }, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		addr, secure, req.Host = edge.ClientIP(r), edge.IsSecure(r), r.Host
	})).ServeHTTP(nil, req)
	if !g.limiter.Allow(edge.IPKey(&http.Request{RemoteAddr: net.JoinHostPort(addr, "0")})) {
		return "", false, &Reply{g.plain(http.StatusTooManyRequests, true), true}
	}
	if s.Host != "" && !sameHost(s.Host, req.Host) {
		return "", false, &Reply{g.plain(http.StatusForbidden, closeConn), closeConn}
	}
	return addr, secure, nil
}

// unmatched answers a request no route matched. Observation is best effort: it gets a copy of the
// request when the body could be read within the limit, and the 404 and close decision never change.
func (g *Gateway) unmatched(req *http.Request, addr string, secure, closeConn bool) Reply {
	rep := Reply{g.plain(http.StatusNotFound, closeConn), closeConn}
	if g.o.ObserveUnmatched == nil || g.o.UnmatchedWanted == nil || !g.o.UnmatchedWanted(req) {
		return rep
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, MaxBody+1))
	if err != nil || len(body) > MaxBody {
		return rep
	}
	g.o.ObserveUnmatched(&Request{Request: req, Body: body, ClientAddr: addr, Secure: secure}, http.StatusNotFound)
	return rep
}

// sameHost compares a Host header with the configured host, ignoring a port and the case.
func sameHost(want, got string) bool {
	return strings.EqualFold(stripPort(want), stripPort(got))
}

func stripPort(h string) string {
	if host, _, err := net.SplitHostPort(h); err == nil {
		return host
	}
	return strings.Trim(h, "[]")
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // never fails: since Go 1.24 a broken random source ends the program
	return hex.EncodeToString(b)
}
