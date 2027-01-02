package frontend

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
)

func frontendDiagnosticCodes(b *diagnostics.Buffer) []diagnostics.Code {
	events := b.Snapshot()
	out := make([]diagnostics.Code, len(events))
	for i, e := range events {
		out[i] = e.Code
	}
	return out
}

func TestFrontendRecordsListenerLifecycleOnce(t *testing.T) {
	f := bareFrontend(t)
	b := diagnostics.NewBuffer()
	f.SetDiagnostics(b)
	h := f.Handler()
	f.StartListeners(h)
	f.StartListeners(h)
	if got := frontendDiagnosticCodes(b); !slices.Equal(got, []diagnostics.Code{diagnostics.CodeStarted}) {
		t.Fatalf("events after starting listeners: %v", got)
	}
	for _, e := range b.Snapshot() {
		if !e.ValidFor(diagnostics.ServiceWeb) {
			t.Errorf("invalid web event: %+v", e)
		}
	}

	f.Close()
	f.Close()
	want := []diagnostics.Code{diagnostics.CodeStopped, diagnostics.CodeStarted}
	if got := frontendDiagnosticCodes(b); !slices.Equal(got, want) {
		t.Fatalf("events after close: %v, want %v", got, want)
	}
}

func TestFrontendDiagnosticsAreSafeWithoutABuffer(t *testing.T) {
	f := bareFrontend(t)
	f.SetDiagnostics(nil)
	h := f.Handler()
	f.StartListeners(h)
	f.record(diagnostics.CodeStarted)
	f.Close()

	g := bareFrontend(t)
	b := diagnostics.NewBuffer()
	g.SetDiagnostics(b)
	g.Close()
	if got := frontendDiagnosticCodes(b); len(got) != 0 {
		t.Fatalf("closing a frontend whose listeners never started recorded %v", got)
	}
}

func TestFrontendRecordsBackendTransitionsOnceWithoutPerRequestNoise(t *testing.T) {
	fs := newFaultStack(t)
	b := diagnostics.NewBuffer()
	fs.f.SetDiagnostics(b)

	for range 3 {
		if res := fs.get("/u/1/settings"); res.code != http.StatusOK {
			t.Fatalf("healthy page: %d %s", res.code, res.body)
		}
	}
	if got := frontendDiagnosticCodes(b); len(got) != 0 {
		t.Fatalf("healthy requests recorded %v", got)
	}

	fs.fail(serverError, "GET", "/session")
	for range 3 {
		if res := fs.get("/u/1/settings"); res.code != http.StatusServiceUnavailable {
			t.Fatalf("unavailable page: %d %s", res.code, res.body)
		}
	}
	if got := frontendDiagnosticCodes(b); !slices.Equal(got, []diagnostics.Code{diagnostics.CodeDependencyUnavailable}) {
		t.Fatalf("events while the backend is unavailable: %v", got)
	}

	fs.heal()
	for range 3 {
		if res := fs.get("/u/1/settings"); res.code != http.StatusOK {
			t.Fatalf("recovered page: %d %s", res.code, res.body)
		}
	}
	want := []diagnostics.Code{diagnostics.CodeDependencyRecovered, diagnostics.CodeDependencyUnavailable}
	if got := frontendDiagnosticCodes(b); !slices.Equal(got, want) {
		t.Fatalf("events after recovery: %v, want %v", got, want)
	}
	for _, e := range b.Snapshot() {
		if !e.ValidFor(diagnostics.ServiceWeb) {
			t.Errorf("invalid web event: %+v", e)
		}
	}
}

