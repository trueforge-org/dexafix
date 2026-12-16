package mainbackend

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// seriesRig is a jobRig with an ECG recording each for root (id 1) and alice (id 2), and a heart
// rate of one day for alice.
type seriesRig struct {
	*jobRig
	aliceECG, rootECG, aliceHR int64
}

func newSeriesRig(t *testing.T) *seriesRig {
	t.Helper()
	r := &seriesRig{jobRig: newJobRig(t)}
	ctx := context.Background()
	at := time.Date(2026, 3, 2, 9, 30, 0, 0, time.UTC)
	ecg := func(ext string) models.Series {
		return models.Series{Source: "withings", Kind: models.SeriesECG, ExternalID: ext, MeasuredAt: at, SamplingHz: 500,
			Samples: []float64{1, 2, 3, 2, 1}, Values: map[string]float64{"ecg_heart_rate_bpm": 70}}
	}
	hr := models.Series{Source: "withings", Kind: models.SeriesHRIntraday, ExternalID: "2026-03-02", MeasuredAt: time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC),
		Points: []models.SeriesPoint{{T: at.Unix(), V: 61}, {T: at.Add(time.Minute).Unix(), V: 63}}}
	if _, err := r.st.UpsertSeries(ctx, 2, []models.Series{ecg("a"), hr}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.UpsertSeries(ctx, 1, []models.Series{ecg("r")}); err != nil {
		t.Fatal(err)
	}
	r.aliceECG = r.idOf(2, models.SeriesECG)
	r.rootECG = r.idOf(1, models.SeriesECG)
	r.aliceHR = r.idOf(2, models.SeriesHRIntraday)
	return r
}

func (r *seriesRig) idOf(user int64, kind string) int64 {
	r.t.Helper()
	list, _, err := r.st.ListSeriesPage(context.Background(), user, kind, store.ListFilter{})
	if err != nil || len(list) != 1 {
		r.t.Fatalf("series of %d: %v %v", user, list, err)
	}
	return list[0].ID
}

func statusOf(err error) int {
	var e *apiclient.Error
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}

func TestTheEcgEndpointsServeAndDeleteOnlyTheUsersOwnRecordings(t *testing.T) {
	r := newSeriesRig(t)
	ctx := r.alice

	page, err := r.api.ECGPage(ctx, 2, "")
	if err != nil || len(page.Series) != 1 || len(page.Series[0].Samples) != 0 || page.Series[0].Values["ecg_heart_rate_bpm"] != 70 {
		t.Fatalf("the list (no signal): %+v %v", page, err)
	}
	if page, err := r.api.ECGPage(ctx, 2, "1.1"); err != nil || len(page.Series) != 0 {
		t.Fatalf("a page after a cursor: %+v %v", page, err)
	}
	if _, err := r.api.ECGPage(ctx, 2, "nonsense"); statusOf(err) != http.StatusBadRequest {
		t.Errorf("a cursor that is not one: %v", err)
	}

	x, err := r.api.ECG(ctx, 2, r.aliceECG)
	if err != nil || len(x.Samples) != 5 {
		t.Fatalf("one recording: %+v %v", x, err)
	}
	for name, id := range map[string]int64{"another user's recording": r.rootECG, "a heart rate day": r.aliceHR, "nothing": 9999} {
		if _, err := r.api.ECG(ctx, 2, id); statusOf(err) != http.StatusNotFound {
			t.Errorf("get %s: %v", name, err)
		}
		if err := r.api.DeleteECG(ctx, 2, id); statusOf(err) != http.StatusNotFound {
			t.Errorf("delete %s: %v", name, err)
		}
	}
	if got := r.raw("GET", "/users/2/pages/ecg/abc", ""); got != http.StatusNotFound {
		t.Errorf("an id that is not a number: %d", got)
	}
	if got := r.raw("DELETE", "/users/2/ecg/abc", ""); got != http.StatusNotFound {
		t.Errorf("a delete of an id that is not a number: %d", got)
	}
	if r.idOf(1, models.SeriesECG) != r.rootECG || r.idOf(2, models.SeriesHRIntraday) != r.aliceHR {
		t.Fatal("a refused delete removed something")
	}

	if err := r.api.DeleteECG(ctx, 2, r.aliceECG); err != nil {
		t.Fatal(err)
	}
	if _, err := r.api.ECG(ctx, 2, r.aliceECG); statusOf(err) != http.StatusNotFound {
		t.Errorf("a deleted recording: %v", err)
	}
	events, err := r.st.ListAuditEvents(context.Background(), store.AuditFilter{UserID: 2})
	if err != nil {
		t.Fatal(err)
	}
	var audited bool
	for _, e := range events {
		audited = audited || (e.Action == auditMeasurementDeleted && e.Detail == "ecg")
	}
	if !audited {
		t.Error("the delete of the recording is not in the audit log")
	}
}

