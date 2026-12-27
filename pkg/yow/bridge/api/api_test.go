package bridgeapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
)

func TestExchangePassesTheReplyOnAndFailsWhenTheApiDoes(t *testing.T) {
	status := 401
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(yowapi.HeaderYow) != "s" || r.URL.Path != PathExchange {
			t.Error(r.URL.Path)
		}
		w.WriteHeader(status)
		w.Write([]byte("{}"))
	}))
	c, err := New(api.URL, nil, "s")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if code, body, err := c.Exchange(ctx, ExchangeCall{}); code != 401 || string(body) != "{}" || err != nil {
		t.Fatal(code, string(body), err)
	}
	status = 500
	if _, _, err := c.Exchange(ctx, ExchangeCall{}); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	api.Close()
	if _, _, err := c.Exchange(ctx, ExchangeCall{}); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := New("api:1", nil, "s"); err == nil {
		t.Fatal("accepted")
	}
}
