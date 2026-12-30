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

func TestTheDeviceHostsClientUsesTheDocumentedRouteAndShape(t *testing.T) {
	var got, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got, body = r.Method+" "+strings.TrimPrefix(r.URL.Path, Prefix), string(b)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"message":"saved"}`)
	}))
	defer srv.Close()
	c, err := New(srv.URL, nil, "current-secret-0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.AdminSaveDeviceHosts(context.Background(), DeviceHostsForm{Hosts: []DeviceHost{{Model: "WBS13", Host: "wbs13.example.com"}}})
	if err != nil || res.Message != "saved" || got != "POST /admin/yow/device-hosts" ||
		body != `{"Hosts":[{"Model":"WBS13","Host":"wbs13.example.com","InDefaultCert":false}]}` {
		t.Fatalf("%q %q %+v %v", got, body, res, err)
	}
}

func TestTheDeviceHostsClientReportsErrors(t *testing.T) {
	c := clientFor(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", http.StatusInternalServerError) })
	if _, err := c.AdminSaveDeviceHosts(context.Background(), DeviceHostsForm{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
}
