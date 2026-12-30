package sqlstore

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

func ecgSeries(id string, at time.Time, samples ...float64) models.Series {
	pos := 2
	return models.Series{Source: "withings", Kind: models.SeriesECG, ExternalID: id, MeasuredAt: at, SamplingHz: 500, WearPosition: &pos,
		Values: map[string]float64{"ecg_heart_rate_bpm": 60}, Samples: samples}
}

func TestSeriesAreStoredReplacedListedReadAndDeleted(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	alice, _ := s.CreateUser(ctx, "alice")
	bob, _ := s.CreateUser(ctx, "bob")
	at := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	hr := models.Series{Source: "withings", Kind: models.SeriesHRIntraday, ExternalID: "2026-03-02", MeasuredAt: at.Add(24 * time.Hour),
		Points: []models.SeriesPoint{{T: at.Unix(), V: 60}, {T: at.Unix() + 5, V: 61}}}
	v0, _ := s.BodyVersion(ctx, alice.ID)
	if n, err := s.UpsertSeries(ctx, alice.ID, nil); err != nil || n != 0 {
		t.Fatalf("empty upsert = %d, %v", n, err)
	}
	// the last of a repeated key wins
	n, err := s.UpsertSeries(ctx, alice.ID, []models.Series{ecgSeries("a", at, 1, 2), ecgSeries("a", at, 1, 2, 3), hr})
	if err != nil || n != 2 {
		t.Fatalf("upsert = %d, %v", n, err)
	}
	if v1, _ := s.BodyVersion(ctx, alice.ID); v1 != v0 {
		t.Errorf("body version moved %d -> %d", v0, v1)
	}
	if _, err := s.UpsertSeries(ctx, bob.ID, []models.Series{ecgSeries("a", at, 9)}); err != nil {
		t.Fatal(err)
	}

	list, next, err := s.ListSeriesPage(ctx, alice.ID, "", store.ListFilter{})
	if err != nil || next != nil || len(list) != 2 || list[0].Kind != models.SeriesHRIntraday || list[1].N != 3 {
		t.Fatalf("list = %+v, %v, %v", list, next, err)
	}
	for _, x := range list {
		if len(x.Samples) != 0 || len(x.Points) != 0 {
			t.Errorf("a list holds samples: %+v", x)
		}
	}
	if list[1].SamplingHz != 500 || list[1].WearPosition == nil || *list[1].WearPosition != 2 || list[1].Values["ecg_heart_rate_bpm"] != 60 || !list[1].MeasuredAt.Equal(at) {
		t.Errorf("description lost: %+v", list[1])
	}
	only, _, err := s.ListSeriesPage(ctx, alice.ID, models.SeriesECG, store.ListFilter{})
	if err != nil || len(only) != 1 || only[0].ExternalID != "a" {
		t.Fatalf("kind filter = %+v, %v", only, err)
	}
	first, next, err := s.ListSeriesPage(ctx, alice.ID, "", store.ListFilter{Limit: 1})
	if err != nil || len(first) != 1 || next == nil || first[0].Kind != models.SeriesHRIntraday {
		t.Fatalf("first page = %+v, %v, %v", first, next, err)
	}
	second, next, err := s.ListSeriesPage(ctx, alice.ID, "", store.ListFilter{Limit: 1, After: next})
	if err != nil || len(second) != 1 || next != nil || second[0].ExternalID != "a" {
		t.Fatalf("second page = %+v, %v, %v", second, next, err)
	}

	ids, err := s.SeriesExternalIDs(ctx, alice.ID, "withings", models.SeriesECG)
	if err != nil || len(ids) != 1 || ids[0] != "a" {
		t.Fatalf("ids = %v, %v", ids, err)
	}

	got, err := s.GetSeries(ctx, alice.ID, list[1].ID)
	if err != nil || len(got.Samples) != 3 || got.Samples[2] != 3 {
		t.Fatalf("get = %+v, %v", got, err)
	}
	gotHR, err := s.GetSeries(ctx, alice.ID, list[0].ID)
	if err != nil || len(gotHR.Points) != 2 || gotHR.Points[1].V != 61 {
		t.Fatalf("get hr = %+v, %v", gotHR, err)
	}
	// replacing keeps one row, with the new data
	if _, err := s.UpsertSeries(ctx, alice.ID, []models.Series{ecgSeries("a", at.Add(time.Minute), 7)}); err != nil {
		t.Fatal(err)
	}
	again, err := s.GetSeries(ctx, alice.ID, list[1].ID)
	if err != nil || len(again.Samples) != 1 || again.Samples[0] != 7 || again.N != 1 || !again.MeasuredAt.Equal(at.Add(time.Minute)) {
		t.Fatalf("replaced = %+v, %v", again, err)
	}

	// another user's series is not found, and not deleted
	if _, err := s.GetSeries(ctx, bob.ID, list[0].ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("get of another user's: %v", err)
	}
	if _, err := s.GetSeries(ctx, alice.ID, 99999); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("get of a missing one: %v", err)
	}
	if err := s.DeleteSeries(ctx, bob.ID, list[0].ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("delete of another user's: %v", err)
	}
	if err := s.DeleteSeries(ctx, alice.ID, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSeries(ctx, alice.ID, list[0].ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleted one: %v", err)
	}
}

