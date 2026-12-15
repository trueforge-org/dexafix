package sqlstore

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
)

const legacyGroup = `{"grpid":1,"attrib":8,"date":1,"category":1,"hash_deviceid":"h1","model":"Body Scan","modelid":22,
	"timezone":"Europe/Amsterdam","measures":[{"value":75617,"type":1,"unit":-3,"algo":218300672,"fm":131},
	{"value":3680,"type":173,"unit":-3,"position":12,"algo":218300672},{"value":78164,"type":158,"unit":-3}]}`

func legacyMeasurement(id string, at time.Time) models.Measurement {
	return models.Measurement{MeasuredAt: at, Source: "withings", ExternalID: id, Method: models.MethodDevice, Kind: models.KindScale,
		Values: map[string]float64{"weight_kg": 75.617, "fat_free_mass_segment_p12": 3.68, "withings_type_158": 78.164}, Raw: []byte(legacyGroup)}
}

func legacyReading(id string, at time.Time) models.ScaleReading {
	w := 75.617
	return models.ScaleReading{MeasuredAt: at, Source: "withings", Method: models.MethodScale, ExternalID: &id, WeightKg: &w}
}

// What an earlier version stored is brought to the current keys and metadata when the database is
// opened, with or without a key, and a second start changes nothing.
func TestOldMeasurementsAndReadingsAreUpgradedAtStart(t *testing.T) {
	ctx := context.Background()
	for name, opts := range map[string][]Option{"without a key": nil, "with a key": {WithCipher(testCipher(t, 1))}} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "a.db")
			at := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
			s := openFile(t, path, opts...)
			u, _ := s.CreateUser(ctx, "alice")
			if _, err := s.UpsertMeasurements(ctx, u.ID, []models.Measurement{legacyMeasurement("1", at)}); err != nil {
				t.Fatal(err)
			}
			if _, err := s.UpsertScaleReadings(ctx, u.ID, []models.ScaleReading{legacyReading("1", at)}); err != nil {
				t.Fatal(err)
			}
			before, _ := s.BodyVersion(ctx, u.ID)
			s.Close()

			s = openFile(t, path, opts...)
			ms, err := s.ListMeasurements(ctx, u.ID)
			if err != nil || len(ms) != 1 {
				t.Fatalf("measurements: %+v, %v", ms, err)
			}
			m := ms[0]
			if _, old := m.Values["fat_free_mass_segment_p12"]; old || m.Values["fat_free_mass_trunk_kg"] != 3.68 || m.Values["nerve_health_score_left_foot"] != 78.164 || len(m.Values) != 3 {
				t.Errorf("values: %+v", m.Values)
			}
			if m.Device == nil || m.Device.Model != "Body Scan" || m.Timezone != "Europe/Amsterdam" || m.Attrib != 8 {
				t.Errorf("device, time zone, attribution: %+v", m)
			}
			if v := m.Meta["fat_free_mass_trunk_kg"]; v.AlgoVersion() != "13.3.1.0" || *v.Position != 12 {
				t.Errorf("meta: %+v", m.Meta)
			}
			if _, ok := m.Meta["nerve_health_score_left_foot"]; ok || len(m.Meta) != 2 {
				t.Errorf("a value without metadata has an entry: %+v", m.Meta)
			}
			rs, err := s.ListScaleReadings(ctx, u.ID)
			if err != nil || len(rs) != 1 || rs[0].Device == nil || rs[0].Device.ID != "h1" || rs[0].Meta == nil || rs[0].Meta.AlgoVersion() != "13.3.1.0" || *rs[0].Meta.FM != 131 {
				t.Fatalf("readings: %+v, %v", rs, err)
			}
			if after, _ := s.BodyVersion(ctx, u.ID); after != before+1 {
				t.Errorf("body version %d -> %d, want one step", before, after)
			}

			uids := []string{rawColumn(t, s, `SELECT row_uid FROM measurements`), rawColumn(t, s, `SELECT row_uid FROM scale_readings`)}
			s.Close()
			s = openFile(t, path, opts...)
			if got := []string{rawColumn(t, s, `SELECT row_uid FROM measurements`), rawColumn(t, s, `SELECT row_uid FROM scale_readings`)}; got[0] != uids[0] || got[1] != uids[1] {
				t.Errorf("a second start rewrote the rows: %v -> %v", uids, got)
			}
			if again, _ := s.BodyVersion(ctx, u.ID); again != before+1 {
				t.Errorf("a second start changed the body version to %d", again)
			}
		})
	}
}

