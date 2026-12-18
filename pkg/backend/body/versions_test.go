package bodybackend

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
)

func algo(a, b, c, d int64) *int64 { v := a<<24 | b<<16 | c<<8 | d; return &v }

func ip(v int) *int { return &v }

// weighIn is a Withings measurement of a device with the given versions of the body composition (fat-free
// mass) and heart rate algorithms; an empty version leaves that value out.
func weighIn(at time.Time, dev *models.DeviceRef, body, heart *int64) models.Measurement {
	m := models.Measurement{MeasuredAt: at, Source: withingsSource, Device: dev, Meta: map[string]models.ValueMeta{}}
	if body != nil {
		m.Meta["fat_free_mass_kg"] = models.ValueMeta{Algo: body}
	}
	if heart != nil {
		m.Meta["heart_pulse_bpm"] = models.ValueMeta{Algo: heart}
	}
	return m
}

func hours(h int) time.Time { return day(0).Add(time.Duration(h) * time.Hour) }

func TestMeasurementsAreGroupedByTheDeviceThatMadeThem(t *testing.T) {
	scale := &models.DeviceRef{ID: "hash-1", Model: "Body Scan", ModelID: ip(16)}
	noID := &models.DeviceRef{Model: "Body+"}
	v := algo(13, 3, 1, 0)
	other := weighIn(hours(1), scale, v, nil)
	other.Source = "demo"
	runs := deviceRuns([]models.Measurement{
		weighIn(hours(0), scale, v, nil),
		weighIn(hours(2), scale, v, nil),
		other,                              // not Withings
		weighIn(hours(3), nil, v, nil),     // no device
		weighIn(hours(4), scale, nil, nil), // no version
		weighIn(hours(5), noID, v, nil),
	})
	if len(runs) != 2 {
		t.Fatalf("got %+v", runs)
	}
	if r := runs["hash-1"]; r == nil || r.model != "Body Scan" || *r.modelID != 16 || len(r.obs) != 2 || r.obs[1].at != hours(2) {
		t.Fatalf("by id: %+v", r)
	}
	if r := runs["Body+"]; r == nil || r.model != "Body+" || r.modelID != nil || len(r.obs) != 1 {
		t.Fatalf("a device without an id is told apart by its model: %+v", r)
	}
}

