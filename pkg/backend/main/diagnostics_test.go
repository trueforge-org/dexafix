package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
)

const (
	diagServiceSecret = "service-secret-0123456789abcdef"
	diagYowSecret     = "yow-secret-0123456789abcdef"
)

func (f *flakyStore) AddDiagnostics(ctx context.Context, source diagnostics.Source, events []diagnostics.Event, now time.Time) error {
	if f.fails("AddDiagnostics") {
		return errFlaky
	}
	return f.Store.AddDiagnostics(ctx, source, events, now)
}

func (f *flakyStore) ListDiagnostics(ctx context.Context, filter diagnostics.Filter, now time.Time) ([]diagnostics.Entry, error) {
	if f.fails("ListDiagnostics") {
		return nil, errFlaky
	}
	return f.Store.ListDiagnostics(ctx, filter, now)
}

func (f *flakyStore) PurgeDiagnostics(ctx context.Context, now time.Time) error {
	if f.fails("PurgeDiagnostics") {
		return errFlaky
	}
	return f.Store.PurgeDiagnostics(ctx, now)
}

func diagEvent(n int, at time.Time, code diagnostics.Code) diagnostics.Event {
	return diagnostics.Event{ID: fmt.Sprintf("%032x", n), At: at.UTC(), Code: code}
}