func TestSeriesWithoutWhatTheStoreNeedsAreRefused(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, _ := s.CreateUser(ctx, "alice")
	at := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	noTime, noSource, noID, badKind := ecgSeries("a", time.Time{}, 1), ecgSeries("a", at, 1), ecgSeries("", at, 1), ecgSeries("a", at, 1)
	noSource.Source, badKind.Kind = "", "other"
	for name, x := range map[string]models.Series{"no time": noTime, "no source": noSource, "no id": noID, "unknown kind": badKind} {
		if _, err := s.UpsertSeries(ctx, u.ID, []models.Series{x}); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if ids, err := s.SeriesExternalIDs(ctx, u.ID, "withings", models.SeriesECG); err != nil || len(ids) != 0 {
		t.Errorf("something was stored: %v, %v", ids, err)
	}
	// a sample JSON cannot hold fails to seal, and nothing is stored
	if _, err := s.UpsertSeries(ctx, u.ID, []models.Series{ecgSeries("n", at, math.NaN())}); err == nil {
		t.Error("a NaN sample was stored")
	}
}

func TestSeriesChannelAndDeviceAreValidatedAndStored(t *testing.T) {
	ctx := context.Background()
	b := devBody(t)
	base := ecgSeries("channel", t0, 1, 2)
	ptr := func(n int) *int { return &n }
	for name, change := range map[string]func(*models.Series){
		"negative channel":  func(x *models.Series) { x.Channel = -1 },
		"large channel":     func(x *models.Series) { x.Channel = models.MaxSeriesChannels + 1 },
		"long id":           func(x *models.Series) { x.Device = &models.DeviceRef{ID: strings.Repeat("a", 129)} },
		"long model":        func(x *models.Series) { x.Device = &models.DeviceRef{Model: strings.Repeat("a", 129)} },
		"negative model id": func(x *models.Series) { x.Device = &models.DeviceRef{ModelID: ptr(-1)} },
		"large model id":    func(x *models.Series) { x.Device = &models.DeviceRef{ModelID: ptr(1<<32 + 1)} },
	} {
		t.Run(name, func(t *testing.T) {
			x := base
			change(&x)
			if _, err := b.UpsertSeries(ctx, 1, []models.Series{x}); !errors.Is(err, store.ErrInvalid) {
				t.Fatalf("got %v", err)
			}
		})
	}
	base.Channel = models.MaxSeriesChannels
	base.Device = &models.DeviceRef{ID: devMAC, Model: "WBS08", ModelID: ptr(1 << 32)}
	if _, err := b.UpsertSeries(ctx, 1, []models.Series{base, ecgSeries("legacy", t0, 3)}); err != nil {
		t.Fatal(err)
	}
	list, _, err := b.ListSeriesPage(ctx, 1, "", store.ListFilter{})
	if err != nil || len(list) != 2 {
		t.Fatalf("list: %+v %v", list, err)
	}
	for _, x := range list {
		got, err := b.GetSeries(ctx, 1, x.ID)
		if err != nil {
			t.Fatal(err)
		}
		if x.ExternalID == "channel" {
			if x.Channel != 4 || x.Device == nil || got.Device == nil || got.Device.ID != devMAC || got.Channel != 4 || len(got.Samples) != 2 {
				t.Fatalf("channel: %+v %+v", x, got)
			}
		} else if got.Channel != 0 || got.Device != nil {
			t.Fatalf("legacy: %+v", got)
		}
	}
}

func TestManySeriesAreWrittenInChunks(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, _ := s.CreateUser(ctx, "alice")
	at := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	var all []models.Series
	for i := range seriesChunk*2 + 1 {
		all = append(all, ecgSeries("id"+strconv.Itoa(i), at.Add(time.Duration(i)*time.Minute), 1))
	}
	if n, err := s.UpsertSeries(ctx, u.ID, all); err != nil || n != len(all) {
		t.Fatalf("upsert = %d, %v", n, err)
	}
	if ids, err := s.SeriesExternalIDs(ctx, u.ID, "withings", models.SeriesECG); err != nil || len(ids) != len(all) {
		t.Fatalf("ids = %d, %v", len(ids), err)
	}
}

func TestSeriesReadsFailCleanlyWhenTheTableIsBrokenOrTheDataUnreadable(t *testing.T) {
	ctx := context.Background()
	s, _ := newFaultyStore(t, nil)
	u, _ := s.CreateUser(ctx, "alice")
	at := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	if _, err := s.UpsertSeries(ctx, u.ID, []models.Series{ecgSeries("a", at, 1)}); err != nil {
		t.Fatal(err)
	}
	list, _, err := s.ListSeriesPage(ctx, u.ID, "", store.ListFilter{})
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	id := list[0].ID
	reads := map[string]func() error{
		"list": func() error { _, _, err := s.ListSeriesPage(ctx, u.ID, "", store.ListFilter{}); return err },
		"get":  func() error { _, err := s.GetSeries(ctx, u.ID, id); return err },
	}
	for _, data := range []string{"{not json", unknownKeyValue} {
		if err := s.ExecForTests(ctx, `UPDATE series SET data = '`+data+`'`); err != nil {
			t.Fatal(err)
		}
		for name, read := range reads {
			if err := read(); err == nil {
				t.Errorf("%s of %q: no error", name, data)
			}
		}
	}
	if err := s.ExecForTests(ctx, `ALTER TABLE series RENAME TO series_gone`); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"list":   reads["list"](),
		"get":    reads["get"](),
		"ids":    e1(s.SeriesExternalIDs(ctx, u.ID, "withings", models.SeriesECG)),
		"delete": s.DeleteSeries(ctx, u.ID, id),
		"upsert": e1(s.UpsertSeries(ctx, u.ID, []models.Series{ecgSeries("b", at, 1)})),
	} {
		if err == nil || errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s on a missing table: %v", name, err)
		}
	}
}
