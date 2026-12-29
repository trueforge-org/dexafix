package bodyapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

func TestSleepScopeIsDeviceBoundAndOnlyAllowsItself(t *testing.T) {
	if !ScopeDeviceSleep.IsDevice() {
		t.Error("device-sleep is not a device scope")
	}
	for _, tc := range []struct {
		have, need Scope
		ok         bool
	}{
		{ScopeDeviceSleep, ScopeDeviceSleep, false},
		{ScopeDeviceSleep, ScopeRead, false},
		{ScopeAdmin, ScopeDeviceSleep, false},
		{ScopeRead, ScopeDeviceSleep, false},
	} {
		if got := tc.have.Allows(tc.need); got != tc.ok {
			t.Errorf("%q allows %q = %v, want %v", tc.have, tc.need, got, tc.ok)
		}
	}
	c := Claims{Scope: ScopeDeviceSleep, Device: "device:9"}
	if !c.AllowsDevice(ScopeDeviceSleep, "device:9") || c.AllowsDevice(ScopeDeviceSleep, "device:8") {
		t.Error("AllowsDevice for device-sleep")
	}
	s, pub := newPair(t)
	now := time.Now()
	tok := mustSign(t, s, 0, ScopeDeviceSleep, "device:9", now)
	if _, err := NewVerifier(pub).Verify(tok, now); err != nil {
		t.Errorf("device-sleep token: %v", err)
	}
	if _, err := NewVerifier(pub).Verify(mustSign(t, s, 0, ScopeDeviceSleep, "", now), now); err == nil {
		t.Error("a device-sleep token without a device was accepted")
	}
}

func mustSign(t *testing.T, s *Signer, subject int64, scope Scope, device string, now time.Time) string {
	t.Helper()
	tok, err := s.Sign(subject, scope, device, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestSleepCallsUseTheirPathsQueriesScopesAndTargetTokens(t *testing.T) {
	ctx := context.Background()
	s, pub := newPair(t)
	v := NewVerifier(pub)
	var method, path, query, body string
	var primary, target Claims
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.EscapedPath(), r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		primary, _ = v.Verify(r.Header.Get(HeaderToken), time.Now())
		target, _ = Claims{}, Claims{}
		if h := r.Header.Get(HeaderTargetToken); h != "" {
			target, _ = v.Verify(h, time.Now())
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/minutes"):
			w.Write([]byte(`{"items":[{"at":1767225600,"st":-1}]}`))
		case strings.HasSuffix(r.URL.Path, "/records"):
			w.Write([]byte(`{"items":[{"kind":"summary","external_id":"s1"}]}`))
		case strings.HasSuffix(r.URL.Path, "/sleep/last"):
			w.Write([]byte(`{"at":1767225600}`))
		case strings.HasSuffix(r.URL.Path, "/sleep/unassigned") && r.Method == http.MethodGet:
			w.Write([]byte(`{"items":[{"count":2}]}`))
		case strings.HasSuffix(r.URL.Path, "/sleep/unassigned") && r.Method == http.MethodDelete:
			w.Write([]byte(`{"minutes":1,"records":2}`))
		case strings.HasSuffix(r.URL.Path, "/claim"):
			w.Write([]byte(`{"minutes":3,"records":1}`))
		case strings.HasSuffix(r.URL.Path, "/sleep/purge"):
			w.Write([]byte(`{"deleted":4}`))
		default:
			w.Write([]byte(`{"minutes":5,"records":2}`))
		}
	}))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL, nil, "secret", s)
	if err != nil {
		t.Fatal(err)
	}
	const dev = "device:7"
	base := Prefix + "/devices/device:7"
	u := Subject{ID: 5}
	from := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	to := from.Add(6 * time.Hour)
	wantQuery := "from=2026-01-02T03%3A04%3A05Z&to=2026-01-02T09%3A04%3A05Z"

	ms, err := c.ListSleepMinutes(ctx, u, from, to)
	if err != nil || len(ms) != 1 || ms[0].At != 1767225600 || ms[0].Stage == nil || *ms[0].Stage != -1 ||
		method != "GET" || path != Prefix+"/users/5/sleep/minutes" || query != wantQuery || primary.Scope != ScopeRead || primary.Subject != 5 {
		t.Fatalf("minutes: %+v %v %s %s ?%s %+v", ms, err, method, path, query, primary)
	}
	rs, err := c.ListSleepRecords(ctx, u, from, to)
	if err != nil || len(rs) != 1 || rs[0].Kind != "summary" || rs[0].ExternalID != "s1" ||
		path != Prefix+"/users/5/sleep/records" || query != wantQuery || primary.Scope != ScopeRead {
		t.Fatalf("records: %+v %v %s ?%s %+v", rs, err, path, query, primary)
	}
	last, err := c.LastSleep(ctx, u)
	if err != nil || last.At != 1767225600 || method != "GET" || path != Prefix+"/users/5/sleep/last" || primary.Scope != ScopeRead {
		t.Fatalf("last: %+v %v %s %+v", last, err, path, primary)
	}

	m := []models.SleepMinute{{At: from.Unix()}}
	res, err := c.PutSleep(ctx, dev, 0, m, nil)
	if err != nil || res.Minutes != 5 || res.Records != 2 || method != "POST" || path != base+"/sleep" ||
		primary.Scope != ScopeDeviceSleep || primary.Subject != 0 || primary.Device != dev || target.Subject != 0 ||
		!strings.Contains(body, `"device_ref":"`+dev+`"`) || strings.Contains(body, `"target_user"`) {
		t.Fatalf("put unassigned: %+v %v %s %s %s %+v %+v", res, err, method, path, body, primary, target)
	}
	res, err = c.PutSleep(ctx, dev, 9, m, nil)
	if err != nil || res.Minutes != 5 || primary.Scope != ScopeDeviceSleep || primary.Subject != 0 ||
		target.Scope != ScopeWrite || target.Subject != 9 || target.Device != "" || !strings.Contains(body, `"target_user":9`) {
		t.Fatalf("put for user: %+v %v %s %+v %+v", res, err, body, primary, target)
	}

	spans, err := c.UnassignedSleep(ctx, dev, from, to)
	if err != nil || len(spans) != 1 || spans[0].Count != 2 || method != "GET" || path != base+"/sleep/unassigned" ||
		query != wantQuery || primary.Scope != ScopeDeviceSleep || primary.Subject != 0 || primary.Device != dev || target.Subject != 0 {
		t.Fatalf("spans: %+v %v %s ?%s %+v %+v", spans, err, path, query, primary, target)
	}
	res, err = c.ClaimSleep(ctx, dev, from, to, 9)
	if err != nil || res.Minutes != 3 || res.Records != 1 || method != "POST" || path != base+"/sleep/unassigned/claim" ||
		primary.Scope != ScopeDeviceSleep || primary.Subject != 0 || primary.Device != dev ||
		target.Scope != ScopeWrite || target.Subject != 9 || !strings.Contains(body, `"from":"2026-01-02T03:04:05Z"`) {
		t.Fatalf("claim: %+v %v %s %s %+v %+v", res, err, path, body, primary, target)
	}
	res, err = c.DeleteUnassignedSleep(ctx, dev, from, to)
	if err != nil || res.Minutes != 1 || res.Records != 2 || method != "DELETE" || path != base+"/sleep/unassigned" ||
		query != wantQuery || primary.Scope != ScopeDeviceSleep || primary.Subject != 0 || primary.Device != dev {
		t.Fatalf("delete: %+v %v %s %s ?%s %+v", res, err, method, path, query, primary)
	}
	n, err := c.PurgeUnassignedSleep(ctx, 30)
	if err != nil || n != 4 || method != "POST" || path != Prefix+"/sleep/purge" || primary.Scope != ScopeAdmin || primary.Subject != 0 ||
		!strings.Contains(body, `"days":30`) {
		t.Fatalf("purge: %d %v %s %s %+v", n, err, path, body, primary)
	}
}

