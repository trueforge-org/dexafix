package bodybackend

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
)

func TestDiagnosticsSnapshotIsRecordedAndGuardedByItsOwnScope(t *testing.T) {
	r := newRig(t)
	if snap, err := r.client.Diagnostics(context.Background()); err != nil || len(snap.Events) != 0 {
		t.Fatalf("fresh snapshot = %+v, err %v", snap, err)
	}
	if r.svc.RecordDiagnostic("raw error text") || r.svc.RecordDiagnosticAt(time.Now(), diagnostics.CodeStarted, time.Millisecond) {
		t.Fatal("invalid events were accepted")
	}
	at := time.Now().Add(-time.Minute).UTC()
	if !r.svc.RecordDiagnosticAt(at, diagnostics.CodeStarted, 0) || !r.svc.RecordDiagnostic(diagnostics.CodeReady) {
		t.Fatal("valid events were refused")
	}
	if snap := r.svc.DiagnosticsSnapshot(); len(snap) != 2 || snap[0].Code != diagnostics.CodeReady || snap[1].Code != diagnostics.CodeStarted {
		t.Fatalf("snapshot = %+v", snap)
	}
	snap, err := r.client.Diagnostics(context.Background())
	if err != nil || len(snap.Events) != 2 || snap.Events[0].Code != diagnostics.CodeReady || !snap.Events[1].At.Equal(at) {
		t.Fatalf("client snapshot = %+v, err %v", snap, err)
	}

	good := map[string]string{bodyapi.HeaderSecret: testSecret, bodyapi.HeaderToken: r.token(0, bodyapi.ScopeDiagnostics)}
	if resp := r.do(t, http.MethodGet, "/diagnostics", good, ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("control: %d", resp.StatusCode)
	}
	for name, tc := range map[string]struct {
		header map[string]string
		want   int
	}{
		"no headers":                      {map[string]string{}, http.StatusUnauthorized},
		"wrong secret":                    {map[string]string{bodyapi.HeaderSecret: "nope", bodyapi.HeaderToken: good[bodyapi.HeaderToken]}, http.StatusUnauthorized},
		"no token":                        {map[string]string{bodyapi.HeaderSecret: testSecret}, http.StatusUnauthorized},
		"a ranked read token":             {map[string]string{bodyapi.HeaderSecret: testSecret, bodyapi.HeaderToken: r.token(0, bodyapi.ScopeRead)}, http.StatusForbidden},
		"a ranked admin token":            {map[string]string{bodyapi.HeaderSecret: testSecret, bodyapi.HeaderToken: r.token(0, bodyapi.ScopeAdmin)}, http.StatusForbidden},
		"a token for a user":              {map[string]string{bodyapi.HeaderSecret: testSecret, bodyapi.HeaderToken: r.token(r.users[0].ID, bodyapi.ScopeDiagnostics)}, http.StatusForbidden},
		"a diagnostics token with device": {map[string]string{bodyapi.HeaderSecret: testSecret, bodyapi.HeaderToken: r.devToken(0, bodyapi.ScopeDiagnostics, "device:1")}, http.StatusUnauthorized},
	} {
		if resp := r.do(t, http.MethodGet, "/diagnostics", tc.header, ""); resp.StatusCode != tc.want {
			t.Errorf("%s: status %d, want %d", name, resp.StatusCode, tc.want)
		}
	}
}