func diagBatch(t *testing.T, events ...diagnostics.Event) string {
	t.Helper()
	b, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func postDiagnostics(t *testing.T, base, path string, hdr map[string]string, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, base+apiclient.Prefix+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func diagnosticsErrorCode(t *testing.T, body string) string {
	t.Helper()
	var e apiclient.Error
	if err := json.Unmarshal([]byte(body), &e); err != nil {
		t.Fatalf("error body %q: %v", body, err)
	}
	return e.Code
}

func getInternal(t *testing.T, base, path string, hdr map[string]string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, base+apiclient.Prefix+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestServiceDiagnosticsRouteStoresWebEventsIdempotently(t *testing.T) {
	r := newJobRig(t)
	ctx := context.Background()
	now := time.Now()
	ev := diagEvent(1, now, diagnostics.CodeStarted)
	if err := r.api.ReportDiagnostics(ctx, []diagnostics.Event{ev}); err != nil {
		t.Fatalf("report: %v", err)
	}
	if err := r.api.ReportDiagnostics(ctx, []diagnostics.Event{ev}); err != nil {
		t.Fatalf("retry: %v", err)
	}
	got, err := r.st.ListDiagnostics(ctx, diagnostics.Filter{Service: diagnostics.ServiceWeb}, time.Now())
	if err != nil || len(got) != 1 {
		t.Fatalf("entries = %+v, err %v", got, err)
	}
	if got[0].Event != ev || got[0].Source != (diagnostics.Source{Service: diagnostics.ServiceWeb}) {
		t.Fatalf("stored = %+v", got[0])
	}
	if err := r.api.ReportDiagnostics(ctx, nil); err != nil {
		t.Fatalf("empty batch: %v", err)
	}

	headers := map[string]string{apiclient.HeaderService: diagServiceSecret}
	if code, body := postDiagnostics(t, r.internal.URL, "/service/diagnostics", headers, diagBatch(t, diagEvent(2, now, diagnostics.CodeReady))); code != http.StatusNoContent || body != "" {
		t.Fatalf("valid batch: %d %q", code, body)
	}
	many := make([]diagnostics.Event, diagnostics.MaxBatch+1)
	for i := range many {
		many[i] = diagEvent(100+i, now, diagnostics.CodeReady)
	}
	for name, tc := range map[string]struct {
		body string
		code string
	}{
		"malformed JSON":      {`{`, apiclient.CodeInvalid},
		"trailing data":       {`[] {}`, apiclient.CodeInvalid},
		"unknown field":       {`[{"id":"` + strings.Repeat("b", 32) + `","at":"` + now.Format(time.RFC3339Nano) + `","code":"started","source":"api"}]`, apiclient.CodeInvalid},
		"unknown code":        {diagBatch(t, diagnostics.Event{ID: strings.Repeat("b", 32), At: now, Code: "raw error text"}), apiclient.CodeInvalid},
		"duration on started": {diagBatch(t, diagnostics.Event{ID: strings.Repeat("b", 32), At: now, Code: diagnostics.CodeStarted, DurationMS: 1}), apiclient.CodeInvalid},
		"future event":        {diagBatch(t, diagEvent(3, now.Add(2*diagnostics.MaxClockSkew), diagnostics.CodeStarted)), apiclient.CodeInvalid},
		"too many events":     {diagBatch(t, many...), apiclient.CodeInvalid},
		"oversized body":      {"[" + strings.Repeat(" ", diagnosticsMaxBody) + "]", apiclient.CodeInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			code, body := postDiagnostics(t, r.internal.URL, "/service/diagnostics", headers, tc.body)
			if code != http.StatusBadRequest || diagnosticsErrorCode(t, body) != tc.code {
				t.Fatalf("%d %s", code, body)
			}
		})
	}
	if got, err := r.st.ListDiagnostics(ctx, diagnostics.Filter{Service: diagnostics.ServiceWeb}, time.Now()); err != nil || len(got) != 2 {
		t.Fatalf("refused batches were stored or the valid one was lost: %+v %v", got, err)
	}

	r.flaky.failOn("AddDiagnostics")
	if err := r.api.ReportDiagnostics(ctx, []diagnostics.Event{diagEvent(4, now, diagnostics.CodeReady)}); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Fatalf("store failure: %v", err)
	}
	r.flaky.heal()
}

func TestServiceDiagnosticsRouteNeedsTheServiceDoorOnly(t *testing.T) {
	r := newJobRig(t)
	now := time.Now()
	body := diagBatch(t, diagEvent(1, now, diagnostics.CodeStarted))
	for name, hdr := range map[string]map[string]string{
		"no secret":     nil,
		"wrong secret":  {apiclient.HeaderService: "wrong"},
		"worker secret": {apiclient.HeaderService: testWorkerSecret},
		"yow secret":    {apiclient.HeaderService: diagYowSecret},
	} {
		if code, _ := postDiagnostics(t, r.internal.URL, "/service/diagnostics", hdr, body); code != http.StatusUnauthorized {
			t.Errorf("%s: status %d", name, code)
		}
	}
	r.b.SetYowSecrets(diagYowSecret)
	for name, tc := range map[string]struct {
		path string
		hdr  map[string]string
	}{
		"service secret on the worker door": {"/worker/diagnostics", map[string]string{workerapi.HeaderWorker: diagServiceSecret}},
		"yow secret on the worker door":     {"/worker/diagnostics", map[string]string{workerapi.HeaderWorker: diagYowSecret}},
		"service secret on the yow door":    {"/yow/diagnostics", map[string]string{yowapi.HeaderYow: diagServiceSecret}},
		"worker secret on the yow door":     {"/yow/diagnostics", map[string]string{yowapi.HeaderYow: testWorkerSecret}},
	} {
		if code, _ := postDiagnostics(t, r.internal.URL, tc.path, tc.hdr, body); code != http.StatusUnauthorized {
			t.Errorf("%s: status %d", name, code)
		}
	}
}

func TestWorkerDiagnosticsRouteUsesTheSoleAuthorizedProvider(t *testing.T) {
	r := newJobRig(t)
	ctx := context.Background()
	if err := r.b.SetWorkerSecrets(WorkerSecrets{Providers: []string{"mail"}, Secrets: []string{testWorkerSecret}}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ev := diagnostics.Event{ID: strings.Repeat("c", 32), At: now.UTC(), Code: diagnostics.CodeJobFailed, DurationMS: 1500}
	if err := r.worker.ReportDiagnostics(ctx, []diagnostics.Event{ev}); err != nil {
		t.Fatalf("report: %v", err)
	}
	got, err := r.st.ListDiagnostics(ctx, diagnostics.Filter{Service: diagnostics.ServiceWorker, Provider: "mail"}, time.Now())
	if err != nil || len(got) != 1 || got[0].Source != (diagnostics.Source{Service: diagnostics.ServiceWorker, Provider: "mail"}) {
		t.Fatalf("entries = %+v, err %v", got, err)
	}

	// A worker secret that opens more than one provider cannot pick one of them implicitly.
	if err := r.b.SetWorkerSecrets(WorkerSecrets{Providers: []string{"mail", "oidc"}, Secrets: []string{testWorkerSecret}}); err != nil {
		t.Fatal(err)
	}
	err = r.worker.ReportDiagnostics(ctx, []diagnostics.Event{diagEvent(2, now, diagnostics.CodeJobSucceeded)})
	if !apiclient.IsCode(err, apiclient.CodeForbidden) || apiclient.StatusOf(err) != http.StatusForbidden {
		t.Fatalf("ambiguous secret: %v", err)
	}
	// Naming a provider the same secret opens is accepted; naming another is refused.
	if err := r.worker.ReportDiagnosticsFor(ctx, "oidc", []diagnostics.Event{diagEvent(6, now, diagnostics.CodeJobSucceeded)}); err != nil {
		t.Fatalf("chosen provider: %v", err)
	}
	if got, err := r.st.ListDiagnostics(ctx, diagnostics.Filter{Service: diagnostics.ServiceWorker, Provider: "oidc"}, time.Now()); err != nil || len(got) != 1 {
		t.Fatalf("oidc entries = %+v, err %v", got, err)
	}
	err = r.worker.ReportDiagnosticsFor(ctx, "withings", []diagnostics.Event{diagEvent(7, now, diagnostics.CodeJobSucceeded)})
	if !apiclient.IsCode(err, apiclient.CodeForbidden) || apiclient.StatusOf(err) != http.StatusForbidden {
		t.Fatalf("provider not opened by the secret: %v", err)
	}
	headers := map[string]string{workerapi.HeaderWorker: testWorkerSecret, workerapi.HeaderProvider: "oidc"}
	if code, body := postDiagnostics(t, r.internal.URL, "/worker/diagnostics", headers, diagBatch(t, diagEvent(8, now, diagnostics.CodeJobSucceeded))); code != http.StatusNoContent {
		t.Fatalf("chosen provider over HTTP: %d %s", code, body)
	}
	headers[workerapi.HeaderProvider] = "withings"
	if code, body := postDiagnostics(t, r.internal.URL, "/worker/diagnostics", headers, diagBatch(t, diagEvent(9, now, diagnostics.CodeJobSucceeded))); code != http.StatusForbidden || diagnosticsErrorCode(t, body) != apiclient.CodeForbidden {
		t.Fatalf("provider not opened by the secret over HTTP: %d %s", code, body)
	}

	for name, providers := range map[string]map[string]bool{
		"no provider":      {},
		"invalid provider": {"Bad_Name": true},
	} {
		req := httptest.NewRequest(http.MethodPost, apiclient.Prefix+"/worker/diagnostics", strings.NewReader("[]"))
		req = req.WithContext(context.WithValue(req.Context(), workerProvidersKey{}, providers))
		rec := httptest.NewRecorder()
		r.b.internalWorkerDiagnostics(rec, req)
		if rec.Code != http.StatusForbidden || diagnosticsErrorCode(t, rec.Body.String()) != apiclient.CodeForbidden {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}

	if err := r.b.SetWorkerSecrets(WorkerSecrets{Providers: []string{"mail"}, Secrets: []string{testWorkerSecret}}); err != nil {
		t.Fatal(err)
	}
	plainHeaders := map[string]string{workerapi.HeaderWorker: testWorkerSecret}
	invalid := diagnostics.Event{ID: strings.Repeat("d", 32), At: now, Code: diagnostics.CodeStarted, DurationMS: 1}
	if code, body := postDiagnostics(t, r.internal.URL, "/worker/diagnostics", plainHeaders, diagBatch(t, invalid)); code != http.StatusBadRequest || diagnosticsErrorCode(t, body) != apiclient.CodeInvalid {
		t.Fatalf("invalid event: %d %s", code, body)
	}
	if code, _ := postDiagnostics(t, r.internal.URL, "/worker/diagnostics", plainHeaders, diagBatch(t, diagEvent(4, now, diagnostics.CodeJobFailed))); code != http.StatusNoContent {
		t.Fatalf("job event without duration: %d", code)
	}
	r.flaky.failOn("AddDiagnostics")
	if err := r.worker.ReportDiagnostics(ctx, []diagnostics.Event{diagEvent(5, now, diagnostics.CodeJobFailed)}); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Fatalf("store failure: %v", err)
	}
	r.flaky.heal()
}

func TestYowDiagnosticsRouteStoresOnlyYowEvents(t *testing.T) {
	r := newJobRig(t)
	r.b.SetYowSecrets(diagYowSecret)
	now := time.Now()
	headers := map[string]string{yowapi.HeaderYow: diagYowSecret}
	if code, body := postDiagnostics(t, r.internal.URL, "/yow/diagnostics", headers, diagBatch(t, diagEvent(1, now, diagnostics.CodeStarted))); code != http.StatusNoContent || body != "" {
		t.Fatalf("valid batch: %d %q", code, body)
	}
	got, err := r.st.ListDiagnostics(context.Background(), diagnostics.Filter{Service: diagnostics.ServiceYOW}, time.Now())
	if err != nil || len(got) != 1 || got[0].Source != (diagnostics.Source{Service: diagnostics.ServiceYOW}) {
		t.Fatalf("entries = %+v, err %v", got, err)
	}
	for name, hdr := range map[string]map[string]string{
		"no secret":      nil,
		"wrong secret":   {yowapi.HeaderYow: "wrong"},
		"service secret": {yowapi.HeaderYow: diagServiceSecret},
		"worker secret":  {yowapi.HeaderYow: testWorkerSecret},
	} {
		if code, _ := postDiagnostics(t, r.internal.URL, "/yow/diagnostics", hdr, diagBatch(t, diagEvent(2, now, diagnostics.CodeReady))); code != http.StatusUnauthorized {
			t.Errorf("%s: status %d", name, code)
		}
	}
	if code, body := postDiagnostics(t, r.internal.URL, "/yow/diagnostics", headers, diagBatch(t, diagEvent(3, now, diagnostics.CodeJobFailed))); code != http.StatusBadRequest || diagnosticsErrorCode(t, body) != apiclient.CodeInvalid {
		t.Fatalf("job event for yow: %d %s", code, body)
	}
	r.flaky.failOn("AddDiagnostics")
	if code, body := postDiagnostics(t, r.internal.URL, "/yow/diagnostics", headers, diagBatch(t, diagEvent(4, now, diagnostics.CodeReady))); code != http.StatusInternalServerError || diagnosticsErrorCode(t, body) != apiclient.CodeInternal {
		t.Fatalf("store failure: %d %s", code, body)
	}
	r.flaky.heal()
}

func TestAdminLogsMapsFiltersAndDerivesFixedDisplayFields(t *testing.T) {
	bs, srv, ck := newInternalServer(t)
	ctx := context.Background()
	now := time.Now()
	seed := []struct {
		source diagnostics.Source
		event  diagnostics.Event
	}{
		{diagnostics.Source{Service: diagnostics.ServiceWeb}, diagEvent(1, now.Add(-6*time.Minute), diagnostics.CodeStarted)},
		{diagnostics.Source{Service: diagnostics.ServiceAPI}, diagEvent(2, now.Add(-5*time.Minute), diagnostics.CodeNotReady)},
		{diagnostics.Source{Service: diagnostics.ServiceWorker, Provider: "mail"}, diagEvent(3, now.Add(-4*time.Minute), diagnostics.CodeJobFailed)},
		{diagnostics.Source{Service: diagnostics.ServiceWorker, Provider: "oidc"}, diagEvent(4, now.Add(-3*time.Minute), diagnostics.CodeJobSucceeded)},
		{diagnostics.Source{Service: diagnostics.ServiceBody}, diagEvent(5, now.Add(-2*time.Minute), diagnostics.CodeReady)},
		{diagnostics.Source{Service: diagnostics.ServiceYOW}, diagEvent(6, now.Add(-time.Minute), diagnostics.CodeDependencyUnavailable)},
	}
	for _, s := range seed {
		if err := srv.store.AddDiagnostics(ctx, s.source, []diagnostics.Event{s.event}, now); err != nil {
			t.Fatal(err)
		}
	}
	srv.workerSecrets = append(srv.workerSecrets,
		workerSecret{providers: map[string]bool{"mail": true, "Bad_Name": true}},
		workerSecret{providers: map[string]bool{"oidc": true}},
	)
	admin := map[string]string{
		apiclient.HeaderService: "current-secret-0123456789abcdef",
		apiclient.HeaderCookie:  sessionCookie + "=" + ck.Value,
	}
	read := func(query string) (int, string) {
		return getInternal(t, bs.URL, "/admin/logs"+query, admin)
	}
	code, body := read("")
	if code != http.StatusOK {
		t.Fatalf("logs: %d %s", code, body)
	}
	var page apiclient.AdminLogsPage
	if err := json.Unmarshal([]byte(body), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Entries) != len(seed) {
		t.Fatalf("entries = %+v", page.Entries)
	}
	for i, want := range []struct{ source, level, message string }{
		{"yow", "warn", "Service dependency unavailable"},
		{"body", "info", "Service is ready"},
		{"worker:oidc", "info", "Worker job succeeded"},
		{"worker:mail", "error", "Worker job failed"},
		{"api", "warn", "Service is not ready"},
		{"web", "info", "Service started"},
	} {
		e := page.Entries[i]
		if e.Source != want.source || e.Level != want.level || e.Message != want.message {
			t.Errorf("entry %d = %+v, want %+v", i, e, want)
		}
	}
	if !slices.IsSorted(page.Sources) || !slices.Contains(page.Sources, "worker:mail") || !slices.Contains(page.Sources, "yow") || slices.Contains(page.Sources, "worker:Bad_Name") {
		t.Errorf("sources = %v", page.Sources)
	}

	filters := []struct {
		query string
		want  int
	}{
		{"?level=error", 1},
		{"?source=worker%3Amail", 1},
		{"?source=worker%3Amail&level=error", 1},
		{"?source=web&level=info", 1},
		{"?source=api&level=warn", 1},
		{"?source=worker%3Aoidc&level=warn", 0},
	}
	for _, tc := range filters {
		code, body := read(tc.query)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %s", tc.query, code, body)
		}
		var got apiclient.AdminLogsPage
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Entries) != tc.want || len(got.Sources) != len(page.Sources) {
			t.Errorf("%s: entries %d sources %d", tc.query, len(got.Entries), len(got.Sources))
		}
	}
	for _, query := range []string{"?source=custom", "?source=worker%3A", "?source=worker%3ABad", "?level=debug"} {
		if code, body := read(query); code != http.StatusBadRequest || diagnosticsErrorCode(t, body) != apiclient.CodeInvalid {
			t.Errorf("%s: %d %s", query, code, body)
		}
	}

	noCookie := map[string]string{apiclient.HeaderService: "current-secret-0123456789abcdef"}
	if code, _ := getInternal(t, bs.URL, "/admin/logs", noCookie); code != http.StatusUnauthorized {
		t.Errorf("signed out: %d", code)
	}
	bob, err := srv.store.CreateUser(ctx, "bob")
	if err != nil {
		t.Fatal(err)
	}
	token := "bob-session-token-0123456789abcdef"
	if err := srv.store.CreateSession(ctx, hashToken(token), bob.ID, "test", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	ordinary := map[string]string{
		apiclient.HeaderService: "current-secret-0123456789abcdef",
		apiclient.HeaderCookie:  sessionCookie + "=" + token,
	}
	if code, _ := getInternal(t, bs.URL, "/admin/logs", ordinary); code != http.StatusForbidden {
		t.Errorf("ordinary user: %d", code)
	}

	flaky := &flakyStore{Store: srv.store}
	srv.store = flaky
	flaky.failOn("ListDiagnostics")
	if code, body := read(""); code != http.StatusInternalServerError || diagnosticsErrorCode(t, body) != apiclient.CodeInternal {
		t.Errorf("store failure: %d %s", code, body)
	}
	flaky.heal()
}

func TestAdminLogsPageShowsStoredEventsAcrossTheStack(t *testing.T) {
	ts, alice, _ := newAuthServer(t)
	signup(t, ts, alice, "alice")
	now := time.Now()
	if err := serverOf(ts).Backend.store.AddDiagnostics(context.Background(), diagnostics.Source{Service: diagnostics.ServiceWeb},
		[]diagnostics.Event{diagEvent(1, now, diagnostics.CodeStarted)}, now); err != nil {
		t.Fatal(err)
	}
	resp := get(t, alice, ts.URL+"/admin/logs", nil)
	body := readBody(resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "Service started") || !strings.Contains(body, "web") {
		t.Fatalf("logs page: %d %.200q", resp.StatusCode, body)
	}
	for _, key := range []string{"Cache-Control", "CDN-Cache-Control", "Surrogate-Control"} {
		if got := resp.Header.Get(key); got != "no-store" {
			t.Errorf("%s = %q", key, got)
		}
	}
	resp = get(t, alice, ts.URL+"/admin/logs?source=web&level=info", nil)
	body = readBody(resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "Service started") {
		t.Fatalf("filtered logs page: %d %.200q", resp.StatusCode, body)
	}
}

func TestBackendRecordsAndCollectsBodyDiagnostics(t *testing.T) {
	r := newJobRig(t)
	ctx := context.Background()
	if !r.b.RecordDiagnostic(diagnostics.CodeStarted) || r.b.RecordDiagnostic("raw error text") {
		t.Fatal("record acceptance")
	}
	at := time.Now().Add(-time.Minute).UTC()
	if !r.b.RecordDiagnosticAt(at, diagnostics.CodeReady, 0) {
		t.Fatal("explicit-time event was refused")
	}
	if snap := r.b.DiagnosticsBuffer().Snapshot(); len(snap) != 2 || snap[0].Code != diagnostics.CodeReady || snap[1].Code != diagnostics.CodeStarted {
		t.Fatalf("backend buffer = %+v", snap)
	}

	if err := r.b.CollectBodyDiagnostics(ctx); err != nil {
		t.Fatalf("empty body snapshot: %v", err)
	}
	svc := testBodyOf(r.b)
	if !svc.RecordDiagnostic(diagnostics.CodeReady) {
		t.Fatal("body refused a diagnostic event")
	}
	if err := r.b.CollectBodyDiagnostics(ctx); err != nil {
		t.Fatalf("collect: %v", err)
	}
	got, err := r.st.ListDiagnostics(ctx, diagnostics.Filter{Service: diagnostics.ServiceBody}, time.Now())
	if err != nil || len(got) != 1 || got[0].Source != (diagnostics.Source{Service: diagnostics.ServiceBody}) || got[0].Code != diagnostics.CodeReady {
		t.Fatalf("body entries = %+v, err %v", got, err)
	}
	if err := r.b.CollectBodyDiagnostics(ctx); err != nil {
		t.Fatalf("repeat collect: %v", err)
	}
	if again, err := r.st.ListDiagnostics(ctx, diagnostics.Filter{Service: diagnostics.ServiceBody}, time.Now()); err != nil || len(again) != 1 {
		t.Fatalf("repeat collect duplicated events: %+v %v", again, err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"code":"unavailable","message":"down"}`))
	}))
	t.Cleanup(srv.Close)
	_, _, priv := bodyapi.GenerateKey()
	bc, err := bodyapi.New(srv.URL, nil, "secret", bodyapi.NewSigner(priv))
	if err != nil {
		t.Fatal(err)
	}
	r.b.body = bodyService{c: bc}
	if err := r.b.CollectBodyDiagnostics(ctx); !errors.Is(err, bodyapi.ErrUnavailable) {
		t.Fatalf("unavailable body: %v", err)
	}
}

func TestMaintenancePurgesDiagnosticsAndLogsAFailure(t *testing.T) {
	t.Run("old rows are purged", func(t *testing.T) {
		old := auditPurgeEvery
		auditPurgeEvery = 10 * time.Millisecond
		t.Cleanup(func() { auditPurgeEvery = old })
		r := newJobRig(t)
		ctx := context.Background()
		eventAt := time.Now().Add(-48 * time.Hour)
		if err := r.st.AddDiagnostics(ctx, diagnostics.Source{Service: diagnostics.ServiceAPI},
			[]diagnostics.Event{diagEvent(1, eventAt, diagnostics.CodeStarted)}, eventAt); err != nil {
			t.Fatal(err)
		}
		r.b.StartMaintenance()
		deadline := time.Now().Add(10 * time.Second)
		for {
			if got, err := r.st.ListDiagnostics(ctx, diagnostics.Filter{}, eventAt); err != nil || len(got) == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the expired diagnostic row was never purged")
			}
			time.Sleep(5 * time.Millisecond)
		}
	})
	t.Run("a purge that fails is logged", func(t *testing.T) {
		lines := captureLog(t)
		r := newJobRig(t)
		r.flaky.failOn("PurgeDiagnostics")
		r.b.StartMaintenance()
		lines.waitFor(t, "purge diagnostics")
	})
}
