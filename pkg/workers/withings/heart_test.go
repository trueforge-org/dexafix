package withings

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
)

// heartFake answers the heart, activity, sleep and intraday calls. reply returns the body for a call,
// or ok=false to refuse it with an API status that is not retried.
type heartFake struct {
	mu    sync.Mutex
	calls []string
	forms []url.Values
	reply func(path string, form url.Values) (body any, ok bool)
}

func (h *heartFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	_ = r.ParseForm()
	name := r.URL.Path + "?" + r.PostForm.Get("action")
	h.calls = append(h.calls, name)
	h.forms = append(h.forms, r.PostForm)
	body, ok := h.reply(r.URL.Path, r.PostForm)
	if !ok {
		_, _ = w.Write([]byte(`{"status":293,"error":"refused"}`))
		return
	}
	b, _ := json.Marshal(map[string]any{"status": 0, "body": body})
	_, _ = w.Write(b)
}

func (h *heartFake) count(name string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, c := range h.calls {
		if c == name {
			n++
		}
	}
	return n
}

func heartWorker(t *testing.T, reply func(path string, form url.Values) (any, bool)) (*Worker, *heartFake) {
	t.Helper()
	w, _, _ := setup(t)
	h := &heartFake{reply: reply}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	w.cfg.APIBase = srv.URL
	return w, h
}

type cancelAfter struct {
	rt     http.RoundTripper
	cancel context.CancelFunc
}

func (c cancelAfter) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := c.rt.RoundTrip(r)
	c.cancel() // the answer arrives whole, then the job ends: the next pause sees it
	return resp, err
}

// endJobAfterFirstAnswer makes the job's context end right after the first answer was received.
func endJobAfterFirstAnswer(w *Worker) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	w.http = &http.Client{Transport: cancelAfter{rt: http.DefaultTransport, cancel: cancel}}
	return ctx
}

func raw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func TestHasScopeSplitsOnCommasAndSpaces(t *testing.T) {
	for scopes, want := range map[string]bool{
		"user.metrics,user.activity": true,
		"user.metrics user.activity": true,
		"user.activity":              true,
		"user.metrics,user.info":     false,
		"":                           false,
		"user.activity2":             false,
	} {
		if got := hasScope(scopes, ScopeActivity); got != want {
			t.Errorf("hasScope(%q) = %v, want %v", scopes, got, want)
		}
	}
}

