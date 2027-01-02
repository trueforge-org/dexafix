package scaleapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
)

const secret = "0123456789abcdef0123456789abcdef"

func door(t *testing.T) (*Client, *http.Request) {
	t.Helper()
	var last http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		last = *r.Clone(r.Context())
		if r.Header.Get(yowapi.HeaderYow) != secret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case PathScale:
			var in ScaleCallRequest
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &in)
			last.Header.Set("X-Test-Form", string(in.Form))
			_ = json.NewEncoder(w).Encode(ScaleCallResponse{Status: 200, Body: []byte("{\"status\":0}\n"), Model: "WBS13", Close: true})
		case PathConfig:
			_ = json.NewEncoder(w).Encode(GatewayConfig{Enabled: true, Host: "scale.example", DeviceHosts: []string{"wbs13.example.com"}, ProxyProtocol: true, ObserveUnsupported: true, IncludeUnverified: true})
		case PathHeartbeat:
			io.WriteString(w, `{"ok":true}`)
		case PathUnsupported:
			body, _ := io.ReadAll(r.Body)
			last.Header.Set("X-Test-Report", string(body))
			io.WriteString(w, `{"ok":true}`)
		case PathDiagnostics:
			body, _ := io.ReadAll(r.Body)
			last.Header.Set("X-Test-Diagnostics", string(body))
			w.WriteHeader(http.StatusNoContent)
		case "/internal/v1/yow/garbage":
			io.WriteString(w, "not json")
		}
	}))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL+"/", nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	return c, &last
}

func TestTheClientCarriesTheSecretTheRequestIdAndTheExactBody(t *testing.T) {
	c, last := door(t)
	ctx := WithRequestID(context.Background(), "abc123")
	resp, err := c.Scale(ctx, ScaleCallRequest{Path: "/once", Form: []byte("action=get"), ClientAddr: "10.0.0.1", Host: "h", TLS: true})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != 200 || string(resp.Body) != "{\"status\":0}\n" || !resp.Close || resp.Model != "WBS13" {
		t.Fatalf("response %+v", resp)
	}
	if last.Header.Get(HeaderRequestID) != "abc123" || last.Header.Get("X-Test-Form") != "action=get" || last.Method != "POST" {
		t.Fatalf("request %+v", last.Header)
	}
	cfg, err := c.Config(context.Background())
	if err != nil || !cfg.Enabled || cfg.Host != "scale.example" || len(cfg.DeviceHosts) != 1 || cfg.DeviceHosts[0] != "wbs13.example.com" ||
		!cfg.ProxyProtocol || !cfg.ObserveUnsupported || !cfg.IncludeUnverified {
		t.Fatalf("config %+v %v", cfg, err)
	}
	if last.Header.Get(HeaderRequestID) != "" || last.Header.Get("Content-Type") != "" {
		t.Fatalf("a call without a body or an id carries neither: %v", last.Header)
	}
	if err := c.Heartbeat(context.Background(), Heartbeat{Version: "v1", Addr: ":8090"}); err != nil {
		t.Fatal(err)
	}
	report := UnsupportedCallsReport{Calls: []UnsupportedCall{{Detail: []byte(`{"path":"/v2/x"}`), SessionID: "s", ClientAddr: "10.0.0.2"}}}
	if err := c.ReportUnsupported(context.Background(), report); err != nil {
		t.Fatal(err)
	}
	if last.URL.Path != PathUnsupported || !strings.Contains(last.Header.Get("X-Test-Report"), `"session_id":"s"`) || last.Header.Get(yowapi.HeaderYow) != secret {
		t.Fatalf("report request %+v %s", last.URL, last.Header.Get("X-Test-Report"))
	}
}

func TestAWrongSecretIsAnErrorWithTheStatus(t *testing.T) {
	c, _ := door(t)
	c.secret = "wrong"
	_, err := c.Scale(context.Background(), ScaleCallRequest{})
	var e *Error
	if !errors.As(err, &e) || e.Status != 401 || !strings.Contains(err.Error(), "401") || errors.Is(err, ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}

func TestAnUnreachableOrFailingApiIsUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case PathScale:
			w.WriteHeader(502)
		case PathConfig:
			io.WriteString(w, "not json")
		default:
			w.Header().Set("Content-Length", "10")
			io.WriteString(w, "short") // the connection ends before the length
		}
	}))
	c, _ := New(srv.URL, srv.Client(), secret)
	ctx := context.Background()
	if _, err := c.Scale(ctx, ScaleCallRequest{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("5xx: %v", err)
	}
	if _, err := c.Config(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("garbage: %v", err)
	}
	if err := c.Heartbeat(ctx, Heartbeat{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("cut short: %v", err)
	}
	srv.Close()
	if _, err := c.Config(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("closed: %v", err)
	}
}

func TestNewChecksTheAddress(t *testing.T) {
	for _, bad := range []string{"", "api:8081", "ftp://api", "http://", "http://%zz"} {
		if _, err := New(bad, nil, secret); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestTheInProcessClientRunsAgainstAHandler(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(yowapi.HeaderYow) != secret || r.URL.Path != PathConfig {
			w.WriteHeader(401)
			return
		}
		io.WriteString(w, `{"enabled":true}`)
	})
	cfg, err := InProcess(h, secret).Config(context.Background())
	if err != nil || !cfg.Enabled {
		t.Fatalf("%+v %v", cfg, err)
	}
}

func TestReportDiagnosticsSendsTheBatchAndAcceptsAnEmptyNoContentAnswer(t *testing.T) {
	c, last := door(t)
	ev := diagnostics.Event{ID: strings.Repeat("a", 32), At: time.Date(2026, 7, 26, 12, 0, 0, 0, time.UTC), Code: diagnostics.CodeStarted}
	if err := c.ReportDiagnostics(context.Background(), []diagnostics.Event{ev}); err != nil {
		t.Fatalf("report: %v", err)
	}
	if last.Method != http.MethodPost || last.URL.Path != PathDiagnostics || last.Header.Get(yowapi.HeaderYow) != secret ||
		last.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("request = %s %s headers %v", last.Method, last.URL.Path, last.Header)
	}
	var got []diagnostics.Event
	if err := json.Unmarshal([]byte(last.Header.Get("X-Test-Diagnostics")), &got); err != nil || len(got) != 1 || got[0] != ev {
		t.Fatalf("events = %s (%v)", last.Header.Get("X-Test-Diagnostics"), err)
	}
	if err := c.ReportDiagnostics(context.Background(), nil); err != nil {
		t.Fatalf("empty report: %v", err)
	}
	if got := last.Header.Get("X-Test-Diagnostics"); got != "[]" {
		t.Fatalf("empty body = %q", got)
	}
	c.secret = "wrong"
	err := c.ReportDiagnostics(context.Background(), nil)
	var e *Error
	if !errors.As(err, &e) || e.Status != 401 {
		t.Fatalf("wrong secret: %v", err)
	}
}