func TestTheHeartDayEndpointNamesTheDaysAndFindsTheSeriesOfTheDay(t *testing.T) {
	r := newSeriesRig(t)
	ctx := r.alice
	// A neighbouring day stored in the evening before it lies inside the window that is
	// searched around the day asked for, and is not the day.
	if _, err := r.st.UpsertSeries(context.Background(), 2, []models.Series{{Source: "withings", Kind: models.SeriesHRIntraday, ExternalID: "2026-03-03",
		MeasuredAt: time.Date(2026, 3, 2, 22, 0, 0, 0, time.UTC), Points: []models.SeriesPoint{{T: 1, V: 50}}}}); err != nil {
		t.Fatal(err)
	}
	d, err := r.api.HeartDayPage(ctx, 2, "2026-03-02")
	if err != nil || d.Day != "2026-03-02" || len(d.Days) != 2 || d.Days[1] != "2026-03-03" || d.Series == nil || d.Series.ExternalID != "2026-03-02" || len(d.Series.Points) != 2 {
		t.Fatalf("the newest day: %+v %v", d, err)
	}
	if d, err = r.api.HeartDayPage(ctx, 2, ""); err != nil || d.Day != "2026-03-03" {
		t.Fatalf("the newest day: %+v %v", d, err)
	}
	if d, err = r.api.HeartDayPage(ctx, 2, "2026-01-01"); err != nil || d.Day != "2026-01-01" || d.Series != nil || len(d.Days) != 2 {
		t.Fatalf("a day without data: %+v %v", d, err)
	}
	if _, err = r.api.HeartDayPage(ctx, 2, "yesterday"); statusOf(err) != http.StatusBadRequest {
		t.Errorf("a day that is not a date: %v", err)
	}
	if d, err = r.api.HeartDayPage(r.root, 1, ""); err != nil || d.Day != "" || len(d.Days) != 0 || d.Series != nil {
		t.Errorf("a user without heart rate: %+v %v", d, err)
	}
	if _, err = r.api.HeartDayPage(ctx, 1, ""); err == nil {
		t.Error("another user's heart rate was served")
	}
}

func TestTheHeartDayEndpointNamesAtMostTheNewestDays(t *testing.T) {
	r := newSeriesRig(t)
	start := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	var batch []models.Series
	flush := func() {
		if _, err := r.st.UpsertSeries(context.Background(), 1, batch); err != nil {
			t.Fatal(err)
		}
		batch = nil
	}
	for i := 0; i <= maxHeartDays; i++ {
		at := start.AddDate(0, 0, i)
		batch = append(batch, models.Series{Source: "withings", Kind: models.SeriesHRIntraday, ExternalID: at.Format(dateLayout), MeasuredAt: at, Points: []models.SeriesPoint{{T: at.Unix(), V: 60}}})
		if len(batch) == 500 {
			flush()
		}
	}
	flush()
	d, err := r.api.HeartDayPage(r.root, 1, "")
	if err != nil || len(d.Days) != maxHeartDays || d.Days[0] != start.AddDate(0, 0, 1).Format(dateLayout) {
		t.Fatalf("%d days, first %q, err %v", len(d.Days), d.Days[0], err)
	}
}

