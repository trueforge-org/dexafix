package scalegateway

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/gateway"
	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
)

const (
	observeQueue   = 32
	observeBatch   = 16
	observeTimeout = 5 * time.Second
	// Admission and reporting are deliberately tiny: observation must not take the YOW API budget or
	// the database away from real scale requests.
	observeAdmissionRate  = 10
	observeAdmissionBurst = 60
	observeReportRate     = 2
	observeReportBurst    = 4
)

// rawObservation is the minimum needed to classify and sanitize a request in the background. The
// body slice belongs to the request and is not modified after Handle returns.
type rawObservation struct {
	method, path, query, contentType string
	body                             []byte
	status                           int
	secure                           bool
	clientAddr                       string
}

// observer keeps unsupported-call diagnostics outside the scale request's response path. It has
// one bounded queue and one worker; a full queue drops observations, never requests.
type observer struct {
	client     *scaleapi.Client
	enabled    atomic.Bool
	unverified atomic.Bool
	queue      chan rawObservation
	dropped    atomic.Int64
	admit      *edge.Limiter
	report     *edge.Limiter
}

func newObserver(c *scaleapi.Client) *observer {
	return &observer{
		client: c, queue: make(chan rawObservation, observeQueue),
		admit:  &edge.Limiter{Rate: observeAdmissionRate, Burst: observeAdmissionBurst},
		report: &edge.Limiter{Rate: observeReportRate, Burst: observeReportBurst},
	}
}

func (o *observer) configure(cfg scaleapi.GatewayConfig) {
	o.enabled.Store(cfg.ObserveUnsupported)
	o.unverified.Store(cfg.IncludeUnverified)
}

// wanted is the cheap precheck called by pkg/gateway before it reads an unmatched request's body.
func (o *observer) wanted(r *http.Request) bool {
	if !o.enabled.Load() {
		return false
	}
	scaleShape := false
	if _, known := scaleproto.Route("POST", r.URL.Path); known {
		scaleShape = true
	} else if r.Method == http.MethodPost && (strings.HasPrefix(r.URL.Path, "/v2/") ||
		strings.HasPrefix(r.URL.Path, "/cgi-bin/") ||
		strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "application/x-www-form-urlencoded") ||
		strings.Contains(r.URL.RawQuery, "action=") || strings.Contains(r.URL.RawQuery, "sessionid=") ||
		strings.Contains(r.URL.RawQuery, "macaddress=")) {
		scaleShape = true
	}
	if !scaleShape {
		return false
	}
	if !o.admit.Allow("observe") {
		o.dropped.Add(1)
		return false
	}
	return true
}

// note records a matched unsupported request. It applies the admission budget itself; requests that
// matched no route were already admitted by wanted.
func (o *observer) note(r *gateway.Request, status int) {
	if o == nil || !o.enabled.Load() {
		return
	}
	if !o.admit.Allow("observe") {
		o.dropped.Add(1)
		return
	}
	o.enqueue(r, status)
}

func (o *observer) enqueue(r *gateway.Request, status int) {
	if !o.enabled.Load() {
		return
	}
	raw := rawObservation{
		method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, body: r.Body,
		contentType: r.Header.Get("Content-Type"), status: status, secure: r.Secure, clientAddr: r.ClientAddr,
	}
	select {
	case o.queue <- raw:
	default:
		o.dropped.Add(1)
	}
}

func (o *observer) run(ctx context.Context) {
	for {
		var first rawObservation
		select {
		case first = <-o.queue:
		case <-ctx.Done():
			return
		}
		batch := []rawObservation{first}
	drain:
		for len(batch) < observeBatch {
			select {
			case next := <-o.queue:
				batch = append(batch, next)
			default:
				break drain
			}
		}
		o.flush(ctx, batch)
	}
}

func (o *observer) flush(ctx context.Context, batch []rawObservation) {
	report := scaleapi.UnsupportedCallsReport{Calls: make([]scaleapi.UnsupportedCall, 0, len(batch))}
	for _, raw := range batch {
		obs, sessionID, ok := scaleproto.Observe(raw.method, raw.path, raw.query, raw.body, raw.contentType, raw.status, raw.secure)
		if !ok {
			continue
		}
		if sessionID == "" && !o.unverified.Load() {
			continue
		}
		detail := must.Value(scaleproto.EncodeUnsupportedRequest(obs))
		report.Calls = append(report.Calls, scaleapi.UnsupportedCall{
			Detail: detail, SessionID: sessionID, ClientAddr: raw.clientAddr,
		})
	}
	if len(report.Calls) == 0 {
		return
	}
	if !o.report.Allow("report") {
		o.dropped.Add(int64(len(report.Calls)))
		return
	}
	cctx, cancel := context.WithTimeout(ctx, observeTimeout)
	defer cancel()
	if err := o.client.ReportUnsupported(cctx, report); err != nil {
		o.dropped.Add(int64(len(report.Calls)))
		if ctx.Err() == nil {
			log.Warn().Err(err).Msg("could not report unsupported scale calls")
		}
	}
}
