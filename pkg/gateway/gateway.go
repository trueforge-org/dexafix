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
// and 60 s for a whole request, a body cap (128 KiB by default, 413), at most 256 connections and 8
// per address (a trusted proxy is not held to the per-address counts: it carries every device), a
// request rate per address (429), the Host check (403) and 404 for what is not a route.
// A head (request line and headers, with the trailers) is at most 32 KiB and 100 fields (400), and a
// reply sent without reading the request's body closes the connection.
// Its settings (the Host, the certificate, the trusted proxies) are swapped at run time with Apply.
//
// A gateway can hold several sites: the default site, configured by the Options fields, and
// additional sites in Options.Sites. Each additional site has its own Host and enabled switch in the
// run-time Settings, and is selected by the Host header before the default site's Host rule applies.
// A named site has its own routes, handler, error framing, body cap, request rate and observation
// hooks. Bodies over MaxBody share a fixed number of slots, so a few large uploads cannot multiply
// without bound.
package gateway

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/shared/edge"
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
	// MaxLargeBodies is the default number of requests with a body over MaxBody that may be in
	// flight at once. More of them get 503 until one finishes.
	MaxLargeBodies = 16
)

// Settings are what the gateway applies at run time.
type Settings struct {
	// Enabled off makes every request to the default site a 404.
	Enabled bool
	// Host, when set, is the only Host header (a port is ignored) that the default site answers,
	// beside the entries of Hosts; others get 403. Named sites are matched by Host before this rule
	// applies.
	Host string
	// Hosts are other Host headers the default site answers when Host is set, e.g. the per-device
	// host names. Each is compared like Host (port and case ignored); an empty entry matches nothing.
	// Ignored when Host is empty. A named site whose Host is one of these is not selected.
	Hosts []string
	// Cert is the certificate of the TLS listener. Without one a handshake fails.
	Cert *tls.Certificate
	// TrustedProxies and ProxyProtocol are as on the main listeners (package edge).
	TrustedProxies []netip.Prefix
	ProxyProtocol  bool
	// Sites holds the run-time settings of Options.Sites, by the same index: a missing entry is a
	// named site with no Host (so it is never selected) and off. Named hosts are matched before
	// Host above; when sites claim the same host (port and case ignored), the default site keeps
	// the one in Host or Hosts, and otherwise the first named site in Options.Sites wins.
	Sites []SiteSettings
}

// SiteSettings are the run-time settings of one named site: its Host and whether it is enabled.
type SiteSettings struct {
	Enabled bool
	Host    string
}

// Site configures an additional kind of device served on the same gateway ("a named site"). It is
// selected by its Host in Settings.Sites and never falls through to the default site.
type Site struct {
	// Match says whether a method and path is a route of this site; everything else gets a 404
	// before its body is read.
	Match func(method, path string) bool
	// Handle answers a matched request.
	Handle func(*Request) Reply
	// PlainFrame builds the bytes of a reply this site's gateway makes itself (400, 403, 404, 413,
	// 429, 503). When nil, the default site's PlainFrame is used.
	PlainFrame func(now time.Time, status int, closeConn bool) []byte
	// BodyCap returns the largest body in bytes accepted for a request of this site; nil means
	// MaxBody. It may depend on the method and path.
	BodyCap func(method, path string) int
	// Rate and Burst are this site's own request rate per address (30 per second, burst 60 by
	// default), separate from the default site's and the other sites'.
	Rate  float64
	Burst int
	// SkipRate, when set, exempts the matched requests for which it returns true from the site's
	// request rate (for example bulk image range downloads).
	SkipRate func(method, path string) bool
	// UnmatchedWanted and ObserveUnmatched are this site's unmatched-route observation hooks, as
	// on Options.
	UnmatchedWanted  func(*http.Request) bool
	ObserveUnmatched func(*Request, int)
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
	// BodyCap returns the largest body in bytes accepted for a default-site request; nil means
	// MaxBody. It may depend on the method and path.
	BodyCap func(method, path string) int
	// Sites are the additional named sites, selected by Host before the default site's Host rule.
	// The default site is configured by the fields above and answers every Host no named site
	// claims; a named site's Host must be in Settings.Sites to be selected.
	Sites []Site

	// Limits; the zero value of each is the default.
	HeaderTimeout  time.Duration // 10 s
	RequestTimeout time.Duration // 60 s
	IdleTimeout    time.Duration // 60 s
	Rate           float64       // requests per second per address, 30
	Burst          int           // 60
	MaxConns       int           // MaxConnections
	MaxPerAddr     int           // MaxPerAddress
	MaxLargeBodies int           // MaxLargeBodies
	// ReadyAge is how old the last Apply may be for Ready (2 minutes).
	ReadyAge time.Duration
}