func TestTheSeriesEndpointsFailCleanly(t *testing.T) {
	cases := []struct {
		name, method, path string
		setup              func(*testing.T, *seriesRig)
		want               int
	}{
		{"the list without the body service", "GET", "/users/2/pages/ecg", func(t *testing.T, r *seriesRig) { r.b.body = bodyService{c: bodyDown(t)} }, 503},
		{"a recording without the body service", "GET", "/users/2/pages/ecg/1", func(t *testing.T, r *seriesRig) { r.b.body = bodyService{c: bodyDown(t)} }, 503},
		{"a delete without the body service", "DELETE", "/users/2/ecg/1", func(t *testing.T, r *seriesRig) { r.b.body = bodyService{c: bodyDown(t)} }, 503},
		{"the heart rate without the body service", "GET", "/users/2/pages/heart-day", func(t *testing.T, r *seriesRig) { r.b.body = bodyService{c: bodyDown(t)} }, 503},
		{"the list when the series table is gone", "GET", "/users/2/pages/ecg", func(t *testing.T, r *seriesRig) { breakTable(t, r.st, "series") }, 503},
		{"a recording when the series table is gone", "GET", "/users/2/pages/ecg/1", func(t *testing.T, r *seriesRig) { breakTable(t, r.st, "series") }, 503},
		{"a delete when the series table is gone", "DELETE", "/users/2/ecg/1", func(t *testing.T, r *seriesRig) { breakTable(t, r.st, "series") }, 503},
		{"the heart rate when the series table is gone", "GET", "/users/2/pages/heart-day", func(t *testing.T, r *seriesRig) { breakTable(t, r.st, "series") }, 503},
		{"a delete the database refuses", "DELETE", "", func(t *testing.T, r *seriesRig) {
			if err := r.st.ExecForTests(context.Background(), "CREATE TRIGGER keep_series BEFORE DELETE ON series BEGIN SELECT RAISE(ABORT, 'kept'); END"); err != nil {
				t.Fatal(err)
			}
		}, 503},
		{"a day whose data cannot be read", "GET", "/users/2/pages/heart-day?day=2026-03-02", func(t *testing.T, r *seriesRig) {
			if err := r.st.ExecForTests(context.Background(), "UPDATE series SET data = 'garbage' WHERE kind = 'hr_intraday'"); err != nil {
				t.Fatal(err)
			}
		}, 503},
		{"a day that the body service cannot list", "GET", "/users/2/pages/heart-day?day=2026-03-02", func(t *testing.T, r *seriesRig) {
			r.b.body = bodyService{c: bodyScripted(t, false)}
		}, 503},
		{"a day that the body service cannot give", "GET", "/users/2/pages/heart-day?day=2026-03-02", func(t *testing.T, r *seriesRig) {
			r.b.body = bodyService{c: bodyScripted(t, true)}
		}, 503},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newSeriesRig(t)
			c.setup(t, r)
			path := c.path
			if path == "" {
				path = "/users/2/ecg/" + strconv.FormatInt(r.aliceECG, 10)
			}
			if got := r.raw(c.method, path, ""); got != c.want {
				t.Fatalf("%s %s: status %d, want %d", c.method, path, got, c.want)
			}
		})
	}
}

