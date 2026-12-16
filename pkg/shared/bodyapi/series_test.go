package bodyapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPointsAndSeriesCallsUseTheirPathsQueriesAndScopes(t *testing.T) {
	ctx := context.Background()
	var method, path, query string
	c := newClientFor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.Path, r.URL.RawQuery
		switch {
		case strings.HasSuffix(r.URL.Path, "/points"):
			w.Write([]byte(`{"items":[{"t":"2026-01-01T00:00:00Z","key":"heart_pulse_bpm","v":61}]}`))
		case strings.HasSuffix(r.URL.Path, "/series/ids"):
			w.Write([]byte(`{"items":["a","b"]}`))
		case strings.HasSuffix(r.URL.Path, "/series"):
			w.Write([]byte(`{"items":[{"id":3,"kind":"ecg","n":2}],"next":"cur"}`))
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.Write([]byte(`{"id":7,"kind":"ecg","samples":[1,2]}`))
		}
	})
	u := Subject{ID: 5}

	pts, err := c.Points(ctx, u, []string{"heart_pulse_bpm", "weight_kg"}, time.Time{})
	if err != nil || len(pts) != 1 || pts[0].V != 61 || method != "GET" || path != Prefix+"/users/5/measurements/points" || query != "keys=heart_pulse_bpm%2Cweight_kg" {
		t.Fatalf("points: %+v, %v, %s %s ?%s", pts, err, method, path, query)
	}
	since := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("x", 3600))
	if _, err := c.Points(ctx, u, []string{"weight_kg"}, since); err != nil || !strings.Contains(query, "since=2026-01-02T02%3A04%3A05Z") {
		t.Fatalf("points since: %v ?%s", err, query)
	}

	ss, next, err := c.Series(ctx, u, Page{Kind: "ecg", Limit: 1})
	if err != nil || next != "cur" || len(ss) != 1 || ss[0].N != 2 || path != Prefix+"/users/5/series" || !strings.Contains(query, "kind=ecg") {
		t.Fatalf("series: %+v, %q, %v, %s ?%s", ss, next, err, path, query)
	}
	ids, err := c.SeriesIDs(ctx, u, "withings", "ecg")
	if err != nil || len(ids) != 2 || path != Prefix+"/users/5/series/ids" || query != "kind=ecg&source=withings" {
		t.Fatalf("ids: %v, %v, %s ?%s", ids, err, path, query)
	}
	x, err := c.GetSeries(ctx, u, 7)
	if err != nil || x.ID != 7 || len(x.Samples) != 2 || path != Prefix+"/users/5/series/7" || method != "GET" {
		t.Fatalf("get: %+v, %v, %s", x, err, path)
	}
	if err := c.DeleteSeries(ctx, u, 7); err != nil || method != "DELETE" || path != Prefix+"/users/5/series/7" {
		t.Fatalf("delete: %v, %s %s", err, method, path)
	}
}

func TestPointsAndSeriesCallsReportAFailingService(t *testing.T) {
	ctx := context.Background()
	c := newClientFor(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "boom", 500) })
	u := Subject{ID: 5}
	if _, err := c.Points(ctx, u, []string{"weight_kg"}, time.Time{}); err == nil {
		t.Error("points: no error")
	}
	if _, _, err := c.Series(ctx, u, Page{}); err == nil {
		t.Error("series: no error")
	}
	if _, err := c.SeriesIDs(ctx, u, "s", "ecg"); err == nil {
		t.Error("ids: no error")
	}
	if _, err := c.GetSeries(ctx, u, 1); err == nil {
		t.Error("get: no error")
	}
	if err := c.DeleteSeries(ctx, u, 1); err == nil {
		t.Error("delete: no error")
	}
}
