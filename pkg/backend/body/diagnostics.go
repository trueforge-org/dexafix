package bodybackend

import (
	"net/http"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
)

// RecordDiagnostic records a fixed operational event in this process's bounded buffer.
func (s *Service) RecordDiagnostic(code diagnostics.Code) bool {
	return s.RecordDiagnosticAt(time.Now(), code, 0)
}

// RecordDiagnosticAt records an event at an explicit time, for callers that measured a duration.
func (s *Service) RecordDiagnosticAt(at time.Time, code diagnostics.Code, duration time.Duration) bool {
	return s.diag.Record(at, code, duration)
}

// DiagnosticsSnapshot returns this process's recent events, newest first.
func (s *Service) DiagnosticsSnapshot() []diagnostics.Event {
	return s.diag.Snapshot()
}

// diagnosticsHandler serves the passive read-only snapshot. The main backend pulls it; the body
// service makes no call back and keeps the snapshot as telemetry, not application state.
func (s *Service) diagnosticsHandler(w http.ResponseWriter, r *http.Request, _ bodyapi.Claims) {
	writeJSON(w, http.StatusOK, bodyapi.DiagnosticsSnapshot{Events: orEmpty(s.diag.Snapshot())})
}
