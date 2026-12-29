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
)

func TestSleepClipCallsUseTheirPathsScopesAndTargetTokens(t *testing.T) {
	ctx := context.Background()
	s, pub := newPair(t)
	v := NewVerifier(pub)
	var method, path, query, body, rangeHeader string
	var primary, target Claims
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, query, rangeHeader = r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("Range")
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		primary, _ = v.Verify(r.Header.Get(HeaderToken), time.Now())
		target = Claims{}
		if h := r.Header.Get(HeaderTargetToken); h != "" {
			target, _ = v.Verify(h, time.Now())
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/data"):
			w.Write([]byte("RIFF-audio"))
		case strings.HasSuffix(r.URL.Path, "/clips/unassigned") && r.Method == http.MethodGet:
			w.Write([]byte(`{"items":[{"id":12,"clip_id":"u1"}]}`))
		case strings.HasSuffix(r.URL.Path, "/clips/unassigned/claim"):
			w.Write([]byte(`{"clips":2}`))
		case strings.HasSuffix(r.URL.Path, "/clips/unassigned") && r.Method == http.MethodDelete:
			w.Write([]byte(`{"clips":1}`))
		case strings.HasSuffix(r.URL.Path, "/sleep/clips/purge"):
			w.Write([]byte(`{"clips":4}`))
		case strings.HasSuffix(r.URL.Path, "/sleep/clips") && r.Method == http.MethodGet:
			w.Write([]byte(`{"items":[{"id":11,"clip_id":"c1","duration_ms":100}]}`))
		case strings.HasSuffix(r.URL.Path, "/sleep/clips"):
			w.Write([]byte(`{"id":11,"clip_id":"c1","start":"2026-01-02T03:04:05Z","duration_ms":100,"sample_rate":4076,"shift":1,"size":44}`))
		default:
			w.WriteHeader(http.StatusNoContent)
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
	to := from.Add(time.Hour)
	wantQuery := "from=2026-01-02T03%3A04%3A05Z&to=2026-01-02T04%3A04%3A05Z"
	audio := []byte("RIFF-audio")

	clip, err := c.PutSleepClip(ctx, dev, 0, SleepClipPutRequest{
		ClipID: "c1", Start: from, DurationMs: 100, SampleRate: 4076, Shift: 1, Audio: audio,
	})
	if err != nil || clip.ID != 11 || clip.ClipID != "c1" || clip.DurationMs != 100 || clip.SampleRate != 4076 ||
		method != "POST" || path != base+"/sleep/clips" || primary.Scope != ScopeDeviceSleep || primary.Subject != 0 ||
		primary.Device != dev || target.Subject != 0 || !strings.Contains(body, `"device_ref":"`+dev+`"`) ||
		strings.Contains(body, `"target_user"`) || !strings.Contains(body, `"audio":"UklGRi1hdWRpbw=="`) {
		t.Fatalf("put unassigned: %+v %v %s %s %s %+v %+v", clip, err, method, path, body, primary, target)
	}
	clip, err = c.PutSleepClip(ctx, dev, 9, SleepClipPutRequest{ClipID: "c1", Start: from})
	if err != nil || primary.Scope != ScopeDeviceSleep || primary.Subject != 0 || target.Scope != ScopeWrite ||
		target.Subject != 9 || target.Device != "" || !strings.Contains(body, `"target_user":9`) {
		t.Fatalf("put for user: %+v %v %s %+v %+v", clip, err, body, primary, target)
	}

	clips, err := c.ListSleepClips(ctx, u, from, to)
	if err != nil || len(clips) != 1 || clips[0].ID != 11 || clips[0].ClipID != "c1" ||
		method != "GET" || path != Prefix+"/users/5/sleep/clips" || query != wantQuery || primary.Scope != ScopeRead || primary.Subject != 5 {
		t.Fatalf("list: %+v %v %s %s ?%s %+v", clips, err, method, path, query, primary)
	}
	data, err := c.SleepClipData(ctx, u, 11)
	if err != nil || string(data) != "RIFF-audio" || method != "GET" || path != Prefix+"/users/5/sleep/clips/11/data" ||
		rangeHeader != "" || primary.Scope != ScopeRead || primary.Subject != 5 {
		t.Fatalf("data: %q %v %s %s range=%q %+v", data, err, method, path, rangeHeader, primary)
	}
	for _, tc := range []struct {
		first, last int64
		want        string
	}{
		{0, 9, "bytes=0-9"},
		{10, -1, "bytes=10-"},
		{-5, 0, "bytes=-5"},
	} {
		data, err = c.SleepClipDataRange(ctx, u, 11, tc.first, tc.last)
		if err != nil || string(data) != "RIFF-audio" || rangeHeader != tc.want || path != Prefix+"/users/5/sleep/clips/11/data" {
			t.Fatalf("range %d,%d: %q %v range=%q %s", tc.first, tc.last, data, err, rangeHeader, path)
		}
	}

	items, err := c.ListUnassignedSleepClips(ctx, dev, from, to)
	if err != nil || len(items) != 1 || items[0].ID != 12 || method != "GET" || path != base+"/sleep/clips/unassigned" ||
		query != wantQuery || primary.Scope != ScopeDeviceSleep || primary.Device != dev || target.Subject != 0 {
		t.Fatalf("unassigned: %+v %v %s %s ?%s %+v %+v", items, err, method, path, query, primary, target)
	}
	n, err := c.ClaimSleepClips(ctx, dev, from, to, 9)
	if err != nil || n != 2 || method != "POST" || path != base+"/sleep/clips/unassigned/claim" ||
		primary.Scope != ScopeDeviceSleep || primary.Device != dev || target.Scope != ScopeWrite || target.Subject != 9 ||
		!strings.Contains(body, `"from":"2026-01-02T03:04:05Z"`) {
		t.Fatalf("claim: %d %v %s %s %s %+v %+v", n, err, method, path, body, primary, target)
	}
	n, err = c.DeleteUnassignedSleepClips(ctx, dev, from, to)
	if err != nil || n != 1 || method != "DELETE" || path != base+"/sleep/clips/unassigned" ||
		query != wantQuery || primary.Scope != ScopeDeviceSleep || primary.Device != dev {
		t.Fatalf("delete unassigned: %d %v %s %s ?%s %+v", n, err, method, path, query, primary)
	}
	if err := c.DeleteSleepClip(ctx, u, 11); err != nil || method != "DELETE" || path != Prefix+"/users/5/sleep/clips/11" ||
		primary.Scope != ScopeWrite || primary.Subject != 5 {
		t.Fatalf("delete: %v %s %s %+v", err, method, path, primary)
	}
	if err := c.DeleteSleepClipRef(ctx, dev, "c 1"); err != nil || method != "DELETE" ||
		path != Prefix+"/devices/device:7/sleep/clips/c%201" || primary.Scope != ScopeDeviceSleep ||
		primary.Subject != 0 || primary.Device != dev {
		t.Fatalf("delete ref: %v %s %s %+v", err, method, path, primary)
	}
	n, err = c.PurgeSleepClips(ctx, 0)
	if err != nil || n != 4 || method != "POST" || path != Prefix+"/sleep/clips/purge" ||
		primary.Scope != ScopeAdmin || primary.Subject != 0 || !strings.Contains(body, `"days":0`) {
		t.Fatalf("purge: %d %v %s %s %+v", n, err, path, body, primary)
	}
}

func TestSleepClipCallsReportAFailingService(t *testing.T) {
	ctx := context.Background()
	c := newClientFor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"code":"conflict","message":"already exists"}`))
	})
	u := Subject{ID: 5}
	from := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	to := from.Add(time.Hour)
	if _, err := c.PutSleepClip(ctx, "device:7", 0, SleepClipPutRequest{ClipID: "c"}); !errors.Is(err, ErrConflict) {
		t.Errorf("put: %v", err)
	}
	if _, err := c.ListSleepClips(ctx, u, from, to); !errors.Is(err, ErrConflict) {
		t.Errorf("list: %v", err)
	}
	if _, err := c.SleepClipData(ctx, u, 1); !errors.Is(err, ErrConflict) {
		t.Errorf("data: %v", err)
	}
	if _, err := c.SleepClipDataRange(ctx, u, 1, 0, 1); !errors.Is(err, ErrConflict) {
		t.Errorf("range: %v", err)
	}
	if _, err := c.ListUnassignedSleepClips(ctx, "device:7", from, to); !errors.Is(err, ErrConflict) {
		t.Errorf("unassigned: %v", err)
	}
	if _, err := c.ClaimSleepClips(ctx, "device:7", from, to, 9); !errors.Is(err, ErrConflict) {
		t.Errorf("claim: %v", err)
	}
	if _, err := c.DeleteUnassignedSleepClips(ctx, "device:7", from, to); !errors.Is(err, ErrConflict) {
		t.Errorf("delete unassigned: %v", err)
	}
	if err := c.DeleteSleepClip(ctx, u, 1); !errors.Is(err, ErrConflict) {
		t.Errorf("delete: %v", err)
	}
	if err := c.DeleteSleepClipRef(ctx, "device:7", "c1"); !errors.Is(err, ErrConflict) {
		t.Errorf("delete ref: %v", err)
	}
	if _, err := c.PurgeSleepClips(ctx, 7); !errors.Is(err, ErrConflict) {
		t.Errorf("purge: %v", err)
	}
}