func TestPause(t *testing.T) {
	live := context.Background()
	canceled, cancel := context.WithCancel(live)
	cancel()
	t.Run("no delay returns at once, with the context's error if it ended", func(t *testing.T) {
		if err := pause(live, 0); err != nil {
			t.Fatal(err)
		}
		if err := pause(canceled, 0); !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("a delay waits it out", func(t *testing.T) {
		if err := pause(live, time.Millisecond); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a canceled context ends a long delay", func(t *testing.T) {
		if err := pause(canceled, time.Hour); !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestCompactRawCompactsAndDropsWhatIsTooLarge(t *testing.T) {
	if got := string(compactRaw(json.RawMessage("{ \"a\": 1,\n \"b\": [ 2 ] }"))); got != `{"a":1,"b":[2]}` {
		t.Fatalf("compacted: %s", got)
	}
	big := json.RawMessage(`{"x":"` + strings.Repeat("a", models.MaxMeasurementRaw) + `"}`)
	if got := compactRaw(big); got != nil {
		t.Fatalf("an oversized group must be dropped, got %d bytes", len(got))
	}
}

func heartEntry(ts int64, signal int64, afib *int, hr *int, device string) map[string]any {
	e := map[string]any{"timestamp": ts, "deviceid": device}
	if hr != nil {
		e["heart_rate"] = *hr
	}
	if signal != 0 || afib != nil {
		ecg := map[string]any{"signalid": signal}
		if afib != nil {
			ecg["afib"] = *afib
		}
		e["ecg"] = ecg
	}
	return e
}

func TestGetECGListsPagesAndFetchesSignals(t *testing.T) {
	w, h := heartWorker(t, func(path string, form url.Values) (any, bool) {
		if path != "/v2/heart" {
			return nil, false
		}
		if form.Get("action") == "get" {
			switch form.Get("signalid") {
			case "11":
				return map[string]any{"signal": []float64{0.1, 0.2, 0.3}, "sampling_frequency": 512, "wearposition": 2}, true
			case "12":
				return nil, false // cannot be fetched: tried again with the next import
			case "13":
				return map[string]any{"signal": []float64{}, "sampling_frequency": 512}, true
			case "14":
				return map[string]any{"signal": []float64{1}, "sampling_frequency": 0}, true
			case "15":
				return map[string]any{"signal": make([]float64, models.MaxECGSamples+1), "sampling_frequency": 512}, true
			}
			return map[string]any{"signal": []float64{5}, "sampling_frequency": 100}, true
		}
		if form.Get("offset") == "" {
			return map[string]any{"series": []any{
				heartEntry(1000, 11, intp(1), intp(72), "dev"),
				heartEntry(900, 12, nil, nil, ""),
				"not an object",
				map[string]any{"timestamp": 0},
				heartEntry(950, 0, nil, intp(60), ""), // no ECG: nothing to take
			}, "more": true, "offset": 5}, true
		}
		return map[string]any{"series": []any{
			heartEntry(800, 13, nil, intp(0), ""), // no values at all, so no measurement, still a signal
			heartEntry(700, 14, intp(0), nil, ""),
			heartEntry(600, 15, nil, intp(50), ""),
			heartEntry(500, 16, intp(2), nil, ""), // known
		}}, true
	})
	o := extraOptions{maxECG: 100, known: map[string]bool{"16": true}}
	var x extras
	start, end := ts("2026-03-01T00:00"), ts("2026-03-02T00:00")
	if err := w.getECG(context.Background(), "at", start, end, o, &x); err != nil {
		t.Fatal(err)
	}
	if h.forms[0].Get("startdate") != strconv.FormatInt(start.Unix(), 10) || h.forms[0].Get("enddate") != strconv.FormatInt(end.Unix(), 10) || h.forms[0].Has("offset") {
		t.Fatalf("first list request: %v", h.forms[0])
	}
	if h.forms[1].Get("offset") != "5" {
		t.Fatalf("second list request must carry the offset: %v", h.forms[1])
	}
	// Measurements: signals 11 (both values), 14 (afib 0), 15 (rate), 16 (afib 2); newest first.
	var ids []string
	for _, m := range x.measurements {
		ids = append(ids, m.ExternalID)
	}
	if strings.Join(ids, ",") != "ecg:11,ecg:14,ecg:15,ecg:16" {
		t.Fatalf("measurements: %v", ids)
	}
	m := x.measurements[0]
	if m.Values["ecg_afib_class"] != 1 || m.Values["ecg_heart_rate_bpm"] != 72 || m.Device == nil || m.Device.ID != "dev" ||
		!m.MeasuredAt.Equal(time.Unix(1000, 0)) || m.Source != Provider || len(m.Raw) == 0 {
		t.Fatalf("first measurement: %+v", m)
	}
	if m := x.measurements[1]; m.Device != nil {
		t.Fatalf("an entry without a device id has no device: %+v", m)
	}
	// Series: only 11 is a usable signal; 12 failed, 13 empty, 14 no rate, 15 too long, 16 known.
	if len(x.series) != 1 {
		t.Fatalf("series: %+v", x.series)
	}
	s := x.series[0]
	if s.ExternalID != "11" || s.Kind != models.SeriesECG || s.SamplingHz != 512 || s.WearPosition == nil || *s.WearPosition != 2 ||
		len(s.Samples) != 3 || s.Values["ecg_afib_class"] != 1 || !s.MeasuredAt.Equal(time.Unix(1000, 0)) {
		t.Fatalf("series: %+v", s)
	}
	if h.count("/v2/heart?get") != 5 {
		t.Fatalf("signals 11..15 are fetched, 16 is known: %v", h.calls)
	}
}

func TestGetECGStopsFetchingSignalsAtTheCap(t *testing.T) {
	w, h := heartWorker(t, func(path string, form url.Values) (any, bool) {
		if form.Get("action") == "get" {
			return map[string]any{"signal": []float64{1}, "sampling_frequency": 100}, true
		}
		return map[string]any{"series": []any{
			heartEntry(100, 1, nil, intp(60), ""), heartEntry(300, 3, nil, intp(60), ""), heartEntry(200, 2, nil, intp(60), ""),
		}}, true
	})
	var x extras
	if err := w.getECG(context.Background(), "at", time.Time{}, time.Time{}, extraOptions{maxECG: 2}, &x); err != nil {
		t.Fatal(err)
	}
	if len(x.measurements) != 3 {
		t.Fatalf("every listed ECG keeps its values: %d", len(x.measurements))
	}
	if len(x.series) != 2 || x.series[0].ExternalID != "3" || x.series[1].ExternalID != "2" {
		t.Fatalf("the two newest signals only: %+v", x.series)
	}
	if h.count("/v2/heart?get") != 2 {
		t.Fatalf("calls: %v", h.calls)
	}
}

func TestGetECGFailures(t *testing.T) {
	t.Run("the list is refused", func(t *testing.T) {
		w, _ := heartWorker(t, func(string, url.Values) (any, bool) { return nil, false })
		var x extras
		if err := w.getECG(context.Background(), "at", time.Time{}, time.Time{}, extraOptions{}, &x); err == nil {
			t.Fatal("expected an error")
		}
	})
	t.Run("the list never stops saying there is more", func(t *testing.T) {
		w, h := heartWorker(t, func(string, url.Values) (any, bool) {
			return map[string]any{"series": []any{}, "more": true, "offset": 1}, true
		})
		var x extras
		err := w.getECG(context.Background(), "at", time.Time{}, time.Time{}, extraOptions{}, &x)
		if err == nil || !strings.Contains(err.Error(), "too many pages") || len(h.calls) != maxExtraPages {
			t.Fatalf("got %v after %d calls", err, len(h.calls))
		}
	})
	t.Run("the job is canceled in the pause before a signal", func(t *testing.T) {
		w, _ := heartWorker(t, func(string, url.Values) (any, bool) {
			return map[string]any{"series": []any{heartEntry(100, 1, nil, intp(60), "")}}, true
		})
		ctx := endJobAfterFirstAnswer(w)
		var x extras
		if err := w.getECG(ctx, "at", time.Time{}, time.Time{}, extraOptions{maxECG: 5, delay: time.Hour}, &x); !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("the job is canceled while a signal is fetched", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		w, _ := heartWorker(t, func(_ string, form url.Values) (any, bool) {
			if form.Get("action") == "get" {
				cancel()
				return nil, false
			}
			return map[string]any{"series": []any{heartEntry(100, 1, nil, intp(60), "")}}, true
		})
		var x extras
		if err := w.getECG(ctx, "at", time.Time{}, time.Time{}, extraOptions{maxECG: 5}, &x); !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestYmdChunksSplitTheRangeInSpansOfAtMost190Days(t *testing.T) {
	w, _, _ := setup(t)
	w.now = func() time.Time { return ts("2026-03-10T08:00") }
	zone := time.UTC
	t.Run("a short range is one span", func(t *testing.T) {
		got := w.ymdChunks(ts("2026-03-01T05:00"), ts("2026-03-03T23:00"), zone)
		if len(got) != 1 || got[0] != [2]string{"2026-03-01", "2026-03-03"} {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("a long range is cut without a gap or an overlap", func(t *testing.T) {
		got := w.ymdChunks(ts("2025-01-01T00:00"), ts("2026-01-01T00:00"), zone)
		if len(got) != 2 || got[0] != [2]string{"2025-01-01", "2025-07-09"} || got[1] != [2]string{"2025-07-10", "2026-01-01"} {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("open ends are ten years back and now", func(t *testing.T) {
		got := w.ymdChunks(time.Time{}, time.Time{}, zone)
		if got[0][0] != "2016-03-10" || got[len(got)-1][1] != "2026-03-10" {
			t.Fatalf("got %v … %v", got[0], got[len(got)-1])
		}
	})
	t.Run("the days are the zone's days", func(t *testing.T) {
		tokyo, _ := time.LoadLocation("Asia/Tokyo")
		got := w.ymdChunks(ts("2026-03-01T20:00"), ts("2026-03-02T05:00"), tokyo)
		if len(got) != 1 || got[0] != [2]string{"2026-03-02", "2026-03-02"} {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("an end before the start gives nothing", func(t *testing.T) {
		if got := w.ymdChunks(ts("2026-03-05T00:00"), ts("2026-03-01T00:00"), zone); len(got) != 0 {
			t.Fatalf("got %v", got)
		}
	})
}

func TestRateIsRoundedAndNeedsAPositiveValue(t *testing.T) {
	v := func(f float64) *float64 { return &f }
	if r, ok := rate(v(61.26)); !ok || r != 61.3 {
		t.Fatalf("%v %v", r, ok)
	}
	for _, in := range []*float64{nil, v(0), v(-3)} {
		if _, ok := rate(in); ok {
			t.Fatalf("%v is no measurement", in)
		}
	}
}

func TestMapActivity(t *testing.T) {
	zone := time.UTC
	t.Run("rates and zones become values of the day, at noon in its time zone", func(t *testing.T) {
		r := raw(map[string]any{"date": "2026-03-01", "timezone": "Europe/Paris", "hr_average": 61.26, "hr_min": 0, "hr_max": 150,
			"hr_zone_0": 100.4, "hr_zone_1": 0, "hr_zone_2": 86401, "hr_zone_3": -1})
		m, ok := mapActivity(r, zone)
		if !ok {
			t.Fatal("expected a measurement")
		}
		want := map[string]float64{"activity_hr_average_bpm": 61.3, "activity_hr_max_bpm": 150, "activity_hr_zone_0_s": 100, "activity_hr_zone_1_s": 0}
		if len(m.Values) != len(want) {
			t.Fatalf("values: %v", m.Values)
		}
		for k, v := range want {
			if m.Values[k] != v {
				t.Fatalf("%s = %v, values %v", k, m.Values[k], m.Values)
			}
		}
		if m.ExternalID != "activity:2026-03-01" || m.Timezone != "Europe/Paris" || !m.MeasuredAt.Equal(time.Date(2026, 3, 1, 11, 0, 0, 0, time.UTC)) ||
			m.Source != Provider || m.Method != models.MethodDevice || len(m.Raw) == 0 {
			t.Fatalf("measurement: %+v", m)
		}
	})
	t.Run("an unknown or missing time zone falls back to the user's", func(t *testing.T) {
		for _, tz := range []string{"", "Nowhere/Land"} {
			m, ok := mapActivity(raw(map[string]any{"date": "2026-03-01", "timezone": tz, "hr_min": 50}), zone)
			if !ok || !m.MeasuredAt.Equal(time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)) {
				t.Fatalf("%q: %+v %v", tz, m, ok)
			}
		}
	})
	t.Run("what is not a day with values is skipped", func(t *testing.T) {
		for name, in := range map[string]json.RawMessage{
			"not json":    json.RawMessage(`[1]`),
			"bad date":    raw(map[string]any{"date": "01/03/2026", "hr_min": 50}),
			"no values":   raw(map[string]any{"date": "2026-03-01", "hr_min": 0}),
			"zone is big": raw(map[string]any{"date": "2026-03-01", "hr_zone_0": 90000}),
		} {
			if _, ok := mapActivity(in, zone); ok {
				t.Errorf("%s must be skipped", name)
			}
		}
	})
}

func TestGetActivityPagesAndChunks(t *testing.T) {
	w, h := heartWorker(t, func(path string, form url.Values) (any, bool) {
		if path != "/v2/measure" || form.Get("action") != "getactivity" {
			return nil, false
		}
		if form.Get("startdateymd") == "2025-01-01" {
			if form.Get("offset") == "" {
				return map[string]any{"activities": []any{
					map[string]any{"date": "2025-01-02", "hr_average": 60},
					map[string]any{"date": "bad", "hr_average": 60},
				}, "more": true, "offset": 7}, true
			}
			return map[string]any{"activities": []any{map[string]any{"date": "2025-01-03", "hr_average": 62}}}, true
		}
		return map[string]any{"activities": []any{map[string]any{"date": "2025-12-30", "hr_max": 170}}}, true
	})
	var x extras
	err := w.getActivity(context.Background(), "at", ts("2025-01-01T00:00"), ts("2026-01-01T00:00"), extraOptions{zone: time.UTC}, &x)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range x.measurements {
		ids = append(ids, m.ExternalID)
	}
	if strings.Join(ids, ",") != "activity:2025-01-02,activity:2025-01-03,activity:2025-12-30" {
		t.Fatalf("ids: %v", ids)
	}
	if h.forms[0].Get("data_fields") != "hr_average,hr_min,hr_max,hr_zone_0,hr_zone_1,hr_zone_2,hr_zone_3" || h.forms[1].Get("offset") != "7" ||
		h.forms[2].Get("startdateymd") != "2025-07-10" || h.forms[2].Has("offset") {
		t.Fatalf("requests: %v", h.forms)
	}
}

func TestGetActivityFailures(t *testing.T) {
	o := extraOptions{zone: time.UTC}
	start, end := ts("2026-03-01T00:00"), ts("2026-03-02T00:00")
	t.Run("the call is refused and nothing is added", func(t *testing.T) {
		w, _ := heartWorker(t, func(string, url.Values) (any, bool) { return nil, false })
		var x extras
		if err := w.getActivity(context.Background(), "at", start, end, o, &x); err == nil || len(x.measurements) != 0 {
			t.Fatalf("got %v, %+v", err, x)
		}
	})
	t.Run("it never stops saying there is more", func(t *testing.T) {
		w, h := heartWorker(t, func(string, url.Values) (any, bool) {
			return map[string]any{"activities": []any{}, "more": true, "offset": 1}, true
		})
		var x extras
		err := w.getActivity(context.Background(), "at", start, end, o, &x)
		if err == nil || !strings.Contains(err.Error(), "too many pages") || len(h.calls) != maxExtraPages {
			t.Fatalf("got %v after %d calls", err, len(h.calls))
		}
	})
	t.Run("the job is canceled in the pause after a span", func(t *testing.T) {
		w, _ := heartWorker(t, func(string, url.Values) (any, bool) { return map[string]any{"activities": []any{}}, true })
		ctx := endJobAfterFirstAnswer(w)
		var x extras
		o := o
		o.delay = time.Hour
		if err := w.getActivity(ctx, "at", start, end, o, &x); !errors.Is(err, context.Canceled) || len(x.measurements) != 0 {
			t.Fatalf("got %v, %+v", err, x)
		}
	})
}

func TestMapSleep(t *testing.T) {
	t.Run("a night becomes values at its end", func(t *testing.T) {
		r := raw(map[string]any{"id": 42, "timezone": "Europe/Paris", "enddate": 1772000000, "data": map[string]any{
			"hr_average": 55.55, "hr_min": 48, "hr_max": 0, "rr_average": 14.04, "rr_min": 12, "rr_max": 18}})
		m, ok := mapSleep(r)
		if !ok {
			t.Fatal("expected a measurement")
		}
		want := map[string]float64{"sleep_hr_average_bpm": 55.6, "sleep_hr_min_bpm": 48, "sleep_rr_average": 14, "sleep_rr_min": 12, "sleep_rr_max": 18}
		if len(m.Values) != len(want) {
			t.Fatalf("values: %v", m.Values)
		}
		for k, v := range want {
			if m.Values[k] != v {
				t.Fatalf("%s = %v, values %v", k, m.Values[k], m.Values)
			}
		}
		if m.ExternalID != "sleep:42" || m.Timezone != "Europe/Paris" || !m.MeasuredAt.Equal(time.Unix(1772000000, 0)) || len(m.Raw) == 0 || m.Source != Provider {
			t.Fatalf("measurement: %+v", m)
		}
	})
	t.Run("what lacks an id, an end or any value is skipped", func(t *testing.T) {
		for name, in := range map[string]json.RawMessage{
			"not json":  json.RawMessage(`"x"`),
			"no id":     raw(map[string]any{"enddate": 10, "data": map[string]any{"hr_min": 50}}),
			"no end":    raw(map[string]any{"id": 1, "data": map[string]any{"hr_min": 50}}),
			"no values": raw(map[string]any{"id": 1, "enddate": 10, "data": map[string]any{"hr_min": 0}}),
		} {
			if _, ok := mapSleep(in); ok {
				t.Errorf("%s must be skipped", name)
			}
		}
	})
}

func TestGetSleepPagesChunksAndFails(t *testing.T) {
	o := extraOptions{zone: time.UTC}
	night := func(id, end int64) map[string]any {
		return map[string]any{"id": id, "enddate": end, "data": map[string]any{"hr_min": 50}}
	}
	t.Run("pages and chunks", func(t *testing.T) {
		w, h := heartWorker(t, func(path string, form url.Values) (any, bool) {
			if path != "/v2/sleep" || form.Get("action") != "getsummary" {
				return nil, false
			}
			switch {
			case form.Get("startdateymd") == "2025-07-10":
				return map[string]any{"series": []any{night(3, 300)}}, true
			case form.Get("offset") == "":
				return map[string]any{"series": []any{night(1, 100), map[string]any{"id": 0}}, "more": true, "offset": 3}, true
			}
			return map[string]any{"series": []any{night(2, 200)}}, true
		})
		var x extras
		if err := w.getSleep(context.Background(), "at", ts("2025-01-01T00:00"), ts("2026-01-01T00:00"), o, &x); err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, m := range x.measurements {
			ids = append(ids, m.ExternalID)
		}
		if strings.Join(ids, ",") != "sleep:1,sleep:2,sleep:3" || h.forms[1].Get("offset") != "3" ||
			h.forms[0].Get("data_fields") != "hr_average,hr_min,hr_max,rr_average,rr_min,rr_max" {
			t.Fatalf("ids %v, requests %v", ids, h.forms)
		}
	})
	start, end := ts("2026-03-01T00:00"), ts("2026-03-02T00:00")
	t.Run("the call is refused", func(t *testing.T) {
		w, _ := heartWorker(t, func(string, url.Values) (any, bool) { return nil, false })
		var x extras
		if err := w.getSleep(context.Background(), "at", start, end, o, &x); err == nil || len(x.measurements) != 0 {
			t.Fatalf("got %v, %+v", err, x)
		}
	})
	t.Run("it never stops saying there is more", func(t *testing.T) {
		w, h := heartWorker(t, func(string, url.Values) (any, bool) {
			return map[string]any{"series": []any{}, "more": true, "offset": 1}, true
		})
		var x extras
		err := w.getSleep(context.Background(), "at", start, end, o, &x)
		if err == nil || !strings.Contains(err.Error(), "too many pages") || len(h.calls) != maxExtraPages {
			t.Fatalf("got %v after %d calls", err, len(h.calls))
		}
	})
	t.Run("the job is canceled in the pause after a span", func(t *testing.T) {
		w, _ := heartWorker(t, func(string, url.Values) (any, bool) { return map[string]any{"series": []any{}}, true })
		ctx := endJobAfterFirstAnswer(w)
		var x extras
		o := o
		o.delay = time.Hour
		if err := w.getSleep(ctx, "at", start, end, o, &x); !errors.Is(err, context.Canceled) || len(x.measurements) != 0 {
			t.Fatalf("got %v, %+v", err, x)
		}
	})
}

func TestMapIntraday(t *testing.T) {
	day := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	hr := func(v float64) struct {
		HeartRate *float64 `json:"heart_rate"`
	} {
		return struct {
			HeartRate *float64 `json:"heart_rate"`
		}{&v}
	}
	type entry = struct {
		HeartRate *float64 `json:"heart_rate"`
	}
	t.Run("points are sorted and what is not a heart rate is dropped", func(t *testing.T) {
		b := intradayBody{Series: map[string]entry{"300": hr(70), "100": hr(60), "x": hr(80), "200": {}, "400": hr(0), "500": hr(401)}}
		s, ok := mapIntraday(b, day)
		if !ok || len(s.Points) != 2 || s.Points[0] != (models.SeriesPoint{T: 100, V: 60}) || s.Points[1] != (models.SeriesPoint{T: 300, V: 70}) {
			t.Fatalf("series: %+v %v", s, ok)
		}
		if s.Kind != models.SeriesHRIntraday || s.ExternalID != "2026-03-01" || !s.MeasuredAt.Equal(day) || s.Source != Provider {
			t.Fatalf("series: %+v", s)
		}
	})
	t.Run("no usable point is no series", func(t *testing.T) {
		if _, ok := mapIntraday(intradayBody{Series: map[string]entry{"1": hr(0)}}, day); ok {
			t.Fatal("expected none")
		}
	})
	t.Run("more than the limit is averaged in equal groups", func(t *testing.T) {
		b := intradayBody{Series: map[string]entry{}}
		for i := 0; i < 2*models.MaxIntradayPoints+1; i++ { // 4001 points: groups of 3, the last has two
			b.Series[strconv.Itoa(1000+i)] = hr(60 + float64(i%3))
		}
		s, ok := mapIntraday(b, day)
		if !ok || len(s.Points) != 1334 {
			t.Fatalf("got %d points", len(s.Points))
		}
		if s.Points[0] != (models.SeriesPoint{T: 1000, V: 61}) || s.Points[1].T != 1003 || s.Points[1].V != 61 || s.Points[1333] != (models.SeriesPoint{T: 4999, V: 60.5}) {
			t.Fatalf("points: %v %v %v", s.Points[0], s.Points[1], s.Points[1333])
		}
	})
}

func TestGetIntradayAsksForOneDayPerCall(t *testing.T) {
	zone, _ := time.LoadLocation("Europe/Paris")
	w, h := heartWorker(t, func(path string, form url.Values) (any, bool) {
		if path != "/v2/measure" || form.Get("action") != "getintradayactivity" {
			return nil, false
		}
		if form.Get("startdate") == strconv.FormatInt(time.Date(2026, 3, 3, 0, 0, 0, 0, zone).Unix(), 10) {
			return map[string]any{"series": map[string]any{}}, true // an empty day adds nothing
		}
		return map[string]any{"series": map[string]any{"1772000000": map[string]any{"heart_rate": 64}}}, true
	})
	var x extras
	o := extraOptions{zone: zone, intradayDays: 30}
	// The range is three days; the cap of 30 days does not bite.
	if err := w.getIntraday(context.Background(), "at", ts("2026-03-01T10:00"), ts("2026-03-03T10:00"), o, &x); err != nil {
		t.Fatal(err)
	}
	if len(h.calls) != 3 || len(x.series) != 2 {
		t.Fatalf("calls %v, series %d", h.calls, len(x.series))
	}
	first := h.forms[0]
	day := time.Date(2026, 3, 3, 0, 0, 0, 0, zone)
	if first.Get("startdate") != strconv.FormatInt(day.Unix(), 10) || first.Get("enddate") != strconv.FormatInt(day.AddDate(0, 0, 1).Unix()-1, 10) || first.Get("data_fields") != "heart_rate" {
		t.Fatalf("first request: %v", first)
	}
	if x.series[0].ExternalID != "2026-03-02" || x.series[1].ExternalID != "2026-03-01" {
		t.Fatalf("series: %+v", x.series)
	}
}

func TestGetIntradayLimits(t *testing.T) {
	one := func(string, url.Values) (any, bool) { return map[string]any{"series": map[string]any{}}, true }
	t.Run("the administrator's number of days bounds the look back from now", func(t *testing.T) {
		w, h := heartWorker(t, one)
		w.now = func() time.Time { return ts("2026-03-10T08:00") }
		var x extras
		if err := w.getIntraday(context.Background(), "at", time.Time{}, time.Time{}, extraOptions{zone: time.UTC, intradayDays: 4}, &x); err != nil {
			t.Fatal(err)
		}
		if len(h.calls) != 4 || h.forms[3].Get("startdate") != strconv.FormatInt(ts("2026-03-07T00:00").Unix(), 10) {
			t.Fatalf("calls %d, last %v", len(h.calls), h.forms[len(h.forms)-1])
		}
	})
	t.Run("zero days switches it off", func(t *testing.T) {
		w, h := heartWorker(t, one)
		var x extras
		if err := w.getIntraday(context.Background(), "at", time.Time{}, time.Time{}, extraOptions{zone: time.UTC}, &x); err != nil || len(h.calls) != 0 {
			t.Fatalf("got %v after %d calls", err, len(h.calls))
		}
	})
	t.Run("a start before the cap does not widen it", func(t *testing.T) {
		w, h := heartWorker(t, one)
		var x extras
		err := w.getIntraday(context.Background(), "at", ts("2020-01-01T00:00"), ts("2026-03-10T08:00"), extraOptions{zone: time.UTC, intradayDays: 2}, &x)
		if err != nil || len(h.calls) != 2 {
			t.Fatalf("got %v after %d calls", err, len(h.calls))
		}
	})
	t.Run("the call is refused", func(t *testing.T) {
		w, _ := heartWorker(t, func(string, url.Values) (any, bool) { return nil, false })
		var x extras
		if err := w.getIntraday(context.Background(), "at", time.Time{}, ts("2026-03-10T08:00"), extraOptions{zone: time.UTC, intradayDays: 1}, &x); err == nil {
			t.Fatal("expected an error")
		}
	})
	t.Run("the job is canceled in the pause after a day", func(t *testing.T) {
		w, _ := heartWorker(t, one)
		ctx := endJobAfterFirstAnswer(w)
		var x extras
		if err := w.getIntraday(ctx, "at", time.Time{}, ts("2026-03-10T08:00"), extraOptions{zone: time.UTC, intradayDays: 1, delay: time.Hour}, &x); !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v", err)
		}
	})
}

// A full fake for fetchExtras: every family answers, unless it is listed in refuse.
func fullHeartFake(refuse map[string]bool) func(string, url.Values) (any, bool) {
	return func(path string, form url.Values) (any, bool) {
		key := path + "?" + form.Get("action")
		if refuse[key] {
			return nil, false
		}
		switch key {
		case "/v2/heart?list":
			return map[string]any{"series": []any{heartEntry(1000, 11, intp(0), intp(70), "")}}, true
		case "/v2/heart?get":
			return map[string]any{"signal": []float64{1, 2}, "sampling_frequency": 300}, true
		case "/v2/measure?getactivity":
			return map[string]any{"activities": []any{map[string]any{"date": "2026-03-01", "hr_average": 60}}}, true
		case "/v2/sleep?getsummary":
			return map[string]any{"series": []any{map[string]any{"id": 5, "enddate": 100, "data": map[string]any{"hr_min": 50}}}}, true
		case "/v2/measure?getintradayactivity":
			return map[string]any{"series": map[string]any{"1": map[string]any{"heart_rate": 64}}}, true
		}
		return nil, false
	}
}

func TestFetchExtras(t *testing.T) {
	start, end := ts("2026-03-01T00:00"), ts("2026-03-01T23:00")
	o := extraOptions{maxECG: 10, zone: time.UTC, intradayDays: 1, hasActivity: true}
	t.Run("every family that answered is listed, and its data kept", func(t *testing.T) {
		w, _ := heartWorker(t, fullHeartFake(nil))
		x, err := w.fetchExtras(context.Background(), "at", start, end, o)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(x.families, ",") != "ecg,activity,sleep" || len(x.measurements) != 3 || len(x.series) != 2 {
			t.Fatalf("families %v, %d measurements, %d series", x.families, len(x.measurements), len(x.series))
		}
	})
	t.Run("without the activity scope only the ECGs are asked for", func(t *testing.T) {
		w, h := heartWorker(t, fullHeartFake(nil))
		o := o
		o.hasActivity = false
		x, err := w.fetchExtras(context.Background(), "at", start, end, o)
		if err != nil || strings.Join(x.families, ",") != "ecg" || len(x.series) != 1 {
			t.Fatalf("got %v, %+v", err, x)
		}
		for _, c := range h.calls {
			if strings.HasPrefix(c, "/v2/sleep") || strings.Contains(c, "activity") {
				t.Fatalf("unexpected call %s", c)
			}
		}
	})
	for name, refused := range map[string]string{
		"ecg":      "/v2/heart?list",
		"activity": "/v2/measure?getactivity",
		"sleep":    "/v2/sleep?getsummary",
		"intraday": "/v2/measure?getintradayactivity",
	} {
		t.Run("a refused "+name+" call is left out without failing the import", func(t *testing.T) {
			w, _ := heartWorker(t, fullHeartFake(map[string]bool{refused: true}))
			x, err := w.fetchExtras(context.Background(), "at", start, end, o)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"ecg": "activity,sleep", "activity": "ecg,sleep", "sleep": "ecg,activity", "intraday": "ecg,activity,sleep"}[name]
			if strings.Join(x.families, ",") != want {
				t.Fatalf("families %v, want %s", x.families, want)
			}
			if name == "intraday" && len(x.series) != 1 {
				t.Fatalf("series: %d", len(x.series))
			}
		})
	}
	t.Run("a canceled job is an error from each call", func(t *testing.T) {
		for _, stop := range []string{"/v2/heart?list", "/v2/measure?getactivity", "/v2/sleep?getsummary", "/v2/measure?getintradayactivity"} {
			ctx, cancel := context.WithCancel(context.Background())
			inner := fullHeartFake(nil)
			w, _ := heartWorker(t, func(path string, form url.Values) (any, bool) {
				if path+"?"+form.Get("action") == stop {
					cancel()
					<-ctx.Done()
					time.Sleep(20 * time.Millisecond) // let the client see the end of its context first
					return nil, false
				}
				return inner(path, form)
			})
			if _, err := w.fetchExtras(ctx, "at", start, end, o); !errors.Is(err, context.Canceled) {
				t.Errorf("%s: got %v", stop, err)
			}
			cancel()
		}
	})
}

// The whole import: a family that fails is neither in the result nor does it fail the job.
func TestImportLeavesAFailingHeartFamilyOutOfTheFamilies(t *testing.T) {
	w, f, rec := setup(t)
	f.groups = []measureGroup{grp(1, "2026-03-01T07:00", 80500)}
	h := &heartFake{reply: fullHeartFake(map[string]bool{"/v2/sleep?getsummary": true})}
	mux := http.NewServeMux()
	for _, p := range []string{"/v2/heart", "/v2/sleep", "/v2/measure"} {
		mux.Handle(p, h)
	}
	mux.Handle("/", f)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	w.cfg.APIBase = srv.URL
	cfg := workerapi.KindConfig{Options: map[string]string{OptionRequestDelay: "0", OptionMaxECG: "5", OptionIntradayDays: "1"}}
	tk := fresh()
	tk.Scope = "user.metrics,user.activity"
	p := workerapi.ImportPayload{App: app, Credentials: creds(t, tk), KnownSeries: []string{"nothing"}}

	res, err := w.importWith(context.Background(), p, rec.save, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.Families, ",") != "meas,ecg,activity" {
		t.Fatalf("families: %v", res.Families)
	}
	var kinds []string
	for _, m := range res.Measurements {
		kinds = append(kinds, strings.SplitN(m.ExternalID, ":", 2)[0])
	}
	joined := strings.Join(kinds, ",")
	if !strings.Contains(joined, "ecg") || !strings.Contains(joined, "activity") || strings.Contains(joined, "sleep") {
		t.Fatalf("measurement ids: %v", kinds)
	}
	if len(res.Series) != 2 {
		t.Fatalf("series: %+v", res.Series)
	}

	t.Run("an old connection without the scope skips activity, sleep and intraday", func(t *testing.T) {
		before := len(h.calls)
		old := fresh() // scope has no user.activity
		res, err := w.importWith(context.Background(), workerapi.ImportPayload{App: app, Credentials: creds(t, old)}, rec.save, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(res.Families, ",") != "meas,ecg" || len(h.calls)-before != 2 {
			t.Fatalf("families %v, heart calls %v", res.Families, h.calls[before:])
		}
	})
	t.Run("a canceled job fails the import", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		h.reply = func(path string, form url.Values) (any, bool) {
			cancel()
			return nil, false
		}
		if _, err := w.importWith(ctx, p, rec.save, cfg); err == nil {
			t.Fatal("expected an error")
		}
	})
}
