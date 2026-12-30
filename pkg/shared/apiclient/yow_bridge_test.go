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

func TestTheBridgeStatusCarriesTheDeviceHosts(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + strings.TrimPrefix(r.URL.Path, Prefix) + "?" + r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"enabled":true,"origin":"https://yow.example","deviceHosts":{"WBS13":"wbs13.example.com"}}`)
	}))
	defer srv.Close()
	c, err := New(srv.URL, nil, "current-secret-0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	st, err := c.BridgeStatus(context.Background(), 3)
	if err != nil || st.DeviceHosts["WBS13"] != "wbs13.example.com" || !st.Enabled || st.Origin != "https://yow.example" {
		t.Fatalf("%+v %v", st, err)
	}
	if got != "GET /bridge/status?household=3" {
		t.Fatalf("route: %q", got)
	}
	raw, err := json.Marshal(YOWBridgeStatus{})
	if err != nil || strings.Contains(string(raw), "deviceHosts") {
		t.Fatalf("empty status: %s %v", raw, err)
	}
	raw, err = json.Marshal(YOWBridgeStatus{DeviceHosts: map[string]string{"WBS13": "wbs13.example.com"}})
	if err != nil || !strings.Contains(string(raw), `"deviceHosts":{"WBS13":"wbs13.example.com"}`) {
		t.Fatalf("status with hosts: %s %v", raw, err)
	}
}
