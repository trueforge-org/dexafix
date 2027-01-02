package mainbackend

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
)

// Operational diagnostics are recent, bounded, fixed-code events kept in the main store so that
// every API replica shows the same Admin logs page. Producers send small batches over their
// existing authenticated internal links; the receiver derives the source from the door it came
// through (and, for a worker, from the provider its secret opens or names when the secret opens
// that one), never from the payload.

const (
	diagnosticsMaxBody = 64 << 10
	// bodyDiagnosticsTimeout bounds the best-effort pull of the body service's snapshot before the
	// admin logs page lists the other sources.
	bodyDiagnosticsTimeout = 2 * time.Second
)

// RecordDiagnostic records a fixed operational event in this process's bounded buffer.
func (s *Backend) RecordDiagnostic(code diagnostics.Code) bool {
	return s.RecordDiagnosticAt(time.Now(), code, 0)
}

// RecordDiagnosticAt records an event at an explicit time, for callers that measured a duration.
func (s *Backend) RecordDiagnosticAt(at time.Time, code diagnostics.Code, duration time.Duration) bool {
	return s.diag.Record(at, code, duration)
}

// DiagnosticsBuffer is this process's bounded recent-event buffer.
func (s *Backend) DiagnosticsBuffer() *diagnostics.Buffer { return s.diag }

// StoreDiagnostics writes a validated batch for an authenticated source; repeated event IDs are
// ignored by the store.
func (s *Backend) StoreDiagnostics(ctx context.Context, source diagnostics.Source, events []diagnostics.Event) error {
	return s.store.AddDiagnostics(ctx, source, events, time.Now())
}

// CollectBodyDiagnostics pulls the body service's bounded snapshot and stores it as body events.
// A body service that cannot be reached is reported as an error by the caller, not a failure of
// the other sources.
func (s *Backend) CollectBodyDiagnostics(ctx context.Context) error {
	events, err := s.body.Diagnostics(ctx)
	if err != nil {
		return err
	}
	if len(events) == 0 {
		return nil
	}
	return s.StoreDiagnostics(ctx, diagnostics.Source{Service: diagnostics.ServiceBody}, events)
}

// ---- ingest ----

func (s *Backend) internalServiceDiagnostics(w http.ResponseWriter, r *http.Request) {
	s.receiveDiagnostics(w, r, diagnostics.Source{Service: diagnostics.ServiceWeb})
}

func (s *Backend) internalYowDiagnostics(w http.ResponseWriter, r *http.Request) {
	s.receiveDiagnostics(w, r, diagnostics.Source{Service: diagnostics.ServiceYOW})
}

func (s *Backend) internalWorkerDiagnostics(w http.ResponseWriter, r *http.Request) {
	allowed, _ := r.Context().Value(workerProvidersKey{}).(map[string]bool)
	names := make([]string, 0, len(allowed))
	for name := range allowed {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) == 0 {
		internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, "the worker secret must open exactly one provider")
		return
	}
	provider := r.Header.Get(workerapi.HeaderProvider)
	if provider == "" {
		if len(names) != 1 {
			internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, "the worker secret must open exactly one provider")
			return
		}
		provider = names[0]
	} else if !allowed[provider] {
		internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, "the worker secret does not open that provider")
		return
	}
	source := diagnostics.Source{Service: diagnostics.ServiceWorker, Provider: provider}
	if !source.Valid() {
		internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, "invalid worker provider")
		return
	}
	s.receiveDiagnostics(w, r, source)
}

