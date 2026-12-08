package sqlstore

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

func bp(at time.Time, id string, sys, dia float64) models.Measurement {
	return models.Measurement{MeasuredAt: at, Source: "withings", ExternalID: id, Method: models.MethodDevice, Kind: models.KindBloodPressure,
		Values: map[string]float64{"systolic_bp_mmhg": sys, "diastolic_bp_mmhg": dia}, Raw: []byte(`{"grpid":` + id + `,"secret":"raw"}`)}
}

func TestMeasurementsAreStoredUpdatedAndListedByKind(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, _ := s.CreateUser(ctx, "alice")
	at := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	temp := models.Measurement{MeasuredAt: at.Add(time.Hour), Source: "withings", ExternalID: "2", Method: models.MethodDevice, Kind: models.KindTemperature,
		Values: map[string]float64{"body_temperature_c": 36.6}}
	v0, _ := s.BodyVersion(ctx, u.ID)
	n, err := s.UpsertMeasurements(ctx, u.ID, []models.Measurement{bp(at, "1", 120, 80), temp})
	if err != nil || n != 2 {
		t.Fatalf("upsert = %d, %v", n, err)
	}
	if v1, _ := s.BodyVersion(ctx, u.ID); v1 != v0+1 {
		t.Errorf("body version %d -> %d, want one step", v0, v1)
	}

	all, err := s.ListMeasurements(ctx, u.ID)
	if err != nil || len(all) != 2 || all[0].Kind != models.KindTemperature {
		t.Fatalf("all = %+v, %v", all, err)
	}
	page, next, err := s.ListMeasurementsPage(ctx, u.ID, models.KindBloodPressure, store.ListFilter{Limit: 5})
	if err != nil || next != nil || len(page) != 1 || page[0].Values["systolic_bp_mmhg"] != 120 || !strings.Contains(string(page[0].Raw), `"secret":"raw"`) {
		t.Fatalf("bp page = %+v, %v, %v", page, next, err)
	}
	if page[0].UserID != u.ID || page[0].CreatedAt.IsZero() || !page[0].MeasuredAt.Equal(at) {
		t.Errorf("bad fields: %+v", page[0])
	}
	// without a kind both come, one per page, with a cursor to the older one
	first, next, err := s.ListMeasurementsPage(ctx, u.ID, "", store.ListFilter{Limit: 1})
	if err != nil || len(first) != 1 || next == nil || first[0].Kind != models.KindTemperature {
		t.Fatalf("first page = %+v, %v, %v", first, next, err)
	}
	second, next, err := s.ListMeasurementsPage(ctx, u.ID, "", store.ListFilter{Limit: 1, After: next})
	if err != nil || len(second) != 1 || next != nil || second[0].Kind != models.KindBloodPressure {
		t.Fatalf("second page = %+v, %v, %v", second, next, err)
	}
	if empty, _, err := s.ListMeasurementsPage(ctx, u.ID, "nothing", store.ListFilter{}); err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty page = %#v, %v", empty, err)
	}

	// the same external id replaces the row (the last of a call wins), another user's does not clash
	if n, err := s.UpsertMeasurements(ctx, u.ID, []models.Measurement{bp(at, "1", 130, 85), bp(at.Add(time.Minute), "1", 135, 88)}); err != nil || n != 1 {
		t.Fatalf("re-upsert = %d, %v", n, err)
	}
	page, _, _ = s.ListMeasurementsPage(ctx, u.ID, models.KindBloodPressure, store.ListFilter{})
	if len(page) != 1 || page[0].Values["systolic_bp_mmhg"] != 135 || !page[0].MeasuredAt.Equal(at.Add(time.Minute)) {
		t.Fatalf("after update: %+v", page)
	}
	other, _ := s.CreateUser(ctx, "bob")
	if _, err := s.UpsertMeasurements(ctx, other.ID, []models.Measurement{bp(at, "1", 110, 70)}); err != nil {
		t.Fatal(err)
	}
	if mine, _ := s.ListMeasurements(ctx, u.ID); len(mine) != 2 {
		t.Errorf("another user's measurement leaked: %+v", mine)
	}
	if n, err := s.UpsertMeasurements(ctx, u.ID, nil); err != nil || n != 0 {
		t.Errorf("empty upsert = %d, %v", n, err)
	}
}

