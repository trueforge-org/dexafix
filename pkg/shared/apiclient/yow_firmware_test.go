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

func TestTheFirmwareStoreCalls(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+strings.TrimPrefix(r.URL.Path, Prefix)+" "+string(body))
		switch {
		case strings.HasSuffix(r.URL.Path, "/missing"):
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"status":404,"code":"not_found","message":"not found"}`)
		case strings.HasSuffix(r.URL.Path, "/abc") && r.Method == http.MethodGet:
			io.WriteString(w, "bytes")
		case strings.HasSuffix(r.URL.Path, "/fetch"):
			io.WriteString(w, `{"message":"ok","jobId":"j1"}`)
		case r.Method == http.MethodDelete:
			io.WriteString(w, `{"message":"gone"}`)
		default:
			io.WriteString(w, `{"store":true,"days":7}`)
		}
	}))
	defer srv.Close()
	c, err := New(srv.URL, nil, "current-secret-0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if v, err := c.AdminYOWFirmware(ctx); err != nil || !v.Store || v.Days != 7 {
		t.Fatal(v, err)
	}
	resp, err := c.AdminYOWFirmwareDownload(ctx, "abc")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(data) != "bytes" {
		t.Fatal(string(data))
	}
	if _, err := c.AdminYOWFirmwareDownload(ctx, "missing"); !IsCode(err, CodeNotFound) {
		t.Fatal(err)
	}
	if v, err := c.AdminYOWFirmwareFetch(ctx, YOWFirmwareFetch{Current: "pw", Mode: "pinned", Model: "WBS13"}); err != nil || v.JobID != "j1" {
		t.Fatal(v, err)
	}
	if v, err := c.AdminYOWFirmwareDelete(ctx, "abc", YOWFirmwareDelete{Current: "pw"}); err != nil || v.Message != "gone" {
		t.Fatal(v, err)
	}
	want := []string{"GET /admin/yow/firmware ", "GET /admin/yow/firmware/abc ", "GET /admin/yow/firmware/missing ",
		`POST /admin/yow/firmware/fetch {"current":"pw","mode":"pinned","model":"WBS13"}`, `DELETE /admin/yow/firmware/abc {"current":"pw"}`}
	for i, w := range want {
		if strings.TrimSpace(got[i]) != strings.TrimSpace(w) {
			t.Errorf("%q, want %q", got[i], w)
		}
	}
	srv.Close()
	if _, err := c.AdminYOWFirmwareDownload(ctx, "abc"); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}
