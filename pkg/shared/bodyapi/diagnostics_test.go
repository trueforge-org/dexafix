package bodyapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
)

func TestDiagnosticsScopeIsNonRankedAndCarriesNoDevice(t *testing.T) {
	for _, tc := range []struct {
		have, need Scope
		ok         bool
	}{
		{ScopeDiagnostics, ScopeDiagnostics, true},
		{ScopeDiagnostics, ScopeRead, false}, {ScopeDiagnostics, ScopeWrite, false}, {ScopeDiagnostics, ScopeAdmin, false},
		{ScopeRead, ScopeDiagnostics, false}, {ScopeWrite, ScopeDiagnostics, false}, {ScopeAdmin, ScopeDiagnostics, false},
		{ScopeDiagnostics, ScopeDeviceMove, false}, {ScopeDeviceMove, ScopeDiagnostics, false},
	} {
		if got := tc.have.Allows(tc.need); got != tc.ok {
			t.Errorf("%q allows %q = %v, want %v", tc.have, tc.need, got, tc.ok)
		}
	}
	s, pub := newPair(t)
	now := time.Now()
	c, err := NewVerifier(pub).Verify(must.Value(s.Sign(0, ScopeDiagnostics, "", nil, now)), now)
	if err != nil || c.Scope != ScopeDiagnostics || c.Subject != 0 || c.Device != "" {
		t.Fatalf("diagnostics token: %+v %v", c, err)
	}
	if _, err := NewVerifier(pub).Verify(must.Value(s.Sign(0, ScopeDiagnostics, "device:1", nil, now)), now); err == nil {
		t.Error("a diagnostics token with a device was accepted")
	}
}

func TestDiagnosticsClientReadsTheSnapshotWithASubjectZeroToken(t *testing.T) {
	s, pub := newPair(t)
	now := time.Date(2026, 7, 26, 12, 0, 0, 0, time.UTC)
	ev := diagnostics.Event{ID: strings.Repeat("a", 32), At: now, Code: diagnostics.CodeStarted}
	var token string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != Prefix+"/diagnostics" || r.Header.Get(HeaderSecret) != "secret" {
			t.Errorf("request = %s %s headers %v", r.Method, r.URL.Path, r.Header)
		}
		token = r.Header.Get(HeaderToken)
		_ = json.NewEncoder(w).Encode(DiagnosticsSnapshot{Events: []diagnostics.Event{ev}})
	}))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL, nil, "secret", s)
	if err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return now }
	snap, err := c.Diagnostics(context.Background())
	if err != nil || len(snap.Events) != 1 || snap.Events[0] != ev {
		t.Fatalf("snapshot = %+v, err %v", snap, err)
	}
	claims, err := NewVerifier(pub).Verify(token, now)
	if err != nil || claims.Scope != ScopeDiagnostics || claims.Subject != 0 {
		t.Fatalf("claims = %+v, err %v", claims, err)
	}
}

func TestDiagnosticsClientReportsRefusalsAndAFailingService(t *testing.T) {
	s, _ := newPair(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"code":"forbidden","message":"forbidden"}`))
	}))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL, nil, "secret", s)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Diagnostics(context.Background())
	var be *Error
	if !errors.As(err, &be) || be.Status != 403 || be.Code != CodeForbidden {
		t.Fatalf("got %v", err)
	}
	cut := newClientFor(t, func(w http.ResponseWriter, r *http.Request) {
		conn, _, _ := w.(http.Hijacker).Hijack()
		conn.Close()
	})
	if _, err := cut.Diagnostics(context.Background()); !errors.As(err, &be) || be.Code != CodeUnavailable {
		t.Fatalf("cut connection: %v", err)
	}
}