func (s *Backend) receiveDiagnostics(w http.ResponseWriter, r *http.Request, source diagnostics.Source) {
	events, now, ok := decodeDiagnostics(w, r, source.Service)
	if !ok {
		return
	}
	if len(events) != 0 {
		if err := s.store.AddDiagnostics(r.Context(), source, events, now); err != nil {
			internalError(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// decodeDiagnostics reads a bounded JSON array of events and validates every one of them before
// any storage work. Unknown fields are refused so the wire contract stays fixed.
func decodeDiagnostics(w http.ResponseWriter, r *http.Request, service diagnostics.Service) ([]diagnostics.Event, time.Time, bool) {
	var events []diagnostics.Event
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, diagnosticsMaxBody))
	dec.DisallowUnknownFields()
	now := time.Now()
	if err := dec.Decode(&events); err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid request: "+err.Error())
		return nil, now, false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid request: trailing data")
		return nil, now, false
	}
	if len(events) > diagnostics.MaxBatch {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "too many diagnostic events")
		return nil, now, false
	}
	for _, event := range events {
		if !event.ValidFor(service) || event.At.After(now.Add(diagnostics.MaxClockSkew)) {
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid diagnostic event")
			return nil, now, false
		}
	}
	return events, now, true
}

// ---- admin read ----

// internalAdminLogs returns the bounded recent diagnostics, newest first, with the canonical
// filter sources. The display level and message come from the stored fixed code, never from a
// producer-supplied string.
func (s *Backend) internalAdminLogs(w http.ResponseWriter, r *http.Request, _ models.User) {
	filter, ok := parseDiagnosticsFilter(w, r)
	if !ok {
		return
	}
	// Pull the body service's snapshot best effort before listing: an unavailable or slow body
	// must not hide the other sources or block the page. No raw error text is stored.
	collectCtx, cancel := context.WithTimeout(r.Context(), bodyDiagnosticsTimeout)
	_ = s.CollectBodyDiagnostics(collectCtx)
	cancel()
	entries, err := s.store.ListDiagnostics(r.Context(), filter, time.Now())
	if err != nil {
		internalError(w, err)
		return
	}
	page := apiclient.AdminLogsPage{Entries: make([]apiclient.AdminLogEntry, 0, len(entries)), Sources: s.diagnosticSources()}
	for _, e := range entries {
		page.Entries = append(page.Entries, apiclient.AdminLogEntry{
			Timestamp: e.At.UTC(),
			Source:    diagnosticSourceKey(e.Source),
			Level:     string(e.Code.Level()),
			Message:   e.Code.Message(),
		})
	}
	internalJSON(w, http.StatusOK, page)
}

func parseDiagnosticsFilter(w http.ResponseWriter, r *http.Request) (diagnostics.Filter, bool) {
	var f diagnostics.Filter
	source := r.URL.Query().Get("source")
	switch {
	case source == "":
	case source == "web":
		f.Service = diagnostics.ServiceWeb
	case source == "api":
		f.Service = diagnostics.ServiceAPI
	case source == "body":
		f.Service = diagnostics.ServiceBody
	case source == "yow":
		f.Service = diagnostics.ServiceYOW
	case strings.HasPrefix(source, "worker:"):
		provider := strings.TrimPrefix(source, "worker:")
		if !(diagnostics.Source{Service: diagnostics.ServiceWorker, Provider: provider}).Valid() {
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "unknown log source")
			return f, false
		}
		f.Service, f.Provider = diagnostics.ServiceWorker, provider
	default:
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "unknown log source")
		return f, false
	}
	if level := r.URL.Query().Get("level"); level != "" {
		f.Level = diagnostics.Level(level)
		if !f.Level.Valid() {
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "unknown log level")
			return f, false
		}
	}
	return f, true
}

// diagnosticSourceKey is the canonical filter key shown to an administrator.
func diagnosticSourceKey(source diagnostics.Source) string {
	if source.Service == diagnostics.ServiceWorker {
		return "worker:" + source.Provider
	}
	return string(source.Service)
}

// diagnosticSources lists the canonical sources that can report in this deployment: the fixed
// components, and the worker providers whose secrets were configured, sorted and without repeats.
func (s *Backend) diagnosticSources() []string {
	sources := []string{"api", "body", "web", "yow"}
	seen := map[string]bool{}
	for _, group := range s.workerSecrets {
		for provider := range group.providers {
			if seen[provider] || !(diagnostics.Source{Service: diagnostics.ServiceWorker, Provider: provider}).Valid() {
				continue
			}
			seen[provider] = true
			sources = append(sources, "worker:"+provider)
		}
	}
	sort.Strings(sources)
	return sources
}
