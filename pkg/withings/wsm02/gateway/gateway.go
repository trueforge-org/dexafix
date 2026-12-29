// Package matgateway is the Withings Sleep mat's side of the gateway process (serve yow): a named site
// of pkg/gateway, selected by the mats' own host name. It parses each request with matproto, passes it
// to the api through matapi and frames the answer. It decides nothing itself, and it imports no
// backend, store or database code. It never logs a body, a hash, a session id or a secret.
package matgateway

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/gateway"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scalegateway "github.com/trueforge-org/dexafix/pkg/withings/gateway"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matproto "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
)

// callTimeout bounds the call to the api; the whole request is capped at 60 s by the gateway.
var callTimeout = 50 * time.Second

// The mats' own request rate per address. A mat sends a few requests every few minutes, and more
// after it was offline.
const (
	rate  = 10
	burst = 30
)

// Mount is the mats' site for scalegateway.StartOptions.Sites, calling the api through c. Its
// settings are the WSM02 part of the gateway config.
func Mount(c *matapi.Client) scalegateway.Site {
	return mount(c, nil)
}

func mount(c *matapi.Client, live *Live) scalegateway.Site {
	return scalegateway.Site{
		Site: gateway.Site{
			Match:      matproto.Match,
			Handle:     handler{client: c, live: live}.handle,
			PlainFrame: plainFrame,
			BodyCap:    func(_, path string) int { return matproto.BodyLimit(path) },
			Rate:       rate,
			Burst:      burst,
			SkipRate:   func(method, _ string) bool { return method == http.MethodGet || method == http.MethodHead },
		},
		Settings: func(cfg scaleapi.GatewayConfig) gateway.SiteSettings {
			return gateway.SiteSettings{Enabled: cfg.WSM02.Enabled, Host: cfg.WSM02.Host}
		},
	}
}

// plainFrame is a reply the gateway makes itself: JSON, never HTML or text. It says keep-alive even
// when the gateway closes the connection after it, as the mat refuses "Connection: close" with a
// Content-Length.
func plainFrame(now time.Time, status int, _ bool) []byte {
	raw, _ := matproto.Frame(now, status, []byte(`{"status":`+strconv.Itoa(status)+`}`)) // every status of the gateway is known to Frame
	return raw
}

func failed(status int) gateway.Reply {
	return gateway.Reply{Raw: plainFrame(time.Now(), status, false)}
}

// failedImage is a binary-route answer the gateway makes itself when the api cannot be reached or
// gives no usable answer.
func failedImage(method string) gateway.Reply {
	raw, _ := matproto.ImageFrame(time.Now(), method, http.StatusServiceUnavailable, map[string]string{
		"Connection": "keep-alive", "Content-Length": "0", "Retry-After": "120",
	}, nil) // the method and status are known to ImageFrame
	return gateway.Reply{Raw: raw}
}

type handler struct {
	client *matapi.Client
	live   *Live
}

// handle passes the request to the api and frames its answer. When the api cannot be reached or
// gives no usable answer, the mat gets a 503 and sends again later.
func (h handler) handle(r *gateway.Request) gateway.Reply {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return h.firmware(r)
	}
	p, err := matproto.Parse(r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Session-Id"), r.Body)
	if err != nil {
		if errors.Is(err, matproto.ErrTooLarge) {
			return failed(http.StatusRequestEntityTooLarge)
		}
		log.Debug().Err(err).Str("id", r.ID).Str("path", r.URL.Path).Msg("a mat request does not parse")
		return failed(http.StatusBadRequest)
	}
	in := matapi.FromProto(r.URL.Path, p)
	in.ClientAddr, in.Host, in.TLS = r.ClientAddr, r.Host, r.Secure
	ctx, cancel := context.WithTimeout(r.Context(), callTimeout)
	defer cancel()
	resp, err := h.client.Call(ctx, r.ID, in)
	if err == nil && len(resp.Body) == 0 {
		err = errors.New("an answer without a body")
	}
	var raw []byte
	if err == nil {
		raw, err = matproto.Frame(time.Now(), resp.Status, resp.Body, resp.Headers...)
		if err == nil && h.live != nil {
			h.live.observe(r, p, resp)
		}
	}
	if err != nil {
		log.Warn().Err(err).Str("id", r.ID).Str("kind", string(p.Kind)).Msg("the api did not answer a mat request")
		return failed(http.StatusServiceUnavailable)
	}
	return gateway.Reply{Raw: raw}
}

// firmware passes a HEAD or GET of /fw/<token> to the api and frames its binary answer.
func (h handler) firmware(r *gateway.Request) gateway.Reply {
	ctx, cancel := context.WithTimeout(r.Context(), callTimeout)
	defer cancel()
	resp, err := h.client.Firmware(ctx, r.ID, matapi.FirmwareRequest{
		Method: r.Method, Path: r.URL.Path, Range: r.Header.Get("Range"), Host: r.Host, ClientAddr: r.ClientAddr,
	})
	if err != nil {
		log.Warn().Err(err).Str("id", r.ID).Msg("the api did not answer a firmware request")
		return failedImage(r.Method)
	}
	raw, err := matproto.ImageFrame(time.Now(), r.Method, resp.Status, resp.Header, resp.Body)
	if err != nil {
		log.Warn().Err(err).Str("id", r.ID).Msg("the api gave an unusable firmware answer")
		return failedImage(r.Method)
	}
	return gateway.Reply{Raw: raw}
}