// site is a Site with its own limiter.
type site struct {
	cfg     Site
	limiter *edge.Limiter
}

// Gateway serves requests on the listeners given to Serve.
type Gateway struct {
	o        Options
	settings atomic.Pointer[Settings]
	applied  atomic.Int64 // unix nanoseconds of the last Apply
	proxy    edge.Proxy
	sites    []site // the default site first, then Options.Sites
	large    chan struct{}
	tlsCfg   *tls.Config

	mu        sync.Mutex
	total     int
	perAddr   map[string]int
	listeners map[net.Listener]bool
	conns     map[net.Conn]bool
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
	if o.MaxLargeBodies <= 0 {
		o.MaxLargeBodies = MaxLargeBodies
	}
	if o.ReadyAge <= 0 {
		o.ReadyAge = 2 * time.Minute
	}
	sites := make([]site, 0, 1+len(o.Sites))
	sites = append(sites, site{
		cfg: Site{Match: o.Match, Handle: o.Handle, PlainFrame: o.PlainFrame, BodyCap: o.BodyCap,
			UnmatchedWanted: o.UnmatchedWanted, ObserveUnmatched: o.ObserveUnmatched},
		limiter: &edge.Limiter{Rate: o.Rate, Burst: o.Burst},
	})
	for _, s := range o.Sites {
		if s.Rate <= 0 {
			s.Rate = 30
		}
		if s.Burst <= 0 {
			s.Burst = 60
		}
		if s.PlainFrame == nil {
			s.PlainFrame = o.PlainFrame
		}
		sites = append(sites, site{cfg: s, limiter: &edge.Limiter{Rate: s.Rate, Burst: s.Burst}})
	}
	g := &Gateway{o: o, sites: sites, large: make(chan struct{}, o.MaxLargeBodies),
		perAddr: map[string]int{}, listeners: map[net.Listener]bool{}, conns: map[net.Conn]bool{}}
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

// Apply swaps the settings in; requests already running keep the ones they started with.
func (g *Gateway) Apply(s Settings) {
	g.settings.Store(&s)
	g.applied.Store(time.Now().UnixNano())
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

func (s *site) plain(status int, closeConn bool) []byte {
	return s.cfg.PlainFrame(time.Now(), status, closeConn)
}

func (s *site) bodyCap(method, path string) int {
	if s.cfg.BodyCap == nil {
		return MaxBody
	}
	return s.cfg.BodyCap(method, path)
}

func (g *Gateway) serveConn(raw net.Conn, tlsOn bool) {
	key := edge.IPKey(&http.Request{RemoteAddr: raw.RemoteAddr().String()})
	counted := g.admitAddr(key, raw)
	defer g.release(key, counted, raw)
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
		if err != nil {
			_, _ = conn.Write(g.sites[0].plain(http.StatusBadRequest, true))
			return
		}
		if fields(req.Header) > maxHeaders {
			idx := g.selectSite(g.settings.Load(), req.Host)
			_, _ = conn.Write(g.sites[idx].plain(http.StatusBadRequest, true))
			return
		}
		_ = conn.SetDeadline(start.Add(g.o.RequestTimeout))
		req.TLS = state
		head := head{size: maxHeader - bc.left - br.Buffered(), fields: fields(req.Header)}
		rep := g.answer(req, bc, head)
		if _, err := conn.Write(rep.Raw); err != nil || rep.Close || req.Close {
			return
		}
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

// selectSite returns the index in g.sites of the site a request's Host belongs to. Named sites are
// matched by their Host (port and case ignored) before the default site, so a named host never falls
// through to it. A named site that claims one of the default site's Host names (Host or Hosts) is
// not selected: the default site keeps it and cannot be hijacked. When two named sites claim the
// same Host, the first in Options.Sites wins.
func (g *Gateway) selectSite(s *Settings, host string) int {
	if s == nil || len(g.sites) == 1 {
		return 0
	}
	key := hostKey(host)
	if key == "" {
		return 0
	}
	for i := 1; i < len(g.sites) && i-1 < len(s.Sites); i++ {
		sh := s.Sites[i-1]
		if sh.Host == "" || defaultHost(s, sh.Host) {
			continue
		}
		if hostKey(sh.Host) == key {
			return i
		}
	}
	return 0
}

// defaultHost reports whether host is one of the default site's Host names: Settings.Host or an
// entry of Settings.Hosts.
func defaultHost(s *Settings, host string) bool {
	if s.Host != "" && sameHost(s.Host, host) {
		return true
	}
	for _, h := range s.Hosts {
		if h != "" && sameHost(h, host) {
			return true
		}
	}
	return false
}

// enabled says whether the site at idx is switched on in s.
func siteEnabled(s *Settings, idx int) bool {
	if idx == 0 {
		return s.Enabled
	}
	return s.Sites[idx-1].Enabled
}

// reserveLarge takes one of the gateway's shared slots when req may hold a body over MaxBody. It
// returns nil when no slot was needed, and false when every slot is busy.
func (g *Gateway) reserveLarge(req *http.Request, cap int) (func(), bool) {
	if cap <= MaxBody || (req.ContentLength >= 0 && req.ContentLength <= MaxBody) {
		return nil, true
	}
	select {
	case g.large <- struct{}{}:
		return func() { <-g.large }, true
	default:
		return nil, false
	}
}

// answer runs one request through the checks and the handler.
func (g *Gateway) answer(req *http.Request, bc *budgetConn, h head) Reply {
	// An early reply leaves a body unread (a length of -1 is a chunked one), which must not be read
	// as the next request.
	closeConn := req.Close || req.ContentLength != 0
	s := g.settings.Load()
	if s == nil {
		return Reply{g.sites[0].plain(http.StatusServiceUnavailable, true), true}
	}
	// Who is asking, behind the trusted proxies; the connection's own address is the proxy's.
	req.RemoteAddr = bc.RemoteAddr().String()
	var addr string
	var secure bool
	g.proxy.Headers(func() (*url.URL, []netip.Prefix) { return nil, s.TrustedProxies }, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		addr, secure, req.Host = edge.ClientIP(r), edge.IsSecure(r), r.Host
	})).ServeHTTP(nil, req)
	idx := g.selectSite(s, req.Host)
	st := &g.sites[idx]
	if !siteEnabled(s, idx) {
		return Reply{st.plain(http.StatusNotFound, true), true}
	}
	if (st.cfg.SkipRate == nil || !st.cfg.SkipRate(req.Method, req.URL.Path)) &&
		!st.limiter.Allow(edge.IPKey(&http.Request{RemoteAddr: net.JoinHostPort(addr, "0")})) {
		return Reply{st.plain(http.StatusTooManyRequests, true), true}
	}
	if idx == 0 && s.Host != "" && !defaultHost(s, req.Host) {
		return Reply{st.plain(http.StatusForbidden, closeConn), closeConn}
	}
	cap := st.bodyCap(req.Method, req.URL.Path)
	bc.left = cap + 1 + budgetSlack
	if !st.cfg.Match(req.Method, req.URL.Path) {
		return g.unmatched(req, st, addr, secure, closeConn, cap)
	}
	// A request with both Transfer-Encoding: chunked and Content-Length is read as chunked: net/http
	// drops the length (RFC 9112 6.3). No proxy follows the gateway, so there is nothing to smuggle.
	if req.ContentLength > int64(cap) {
		return Reply{st.plain(http.StatusRequestEntityTooLarge, true), true}
	}
	release, ok := g.reserveLarge(req, cap)
	if !ok {
		return Reply{st.plain(http.StatusServiceUnavailable, true), true}
	}
	if release != nil {
		defer release()
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, int64(cap)+1))
	switch {
	case err != nil:
		return Reply{st.plain(http.StatusBadRequest, true), true}
	case h.fields+fields(req.Trailer) > maxHeaders, h.size+size(req.Trailer) > maxHeader:
		return Reply{st.plain(http.StatusBadRequest, true), true}
	case len(body) > cap:
		return Reply{st.plain(http.StatusRequestEntityTooLarge, true), true}
	}
	id := newID()
	req.Header.Set(HeaderRequestID, id)
	rep := st.cfg.Handle(&Request{Request: req, Body: body, ClientAddr: addr, Secure: secure, ID: id})
	log.Debug().Str("id", id).Str("path", req.URL.Path).Str("client", addr).Bool("secure", secure).Msg("gateway request")
	return rep
}

// unmatched answers a request no route matched. Observation is best effort: it gets a copy of the
// request when the body could be read within the limit, and the 404 and close decision never change.
func (g *Gateway) unmatched(req *http.Request, st *site, addr string, secure, closeConn bool, cap int) Reply {
	rep := Reply{st.plain(http.StatusNotFound, closeConn), closeConn}
	if st.cfg.ObserveUnmatched == nil || st.cfg.UnmatchedWanted == nil || !st.cfg.UnmatchedWanted(req) {
		return rep
	}
	release, ok := g.reserveLarge(req, cap)
	if !ok {
		return rep
	}
	if release != nil {
		defer release()
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, int64(cap)+1))
	if err != nil || len(body) > cap {
		return rep
	}
	st.cfg.ObserveUnmatched(&Request{Request: req, Body: body, ClientAddr: addr, Secure: secure}, http.StatusNotFound)
	return rep
}

func hostKey(h string) string {
	return strings.ToLower(stripPort(h))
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