// The upgrade leaves alone what it cannot or need not change: other sources, readings typed in,
// readings without a device to take over, rows it cannot open.
func TestTheUpgradeLeavesWhatItCannotChange(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "a.db")
	at := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	s := openFile(t, path)
	u, _ := s.CreateUser(ctx, "alice")
	other := legacyMeasurement("2", at)
	other.Source = "demo" // keys are renamed, nothing is read from its raw group
	deviceless := models.Measurement{MeasuredAt: at, Source: "withings", ExternalID: "3", Method: models.MethodDevice, Kind: models.KindOther,
		Values: map[string]float64{"spo2_pct": 97}, Raw: []byte(`{"grpid":3,"measures":[{"value":97,"type":54,"unit":0}]}`)}
	noRaw := models.Measurement{MeasuredAt: at, Source: "withings", ExternalID: "4", Method: models.MethodDevice, Kind: models.KindOther, Values: map[string]float64{"spo2_pct": 96}}
	badRaw := models.Measurement{MeasuredAt: at, Source: "withings", ExternalID: "5", Method: models.MethodDevice, Kind: models.KindOther,
		Values: map[string]float64{"spo2_pct": 95}, Raw: []byte(`{"model":7,"measures":[{"value":95,"type":54,"unit":0,"fm":3}]}`)}
	if _, err := s.UpsertMeasurements(ctx, u.ID, []models.Measurement{other, deviceless, noRaw, badRaw, legacyMeasurement("6", at)}); err != nil {
		t.Fatal(err)
	}
	manual := models.ScaleReading{MeasuredAt: at, Source: models.SourceManual, Method: models.MethodManualEntry}
	noID := legacyReading("x", at)
	noID.ExternalID = nil // a Withings reading that cannot be matched
	orphan := legacyReading("77", at)
	orphan.MeasuredAt = at.Add(time.Hour) // no measurement with this id
	noDevice := legacyReading("3", at.Add(2*time.Hour))
	has := legacyReading("6", at.Add(3*time.Hour))
	has.Device = &models.DeviceRef{ID: "kept"}
	if _, err := s.UpsertScaleReadings(ctx, u.ID, []models.ScaleReading{manual, orphan, noDevice, has}); err != nil {
		t.Fatal(err)
	}
	// a Withings reading with no external id cannot be stored through the API, so write it directly
	if err := s.ExecForTests(ctx, `UPDATE scale_readings SET external_id = NULL WHERE external_id = '77'`); err != nil {
		t.Fatal(err)
	}
	_ = noID
	s.Close()

	s = openFile(t, path)
	byID := map[string]models.Measurement{}
	ms, _ := s.ListMeasurements(ctx, u.ID)
	for _, m := range ms {
		byID[m.ExternalID] = m
	}
	if m := byID["2"]; m.Values["fat_free_mass_trunk_kg"] != 3.68 || m.Device != nil || m.Meta != nil {
		t.Errorf("another source: %+v", m)
	}
	for _, id := range []string{"3", "4", "5"} {
		if m := byID[id]; m.Device != nil || m.Meta != nil {
			t.Errorf("measurement %s was given metadata: %+v", id, m)
		}
	}
	rs, _ := s.ListScaleReadings(ctx, u.ID)
	for _, r := range rs {
		switch {
		case r.Source == models.SourceManual, r.Meta != nil && r.Device != nil && r.Device.ID == "kept":
		case r.Device != nil && r.Device.ID == "h1":
			t.Errorf("a reading without a measurement to take over from was given a device: %+v", r)
		}
	}
}

