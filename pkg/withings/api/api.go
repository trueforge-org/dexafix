// Package scaleapi is the contract between the YOW gateway (serve yow) and the api process for the
// scale protocol: the DTOs, the paths under yowapi.Prefix and a client. The gateway has no database
// and decides nothing; it passes each scale request to the api (ScaleCall) and frames the answer.
// The gateway also pulls its own settings (Config) and reports that it is alive (Heartbeat).
//
// Routes (the api answers them behind the yow secret only):
//
//	POST /internal/v1/yow/scale            ScaleCallRequest     -> ScaleCallResponse
//	GET  /internal/v1/yow/config           -                    -> GatewayConfig
//	POST /internal/v1/yow/heartbeat        Heartbeat            -> {"ok":true}
//	POST /internal/v1/yow/unsupported-calls UnsupportedCallsReport -> {"ok":true}
//
// A reply other than HTTP 200 is a failure of the link or of the api, never a scale answer: the
// gateway answers the scale 503 then. The package imports the standard library, pkg/shared and matapi (the
// sleep mats' part of the gateway config) only.
package scaleapi

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
)

// The endpoints of the gateway's door, on the api's internal listener.
const (
	PathScale       = yowapi.Prefix + "/scale"
	PathConfig      = yowapi.Prefix + "/config"
	PathHeartbeat   = yowapi.Prefix + "/heartbeat"
	PathUnsupported = yowapi.Prefix + "/unsupported-calls"
	PathDiagnostics = yowapi.Prefix + "/diagnostics"
)

// HeaderRequestID carries the id the gateway made for the request, to the api and the body service.
const HeaderRequestID = "X-Dexafix-Request-Id"

// maxAnswer bounds what the client reads from the api.
const maxAnswer = 1 << 20

// ScaleCallRequest is one scale request, as the gateway saw it.
type ScaleCallRequest struct {
	// Path is the request path as sent ("/once", "/cgi-bin/session", "/v2/screen"), Query the raw
	// query string without "?", and Form the raw request body (after chunking was undone).
	Path  string `json:"path"`
	Query string `json:"query,omitempty"`
	Form  []byte `json:"form,omitempty"`
	// ClientAddr is the scale's address after the trusted proxies were settled, Host the Host
	// header (after the same) and TLS whether the scale used HTTPS.
	ClientAddr string `json:"client_addr"`
	Host       string `json:"host"`
	TLS        bool   `json:"tls"`
}

// ScaleCallResponse is the api's answer: the status and the JSON body exactly as the scale gets
// them (a byte slice, so that a trailing newline survives). The gateway adds the framing.
type ScaleCallResponse struct {
	Status int    `json:"status"`
	Body   []byte `json:"body"`
	// Close asks for the connection to be closed after the reply, whatever the request said.
	Close bool `json:"close,omitempty"`
	// Model is the scale's model name ("WBS13", "WS30"...) when the api knows it; "" if not. The
	// gateway needs it for the framing: the classic models always close the connection.
	Model string `json:"model,omitempty"`
	// UnsupportedReason is set when the call was answered as an unsupported path/action. It tells the
	// gateway to observe the request asynchronously; it does not change the reply.
	UnsupportedReason string `json:"unsupported_reason,omitempty"`
}

// GatewayConfig is what the gateway pulls from the api every 30 seconds and applies without a restart.
type GatewayConfig struct {
	// Enabled is the YOW scales setting. Off: the gateway answers 404 to everything.
	Enabled bool `json:"enabled"`
	// Host is the YOW host setting; when set, other Host headers get 403. May carry a port.
	Host string `json:"host,omitempty"`
	// DeviceHosts are the host names of each device model (device_hosts setting): other Host headers
	// the default site answers when Host is set, sorted.
	DeviceHosts []string `json:"device_hosts,omitempty"`
	// TLSCert and TLSKey are the YOW certificate (PEM, ECDSA P-256) and its key.
	TLSCert string `json:"tls_cert,omitempty"`
	TLSKey  string `json:"tls_key,omitempty"`
	// TrustedProxies (addresses, CIDR ranges, "loopback", "private") and ProxyProtocol are the
	// settings of the main listeners, for scales that sit behind a proxy too.
	TrustedProxies []string `json:"trusted_proxies,omitempty"`
	ProxyProtocol  bool     `json:"proxy_protocol,omitempty"`
	// ObserveUnsupported turns on asynchronous observation of unsupported scale calls. IncludeUnverified
	// additionally accepts calls without a valid active session.
	ObserveUnsupported bool `json:"observe_unsupported,omitempty"`
	IncludeUnverified  bool `json:"include_unverified,omitempty"`
	// WSM02 are the settings of the Withings Sleep mats' site. Absent: off.
	WSM02 matapi.Config `json:"wsm02,omitzero"`
}