func TestSleepCallsReportAFailingService(t *testing.T) {
	ctx := context.Background()
	c := newClientFor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"code":"conflict","message":"already exists"}`))
	})
	u := Subject{ID: 5}
	from := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	to := from.Add(time.Hour)
	if _, err := c.ListSleepMinutes(ctx, u, from, to); !errors.Is(err, ErrConflict) {
		t.Errorf("minutes: %v", err)
	}
	if _, err := c.ListSleepRecords(ctx, u, from, to); !errors.Is(err, ErrConflict) {
		t.Errorf("records: %v", err)
	}
	if _, err := c.LastSleep(ctx, u); !errors.Is(err, ErrConflict) {
		t.Errorf("last: %v", err)
	}
	if _, err := c.PutSleep(ctx, "device:7", 0, nil, nil); !errors.Is(err, ErrConflict) {
		t.Errorf("put: %v", err)
	}
	if _, err := c.UnassignedSleep(ctx, "device:7", from, to); !errors.Is(err, ErrConflict) {
		t.Errorf("spans: %v", err)
	}
	if _, err := c.ClaimSleep(ctx, "device:7", from, to, 9); !errors.Is(err, ErrConflict) {
		t.Errorf("claim: %v", err)
	}
	if _, err := c.DeleteUnassignedSleep(ctx, "device:7", from, to); !errors.Is(err, ErrConflict) {
		t.Errorf("delete: %v", err)
	}
	if _, err := c.PurgeUnassignedSleep(ctx, 30); !errors.Is(err, ErrConflict) {
		t.Errorf("purge: %v", err)
	}
}

// An export holds everything a user has, so it may be larger than other answers.
func TestAnExportMayBeLargerThanOtherAnswers(t *testing.T) {
	pad := strings.Repeat(" ", 1<<20)
	c := newClientFor(t, func(w http.ResponseWriter, r *http.Request) {
		for range maxAnswer>>20 + 1 {
			io.WriteString(w, pad)
		}
		io.WriteString(w, `{"sleep_minutes":[{"at":7}]}`)
	})
	e, err := c.Export(context.Background(), Subject{ID: 5})
	if err != nil || len(e.SleepMinutes) != 1 || e.SleepMinutes[0].At != 7 {
		t.Fatalf("export: %d minutes, %v", len(e.SleepMinutes), err)
	}
}
