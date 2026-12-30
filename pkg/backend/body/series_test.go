package bodybackend

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

func (f *faultyStore) UpsertSeries(ctx context.Context, userID int64, ss []models.Series) (int, error) {
	if err := f.err("UpsertSeries"); err != nil {
		return 0, err
	}
	return f.BodyStore.UpsertSeries(ctx, userID, ss)
}

func (f *faultyStore) SeriesExternalIDs(ctx context.Context, userID int64, source, kind string) ([]string, error) {
	if err := f.err("SeriesExternalIDs"); err != nil {
		return nil, err
	}
	return f.BodyStore.SeriesExternalIDs(ctx, userID, source, kind)
}

func (f *faultyStore) ListSeriesPage(ctx context.Context, userID int64, kind string, fl store.ListFilter) ([]models.Series, *store.Cursor, error) {
	if err := f.err("ListSeriesPage"); err != nil {
		return nil, nil, err
	}
	return f.BodyStore.ListSeriesPage(ctx, userID, kind, fl)
}

func (f *faultyStore) GetSeries(ctx context.Context, userID, id int64) (models.Series, error) {
	if err := f.err("GetSeries"); err != nil {
		return models.Series{}, err
	}
	return f.BodyStore.GetSeries(ctx, userID, id)
}

func (f *faultyStore) DeleteSeries(ctx context.Context, userID, id int64) error {
	if err := f.err("DeleteSeries"); err != nil {
		return err
	}
	return f.BodyStore.DeleteSeries(ctx, userID, id)
}

func ecg(id string, d int, samples ...float64) models.Series {
	return models.Series{Source: "demo", Kind: models.SeriesECG, ExternalID: id, MeasuredAt: day(d), SamplingHz: 500, Samples: samples,
		Values: map[string]float64{"ecg_heart_rate_bpm": 62}}
}

func intraday(id string, d int) models.Series {
	return models.Series{Source: "demo", Kind: models.SeriesHRIntraday, ExternalID: id, MeasuredAt: day(d),
		Points: []models.SeriesPoint{{T: day(d).Unix(), V: 60}, {T: day(d).Unix() + 10, V: 64}}}
}

func TestSeriesThroughTheClientAreImportedListedReadAndDeleted(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	alice, bob := r.sub(0), r.sub(1)
	res, err := r.client.Reconcile(ctx, alice, bodyapi.ReconcileRequest{Source: "demo", Series: []models.Series{ecg("1", 0, 0.1, 0.2, 0.3), intraday("2026-01-02", 1)}})
	if err != nil {
		t.Fatalf("import: %+v, %v", res, err)
	}
	all, next, err := r.client.Series(ctx, alice, bodyapi.Page{})
	if err != nil || next != "" || len(all) != 2 || all[0].Kind != models.SeriesHRIntraday || all[1].N != 3 || len(all[1].Samples) != 0 {
		t.Fatalf("all: %+v, %q, %v", all, next, err)
	}
	if only, _, err := r.client.Series(ctx, alice, bodyapi.Page{Kind: models.SeriesECG}); err != nil || len(only) != 1 || only[0].ExternalID != "1" {
		t.Fatalf("ecg only: %+v, %v", only, err)
	}
	page, next, err := r.client.Series(ctx, alice, bodyapi.Page{Limit: 1})
	if err != nil || len(page) != 1 || next == "" {
		t.Fatalf("first page: %+v, %q, %v", page, next, err)
	}
	if rest, next, err := r.client.Series(ctx, alice, bodyapi.Page{Limit: 1, Before: next}); err != nil || len(rest) != 1 || next != "" || rest[0].ExternalID != "1" {
		t.Fatalf("second page: %+v, %q, %v", rest, next, err)
	}
	if other, _, err := r.client.Series(ctx, bob, bodyapi.Page{}); err != nil || len(other) != 0 {
		t.Fatalf("another user sees %+v, %v", other, err)
	}
	ids, err := r.client.SeriesIDs(ctx, alice, "demo", models.SeriesECG)
	if err != nil || len(ids) != 1 || ids[0] != "1" {
		t.Fatalf("ids: %v, %v", ids, err)
	}
	if none, err := r.client.SeriesIDs(ctx, bob, "demo", models.SeriesECG); err != nil || none == nil || len(none) != 0 {
		t.Fatalf("another user's ids: %#v, %v", none, err)
	}
	got, err := r.client.GetSeries(ctx, alice, all[1].ID)
	if err != nil || len(got.Samples) != 3 || got.Samples[2] != 0.3 || got.Values["ecg_heart_rate_bpm"] != 62 {
		t.Fatalf("get: %+v, %v", got, err)
	}
	if _, err := r.client.GetSeries(ctx, bob, all[1].ID); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("another user's get: %v", err)
	}
	if err := r.client.DeleteSeries(ctx, bob, all[1].ID); err == nil {
		t.Error("another user deleted a series")
	}
	if err := r.client.DeleteSeries(ctx, alice, all[1].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.client.GetSeries(ctx, alice, all[1].ID); err == nil {
		t.Error("a deleted series is still there")
	}
	// an import of the same id replaces the series
	if _, err := r.client.Reconcile(ctx, alice, bodyapi.ReconcileRequest{Source: "demo", Series: []models.Series{intraday("2026-01-02", 1)}}); err != nil {
		t.Fatal(err)
	}
	if again, _, _ := r.client.Series(ctx, alice, bodyapi.Page{}); len(again) != 1 {
		t.Fatalf("a repeated import left %d series", len(again))
	}
}

