package apiclient

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTheScaleCallsUseTheDocumentedRoutes(t *testing.T) {
	var got []string
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+strings.TrimPrefix(r.URL.Path, Prefix))
		bodies = append(bodies, string(b))
		switch {
		case r.Method == "GET":
			io.WriteString(w, `[{"id":3,"mac":"AABBCCDDEEFF","slots":[]}]`)
		case strings.HasSuffix(r.URL.Path, "/enroll"), strings.HasSuffix(r.URL.Path, "/slots"):
			io.WriteString(w, `{"scale":{"id":3},"message":"ok"}`)
		default:
			io.WriteString(w, `{"message":"ok"}`)
		}
	}))
	defer srv.Close()
	c, err := New(srv.URL, nil, "current-secret-0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if l, err := c.AdminYOWScales(ctx); err != nil || len(l) != 1 || l[0].ID != 3 {
		t.Fatal(l, err)
	}
	if r, err := c.AdminYOWEnroll(ctx, YOWEnrollForm{Device: json.RawMessage(`{"a":1}`), Label: "x", Current: "pw"}); err != nil || r.Scale == nil || r.Scale.ID != 3 {
		t.Fatal(r, err)
	}
	if r, err := c.AdminYOWSaveScale(ctx, 3, YOWScaleForm{Label: "x", Enabled: true}); err != nil || r.Message != "ok" {
		t.Fatal(r, err)
	}
	if r, err := c.AdminYOWDeleteScale(ctx, 3, YOWDeleteForm{Current: "pw"}); err != nil || r.Message != "ok" {
		t.Fatal(r, err)
	}
	if r, err := c.AdminYOWSaveSlots(ctx, 3, []YOWSlot{{Username: "ana", ShortName: "A"}}); err != nil || r.Scale == nil {
		t.Fatal(r, err)
	}
	if r, err := c.AdminYOWCapture(ctx, 3); err != nil || r.Message != "ok" {
		t.Fatal(r, err)
	}
	want := []string{"GET /admin/yow/scales", "POST /admin/yow/scales/enroll", "POST /admin/yow/scales/3", "DELETE /admin/yow/scales/3", "POST /admin/yow/scales/3/slots", "POST /admin/yow/scales/3/capture"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("%v", got)
	}
	if !strings.Contains(bodies[1], `"device":{"a":1}`) || !strings.Contains(bodies[3], `"current":"pw"`) || !strings.HasPrefix(bodies[4], `[{`) {
		t.Fatalf("%q", bodies)
	}
}

func TestTheScaleCallsReportAFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", http.StatusInternalServerError) }))
	defer srv.Close()
	c, _ := New(srv.URL, nil, "current-secret-0123456789abcdef")
	if _, err := c.AdminYOWScales(context.Background()); err == nil {
		t.Fatal("a failure was not reported")
	}
}