func TestTheUpgradeSkipsRowsItCannotOpenAndStillStarts(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "a.db")
	at := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	s := openFile(t, path, WithCipher(testCipher(t, 1)))
	u, _ := s.CreateUser(ctx, "alice")
	if _, err := s.UpsertMeasurements(ctx, u.ID, []models.Measurement{legacyMeasurement("1", at), legacyMeasurement("2", at)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertScaleReadings(ctx, u.ID, []models.ScaleReading{legacyReading("1", at)}); err != nil {
		t.Fatal(err)
	}
	// one measurement is moved to another row (its seal no longer opens), the reading is damaged
	if err := s.ExecForTests(ctx, `UPDATE measurements SET row_uid = 'moved' WHERE external_id = '1'`); err != nil {
		t.Fatal(err)
	}
	if err := s.ExecForTests(ctx, `UPDATE scale_readings SET row_uid = 'moved'`); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s = openFile(t, path, WithCipher(testCipher(t, 1)))
	if got := rawColumn(t, s, `SELECT row_uid FROM measurements WHERE external_id = '1'`); got != "moved" {
		t.Errorf("an unreadable measurement was rewritten: %q", got)
	}
	if got := rawColumn(t, s, `SELECT row_uid FROM scale_readings`); got != "moved" {
		t.Errorf("an unreadable reading was rewritten: %q", got)
	}
	if rawColumn(t, s, `SELECT row_uid FROM measurements WHERE external_id = '2'`) == "moved" {
		t.Error("the readable measurement was not upgraded")
	}
	s.Close()

	// without the key the encrypted rows cannot be opened at all, and are left as they are
	plain, err := Open(ctx, DriverSQLite, "file:"+path)
	if err != nil {
		t.Fatalf("start without the key: %v", err)
	}
	defer plain.Close()
	if !strings.HasPrefix(rawColumn(t, plain, `SELECT data FROM measurements WHERE external_id = '2'`), encPrefix) {
		t.Error("an encrypted measurement was changed without the key")
	}
}

func TestTheUpgradeRefusesToStartWhenTheDatabaseRefusesItsWrites(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	for _, c := range []struct{ name, event, table string }{
		{"a measurement", "UPDATE", "measurements"},
		{"a reading", "UPDATE", "scale_readings"},
		{"the change counter", "UPDATE", "body_user_state"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dsn := fileDSN(t)
			s, err := Open(ctx, DriverSQLite, dsn)
			if err != nil {
				t.Fatal(err)
			}
			u, _ := s.CreateUser(ctx, "alice")
			if _, err := s.UpsertMeasurements(ctx, u.ID, []models.Measurement{legacyMeasurement("1", at)}); err != nil {
				t.Fatal(err)
			}
			if _, err := s.UpsertScaleReadings(ctx, u.ID, []models.ScaleReading{legacyReading("1", at)}); err != nil {
				t.Fatal(err)
			}
			s.Close()
			refuseWrites(t, dsn, c.event, c.table)
			if _, err := Open(ctx, DriverSQLite, dsn); err == nil || !strings.Contains(err.Error(), "upgrade measurements") || !strings.Contains(err.Error(), "writes refused") {
				t.Fatalf("got %v", err)
			}
		})
	}
	t.Run("the body database of its own", func(t *testing.T) {
		dsn := fileDSN(t)
		b, err := OpenBody(ctx, DriverSQLite, dsn)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.UpsertMeasurements(ctx, 1, []models.Measurement{legacyMeasurement("1", at)}); err != nil {
			t.Fatal(err)
		}
		b.Close()
		refuseWrites(t, dsn, "UPDATE", "measurements")
		if _, err := OpenBody(ctx, DriverSQLite, dsn); err == nil || !strings.Contains(err.Error(), "upgrade measurements") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("the measurements cannot be read", func(t *testing.T) {
		dsn := fileDSN(t)
		b, err := OpenBody(ctx, DriverSQLite, dsn)
		if err != nil {
			t.Fatal(err)
		}
		if err := execBody(b, `ALTER TABLE measurements RENAME TO gone`); err != nil {
			t.Fatal(err)
		}
		b.Close()
		if _, err := OpenBody(ctx, DriverSQLite, dsn, WithoutMigrate()); err != nil {
			t.Fatalf("without migrations nothing is upgraded: %v", err)
		}
		if _, err := OpenBody(ctx, DriverSQLite, dsn); err == nil || !strings.Contains(err.Error(), "upgrade measurements") {
			t.Fatalf("got %v", err)
		}
	})
}

func TestUpgradeMeasurementKeepsWhatIsAlreadyThereWhenKeysCollide(t *testing.T) {
	zero := int64(3)
	m := models.Measurement{Source: "withings", Values: map[string]float64{"withings_type_159": 1, "nerve_health_score_right_foot": 2, "fat_mass_segment_p12": 5},
		Meta: map[string]models.ValueMeta{"withings_type_159": {FM: new(int)}, "nerve_health_score_right_foot": {Algo: &zero}, "fat_mass_segment_p12": {FM: new(int)}}}
	if !upgradeMeasurement(&m) {
		t.Fatal("a measurement with old keys was not changed")
	}
	if m.Values["nerve_health_score_right_foot"] != 2 || m.Values["fat_mass_trunk_kg"] != 5 || len(m.Values) != 2 {
		t.Errorf("values: %+v", m.Values)
	}
	if m.Meta["nerve_health_score_right_foot"].Algo == nil || m.Meta["fat_mass_trunk_kg"].FM == nil || len(m.Meta) != 2 {
		t.Errorf("meta: %+v", m.Meta)
	}
	if upgradeMeasurement(&m) {
		t.Error("an upgraded measurement was changed again")
	}
}

func execBody(b *BodyStore, q string) error {
	_, err := b.db.ExecContext(context.Background(), q)
	return err
}

func TestUpgradeMeasurementTakesMetadataOnlyForValuesTheMeasurementHas(t *testing.T) {
	m := models.Measurement{Source: "withings", Values: map[string]float64{"spo2_pct": 97},
		Raw: []byte(`{"hash_deviceid":"h","measures":[{"value":75617,"type":1,"unit":-3,"fm":131},{"value":97,"type":54,"unit":0,"fm":3}]}`)}
	if !upgradeMeasurement(&m) || m.Device == nil || len(m.Meta) != 1 || *m.Meta["spo2_pct"].FM != 3 {
		t.Fatalf("measurement: %+v", m)
	}
}
