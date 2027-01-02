// Package scalegateway is the scale protocol's side of the gateway process (serve yow): it tells pkg/gateway
// which requests are scale routes, passes each of them to the api through scaleapi, and frames the
// answer with scaleproto. It decides nothing itself, and it imports no backend, store or database code.
package scalegateway

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/gateway"
	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	"github.com/trueforge-org/dexafix/pkg/shared/tlsutil"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
)

// callTimeout bounds the call to the api; the whole request is capped at 60 s by the gateway.
var callTimeout = 50 * time.Second

// Intervals of the settings poll and the heartbeat; tests shorten them.
var (
	ConfigEvery    = 30 * time.Second
	HeartbeatEvery = 30 * time.Second
)

// Handlers is the scale protocol on a gateway.
type Handlers struct {
	client *scaleapi.Client
	obs    *observer
	sites  []Site

	diag    atomic.Pointer[diagnostics.Buffer] // optional process diagnostics, see SetDiagnostics
	apiDown atomic.Bool                        // the last api observation failed
}

// SetDiagnostics attaches the bounded diagnostics buffer of this process. Nil turns it off.
func (h *Handlers) SetDiagnostics(b *diagnostics.Buffer) { h.diag.Store(b) }

func (h *Handlers) record(code diagnostics.Code) {
	if b := h.diag.Load(); b != nil {
		b.Record(time.Now(), code, 0)
	}
}

// noteAPI records a change in whether the api can be reached. Cancelled calls during shutdown are
// not counted, and repeated failures or successes in the same state record nothing.
func (h *Handlers) noteAPI(ctx context.Context, err error) {
	if ctx.Err() != nil {
		return
	}
	if err == nil || !errors.Is(err, scaleapi.ErrUnavailable) {
		if h.apiDown.Swap(false) {
			h.record(diagnostics.CodeDependencyRecovered)
		}
		return
	}
	if !h.apiDown.Swap(true) {
		h.record(diagnostics.CodeDependencyUnavailable)
	}
}

// Site is another kind of device served by the same gateway process: its named site and how its
// run-time settings follow from the gateway config.
type Site struct {
	Site     gateway.Site
	Settings func(scaleapi.GatewayConfig) gateway.SiteSettings
}

// NewHandlers returns the handlers that call the api through c, with the other sites of the process.
func NewHandlers(c *scaleapi.Client, sites ...Site) *Handlers {
	return &Handlers{client: c, obs: newObserver(c), sites: sites}
}

// Options are the gateway options for the scale protocol.
func (h *Handlers) Options() gateway.Options {
	o := gateway.Options{Match: Match, Handle: h.Handle, PlainFrame: scaleproto.PlainFrame}
	for _, s := range h.sites {
		o.Sites = append(o.Sites, s.Site)
	}
	if h.obs != nil {
		o.UnmatchedWanted = h.obs.wanted
		o.ObserveUnmatched = h.obs.enqueue
	}
	return o
}

// Match is true for a POST to a scale path (/once, /session, /measure, /v2/*, /cgi-bin/*).
func Match(method, path string) bool {
	_, ok := scaleproto.Route(method, path)
	return ok
}

// Handle passes the request to the api and frames its answer. When the api cannot be reached or
// fails, the scale gets a 503 with a JSON error, and keeps the reading to send again.
func (h *Handlers) Handle(r *gateway.Request) gateway.Reply {
	ctx, cancel := context.WithTimeout(scaleapi.WithRequestID(r.Context(), r.ID), callTimeout)
	defer cancel()
	conn := strings.Join(r.Header.Values("Connection"), ",")
	resp, err := h.client.Scale(ctx, scaleapi.ScaleCallRequest{
		Path: r.URL.Path, Query: r.URL.RawQuery, Form: r.Body,
		ClientAddr: r.ClientAddr, Host: r.Host, TLS: r.Secure,
	})
	h.noteAPI(ctx, err)
	if err != nil {
		log.Warn().Err(err).Str("id", r.ID).Msg("the api did not answer a scale request")
		rep := scaleproto.ErrorReply(devicemodel.Model{}, http.StatusServiceUnavailable, "service unavailable")
		closeConn := scaleproto.WantsClose(devicemodel.Model{}, r.Proto, conn)
		return gateway.Reply{Raw: scaleproto.Frame(rep.Status, rep.Body, closeConn), Close: closeConn}
	}
	if resp.UnsupportedReason != "" {
		h.obs.note(r, resp.Status)
	}
	model, _ := devicemodel.Lookup(resp.Model) // unknown: the framing follows the request alone
	closeConn := resp.Close || scaleproto.WantsClose(model, r.Proto, conn)
	return gateway.Reply{Raw: scaleproto.Frame(resp.Status, resp.Body, closeConn), Close: closeConn}
}

