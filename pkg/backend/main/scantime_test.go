package mainbackend

import (
	"github.com/trueforge-org/dexafix/pkg/workers/builtin"
	"net/url"
	"strings"
	"testing"
)

func TestAScanKeepsTheTimeItWasTakenAt(t *testing.T) {
	ts, c, _ := newServerAndStore(t, builtin.Options{})
	signup(t, ts, c, "alice")
	r := post(t, c, ts.URL+"/u/1/dexa", url.Values{"measured_at": {"2026-03-02"}, "taken_at": {"08:15"}, "weight_kg": {"80"}})
	if r.StatusCode != 303 {
		t.Fatalf("scan with a time: %d", r.StatusCode)
	}
	if code, b := body(t, c, ts.URL+"/u/1/dexa"); code != 200 || !strings.Contains(b, "2026-03-02 08:15") {
		t.Fatalf("the time is not on the page: %d", code)
	}
	if r := post(t, c, ts.URL+"/u/1/dexa", url.Values{"measured_at": {"2026-03-03"}, "taken_at": {"late"}, "weight_kg": {"80"}}); r.StatusCode != 422 {
		t.Fatalf("a time that is not a time: %d, want 422", r.StatusCode)
	}
}

func TestTheScanTimeOfThePublicAPIMustAgreeWithItsDate(t *testing.T) {
	r := newJobRig(t)
	status := func(payload string) int {
		s, _, _ := r.call("POST", "/dexa-scans", payload)
		return s
	}
	if s := status(`{"taken_at":"2026-03-01T08:00:00Z","weight_kg":80}`); s != 201 {
		t.Errorf("a time alone: %d, want 201", s)
	}
	if s := status(`{"measured_at":"2026-03-01T00:00:00Z","taken_at":"2026-03-01T08:00:00Z","weight_kg":80}`); s != 201 {
		t.Errorf("a time on its date: %d, want 201", s)
	}
	if s := status(`{"measured_at":"2026-03-01T00:00:00Z","taken_at":"2026-03-02T08:00:00Z","weight_kg":80}`); s != 400 {
		t.Errorf("a time on another day: %d, want 400", s)
	}
	if s := status(`{"measured_at":"2026-03-01T00:00:00Z","taken_at":"1800-01-01T08:00:00Z","weight_kg":80}`); s != 400 {
		t.Errorf("a time before 1900: %d, want 400", s)
	}
}
