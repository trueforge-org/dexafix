// Package bridgegateway is the bridge's side of the gateway process: it adds the bridge's two routes
// to a gateway, passes the exchange to the api and proxies the socket. It decides nothing and imports
// no backend, store or database code.
package bridgegateway

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/gateway"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

// callTimeout bounds the call to the api.
var callTimeout = 30 * time.Second

// Handlers is the bridge protocol on a gateway.
type Handlers struct{ client *bridgeapi.Client }

// NewHandlers returns the handlers that call the api through c.
func NewHandlers(c *bridgeapi.Client) *Handlers { return &Handlers{client: c} }

// Wrap adds the bridge's routes to the options of a gateway, in front of those already there.
func (h *Handlers) Wrap(o gateway.Options) gateway.Options {
	match, handle, upgrade := o.Match, o.Handle, o.Upgrade
	o.Match = func(method, path string) bool {
		if path == bridgeproto.PathExchange {
			return method == http.MethodPost
		}
		if path == bridgeproto.PathSocket {
			return method == http.MethodGet
		}
		return match(method, path)
	}
	o.Handle = func(r *gateway.Request) gateway.Reply {
		switch r.URL.Path {
		case bridgeproto.PathExchange:
			return h.exchange(r)
		case bridgeproto.PathSocket: // a GET that asks for no upgrade
			return reply(http.StatusUpgradeRequired, refusal("a WebSocket upgrade is required"))
		}
		return handle(r)
	}
	o.Upgrade = func(path, clientAddr string) http.Handler {
		if path == bridgeproto.PathSocket {
			return h.client.Socket(clientAddr)
		}
		if upgrade != nil {
			return upgrade(path, clientAddr)
		}
		return nil
	}
	return o
}

func (h *Handlers) exchange(r *gateway.Request) gateway.Reply {
	if len(r.Body) > bridgeproto.MaxExchangeBytes {
		return reply(http.StatusRequestEntityTooLarge, refusal("request too large"))
	}
	ctx, cancel := context.WithTimeout(r.Context(), callTimeout)
	defer cancel()
	status, body, err := h.client.Exchange(ctx, bridgeapi.ExchangeCall{Body: r.Body, ClientAddr: r.ClientAddr})
	if err != nil {
		log.Warn().Err(err).Str("id", r.ID).Msg("the api did not answer a bridge exchange")
		return reply(http.StatusServiceUnavailable, refusal("service unavailable"))
	}
	return reply(status, body)
}

func refusal(msg string) []byte {
	b, _ := json.Marshal(bridgeproto.ErrorResponse{Error: msg}) // a string always marshals
	return b
}

// reply frames an answer of the exchange; the connection closes after it.
func reply(status int, body []byte) gateway.Reply {
	head := "HTTP/1.1 " + strconv.Itoa(status) + " " + http.StatusText(status) + "\r\nContent-Type: application/json\r\n" +
		"Cache-Control: no-store\r\nContent-Length: " + strconv.Itoa(len(body)) + "\r\nConnection: close\r\n\r\n"
	return gateway.Reply{Raw: append([]byte(head), body...), Close: true}
}