// Fetch pulls the gateway's settings from the api and turns them into gateway settings. A setting
// that does not parse is an error, so the gateway keeps the ones it has.
func (h *Handlers) Fetch(ctx context.Context) (gateway.Settings, error) {
	cfg, err := h.client.Config(ctx)
	if err != nil {
		h.noteAPI(ctx, err)
		return gateway.Settings{}, err
	}
	h.noteAPI(ctx, nil)
	s := gateway.Settings{Enabled: cfg.Enabled, Host: cfg.Host, Hosts: cfg.DeviceHosts, ProxyProtocol: cfg.ProxyProtocol}
	if s.TrustedProxies, err = edge.ParseTrustedProxies(cfg.TrustedProxies); err != nil {
		return gateway.Settings{}, err
	}
	if cfg.TLSCert != "" || cfg.TLSKey != "" {
		if s.Cert, _, err = tlsutil.Parse(cfg.TLSCert, cfg.TLSKey); err != nil {
			return gateway.Settings{}, errors.New("the YOW certificate: " + err.Error())
		}
	}
	for _, site := range h.sites {
		s.Sites = append(s.Sites, site.Settings(cfg))
	}
	h.obs.configure(cfg)
	return s, nil
}

// Service is a running gateway: its listeners, the settings poll and the heartbeat.
type Service struct {
	G       *gateway.Gateway
	h       *Handlers
	cancel  context.CancelFunc
	errs    chan error
	lns     []net.Listener
	onClose func()
	started atomic.Bool
}

// StartOptions say where the gateway listens. An empty address is a listener that is off.
type StartOptions struct {
	Listen, TLSListen string
	Version           string
	// Sites are served beside the scales, each on its own host name.
	Sites []Site
	// Diagnostics, when set, receives bounded lifecycle and api transition events.
	Diagnostics *diagnostics.Buffer
	// OnClose, when set, runs at Close after the gateway's own listeners and settings poll stopped.
	OnClose func()
}

// Start runs a gateway for the scale protocol against the api that c reaches: it listens, pulls the
// settings (every ConfigEvery) and reports its heartbeat (every HeartbeatEvery). Stop it with Close.
func Start(ctx context.Context, c *scaleapi.Client, o StartOptions) (*Service, error) {
	h := NewHandlers(c, o.Sites...)
	h.SetDiagnostics(o.Diagnostics)
	g := gateway.New(h.Options())
	ctx, cancel := context.WithCancel(ctx)
	s := &Service{G: g, h: h, cancel: cancel, errs: make(chan error, 2), onClose: o.OnClose}
	go h.obs.run(ctx)
	for _, l := range []struct {
		addr string
		tls  bool
	}{{o.Listen, false}, {o.TLSListen, true}} {
		if l.addr == "" {
			continue
		}
		ln, err := net.Listen("tcp", l.addr)
		if err != nil {
			s.Close()
			return nil, err
		}
		s.lns = append(s.lns, ln)
		go func() { s.errs <- g.Serve(ln, l.tls) }()
	}
	go gateway.Every(ctx, ConfigEvery, func(ctx context.Context) {
		cfg, err := h.Fetch(ctx)
		if err != nil {
			log.Warn().Err(err).Msg("could not pull the gateway settings; keeping the ones in force")
			return
		}
		g.Apply(cfg)
	})
	addr := o.Listen
	if addr == "" {
		addr = o.TLSListen
	}
	go gateway.Every(ctx, HeartbeatEvery, func(ctx context.Context) {
		err := c.Heartbeat(ctx, scaleapi.Heartbeat{Version: o.Version, Addr: addr})
		h.noteAPI(ctx, err)
		if err != nil {
			log.Warn().Err(err).Msg("could not send the heartbeat")
		}
	})
	s.started.Store(true)
	h.record(diagnostics.CodeStarted)
	return s, nil
}

// Addrs are the addresses the listeners are bound to, in the order of StartOptions.
func (s *Service) Addrs() []net.Addr {
	var out []net.Addr
	for _, ln := range s.lns {
		out = append(out, ln.Addr())
	}
	return out
}

// Err delivers the result of a listener that stopped: its error, or nil when Close ended it.
func (s *Service) Err() <-chan error { return s.errs }

// Close stops the listeners, the poll and the heartbeat, and runs StartOptions.OnClose.
func (s *Service) Close() {
	s.cancel()
	s.G.Close()
	for _, ln := range s.lns {
		ln.Close()
	}
	if s.onClose != nil {
		s.onClose()
	}
	if s.started.Swap(false) {
		s.h.record(diagnostics.CodeStopped)
	}
}
