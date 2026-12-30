package apiclient

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTheOverlayCalls(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+strings.TrimPrefix(r.URL.Path, Prefix)+" "+string(body))
		switch {
		case r.Method == http.MethodGet:
			io.WriteString(w, `{"contents":[],"plans":[{"id":"p","version":1,"adapter":"a","recipe":{"model":"M","stockVersion":1,"id":"r","outputSha256":"x"},"compatible":[]}],"stale":[]}`)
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
	if page, err := c.AdminOverlays(ctx); err != nil || len(page.Plans) != 1 || page.Plans[0].ID != "p" {
		t.Fatal(page, err)
	}
	data := []byte("certificate")
	if res, err := c.AdminUploadOverlayContent(ctx, data); err != nil || res.Message != "ok" {
		t.Fatal(res, err)
	}
	if res, err := c.AdminDeleteOverlayContent(ctx, "abc"); err != nil || res.Message != "ok" {
		t.Fatal(res, err)
	}
	if res, err := c.AdminBindOverlay(ctx, "p", "abc"); err != nil || res.Message != "ok" {
		t.Fatal(res, err)
	}
	if res, err := c.AdminUnbindOverlay(ctx, "p"); err != nil || res.Message != "ok" {
		t.Fatal(res, err)
	}
	want := []string{
		"GET /admin/overlays ",
		`POST /admin/overlays/content {"data":"` + base64.StdEncoding.EncodeToString(data) + `"}`,
		"DELETE /admin/overlays/content/abc ",
		`POST /admin/overlays/plans/p/bind {"contentSha256":"abc"}`,
		"DELETE /admin/overlays/plans/p/bind ",
	}
	for i, w := range want {
		if strings.TrimSpace(got[i]) != strings.TrimSpace(w) {
			t.Errorf("%q, want %q", got[i], w)
		}
	}
}