func TestInvalidSeriesAreRefusedAgain(t *testing.T) {
	r, _ := newFaultRig(t)
	pos := func(n int) *int { return &n }
	mut := func(base models.Series, f func(*models.Series)) models.Series { f(&base); return base }
	many := func(n int) []float64 { return make([]float64, n) }
	points := func(n int) []models.SeriesPoint {
		p := make([]models.SeriesPoint, n)
		for i := range p {
			p[i] = models.SeriesPoint{T: day(0).Unix() + int64(i), V: 60}
		}
		return p
	}
	good, hr := ecg("1", 0, 1, 2), intraday("d", 0)
	for name, tc := range map[string]struct {
		x    models.Series
		want string
	}{
		"another source":             {mut(good, func(x *models.Series) { x.Source = "other" }), "needs the source"},
		"no id":                      {mut(good, func(x *models.Series) { x.ExternalID = "" }), "needs the source"},
		"a long id":                  {mut(good, func(x *models.Series) { x.ExternalID = strings.Repeat("x", 129) }), "needs the source"},
		"an unknown kind":            {mut(good, func(x *models.Series) { x.Kind = "x" }), "unknown kind"},
		"a time before 1900":         {mut(good, func(x *models.Series) { x.MeasuredAt = time.Date(1800, 1, 1, 0, 0, 0, 0, time.UTC) }), "measured_at"},
		"an ECG without samples":     {mut(good, func(x *models.Series) { x.Samples = nil }), "an ECG holds"},
		"an ECG with too many":       {mut(good, func(x *models.Series) { x.Samples = many(models.MaxECGSamples + 1) }), "an ECG holds"},
		"an ECG with points":         {mut(good, func(x *models.Series) { x.Points = points(1) }), "an ECG holds"},
		"an ECG without a frequency": {mut(good, func(x *models.Series) { x.SamplingHz = 0 }), "sampling_hz"},
		"an ECG with a huge rate":    {mut(good, func(x *models.Series) { x.SamplingHz = 10001 }), "sampling_hz"},
		"an ECG with a huge sample":  {mut(good, func(x *models.Series) { x.Samples = []float64{1e8} }), "a sample is out of range"},
		"a series without points":    {mut(hr, func(x *models.Series) { x.Points = nil }), "an intraday series holds"},
		"too many points":            {mut(hr, func(x *models.Series) { x.Points = points(models.MaxIntradayPoints + 1) }), "an intraday series holds"},
		"an intraday with samples":   {mut(hr, func(x *models.Series) { x.Samples = []float64{1} }), "an intraday series holds"},
		"a negative bpm":             {mut(hr, func(x *models.Series) { x.Points = []models.SeriesPoint{{T: day(0).Unix(), V: -1}} }), "a point is out of range"},
		"a bpm over 400":             {mut(hr, func(x *models.Series) { x.Points = []models.SeriesPoint{{T: day(0).Unix(), V: 401}} }), "a point is out of range"},
		"a point before 1900":        {mut(hr, func(x *models.Series) { x.Points = []models.SeriesPoint{{T: -5e9, V: 60}} }), "a point is out of range"},
		"five values": {mut(good, func(x *models.Series) {
			x.Values = map[string]float64{"a": 1, "b": 1, "c": 1, "d": 1, "e": 1}
		}), "at most 4 values"},
		"an unknown value":      {mut(good, func(x *models.Series) { x.Values = map[string]float64{"weight_kg": 70} }), "unknown or out of range"},
		"an out of range value": {mut(good, func(x *models.Series) { x.Values = map[string]float64{"ecg_heart_rate_bpm": 9000} }), "unknown or out of range"},
		"a negative position":   {mut(good, func(x *models.Series) { x.WearPosition = pos(-1) }), "wear_position"},
		"a huge position":       {mut(good, func(x *models.Series) { x.WearPosition = pos(1<<32 + 1) }), "wear_position"},
		"negative channel":      {mut(good, func(x *models.Series) { x.Channel = -1 }), "channel"},
		"large channel":         {mut(good, func(x *models.Series) { x.Channel = models.MaxSeriesChannels + 1 }), "channel"},
		"long device id":        {mut(good, func(x *models.Series) { x.Device = &models.DeviceRef{ID: strings.Repeat("x", 129)} }), "device"},
		"long device model":     {mut(good, func(x *models.Series) { x.Device = &models.DeviceRef{Model: strings.Repeat("x", 129)} }), "device"},
		"negative model id":     {mut(good, func(x *models.Series) { x.Device = &models.DeviceRef{ModelID: pos(-1)} }), "model_id"},
		"large model id":        {mut(good, func(x *models.Series) { x.Device = &models.DeviceRef{ModelID: pos(1<<32 + 1)} }), "model_id"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := r.client.Reconcile(context.Background(), r.sub(0), bodyapi.ReconcileRequest{Source: "demo", Series: []models.Series{tc.x}})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
	// the edges are accepted
	edge := mut(good, func(x *models.Series) {
		x.Samples, x.SamplingHz, x.WearPosition = []float64{1e7, -1e7, math.Pi}, 10000, pos(1<<32)
		x.Values = map[string]float64{"ecg_afib_class": 1, "ecg_heart_rate_bpm": 60}
	})
	if _, err := r.client.Reconcile(context.Background(), r.sub(0), bodyapi.ReconcileRequest{Source: "demo", Series: []models.Series{edge, mut(hr, func(x *models.Series) { x.Points = points(models.MaxIntradayPoints) })}}); err != nil {
		t.Fatalf("edges: %v", err)
	}
	t.Run("too many series", func(t *testing.T) {
		a := r.send(t, "POST", "/readings/reconcile", bodyapi.ScopeWrite, true, `{"source":"demo","series":[`+strings.Repeat(`{},`, maxSeries)+`{}]}`)
		if a.status != 400 || !strings.Contains(a.raw, "invalid import") {
			t.Fatalf("got %+v", a)
		}
	})
}

func TestSeriesCallsRefuseWhatDoesNotBelongToTheToken(t *testing.T) {
	r := newRig(t)
	a, b := r.users[0].ID, r.users[1].ID
	hdr := func(secret string, subject int64, scope bodyapi.Scope) map[string]string {
		return map[string]string{bodyapi.HeaderSecret: secret, bodyapi.HeaderToken: r.token(subject, scope)}
	}
	for name, tc := range map[string]struct {
		method, path string
		header       map[string]string
		want         int
	}{
		"list, wrong secret":           {"GET", "/users/" + itoa(a) + "/series", hdr("nope", a, bodyapi.ScopeRead), 401},
		"ids, wrong secret":            {"GET", "/users/" + itoa(a) + "/series/ids?source=x&kind=ecg", hdr("nope", a, bodyapi.ScopeRead), 401},
		"get, wrong secret":            {"GET", "/users/" + itoa(a) + "/series/1", hdr("nope", a, bodyapi.ScopeRead), 401},
		"delete, wrong secret":         {"DELETE", "/users/" + itoa(a) + "/series/1", hdr("nope", a, bodyapi.ScopeWrite), 401},
		"list of another user":         {"GET", "/users/" + itoa(b) + "/series", hdr(testSecret, a, bodyapi.ScopeAdmin), 403},
		"ids of another user":          {"GET", "/users/" + itoa(b) + "/series/ids?source=x&kind=ecg", hdr(testSecret, a, bodyapi.ScopeRead), 403},
		"get of another user":          {"GET", "/users/" + itoa(b) + "/series/1", hdr(testSecret, a, bodyapi.ScopeRead), 403},
		"delete of another user":       {"DELETE", "/users/" + itoa(b) + "/series/1", hdr(testSecret, a, bodyapi.ScopeWrite), 403},
		"delete with a read token":     {"DELETE", "/users/" + itoa(a) + "/series/1", hdr(testSecret, a, bodyapi.ScopeRead), 403},
		"own list with a read token":   {"GET", "/users/" + itoa(a) + "/series", hdr(testSecret, a, bodyapi.ScopeRead), 200},
		"own delete, nothing there":    {"DELETE", "/users/" + itoa(a) + "/series/1", hdr(testSecret, a, bodyapi.ScopeWrite), 404},
		"get, nothing there":           {"GET", "/users/" + itoa(a) + "/series/1", hdr(testSecret, a, bodyapi.ScopeRead), 404},
		"get, an id that is no number": {"GET", "/users/" + itoa(a) + "/series/abc", hdr(testSecret, a, bodyapi.ScopeRead), 404},
		"delete, a bad id":             {"DELETE", "/users/" + itoa(a) + "/series/-", hdr(testSecret, a, bodyapi.ScopeWrite), 404},
		"list, a bad limit":            {"GET", "/users/" + itoa(a) + "/series?limit=x", hdr(testSecret, a, bodyapi.ScopeRead), 400},
		"list, a bad cursor":           {"GET", "/users/" + itoa(a) + "/series?before=x", hdr(testSecret, a, bodyapi.ScopeRead), 400},
		"list, a bad kind":             {"GET", "/users/" + itoa(a) + "/series?kind=x", hdr(testSecret, a, bodyapi.ScopeRead), 400},
		"ids, no source":               {"GET", "/users/" + itoa(a) + "/series/ids?kind=ecg", hdr(testSecret, a, bodyapi.ScopeRead), 400},
		"ids, a bad kind":              {"GET", "/users/" + itoa(a) + "/series/ids?source=x&kind=x", hdr(testSecret, a, bodyapi.ScopeRead), 400},
	} {
		if resp := r.do(t, tc.method, tc.path, tc.header, ""); resp.StatusCode != tc.want {
			t.Errorf("%s: status %d, want %d", name, resp.StatusCode, tc.want)
		}
	}
}

func TestAFailingStoreIsAnsweredAsAnInternalErrorForSeries(t *testing.T) {
	boom := errors.New("disk on fire")
	for _, tc := range []struct {
		name, fail, method, path string
		scope                    bodyapi.Scope
		body                     string
	}{
		{"listing series", "ListSeriesPage", "GET", "/series", bodyapi.ScopeRead, ""},
		{"listing series ids", "SeriesExternalIDs", "GET", "/series/ids?source=demo&kind=ecg", bodyapi.ScopeRead, ""},
		{"reading a series", "GetSeries", "GET", "/series/1", bodyapi.ScopeRead, ""},
		{"deleting a series", "DeleteSeries", "DELETE", "/series/1", bodyapi.ScopeWrite, ""},
		{"an import storing series", "UpsertSeries", "POST", "/readings/reconcile", bodyapi.ScopeWrite, `{"source":"demo"}`},
		{"the points", "ListMeasurementsPage", "GET", "/measurements/points?keys=weight_kg", bodyapi.ScopeRead, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, fs := newFaultRig(t)
			fs.failWith(tc.fail, boom)
			a := r.send(t, tc.method, tc.path, tc.scope, true, tc.body)
			if a.status != http.StatusInternalServerError || a.code != bodyapi.CodeInternal || strings.Contains(a.raw, "disk") {
				t.Fatalf("got %+v", a)
			}
		})
	}
}
