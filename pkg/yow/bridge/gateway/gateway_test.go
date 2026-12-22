package bridgegateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/gateway"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

func request(method, path string, body []byte) *gateway.Request {
	return &gateway.Request{Request: httptest.NewRequest(method, path, nil), Body: body}
}

func TestTheBridgeRoutesAreAddedToThoseOfTheGateway(t *testing.T) {
	api := httptest.NewServer(http.NotFoundHandler())
	c, err := bridgeapi.New(api.URL, nil, "s")
	if err != nil {
		t.Fatal(err)
	}
	api.Close()
	other := http.NotFoundHandler()
	o := NewHandlers(c).Wrap(gateway.Options{
		Match:   func(_, path string) bool { return path == "/other" },
		Handle:  func(*gateway.Request) gateway.Reply { return gateway.Reply{Raw: []byte("other")} },
		Upgrade: func(string, string) http.Handler { return other },
	})
	if !o.Match("POST", bridgeproto.PathExchange) || o.Match("GET", bridgeproto.PathExchange) || !o.Match("GET", bridgeproto.PathSocket) ||
		o.Match("POST", bridgeproto.PathSocket) || !o.Match("POST", "/other") {
		t.Error("match")
	}
	answer := func(method, path string, body []byte) string {
		return string(o.Handle(request(method, path, body)).Raw)
	}
	if got := answer("POST", "/other", nil); got != "other" {
		t.Error(got)
	}
	if got := answer("GET", bridgeproto.PathSocket, nil); !strings.HasPrefix(got, "HTTP/1.1 426 ") {
		t.Error(got)
	}
	if got := answer("POST", bridgeproto.PathExchange, make([]byte, bridgeproto.MaxExchangeBytes+1)); !strings.HasPrefix(got, "HTTP/1.1 413 ") {
		t.Error(got)
	}
	if got := answer("POST", bridgeproto.PathExchange, []byte("{}")); !strings.HasPrefix(got, "HTTP/1.1 503 ") || !strings.Contains(got, `{"error":"service unavailable"}`) {
		t.Error(got)
	}
	if o.Upgrade(bridgeproto.PathSocket, "1.2.3.4") == nil || o.Upgrade("/other", "") == nil {
		t.Error("upgrade")
	}
	bare := NewHandlers(c).Wrap(gateway.Options{Match: func(string, string) bool { return false }})
	if bare.Upgrade("/other", "") != nil {
		t.Error("a handler for nothing")
	}
}