func TestFrontendConfigRefreshRecordsBackendAvailabilityTransitions(t *testing.T) {
	fs := newAnonymousStack(t)
	b := diagnostics.NewBuffer()
	fs.f.SetDiagnostics(b)
	ctx := context.Background()

	for range 2 {
		if err := fs.f.RefreshConfig(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if got := frontendDiagnosticCodes(b); len(got) != 0 {
		t.Fatalf("healthy refreshes recorded %v", got)
	}

	fs.fail(serverError, "GET", "/frontend-config")
	for range 2 {
		if err := fs.f.RefreshConfig(ctx); err == nil {
			t.Fatal("a failing backend was not reported")
		}
	}
	if got := frontendDiagnosticCodes(b); !slices.Equal(got, []diagnostics.Code{diagnostics.CodeDependencyUnavailable}) {
		t.Fatalf("events while unavailable: %v", got)
	}

	fs.heal()
	for range 2 {
		if err := fs.f.RefreshConfig(ctx); err != nil {
			t.Fatal(err)
		}
	}
	want := []diagnostics.Code{diagnostics.CodeDependencyRecovered, diagnostics.CodeDependencyUnavailable}
	if got := frontendDiagnosticCodes(b); !slices.Equal(got, want) {
		t.Fatalf("events after recovery: %v, want %v", got, want)
	}

	fs.fail(answering(http.StatusUnauthorized, `{"code":"unauthorized","message":"no"}`), "GET", "/frontend-config")
	if err := fs.f.RefreshConfig(ctx); err == nil {
		t.Fatal("a refused refresh was not reported")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := fs.f.RefreshConfig(canceled); err == nil {
		t.Fatal("a cancelled refresh was not reported")
	}
	if got := frontendDiagnosticCodes(b); !slices.Equal(got, want) {
		t.Fatalf("a refusal or cancellation changed the state: %v", got)
	}
}

func TestFrontendRecordsAnUnavailablePageCallOnce(t *testing.T) {
	fs := newFaultStack(t)
	b := diagnostics.NewBuffer()
	fs.f.SetDiagnostics(b)

	fs.fail(answering(http.StatusBadRequest, `{"code":"invalid","message":"bad settings"}`), "GET", "/users/1/pages/settings")
	if res := fs.get("/u/1/settings"); res.code != http.StatusBadRequest {
		t.Fatalf("refused page: %d %s", res.code, res.body)
	}
	if got := frontendDiagnosticCodes(b); len(got) != 0 {
		t.Fatalf("a refusal was recorded as an outage: %v", got)
	}

	fs.fail(serverError, "GET", "/users/1/pages/settings")
	if res := fs.get("/u/1/settings"); res.code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable page: %d %s", res.code, res.body)
	}
	if got := frontendDiagnosticCodes(b); !slices.Equal(got, []diagnostics.Code{diagnostics.CodeDependencyUnavailable}) {
		t.Fatalf("events while unavailable: %v", got)
	}

	fs.heal()
	for range 2 {
		if res := fs.get("/u/1/settings"); res.code != http.StatusOK {
			t.Fatalf("recovered page: %d %s", res.code, res.body)
		}
	}
	want := []diagnostics.Code{diagnostics.CodeDependencyRecovered, diagnostics.CodeDependencyUnavailable}
	if got := frontendDiagnosticCodes(b); !slices.Equal(got, want) {
		t.Fatalf("events after recovery: %v, want %v", got, want)
	}
}

func TestFrontendRecordsRecoveryWhenTheBackendRefusesTheSession(t *testing.T) {
	fs := newFaultStack(t)
	b := diagnostics.NewBuffer()
	fs.f.SetDiagnostics(b)

	fs.fail(serverError, "GET", "/session")
	if res := fs.get("/u/1/settings"); res.code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable page: %d %s", res.code, res.body)
	}
	fs.fail(answering(http.StatusForbidden, `{"code":"forbidden","message":"no"}`), "GET", "/session")
	for range 2 {
		if res := fs.get("/u/1/settings"); res.code != http.StatusServiceUnavailable {
			t.Fatalf("refused session: %d %s", res.code, res.body)
		}
	}
	want := []diagnostics.Code{diagnostics.CodeDependencyRecovered, diagnostics.CodeDependencyUnavailable}
	if got := frontendDiagnosticCodes(b); !slices.Equal(got, want) {
		t.Fatalf("events after the backend answered: %v, want %v", got, want)
	}
}