func TestMeasurementsRefuseWhatCannotIdentifyThem(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, _ := s.CreateUser(ctx, "alice")
	at := time.Now().UTC()
	good := bp(at, "1", 120, 80)
	for name, mutate := range map[string]func(*models.Measurement){
		"no time":        func(m *models.Measurement) { m.MeasuredAt = time.Time{} },
		"no source":      func(m *models.Measurement) { m.Source = "" },
		"no external id": func(m *models.Measurement) { m.ExternalID = "" },
		"no kind":        func(m *models.Measurement) { m.Kind = "" },
		"no method":      func(m *models.Measurement) { m.Method = "" },
	} {
		t.Run(name, func(t *testing.T) {
			m := good
			mutate(&m)
			if _, err := s.UpsertMeasurements(ctx, u.ID, []models.Measurement{good, m}); !errors.Is(err, store.ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
			if all, _ := s.ListMeasurements(ctx, u.ID); len(all) != 0 {
				t.Errorf("a batch with a bad row stored %d rows", len(all))
			}
		})
	}
}

func TestMeasurementsForReconcileFindsTheWindowAndTheIds(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, _ := s.CreateUser(ctx, "alice")
	day := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	ms := []models.Measurement{bp(day, "1", 120, 80), bp(day.Add(48*time.Hour), "2", 121, 81), bp(day.Add(96*time.Hour), "3", 122, 82)}
	ms[2].Source = "manual"
	if _, err := s.UpsertMeasurements(ctx, u.ID, ms); err != nil {
		t.Fatal(err)
	}
	ids := func(got []models.Measurement) string {
		var out []string
		for _, m := range got {
			out = append(out, m.ExternalID)
		}
		return strings.Join(out, ",")
	}
	// window only: the source's rows inside it
	got, err := s.MeasurementsForReconcile(ctx, u.ID, store.ListFilter{Since: day.Add(-time.Hour), Until: day.Add(time.Hour)}, "withings", nil)
	if err != nil || ids(got) != "1" {
		t.Fatalf("window = %q, %v", ids(got), err)
	}
	// ids only: wherever they lie; a row that is both comes once
	got, err = s.MeasurementsForReconcile(ctx, u.ID, store.ListFilter{Since: day.Add(-time.Hour), Until: day.Add(time.Hour)}, "withings", []string{"1", "2", "nope"})
	if err != nil || len(got) != 2 {
		t.Fatalf("window and ids = %q, %v", ids(got), err)
	}
	// nothing asked, nothing returned; another source's rows never come
	if got, _ := s.MeasurementsForReconcile(ctx, u.ID, store.ListFilter{}, "withings", nil); len(got) != 0 {
		t.Errorf("no window and no ids returned %q", ids(got))
	}
	if got, _ := s.MeasurementsForReconcile(ctx, u.ID, store.ListFilter{Since: day.Add(-time.Hour)}, "withings", []string{"3"}); ids(got) != "1,2" && ids(got) != "2,1" {
		t.Errorf("another source's row came back: %q", ids(got))
	}
}

func TestMeasurementsCanBeDeletedByTheirOwnerOnly(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, _ := s.CreateUser(ctx, "alice")
	other, _ := s.CreateUser(ctx, "bob")
	at := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	if _, err := s.UpsertMeasurements(ctx, u.ID, []models.Measurement{bp(at, "1", 120, 80), bp(at.Add(time.Hour), "2", 121, 81), bp(at.Add(2*time.Hour), "3", 122, 82)}); err != nil {
		t.Fatal(err)
	}
	all, _ := s.ListMeasurements(ctx, u.ID)
	if err := s.DeleteMeasurement(ctx, other.ID, all[0].ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another user deleted it: %v", err)
	}
	v0, _ := s.BodyVersion(ctx, u.ID)
	if err := s.DeleteMeasurement(ctx, u.ID, all[0].ID); err != nil {
		t.Fatal(err)
	}
	if v1, _ := s.BodyVersion(ctx, u.ID); v1 != v0+1 {
		t.Errorf("version %d -> %d", v0, v1)
	}
	if n, err := s.DeleteMeasurements(ctx, other.ID, []int64{all[1].ID}); err != nil || n != 0 {
		t.Fatalf("another user's bulk delete = %d, %v", n, err)
	}
	if v2, _ := s.BodyVersion(ctx, u.ID); v2 != v0+1 {
		t.Errorf("a delete that removed nothing changed the version to %d", v2)
	}
	if n, err := s.DeleteMeasurements(ctx, u.ID, []int64{all[1].ID, all[2].ID, 999}); err != nil || n != 2 {
		t.Fatalf("bulk delete = %d, %v", n, err)
	}
	if rest, _ := s.ListMeasurements(ctx, u.ID); len(rest) != 0 {
		t.Errorf("left %+v", rest)
	}
}

func TestMeasurementsFollowTheUsersBodyDataLifecycle(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, _ := s.CreateUser(ctx, "alice")
	if _, err := s.UpsertMeasurements(ctx, u.ID, []models.Measurement{bp(time.Now().UTC(), "1", 120, 80)}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUserBodyData(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.ListMeasurements(ctx, u.ID); len(all) != 0 {
		t.Fatalf("deleting the user's body data left %+v", all)
	}
	// a user with only a measurement is a body user, so the orphan sweep can find them
	if err := s.ExecForTests(ctx, `DELETE FROM body_user_state`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertMeasurements(ctx, u.ID, []models.Measurement{bp(time.Now().UTC(), "1", 120, 80)}); err != nil {
		t.Fatal(err)
	}
	if err := s.ExecForTests(ctx, `DELETE FROM body_user_state`); err != nil {
		t.Fatal(err)
	}
	if ids, err := s.BodyUserIDs(ctx); err != nil || len(ids) != 1 || ids[0] != u.ID {
		t.Fatalf("BodyUserIDs = %v, %v", ids, err)
	}
}

func fillMeasurement(t *testing.T, s *Store) models.User {
	t.Helper()
	u, err := s.CreateUser(context.Background(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertMeasurements(context.Background(), u.ID, []models.Measurement{bp(time.Date(2026, 1, 2, 8, 0, 0, 0, time.UTC), "7", 118, 79)}); err != nil {
		t.Fatal(err)
	}
	return u
}

func checkMeasurementReadable(t *testing.T, s *Store, uid int64) {
	t.Helper()
	got, err := s.ListMeasurements(context.Background(), uid)
	if err != nil || len(got) != 1 || got[0].Values["systolic_bp_mmhg"] != 118 || !strings.Contains(string(got[0].Raw), "secret") {
		t.Fatalf("measurements = %+v, %v", got, err)
	}
}

func TestMeasurementsAreEncryptedAtRest(t *testing.T) {
	s := openFile(t, filepath.Join(t.TempDir(), "a.db"), WithCipher(testCipher(t, 1)))
	u := fillMeasurement(t, s)
	checkMeasurementReadable(t, s, u.ID)
	raw := rawColumn(t, s, `SELECT data FROM measurements`)
	if !strings.HasPrefix(raw, encV2) {
		t.Fatalf("not encrypted: %q", raw)
	}
	for _, leak := range []string{"118", "secret", "systolic"} {
		if strings.Contains(raw, leak) {
			t.Errorf("%q is visible in %q", leak, raw)
		}
	}
	// the row's context names the user and the row: moving the document to another row does not open it
	if err := s.ExecForTests(context.Background(), `UPDATE measurements SET row_uid = 'moved'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListMeasurements(context.Background(), u.ID); err == nil {
		t.Error("a document moved to another row was opened")
	}
}

func TestMeasurementsAreEncryptedWhenAKeyArrivesAndFollowARekey(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "a.db")
	plain := openFile(t, path)
	u := fillMeasurement(t, plain)
	if raw := rawColumn(t, plain, `SELECT data FROM measurements`); strings.HasPrefix(raw, encPrefix) || !strings.Contains(raw, "118") {
		t.Fatalf("without a key: %q", raw)
	}
	plain.Close()

	keyed := openFile(t, path, WithCipher(cipherWith(t, 1)))
	if raw := rawColumn(t, keyed, `SELECT data FROM measurements`); !strings.HasPrefix(raw, encV2) {
		t.Fatalf("after enabling a key: %q", raw)
	}
	checkMeasurementReadable(t, keyed, u.ID)
	before := rawColumn(t, keyed, `SELECT data FROM measurements`)
	keyed.Close()

	s := openFile(t, path, WithCipher(cipherWith(t, 2, 1)))
	if dry, err := s.Rekey(ctx, true); err != nil || dry.Body != 1 {
		t.Fatalf("dry run: %+v, %v", dry, err)
	}
	if rawColumn(t, s, `SELECT data FROM measurements`) != before {
		t.Fatal("a dry run changed the data")
	}
	if done, err := s.Rekey(ctx, false); err != nil || done.Body != 1 {
		t.Fatalf("rekey: %+v, %v", done, err)
	}
	if rawColumn(t, s, `SELECT data FROM measurements`) == before {
		t.Error("the measurement was not re-encrypted")
	}
	if again, err := s.Rekey(ctx, false); err != nil || again.Body != 0 {
		t.Errorf("second rekey: %+v, %v", again, err)
	}
	s.Close()
	checkMeasurementReadable(t, openFile(t, path, WithCipher(cipherWith(t, 2))), u.ID)
}

// A database whose only encrypted values are measurements still tells a wrong key from the right one.
func TestKeyCheckWithOnlyMeasurements(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "a.db")
	s := openFile(t, path, WithCipher(cipherWith(t, 1)))
	u := fillMeasurement(t, s)
	for _, q := range []string{`DELETE FROM app_settings WHERE name = 'crypto.check'`, `DELETE FROM body_meta`} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	if _, err := Open(ctx, DriverSQLite, "file:"+path, WithCipher(cipherWith(t, 2))); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("wrong key: %v", err)
	}
	checkMeasurementReadable(t, openFile(t, path, WithCipher(cipherWith(t, 1))), u.ID)
}

// A measurement kept without values (only the raw group) reads back with an empty map, not nil, so
// it encodes as {} in the API.
func TestAMeasurementWithoutValuesReadsBackWithAnEmptyMap(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, _ := s.CreateUser(ctx, "alice")
	m := models.Measurement{MeasuredAt: time.Now().UTC(), Source: "withings", ExternalID: "9", Method: models.MethodDevice, Kind: models.KindOther}
	if _, err := s.UpsertMeasurements(ctx, u.ID, []models.Measurement{m}); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListMeasurements(ctx, u.ID)
	if err != nil || len(got) != 1 || got[0].Values == nil || len(got[0].Values) != 0 || got[0].Raw != nil {
		t.Fatalf("got %+v, %v", got, err)
	}
}