func TestThePointsEndpointRefusesUnknownSectionsAndFailsCleanly(t *testing.T) {
	r := newJobRig(t)
	for _, tc := range []struct {
		name  string
		path  string
		setup func(*testing.T)
		want  int
	}{
		{"a known section", "/users/2/pages/points?sections=heart-rate,ecg", func(*testing.T) {}, 200},
		{"a section that is not one", "/users/2/pages/points?sections=nope", func(*testing.T) {}, 400},
		{"one good and one bad section", "/users/2/pages/points?sections=ecg,nope", func(*testing.T) {}, 400},
		{"no section", "/users/2/pages/points", func(*testing.T) {}, 400},
		{"without the body service", "/users/2/pages/points?sections=ecg", func(t *testing.T) { r.b.body = bodyService{c: bodyDown(t)} }, 503},
	} {
		tc.setup(t)
		if got := r.raw("GET", tc.path, ""); got != tc.want {
			t.Errorf("%s: status %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestThePointsEndpointFailsWhenTheMeasurementsAreGone(t *testing.T) {
	r := newJobRig(t)
	breakTable(t, r.st, "measurements")
	if got := r.raw("GET", "/users/2/pages/points?sections=ecg", ""); got != http.StatusServiceUnavailable {
		t.Errorf("status %d, want 503", got)
	}
}

func TestAMeasurementListPagesFromAValidCursor(t *testing.T) {
	r := newJobRig(t)
	if got := r.raw("GET", "/users/2/pages/measurements/"+models.KindBloodPressure+"?before=1.1", ""); got != http.StatusOK {
		t.Errorf("status %d, want 200", got)
	}
}

// What the web process asks over a real connection: the new series and points routes, and the
// guards in front of them.
func TestSplitTheSeriesAndPointsRoutesWorkOverTheWireAndRefuseTheWrongCaller(t *testing.T) {
	r := newSeriesRig(t)
	ctx := r.alice
	if p, err := r.api.ECGPage(ctx, 2, ""); err != nil || len(p.Series) != 1 {
		t.Fatalf("ecg list: %+v %v", p, err)
	}
	if x, err := r.api.ECG(ctx, 2, r.aliceECG); err != nil || len(x.Samples) != 5 {
		t.Fatalf("ecg: %+v %v", x, err)
	}
	if d, err := r.api.HeartDayPage(ctx, 2, ""); err != nil || d.Series == nil {
		t.Fatalf("heart day: %+v %v", d, err)
	}
	if _, err := r.api.MeasurementPoints(ctx, 2, []string{"heart-rate"}); err != nil {
		t.Fatalf("points: %v", err)
	}

	// A caller with the wrong service secret gets nothing, and neither does a signed-in user
	// asking for somebody else's recordings.
	wrong, err := apiclient.New(r.internal.URL, nil, "wrong-secret-0123456789abcdef0123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wrong.ECG(ctx, 2, r.aliceECG); err == nil || statusOf(err) == http.StatusOK {
		t.Errorf("a wrong service secret was served: %v", err)
	}
	if err := wrong.DeleteECG(ctx, 2, r.aliceECG); err == nil {
		t.Error("a wrong service secret deleted a recording")
	}
	if _, err := r.api.ECGPage(ctx, 1, ""); err == nil {
		t.Error("alice listed root's recordings")
	}
	if err := r.api.DeleteECG(ctx, 1, r.rootECG); err == nil {
		t.Error("alice deleted root's recording")
	}
	if r.idOf(1, models.SeriesECG) != r.rootECG {
		t.Fatal("root's recording is gone")
	}
}

// bodyScripted is a body service that names one day with heart rate and then fails: at the list
// around the day, or (when listOK) at the one series.
func bodyScripted(t *testing.T, listOK bool) *bodyapi.Client {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/series/ids"):
			w.Write([]byte(`{"items":["2026-03-02"]}`))
		case strings.HasSuffix(r.URL.Path, "/series") && listOK:
			w.Write([]byte(`{"items":[{"id":5,"external_id":"2026-03-02","kind":"hr_intraday"}],"next":""}`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"code":"internal","message":"the body service says no"}`))
		}
	}))
	t.Cleanup(ts.Close)
	_, _, priv := bodyapi.GenerateKey()
	c, err := bodyapi.New(ts.URL, bodyapi.HTTPClient(nil), "a-body-secret-of-this-test-0123456789", bodyapi.NewSigner(priv))
	if err != nil {
		t.Fatal(err)
	}
	return c
}