func TestEachVersionIsListedWithWhenItWasFirstAndLastSeen(t *testing.T) {
	fam := func(b, h string) map[string]string {
		m := map[string]string{}
		if b != "" {
			m[models.FamilyBodyComposition] = b
		}
		if h != "" {
			m[models.FamilyHeartRate] = h
		}
		return m
	}
	// Out of order on purpose: first and last are the earliest and the latest, not the first and last given.
	got := spansOf([]observation{
		{hours(5), fam("2.0", "1.6")},
		{hours(1), fam("1.0", "1.6")},
		{hours(3), fam("1.0", "")},
		{hours(9), fam("2.0", "1.6")},
		{hours(7), fam("2.0", "1.6")},
	})
	want := []models.AlgoSpan{
		{Family: models.FamilyBodyComposition, Version: "1.0", First: hours(1), Last: hours(3), Readings: 2},
		{Family: models.FamilyBodyComposition, Version: "2.0", First: hours(5), Last: hours(9), Readings: 3},
		{Family: models.FamilyHeartRate, Version: "1.6", First: hours(1), Last: hours(9), Readings: 4},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if got := spansOf(nil); got == nil || len(got) != 0 {
		t.Fatalf("no observations are an empty list, got %#v", got)
	}
}

func TestStretchesWithTheSameVersionsAreFirmwareGuessesAndNearbyChangesAreOneUpdate(t *testing.T) {
	b, h := models.FamilyBodyComposition, models.FamilyHeartRate
	for _, tc := range []struct {
		name string
		obs  []observation
		want []models.FirmwareGuess
	}{
		{"nothing observed", nil, nil},
		{"one stretch when nothing changes, however the input is ordered", []observation{
			{hours(10), map[string]string{b: "1"}}, {hours(0), map[string]string{b: "1"}}},
			[]models.FirmwareGuess{{From: hours(0), To: hours(10), Readings: 2, Versions: map[string]string{b: "1"}}}},
		{"a family seen for the first time joins the stretch", []observation{
			{hours(0), map[string]string{b: "1"}}, {hours(200), map[string]string{b: "1", h: "6"}}},
			[]models.FirmwareGuess{{From: hours(0), To: hours(200), Readings: 2, Versions: map[string]string{b: "1", h: "6"}}}},
		{"a change long after the stretch began starts a new one", []observation{
			{hours(0), map[string]string{b: "1"}}, {hours(100), map[string]string{b: "2"}}, {hours(110), map[string]string{b: "2"}}},
			[]models.FirmwareGuess{
				{From: hours(0), To: hours(0), Readings: 1, Versions: map[string]string{b: "1"}},
				{From: hours(100), To: hours(110), Readings: 2, Versions: map[string]string{b: "2"}}}},
		{"two families changing within the merge time are one update", []observation{
			{hours(0), map[string]string{b: "1", h: "6"}}, {hours(100), map[string]string{b: "2", h: "6"}}, {hours(120), map[string]string{b: "2", h: "7"}}},
			[]models.FirmwareGuess{
				{From: hours(0), To: hours(0), Readings: 1, Versions: map[string]string{b: "1", h: "6"}},
				{From: hours(100), To: hours(120), Readings: 2, Versions: map[string]string{b: "2", h: "7"}}}},
		{"a change right after the first stretch began is not a new stretch", []observation{
			{hours(0), map[string]string{b: "1"}}, {hours(1), map[string]string{b: "2"}}},
			[]models.FirmwareGuess{{From: hours(0), To: hours(1), Readings: 2, Versions: map[string]string{b: "2"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := generationsOf(tc.obs); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestAUsersDevicesAreListedWithTheOneWithMostReadingsFirst(t *testing.T) {
	v1, v2 := algo(1, 0, 0, 0), algo(2, 0, 0, 0)
	a := &models.DeviceRef{ID: "a", Model: "Body+"}
	b := &models.DeviceRef{ID: "b", Model: "Body Scan"}
	c := &models.DeviceRef{ID: "c", Model: "Other"}
	got := versionsOfUser([]models.Measurement{
		weighIn(hours(0), c, v1, nil),
		weighIn(hours(1), a, v1, nil),
		weighIn(hours(2), b, v1, nil), weighIn(hours(3), b, v2, nil), weighIn(hours(4), b, v2, nil),
	})
	var names []string
	for _, d := range got {
		names = append(names, d.Model)
	}
	if !reflect.DeepEqual(names, []string{"Body Scan", "Body+", "Other"}) {
		t.Fatalf("most readings first, then by id: %v", names)
	}
	if len(got[0].Spans) != 2 || got[0].Generations == nil {
		t.Fatalf("got %+v", got[0])
	}
	if got := versionsOfUser(nil); got == nil || len(got) != 0 {
		t.Fatalf("no measurements are an empty list, got %#v", got)
	}
}

func TestTheVersionsOfManyUsersAreSummedPerModelWithoutMixingModels(t *testing.T) {
	b := models.FamilyBodyComposition
	span := func(version string, first, last int, n int) models.AlgoSpan {
		return models.AlgoSpan{Family: b, Version: version, First: hours(first), Last: hours(last), Readings: n}
	}
	gen := func(version string, from, to, n int) models.FirmwareGuess {
		return models.FirmwareGuess{From: hours(from), To: hours(to), Readings: n, Versions: map[string]string{b: version}}
	}
	scan := func(spans []models.AlgoSpan, gens []models.FirmwareGuess) models.DeviceVersions {
		return models.DeviceVersions{Model: "Body Scan", ModelID: ip(16), Spans: spans, Generations: gens}
	}
	s := newVersionsSummary()
	// A user with two devices of one model counts once for the model, once for each version.
	s.add([]models.DeviceVersions{
		scan([]models.AlgoSpan{span("1", 10, 20, 3)}, []models.FirmwareGuess{gen("1", 10, 20, 3)}),
		scan([]models.AlgoSpan{span("1", 12, 22, 2)}, []models.FirmwareGuess{gen("1", 12, 22, 2)}),
		{Model: "Body+", Spans: []models.AlgoSpan{span("5", 0, 1, 1)}},
	})
	// A second user widens the span in both directions, adds a version and a guess of its own.
	s.add([]models.DeviceVersions{scan([]models.AlgoSpan{span("1", 5, 30, 4), span("2", 31, 40, 6)},
		[]models.FirmwareGuess{gen("1", 5, 30, 4), gen("2", 31, 40, 6)})})
	// A third narrower one changes neither end.
	s.add([]models.DeviceVersions{scan([]models.AlgoSpan{span("1", 15, 16, 1)}, []models.FirmwareGuess{gen("1", 15, 16, 1)})})

	got := s.result()
	if len(got) != 2 || got[0].Name() != "Body Scan (16)" && got[0].Model != "Body Scan" || got[1].Model != "Body+" {
		t.Fatalf("models by name: %+v", got)
	}
	d := got[0]
	if d.Users != 3 || d.ModelID == nil || *d.ModelID != 16 {
		t.Fatalf("users and model: %+v", d)
	}
	wantSpans := []models.AlgoSpan{
		{Family: b, Version: "1", First: hours(5), Last: hours(30), Readings: 10, Users: 3},
		{Family: b, Version: "2", First: hours(31), Last: hours(40), Readings: 6, Users: 1},
	}
	if !reflect.DeepEqual(d.Spans, wantSpans) {
		t.Fatalf("spans: %+v", d.Spans)
	}
	wantGens := []models.FirmwareGuess{
		{From: hours(5), To: hours(30), Readings: 10, Users: 3, Versions: map[string]string{b: "1"}},
		{From: hours(31), To: hours(40), Readings: 6, Users: 1, Versions: map[string]string{b: "2"}},
	}
	if !reflect.DeepEqual(d.Generations, wantGens) {
		t.Fatalf("generations: %+v", d.Generations)
	}
	if got[1].Users != 1 || len(got[1].Generations) != 0 || got[1].Generations == nil {
		t.Fatalf("another model stays apart: %+v", got[1])
	}
	if r := newVersionsSummary().result(); r == nil || len(r) != 0 {
		t.Fatalf("an empty summary is an empty list, got %#v", r)
	}
}

func TestAGuessKeyIsTheSameForTheSameVersionsInAnyOrder(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   map[string]string
		want string
	}{
		{"nothing", nil, ""},
		{"sorted by family", map[string]string{"b": "2", "a": "1"}, "a=1;b=2;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := guessKey(tc.in); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func storeWeighIns(t *testing.T, r *rig, user int, ms ...models.Measurement) {
	t.Helper()
	for i := range ms {
		ms[i].Kind, ms[i].Method, ms[i].ExternalID = models.KindScale, models.MethodDevice, "w"+itoa(int64(i))
		ms[i].Values = map[string]float64{"weight_kg": 80}
	}
	if _, err := r.svc.store.UpsertMeasurements(context.Background(), r.users[user].ID, ms); err != nil {
		t.Fatal(err)
	}
}

func TestTheVersionsOfOneUserAndOfEveryUserAreAnsweredOverTheClient(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	scan := &models.DeviceRef{ID: "a", Model: "Body Scan", ModelID: ip(16)}
	storeWeighIns(t, r, 0, weighIn(hours(0), scan, algo(1, 0, 0, 0), nil), weighIn(hours(2), scan, algo(1, 0, 0, 0), nil))
	storeWeighIns(t, r, 1, weighIn(hours(1), scan, algo(1, 0, 0, 0), nil))
	one, err := r.client.DeviceVersions(ctx, r.sub(0))
	if err != nil || len(one) != 1 || one[0].Spans[0].Readings != 2 || one[0].Users != 0 {
		t.Fatalf("one user: %+v %v", one, err)
	}
	none, err := r.client.DeviceVersions(ctx, r.sub(2))
	if err != nil || len(none) != 0 {
		t.Fatalf("a user without measurements: %+v %v", none, err)
	}
	all, err := r.client.WithingsVersions(ctx)
	if err != nil || len(all) != 1 || all[0].Users != 2 || all[0].Spans[0].Readings != 3 || all[0].Spans[0].Users != 2 {
		t.Fatalf("every user: %+v %v", all, err)
	}
}

func TestTheVersionsCallsFailCleanlyWhenTheStoreDoes(t *testing.T) {
	boom := errors.New("disk on fire")
	t.Run("one user's measurements cannot be read", func(t *testing.T) {
		r, fs := newFaultRig(t)
		fs.failWith("ListMeasurements", boom)
		a := r.send(t, "GET", "/device-versions", bodyapi.ScopeRead, true, "")
		if a.status != http.StatusInternalServerError || strings.Contains(a.raw, "disk") {
			t.Fatalf("got %+v", a)
		}
	})
	t.Run("the list of users cannot be read", func(t *testing.T) {
		r, fs := newFaultRig(t)
		fs.failWith("BodyUserIDs", boom)
		if _, err := r.client.WithingsVersions(context.Background()); err == nil || strings.Contains(err.Error(), "disk") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("a user's measurements cannot be read while summing", func(t *testing.T) {
		r, fs := newFaultRig(t)
		storeWeighIns(t, r, 0, weighIn(hours(0), &models.DeviceRef{ID: "a"}, algo(1, 0, 0, 0), nil))
		fs.failWith("ListMeasurements", boom)
		if _, err := r.client.WithingsVersions(context.Background()); err == nil || strings.Contains(err.Error(), "disk") {
			t.Fatalf("got %v", err)
		}
	})
}

func TestTheSummaryOfEveryUsersVersionsSaysTheServiceIsBusyWhenItsSlotsAreTaken(t *testing.T) {
	r, _ := newFaultRig(t)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for range cap(r.svc.estimateSlots) {
		r.svc.estimateSlots <- struct{}{}
	}
	req := httptest.NewRequest("GET", bodyapi.Prefix+"/withings-versions", nil).WithContext(cancelled)
	req.Header.Set(bodyapi.HeaderSecret, testSecret)
	req.Header.Set(bodyapi.HeaderToken, must.Value(r.signer.Sign(0, bodyapi.ScopeAdmin, "", nil, time.Now())))
	rec := httptest.NewRecorder()
	r.svc.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
}

func TestTheSummaryListsTheVersionsOfEachFamilyTogetherOldestFirst(t *testing.T) {
	s := newVersionsSummary()
	s.add([]models.DeviceVersions{{Model: "Body Scan", Spans: []models.AlgoSpan{
		{Family: models.FamilyHeartRate, Version: "1", First: hours(1), Last: hours(2), Readings: 1},
		{Family: models.FamilyBodyComposition, Version: "2", First: hours(5), Last: hours(6), Readings: 1},
		{Family: models.FamilyBodyComposition, Version: "1", First: hours(1), Last: hours(2), Readings: 1},
	}}})
	var got []string
	for _, sp := range s.result()[0].Spans {
		got = append(got, sp.Family+" "+sp.Version)
	}
	want := []string{models.FamilyBodyComposition + " 1", models.FamilyBodyComposition + " 2", models.FamilyHeartRate + " 1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}