// UnsupportedCall is one observed request to a scale path/action this server does not implement.
// Detail is the sanitized JSON of scaleproto.UnsupportedRequest; SessionID is transient, used only
// by the api to verify the scale and never stored or logged.
type UnsupportedCall struct {
	Detail     []byte `json:"detail"`
	SessionID  string `json:"session_id,omitempty"`
	ClientAddr string `json:"client_addr,omitempty"`
}

// UnsupportedCallsReport is a bounded batch sent by the gateway's background observer.
type UnsupportedCallsReport struct {
	Calls []UnsupportedCall `json:"calls"`
}

// Heartbeat is what the gateway reports so that the Admin page lists it.
type Heartbeat struct {
	Version string `json:"version"`
	Addr    string `json:"addr"`
}

// Error is an answer of the api that is not a success: a refused secret or a bad request.
type Error struct{ Status int }

func (e *Error) Error() string { return fmt.Sprintf("the api answered %d", e.Status) }

// ErrUnavailable is returned when the api cannot be reached or fails (5xx); the gateway answers 503.
var ErrUnavailable = errors.New("the api is not available")

// Client calls the gateway's door. It is safe for concurrent use.
type Client struct {
	base   *url.URL
	hc     *http.Client
	secret string
}

// New returns a client for the api at base (http://api:8081). hc may be nil (a plain HTTP client);
// build one with HTTPClient for mutual TLS, or with InProcess for the combined process.
func New(base string, hc *http.Client, secret string) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("backend URL %q: use the form http://host:port", base)
	}
	if hc == nil {
		hc = HTTPClient(nil)
	}
	return &Client{base: u, hc: hc, secret: secret}, nil
}

// HTTPClient is the internal link's client with an optional TLS configuration (mutual TLS).
func HTTPClient(cfg *tls.Config) *http.Client { return apiclient.HTTPClient(cfg) }

// InProcess is a client for a handler in the same process (the api's InternalHandler).
func InProcess(h http.Handler, secret string) *Client {
	c, _ := New("http://backend.internal", &http.Client{Transport: apiclient.InProcess(h)}, secret) // the address is fixed and valid
	return c
}

// Scale passes one scale request to the api.
func (c *Client) Scale(ctx context.Context, in ScaleCallRequest) (ScaleCallResponse, error) {
	var out ScaleCallResponse
	err := c.do(ctx, http.MethodPost, PathScale, in, &out)
	return out, err
}

// Config pulls the gateway's settings.
func (c *Client) Config(ctx context.Context) (GatewayConfig, error) {
	var out GatewayConfig
	err := c.do(ctx, http.MethodGet, PathConfig, nil, &out)
	return out, err
}

// Heartbeat reports that the gateway is alive.
func (c *Client) Heartbeat(ctx context.Context, hb Heartbeat) error {
	return c.do(ctx, http.MethodPost, PathHeartbeat, hb, nil)
}

// ReportUnsupported sends a bounded batch of sanitized unsupported-call observations.
func (c *Client) ReportUnsupported(ctx context.Context, in UnsupportedCallsReport) error {
	return c.do(ctx, http.MethodPost, PathUnsupported, in, nil)
}

// ReportDiagnostics sends a bounded batch of operational events from the gateway. The api assigns
// the yow source itself.
func (c *Client) ReportDiagnostics(ctx context.Context, events []diagnostics.Event) error {
	if events == nil {
		events = []diagnostics.Event{}
	}
	return c.do(ctx, http.MethodPost, PathDiagnostics, events, nil)
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		body = bytes.NewReader(must.Value(json.Marshal(in))) // a DTO of this package always marshals
	}
	req := must.Value(http.NewRequestWithContext(ctx, method, c.base.String()+path, body)) // a fixed method and a checked URL
	req.Header.Set(yowapi.HeaderYow, c.secret)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if id, ok := ctx.Value(idKey{}).(string); ok {
		req.Header.Set(HeaderRequestID, id)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	switch {
	case resp.StatusCode >= 500:
		return fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	case resp.StatusCode == http.StatusNoContent && out == nil:
		return nil
	case resp.StatusCode != http.StatusOK:
		return &Error{Status: resp.StatusCode}
	case out == nil:
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return nil
}

type idKey struct{}

// WithRequestID makes the calls of ctx carry the gateway's request id in HeaderRequestID.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, idKey{}, id)
}
