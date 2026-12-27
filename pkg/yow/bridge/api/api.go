// Package bridgeapi is the contract between the YOW gateway (serve yow) and the api process for the
// bridge: the paths under yowapi.Prefix, the DTO of an exchange, and a client. The gateway decides
// nothing: it passes the exchange on and proxies the bridge's socket.
//
// Routes (the api answers them behind the yow secret only):
//
//	POST /internal/v1/yow/bridge/exchange  ExchangeCall -> the reply for the bridge, with its status
//	GET  /internal/v1/yow/bridge/socket    upgrade, with HeaderBridge and bridgeproto.HeaderRun
package bridgeapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/shared/socketproxy"
	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

// The endpoints of the gateway's door.
const (
	PathExchange = yowapi.Prefix + "/bridge/exchange"
	PathSocket   = yowapi.Prefix + "/bridge/socket"
)

// HeaderBridge carries the bridge's Authorization header: the internal API ignores Authorization.
const HeaderBridge = "X-Dexafix-Yow-Bridge"

// ExchangeCall is one exchange, as the gateway saw it.
type ExchangeCall struct {
	Body       []byte `json:"body"` // the request body as the bridge sent it
	ClientAddr string `json:"client_addr"`
}

// ErrUnavailable is returned when the api cannot be reached or fails.
var ErrUnavailable = errors.New("the api is not available")

// Client calls the bridge's part of the gateway's door.
type Client struct {
	base   *url.URL
	hc     *http.Client
	direct http.Handler
	secret string
}

// New returns a client for the api at base. hc may be nil (plain HTTP).
func New(base string, hc *http.Client, secret string) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("backend URL %q: use the form http://host:port", base)
	}
	if hc == nil {
		hc = apiclient.HTTPClient(nil)
	}
	return &Client{base: u, hc: hc, secret: secret}, nil
}

// InProcess is a client for the api's InternalHandler in the same process.
func InProcess(h http.Handler, secret string) *Client {
	c, _ := New("http://backend.internal", &http.Client{Transport: apiclient.InProcess(h)}, secret) // the address is fixed and valid
	c.direct = h
	return c
}

// Exchange passes an exchange on and returns the status and body for the bridge.
func (c *Client) Exchange(ctx context.Context, in ExchangeCall) (int, []byte, error) {
	body := must.Value(json.Marshal(in)) // bytes and a string always marshal
	req := must.Value(http.NewRequestWithContext(ctx, http.MethodPost, c.base.String()+PathExchange, bytes.NewReader(body)))
	req.Header.Set(yowapi.HeaderYow, c.secret)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, bridgeproto.MaxExchangeBytes))
	if err != nil || resp.StatusCode >= 500 {
		return 0, nil, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
	return resp.StatusCode, data, nil
}

// Socket returns the handler that proxies the bridge's socket. The request's RemoteAddr must hold
// the bridge's address, after the trusted proxies were settled.
func (c *Client) Socket(clientAddr string) http.Handler {
	return socketproxy.Handler(socketproxy.Options{
		Base: c.base, Path: PathSocket, Transport: c.hc.Transport, Direct: c.direct,
		Prepare: func(in, out *http.Request) {
			out.Header.Set(yowapi.HeaderYow, c.secret)
			out.Header.Set(HeaderBridge, in.Header.Get("Authorization"))
			out.Header.Set(bridgeproto.HeaderRun, in.Header.Get(bridgeproto.HeaderRun))
			out.Header.Set(apiclient.HeaderClientIP, clientAddr)
		},
	})
}
