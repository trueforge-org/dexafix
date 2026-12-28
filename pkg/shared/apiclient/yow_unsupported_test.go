package apiclient

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTheUnsupportedCallsClientUsesTheDocumentedRoutesAndShapes(t *testing.T) {
	var got []string
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+strings.TrimPrefix(r.URL.Path, Prefix))
		bodies = append(bodies, string(b))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/admin/yow/unsupported-calls"):
			io.WriteString(w, `{"observe_calls":true,"observe_unverified":true,"rows":[{"verified":true,"path":"/measure","action":"upload","method":"POST","status":404,"transport":"https","model":"WBS13","firmware":1731,"claimed_model":"WBS06","claimed_firmware":42,"detail":"d","first_seen":10,"last_seen":20,"count":3}]}`)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/settings"):
			io.WriteString(w, `{"message":"saved"}`)
		default:
			io.WriteString(w, `{"message":"cleared"}`)
		}
	}))
	defer srv.Close()
	c, err := New(srv.URL, nil, "current-secret-0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	page, err := c.AdminYOWScaleUnsupportedCalls(ctx)
	wantRow := YOWScaleUnsupportedCall{Verified: true, Path: "/measure", Action: "upload", Method: "POST", Status: 404,
		Transport: "https", Model: "WBS13", Firmware: 1731, ClaimedModel: "WBS06", ClaimedFirmware: 42, Detail: "d",
		FirstSeen: 10, LastSeen: 20, Count: 3}
	if err != nil || !page.ObserveCalls || !page.ObserveUnverified || len(page.Rows) != 1 || page.Rows[0] != wantRow {
		t.Fatalf("%+v %v", page, err)
	}
	res, err := c.AdminSaveYOWScaleUnsupportedCalls(ctx, YOWScaleUnsupportedCallsForm{ObserveCalls: true, ObserveUnverified: true})
	if err != nil || res.Message != "saved" {
		t.Fatal(res, err)
	}
	res, err = c.AdminClearYOWScaleUnsupportedCalls(ctx)
	if err != nil || res.Message != "cleared" {
		t.Fatal(res, err)
	}
	want := []string{
		"GET /admin/yow/unsupported-calls",
		"POST /admin/yow/unsupported-calls/settings",
		"POST /admin/yow/unsupported-calls/clear",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("%v", got)
	}
	if bodies[0] != "" || bodies[2] != "" || bodies[1] != `{"observe_calls":true,"observe_unverified":true}` {
		t.Fatalf("%q", bodies)
	}
}

func TestTheUnsupportedCallsClientReportsErrors(t *testing.T) {
	calls := map[string]func(*Client, context.Context) error{
		"read": func(c *Client, ctx context.Context) error { _, err := c.AdminYOWScaleUnsupportedCalls(ctx); return err },
		"save": func(c *Client, ctx context.Context) error {
			_, err := c.AdminSaveYOWScaleUnsupportedCalls(ctx, YOWScaleUnsupportedCallsForm{})
			return err
		},
		"clear": func(c *Client, ctx context.Context) error {
			_, err := c.AdminClearYOWScaleUnsupportedCalls(ctx)
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			c := clientFor(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", http.StatusInternalServerError) })
			if err := call(c, context.Background()); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("want ErrUnavailable, got %v", err)
			}
		})
	}
}

func TestTheUnsupportedCallsClientReportsANotFoundAndABadAnswer(t *testing.T) {
	c := clientFor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"status":404,"code":"not_found","message":"not found"}`)
	})
	if _, err := c.AdminYOWScaleUnsupportedCalls(context.Background()); !IsCode(err, CodeNotFound) {
		t.Fatalf("want CodeNotFound, got %v", err)
	}

	bad := clientFor(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{this is not json`)) })
	if _, err := bad.AdminYOWScaleUnsupportedCalls(context.Background()); err == nil || !strings.Contains(err.Error(), "backend answer") {
		t.Fatalf("want a 'backend answer' error, got %v", err)
	}
}
