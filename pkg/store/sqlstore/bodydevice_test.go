package sqlstore

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

const (
	devRef = "device:7"
	devMAC = "AA11BB22CC33"
)

func devBody(t *testing.T) *BodyStore {
	t.Helper()
	return openBodyFile(t, filepath.Join(t.TempDir(), "body.db"), WithCipher(cipherWith(t, 7)))
}

func devReading(ext string, at time.Time, mac string) models.ScaleReading {
	w := 70.5
	return models.ScaleReading{
		MeasuredAt: at, WeightKg: &w, Source: "yow", Method: models.MethodScale, ExternalID: &ext,
		Device: &models.DeviceRef{ID: mac},
	}
}

func devMeasurement(ext string, at time.Time, mac string) models.Measurement {
	return models.Measurement{
		MeasuredAt: at, Source: "yow", Method: models.MethodScale, Kind: models.KindScale, ExternalID: ext,
		Values: map[string]float64{"weight_kg": 70.5}, Device: &models.DeviceRef{ID: mac},
	}
}

func mustExecBody(t *testing.T, b *BodyStore, q string) {
	t.Helper()
	if _, err := b.db.ExecContext(context.Background(), q); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// failOn makes a statement on a table fail, as a disk or constraint error would.
func failOn(t *testing.T, b *BodyStore, event, table string) {
	t.Helper()
	mustExecBody(t, b, fmt.Sprintf(`CREATE TRIGGER fail_%s_%s BEFORE %s ON %s BEGIN SELECT RAISE(ABORT, 'disk on fire'); END`, event, table, event, table))
}

var t0 = time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC)

func TestReadingsOfADeviceAreListedByItsReferenceAndKeepItOnUpdate(t *testing.T) {
	ctx := context.Background()
	b := devBody(t)
	for i := 0; i < 3; i++ {
		user := int64(1 + i%2)
		if _, err := b.UpsertScaleReadingsOnDevice(ctx, user, devRef, []models.ScaleReading{devReading(fmt.Sprint("e", i), t0.Add(time.Duration(i)*time.Hour), devMAC)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.UpsertScaleReadings(ctx, 1, []models.ScaleReading{devReading("other", t0, devMAC)}); err != nil { // no reference
		t.Fatal(err)
	}
	if _, err := b.UpsertMeasurementsOnDevice(ctx, 1, devRef, []models.Measurement{devMeasurement("e0", t0, devMAC)}); err != nil {
		t.Fatal(err)
	}
	// An update without a reference keeps the one the row has.
	if _, err := b.UpsertScaleReadings(ctx, 1, []models.ScaleReading{devReading("e0", t0, devMAC)}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.UpsertMeasurements(ctx, 1, []models.Measurement{devMeasurement("e0", t0, devMAC)}); err != nil {
		t.Fatal(err)
	}
	if got := rawBody(t, b, `SELECT COUNT(*) FROM scale_readings WHERE device_ref = 'device:7'`); got != "3" {
		t.Fatalf("readings with the reference: %s", got)
	}
	if got := rawBody(t, b, `SELECT COUNT(*) FROM measurements WHERE device_ref = 'device:7'`); got != "1" {
		t.Fatalf("measurements with the reference: %s", got)
	}
	if got := rawBody(t, b, `SELECT COUNT(*) FROM scale_readings WHERE device_ref IS NULL`); got != "1" {
		t.Fatalf("readings without: %s", got)
	}

	page, next, err := b.ListDeviceReadings(ctx, devRef, store.ListFilter{Limit: 2})
	if err != nil || len(page) != 2 || next == nil || *page[0].ExternalID != "e2" || page[0].UserID != 1 || page[1].UserID != 2 {
		t.Fatalf("first page: %+v %v %v", page, next, err)
	}
	page, next, err = b.ListDeviceReadings(ctx, devRef, store.ListFilter{Limit: 2, After: next})
	if err != nil || len(page) != 1 || next != nil || *page[0].ExternalID != "e0" {
		t.Fatalf("second page: %+v %v %v", page, next, err)
	}
	all, _, err := b.ListDeviceReadings(ctx, devRef, store.ListFilter{Since: t0.Add(time.Hour), Until: t0.Add(2 * time.Hour)})
	if err != nil || len(all) != 2 {
		t.Fatalf("window: %+v %v", all, err)
	}
	if none, _, err := b.ListDeviceReadings(ctx, "device:8", store.ListFilter{}); err != nil || len(none) != 0 {
		t.Fatalf("another device: %+v %v", none, err)
	}
	// A row that cannot be opened fails the listing; a broken table too.
	mustExecBody(t, b, `UPDATE scale_readings SET data = 'not json' WHERE device_ref = 'device:7'`)
	if _, _, err := b.ListDeviceReadings(ctx, devRef, store.ListFilter{}); err == nil {
		t.Error("a damaged row listed")
	}
	mustExecBody(t, b, `DROP TABLE scale_readings`)
	if _, _, err := b.ListDeviceReadings(ctx, devRef, store.ListFilter{}); err == nil {
		t.Error("a missing table listed")
	}
}

func TestMovingAReadingReSealsItForTheTargetAndCanBeUndone(t *testing.T) {
	ctx := context.Background()
	b := devBody(t)
	if _, err := b.UpsertScaleReadingsOnDevice(ctx, 1, devRef, []models.ScaleReading{devReading("v1:7:100:w", t0, devMAC)}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.UpsertMeasurementsOnDevice(ctx, 1, devRef, []models.Measurement{devMeasurement("v1:7:100:w", t0, devMAC)}); err != nil {
		t.Fatal(err)
	}
	v1, _ := b.BodyVersion(ctx, 1)
	v2, _ := b.BodyVersion(ctx, 2)
	list, _, _ := b.ListDeviceReadings(ctx, devRef, store.ListFilter{})
	newID, err := b.MoveScaleReading(ctx, devRef, devMAC, 1, 2, list[0].ID)
	if err != nil || newID == 0 {
		t.Fatalf("move: %d %v", newID, err)
	}
	if n, _ := b.ListScaleReadings(ctx, 1); len(n) != 0 {
		t.Errorf("the original stayed: %+v", n)
	}
	if n, _ := b.ListMeasurements(ctx, 1); len(n) != 0 {
		t.Errorf("the original group stayed: %+v", n)
	}
	moved, err := b.ListScaleReadings(ctx, 2) // opens the re-sealed row
	if err != nil || len(moved) != 1 || moved[0].ID != newID || *moved[0].WeightKg != 70.5 || *moved[0].ExternalID != "v1:7:100:w" || moved[0].Device.ID != devMAC {
		t.Fatalf("moved: %+v %v", moved, err)
	}
	if ms, err := b.ListMeasurements(ctx, 2); err != nil || len(ms) != 1 || ms[0].Values["weight_kg"] != 70.5 {
		t.Fatalf("moved group: %+v %v", ms, err)
	}
	if got := rawBody(t, b, `SELECT moved_from FROM measurements`); got != "1" {
		t.Errorf("group moved_from = %s", got)
	}
	if n, _ := b.BodyVersion(ctx, 1); n != v1+1 {
		t.Errorf("source version %d, want %d", n, v1+1)
	}
	if n, _ := b.BodyVersion(ctx, 2); n != v2+1 {
		t.Errorf("target version %d, want %d", n, v2+1)
	}
	list, _, _ = b.ListDeviceReadings(ctx, devRef, store.ListFilter{})
	if len(list) != 1 || list[0].UserID != 2 || list[0].MovedFrom != 1 {
		t.Fatalf("owner list: %+v", list)
	}
	// Undo: moving it back records the other user.
	if _, err := b.MoveScaleReading(ctx, devRef, devMAC, 2, 1, list[0].ID); err != nil {
		t.Fatal(err)
	}
	list, _, _ = b.ListDeviceReadings(ctx, devRef, store.ListFilter{})
	if len(list) != 1 || list[0].UserID != 1 || list[0].MovedFrom != 2 {
		t.Fatalf("after undo: %+v", list)
	}
}

func TestAMoveIsRefusedWhenItDoesNotFitAndLeavesEverythingAsItWas(t *testing.T) {
	ctx := context.Background()
	setup := func(t *testing.T) (*BodyStore, int64) {
		b := devBody(t)
		if _, err := b.UpsertScaleReadingsOnDevice(ctx, 1, devRef, []models.ScaleReading{devReading("x", t0, devMAC)}); err != nil {
			t.Fatal(err)
		}
		if _, err := b.UpsertMeasurementsOnDevice(ctx, 1, devRef, []models.Measurement{devMeasurement("x", t0, devMAC)}); err != nil {
			t.Fatal(err)
		}
		l, _, _ := b.ListDeviceReadings(ctx, devRef, store.ListFilter{})
		return b, l[0].ID
	}
	unchanged := func(t *testing.T, b *BodyStore) {
		t.Helper()
		if n, _ := b.ListScaleReadings(ctx, 1); len(n) != 1 {
			t.Errorf("the reading of the source is gone")
		}
		if n, _ := b.ListScaleReadings(ctx, 2); len(n) != 0 {
			t.Errorf("the target got a reading")
		}
		if n, _ := b.ListMeasurements(ctx, 2); len(n) != 0 {
			t.Errorf("the target got a measurement")
		}
	}
	for name, tc := range map[string]struct {
		do   func(b *BodyStore, id int64) error
		want error
	}{
		"another source user": {func(b *BodyStore, id int64) error {
			_, e := b.MoveScaleReading(ctx, devRef, devMAC, 3, 2, id)
			return e
		}, store.ErrNotFound},
		"another device": {func(b *BodyStore, id int64) error {
			_, e := b.MoveScaleReading(ctx, "device:8", devMAC, 1, 2, id)
			return e
		}, store.ErrNotFound},
		"another device id": {func(b *BodyStore, id int64) error {
			_, e := b.MoveScaleReading(ctx, devRef, "FFFFFFFFFFFF", 1, 2, id)
			return e
		}, store.ErrNotFound},
		"no device id": {func(b *BodyStore, id int64) error { _, e := b.MoveScaleReading(ctx, devRef, "", 1, 2, id); return e }, store.ErrNotFound},
		"no such reading": {func(b *BodyStore, id int64) error {
			_, e := b.MoveScaleReading(ctx, devRef, devMAC, 1, 2, id+99)
			return e
		}, store.ErrNotFound},
		"the same user": {func(b *BodyStore, id int64) error {
			_, e := b.MoveScaleReading(ctx, devRef, devMAC, 1, 1, id)
			return e
		}, store.ErrInvalid},
		"no device": {func(b *BodyStore, id int64) error { _, e := b.MoveScaleReading(ctx, "", devMAC, 1, 2, id); return e }, store.ErrInvalid},
		"the target has it too": {func(b *BodyStore, id int64) error {
			if _, e := b.UpsertScaleReadings(ctx, 2, []models.ScaleReading{devReading("x", t0, devMAC)}); e != nil {
				return e
			}
			_, e := b.MoveScaleReading(ctx, devRef, devMAC, 1, 2, id)
			return e
		}, store.ErrExists},
		"the target has its group": {func(b *BodyStore, id int64) error {
			if _, e := b.UpsertMeasurements(ctx, 2, []models.Measurement{devMeasurement("x", t0, devMAC)}); e != nil {
				return e
			}
			_, e := b.MoveScaleReading(ctx, devRef, devMAC, 1, 2, id)
			return e
		}, store.ErrExists},
	} {
		t.Run(name, func(t *testing.T) {
			b, id := setup(t)
			if err := tc.do(b, id); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if n, _ := b.ListScaleReadings(ctx, 1); len(n) != 1 {
				t.Errorf("the reading of the source is gone")
			}
			if n, _ := b.ListMeasurements(ctx, 1); len(n) != 1 {
				t.Errorf("the group of the source is gone")
			}
			if name != "the target has it too" && name != "the target has its group" {
				unchanged(t, b)
			}
		})
	}

	t.Run("a reading without an external id", func(t *testing.T) {
		b := devBody(t)
		r := devReading("x", t0, devMAC)
		r.ExternalID = nil
		if _, err := b.UpsertScaleReadingsOnDevice(ctx, 1, devRef, []models.ScaleReading{r}); err != nil {
			t.Fatal(err)
		}
		l, _, _ := b.ListDeviceReadings(ctx, devRef, store.ListFilter{})
		if _, err := b.MoveScaleReading(ctx, devRef, devMAC, 1, 2, l[0].ID); !errors.Is(err, store.ErrInvalid) {
			t.Fatalf("got %v", err)
		}
	})

	faults := map[string]func(t *testing.T, b *BodyStore){
		"the reading cannot be opened": func(t *testing.T, b *BodyStore) { mustExecBody(t, b, `UPDATE scale_readings SET data = 'not json'`) },
		"the group cannot be opened": func(t *testing.T, b *BodyStore) {
			mustExecBody(t, b, `UPDATE measurements SET data = '`+encV2+`garbage'`)
		},
		"the reading cannot be written":   func(t *testing.T, b *BodyStore) { failOn(t, b, "INSERT", "scale_readings") },
		"the original cannot be deleted":  func(t *testing.T, b *BodyStore) { failOn(t, b, "DELETE", "scale_readings") },
		"the groups cannot be read":       func(t *testing.T, b *BodyStore) { mustExecBody(t, b, `DROP TABLE measurements`) },
		"the group cannot be written":     func(t *testing.T, b *BodyStore) { failOn(t, b, "INSERT", "measurements") },
		"the original group cannot go":    func(t *testing.T, b *BodyStore) { failOn(t, b, "DELETE", "measurements") },
		"the version of the source fails": func(t *testing.T, b *BodyStore) { mustExecBody(t, b, `DROP TABLE body_user_state`) },
		"the select fails": func(t *testing.T, b *BodyStore) {
			mustExecBody(t, b, `ALTER TABLE scale_readings RENAME COLUMN device_ref TO gone`)
		},
	}
	for name, fault := range faults {
		t.Run(name, func(t *testing.T) {
			b, id := setup(t)
			fault(t, b)
			if _, err := b.MoveScaleReading(ctx, devRef, devMAC, 1, 2, id); err == nil || errors.Is(err, store.ErrNotFound) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func devGroup(ext string, mac string) models.UnattributedGroup {
	r := devReading(ext, t0, mac)
	return models.UnattributedGroup{Reading: &r, Measurements: []models.Measurement{devMeasurement(ext, t0, mac)}, Reason: "unknown_user"}
}

func TestUnattributedGroupsAreSealedListedAndDeleted(t *testing.T) {
	ctx := context.Background()
	b := devBody(t)
	id1, err := b.InsertUnattributed(ctx, devRef, devGroup("g1", devMAC), t0, false)
	if err != nil {
		t.Fatal(err)
	}
	id2, err := b.InsertUnattributed(ctx, devRef, devGroup("g2", devMAC), t0.Add(time.Hour), true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.InsertUnattributed(ctx, "device:8", devGroup("g3", devMAC), t0, false); err != nil {
		t.Fatal(err)
	}
	if raw := rawBody(t, b, `SELECT data FROM unattributed_readings WHERE id = `+fmt.Sprint(id1)); !strings.HasPrefix(raw, encV2) || strings.Contains(raw, devMAC) {
		t.Fatalf("not sealed: %q", raw)
	}
	page, next, err := b.ListUnattributed(ctx, devRef, store.ListFilter{Limit: 1})
	if err != nil || len(page) != 1 || next == nil || page[0].ID != id2 || !page[0].UntrustedTime || page[0].ScaleRef != devRef || page[0].Group.Reading.Device.ID != devMAC || page[0].Group.Reason != "unknown_user" {
		t.Fatalf("page: %+v %v %v", page, next, err)
	}
	if page, next, err = b.ListUnattributed(ctx, devRef, store.ListFilter{Limit: 1, After: next, Since: t0}); err != nil || len(page) != 1 || next != nil || page[0].ID != id1 {
		t.Fatalf("page 2: %+v %v %v", page, next, err)
	}
	if page, _, err = b.ListUnattributed(ctx, devRef, store.ListFilter{Until: t0.Add(-time.Hour)}); err != nil || len(page) != 0 {
		t.Fatalf("before: %+v %v", page, err)
	}
	if g, err := b.GetUnattributed(ctx, devRef, id1); err != nil || g.Group.Measurements[0].ExternalID != "g1" {
		t.Fatalf("get: %+v %v", g, err)
	}
	if _, err := b.GetUnattributed(ctx, "device:8", id1); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("another device's get: %v", err)
	}
	if err := b.DeleteUnattributed(ctx, "device:8", id1); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("another device's delete: %v", err)
	}
	if err := b.DeleteUnattributed(ctx, devRef, id1); err != nil {
		t.Fatal(err)
	}
	if _, err := b.GetUnattributed(ctx, devRef, id1); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("get after delete: %v", err)
	}
	for _, c := range []struct {
		ref string
		at  time.Time
	}{{"", t0}, {devRef, time.Time{}}} {
		if _, err := b.InsertUnattributed(ctx, c.ref, devGroup("x", devMAC), c.at, false); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("insert %+v: %v", c, err)
		}
	}
	nan := math.NaN()
	if _, err := b.InsertUnattributed(ctx, devRef, models.UnattributedGroup{Reading: &models.ScaleReading{WeightKg: &nan}}, t0, false); err == nil {
		t.Error("a group that cannot be encoded was stored")
	}

	// A damaged row fails the reads that open it.
	mustExecBody(t, b, `UPDATE unattributed_readings SET data = 'not json'`)
	if _, _, err := b.ListUnattributed(ctx, devRef, store.ListFilter{}); err == nil {
		t.Error("a damaged row listed")
	}
	if _, err := b.GetUnattributed(ctx, devRef, id2); err == nil || errors.Is(err, store.ErrNotFound) {
		t.Errorf("a damaged row got: %v", err)
	}
	mustExecBody(t, b, `UPDATE unattributed_readings SET data = '`+encV2+`garbage'`)
	if _, err := b.GetUnattributed(ctx, devRef, id2); err == nil {
		t.Error("a row that does not open got")
	}

	mustExecBody(t, b, `DROP TABLE unattributed_readings`)
	if _, _, err := b.ListUnattributed(ctx, devRef, store.ListFilter{}); err == nil {
		t.Error("list")
	}
	if _, err := b.GetUnattributed(ctx, devRef, 1); err == nil || errors.Is(err, store.ErrNotFound) {
		t.Error("get")
	}
	if err := b.DeleteUnattributed(ctx, devRef, 1); err == nil || errors.Is(err, store.ErrNotFound) {
		t.Error("delete")
	}
	if _, err := b.InsertUnattributed(ctx, devRef, devGroup("x", devMAC), t0, false); err == nil {
		t.Error("insert")
	}
	if _, err := b.PurgeUnattributed(ctx, t0); err == nil {
		t.Error("purge")
	}
}

func TestOnlyTheNewestGroupsOfADeviceAreKeptAndOldOnesArePurged(t *testing.T) {
	ctx := context.Background()
	b := devBody(t)
	other, _ := b.InsertUnattributed(ctx, "device:8", devGroup("o", devMAC), t0, false)
	var first int64
	for i := 0; i < store.MaxUnattributedPerScale+3; i++ {
		id, err := b.InsertUnattributed(ctx, devRef, models.UnattributedGroup{Measurements: []models.Measurement{devMeasurement(fmt.Sprint("m", i), t0, devMAC)}}, t0.Add(time.Duration(i)*time.Second), false)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = id
		}
	}
	if n := rawBody(t, b, `SELECT COUNT(*) FROM unattributed_readings WHERE scale_ref = 'device:7'`); n != "500" {
		t.Fatalf("kept %s", n)
	}
	if _, err := b.GetUnattributed(ctx, devRef, first); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the oldest stayed: %v", err)
	}
	if _, err := b.GetUnattributed(ctx, "device:8", other); err != nil {
		t.Errorf("another device's group went: %v", err)
	}
	failOn(t, b, "DELETE", "unattributed_readings")
	if _, err := b.InsertUnattributed(ctx, devRef, devGroup("x", devMAC), t0, false); err == nil {
		t.Error("an insert whose clean-up failed succeeded")
	}
	mustExecBody(t, b, `DROP TRIGGER fail_DELETE_unattributed_readings`)
	if n := rawBody(t, b, `SELECT COUNT(*) FROM unattributed_readings WHERE scale_ref = 'device:7'`); n != "500" {
		t.Errorf("a failed insert left %s", n)
	}

	mustExecBody(t, b, `UPDATE unattributed_readings SET created_at = '2020-01-01 00:00:00' WHERE id <= 300`)
	n, err := b.PurgeUnattributed(ctx, time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || n == 0 {
		t.Fatalf("purge: %d %v", n, err)
	}
	if left := rawBody(t, b, `SELECT COUNT(*) FROM unattributed_readings WHERE created_at < '2021-01-01'`); left != "0" {
		t.Errorf("old rows left: %s", left)
	}
}

func TestClaimingAGroupStoresItForTheUserInOneStep(t *testing.T) {
	ctx := context.Background()
	b := devBody(t)
	id, _ := b.InsertUnattributed(ctx, devRef, devGroup("c1", devMAC), t0, false)
	before, _ := b.BodyVersion(ctx, 5)
	if _, err := b.ClaimUnattributed(ctx, devRef, id, devMAC, 5, true); err != nil {
		t.Fatal(err)
	}
	rs, err := b.ListScaleReadings(ctx, 5)
	if err != nil || len(rs) != 1 || !rs[0].AthleteMode || *rs[0].ExternalID != "c1" || rs[0].Source != "yow" || rs[0].Method != models.MethodScale {
		t.Fatalf("readings: %+v %v", rs, err)
	}
	if ms, err := b.ListMeasurements(ctx, 5); err != nil || len(ms) != 1 {
		t.Fatalf("measurements: %+v %v", ms, err)
	}
	if got := rawBody(t, b, `SELECT COUNT(*) FROM scale_readings WHERE device_ref = 'device:7'`); got != "1" {
		t.Errorf("device_ref not set: %s", got)
	}
	if n, _ := b.BodyVersion(ctx, 5); n != before+1 {
		t.Errorf("version %d", n)
	}
	if _, err := b.GetUnattributed(ctx, devRef, id); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the group stayed: %v", err)
	}

	// A group with a measurement only, and a reading without a method.
	mid, _ := b.InsertUnattributed(ctx, devRef, models.UnattributedGroup{Measurements: []models.Measurement{devMeasurement("c2", t0, devMAC)}}, t0, false)
	if claimedID, err := b.ClaimUnattributed(ctx, devRef, mid, devMAC, 5, false); err != nil || claimedID != 0 {
		t.Fatalf("measurement-only claim id: %d, %v", claimedID, err)
	}
	g := devGroup("c3", devMAC)
	g.Reading.Method = ""
	g.Measurements = nil
	nid, _ := b.InsertUnattributed(ctx, devRef, g, t0, false)
	if _, err := b.ClaimUnattributed(ctx, devRef, nid, devMAC, 5, false); err != nil {
		t.Fatal(err)
	}
	if rs, _ := b.ListScaleReadings(ctx, 5); len(rs) != 2 || rs[0].Method != models.MethodScale {
		t.Errorf("method default: %+v", rs)
	}
}

func TestClaimAndUnassignMoveECGChannelsInOneTransaction(t *testing.T) {
	ctx := context.Background()
	b := devBody(t)
	ext := "v1:device:100:e"
	group := devGroup(ext, devMAC)
	for n := 1; n <= models.MaxSeriesChannels; n++ {
		x := ecgSeries(fmt.Sprint(ext, n), t0, float64(n), 42)
		x.Source, x.Channel, x.Device = "yow", n, &models.DeviceRef{ID: devMAC, Model: "WBS08"}
		group.Series = append(group.Series, x)
	}
	// The claimant's existing series is replaced, not duplicated.
	if _, err := b.UpsertSeries(ctx, 5, []models.Series{group.Series[0]}); err != nil {
		t.Fatal(err)
	}
	group.Series[0].Samples[0] = 99
	id, err := b.InsertUnattributed(ctx, devRef, group, t0, false)
	if err != nil {
		t.Fatal(err)
	}
	readingID, err := b.ClaimUnattributed(ctx, devRef, id, devMAC, 5, false)
	if err != nil || readingID == 0 {
		t.Fatalf("claim: %d %v", readingID, err)
	}
	list, _, err := b.ListSeriesPage(ctx, 5, "", store.ListFilter{})
	if err != nil || len(list) != 4 {
		t.Fatalf("series: %+v %v", list, err)
	}
	for _, x := range list {
		got, err := b.GetSeries(ctx, 5, x.ID)
		if err != nil || got.Device == nil || got.Device.ID != devMAC || len(got.Samples) != 2 || (got.Channel == 1 && got.Samples[0] != 99) {
			t.Fatalf("series: %+v %v", got, err)
		}
	}
	// Similar IDs belonging to another source, user or kind must not be moved.
	other := ecgSeries(ext+"1", t0, 7)
	if _, err := b.UpsertSeries(ctx, 5, []models.Series{other}); err != nil {
		t.Fatal(err)
	}
	other.Source = "yow"
	if _, err := b.UpsertSeries(ctx, 6, []models.Series{other}); err != nil {
		t.Fatal(err)
	}
	other.Kind, other.Samples, other.Points = models.SeriesHRIntraday, nil, []models.SeriesPoint{{T: t0.Unix(), V: 60}}
	if _, err := b.UpsertSeries(ctx, 5, []models.Series{other}); err != nil {
		t.Fatal(err)
	}
	gid, _, err := b.UnassignScaleReading(ctx, devRef, devMAC, 5, readingID)
	if err != nil {
		t.Fatal(err)
	}
	g, err := b.GetUnattributed(ctx, devRef, gid)
	if err != nil || len(g.Group.Series) != 4 {
		t.Fatalf("unassigned: %+v %v", g, err)
	}
	for _, x := range g.Group.Series {
		if x.ID != 0 || x.UserID != 0 || !x.CreatedAt.IsZero() || len(x.Samples) != 2 || x.Device == nil || x.Device.Model != "WBS08" {
			t.Fatalf("unassigned series: %+v", x)
		}
	}
	if ids, err := b.SeriesExternalIDs(ctx, 5, "yow", models.SeriesECG); err != nil || len(ids) != 0 {
		t.Fatalf("original: %v %v", ids, err)
	}
	for _, q := range []struct {
		user         int64
		source, kind string
	}{{5, "withings", models.SeriesECG}, {6, "yow", models.SeriesECG}, {5, "yow", models.SeriesHRIntraday}} {
		if ids, err := b.SeriesExternalIDs(ctx, q.user, q.source, q.kind); err != nil || len(ids) != 1 {
			t.Fatalf("unrelated: %v %v", ids, err)
		}
	}
}

func TestClaimRejectsEachItemWithoutTheRequestedDevice(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name   string
		change func(*models.UnattributedGroup)
	}{
		{"reading wrong", func(g *models.UnattributedGroup) { g.Reading.Device = &models.DeviceRef{ID: "other"} }},
		{"measurement wrong", func(g *models.UnattributedGroup) { g.Measurements[0].Device = &models.DeviceRef{ID: "other"} }},
		{"measurement missing", func(g *models.UnattributedGroup) { g.Measurements[0].Device = nil }},
		{"series wrong", func(g *models.UnattributedGroup) { g.Series[0].Device = &models.DeviceRef{ID: "other"} }},
		{"series missing", func(g *models.UnattributedGroup) { g.Series[0].Device = nil }},
		{"series-only mixed", func(g *models.UnattributedGroup) {
			g.Reading = nil
			g.Measurements = nil
			x := g.Series[0]
			x.Device = &models.DeviceRef{ID: "other"}
			g.Series = append(g.Series, x)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := devBody(t)
			g := devGroup("v1:device:100:e", devMAC)
			x := ecgSeries("v1:device:100:e1", t0, 3)
			x.Source, x.Device = "yow", &models.DeviceRef{ID: devMAC}
			g.Series = []models.Series{x}
			tc.change(&g)
			id, err := b.InsertUnattributed(ctx, devRef, g, t0, false)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := b.ClaimUnattributed(ctx, devRef, id, devMAC, 5, false); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("claim: %v", err)
			}
			if _, err := b.GetUnattributed(ctx, devRef, id); err != nil {
				t.Fatalf("group missing: %v", err)
			}
			if ids, err := b.SeriesExternalIDs(ctx, 5, "yow", models.SeriesECG); err != nil || len(ids) != 0 {
				t.Fatalf("series: %v %v", ids, err)
			}
		})
	}
}

func TestUnassignOnlyMovesSeriesOfTheRequestedDevice(t *testing.T) {
	ctx := context.Background()
	b := devBody(t)
	ext := "v1:device:100:e"
	if _, err := b.UpsertScaleReadingsOnDevice(ctx, 5, devRef, []models.ScaleReading{devReading(ext, t0, devMAC)}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.UpsertMeasurementsOnDevice(ctx, 5, devRef, []models.Measurement{devMeasurement(ext, t0, "other")}); err != nil {
		t.Fatal(err)
	}
	var input []models.Series
	for n := 0; n < 3; n++ {
		x := ecgSeries(fmt.Sprint(ext, n), t0, float64(n))
		x.Source, x.Channel = "yow", n
		if n == 0 {
			x.Device = &models.DeviceRef{ID: devMAC}
		}
		if n == 1 {
			x.Device = &models.DeviceRef{ID: "other"}
		}
		input = append(input, x)
	}
	if _, err := b.UpsertSeries(ctx, 5, input); err != nil {
		t.Fatal(err)
	}
	readings, _, err := b.ListDeviceReadings(ctx, devRef, store.ListFilter{})
	if err != nil || len(readings) != 1 {
		t.Fatalf("readings: %+v %v", readings, err)
	}
	gid, _, err := b.UnassignScaleReading(ctx, devRef, devMAC, 5, readings[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	g, err := b.GetUnattributed(ctx, devRef, gid)
	if err != nil || len(g.Group.Series) != 1 || g.Group.Series[0].Channel != 0 || g.Group.Series[0].ExternalID != ext+"0" {
		t.Fatalf("group: %+v %v", g, err)
	}
	ids, err := b.SeriesExternalIDs(ctx, 5, "yow", models.SeriesECG)
	if err != nil || len(ids) != 2 || ids[0] != ext+"1" || ids[1] != ext+"2" {
		t.Fatalf("remaining: %v %v", ids, err)
	}
	if ms, err := b.ListMeasurements(ctx, 5); err != nil || len(ms) != 1 || ms[0].Device.ID != "other" || len(g.Group.Measurements) != 0 {
		t.Fatalf("measurements: %+v %v", ms, err)
	}
}

func TestUnassignRejectsMoreSeriesThanAGroupCanHold(t *testing.T) {
	ctx := context.Background()
	b := devBody(t)
	ext := "v1:device:100:e"
	if _, err := b.UpsertScaleReadingsOnDevice(ctx, 5, devRef, []models.ScaleReading{devReading(ext, t0, devMAC)}); err != nil {
		t.Fatal(err)
	}
	var input []models.Series
	for n := 0; n <= models.MaxSeriesChannels; n++ {
		x := ecgSeries(fmt.Sprint(ext, n), t0, float64(n))
		x.Source, x.Channel, x.Device = "yow", n, &models.DeviceRef{ID: devMAC}
		input = append(input, x)
	}
	if _, err := b.UpsertSeries(ctx, 5, input); err != nil {
		t.Fatal(err)
	}
	readings, _, err := b.ListDeviceReadings(ctx, devRef, store.ListFilter{})
	if err != nil || len(readings) != 1 {
		t.Fatalf("readings: %+v %v", readings, err)
	}
	if _, _, err := b.UnassignScaleReading(ctx, devRef, devMAC, 5, readings[0].ID); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("unassign: %v", err)
	}
	ids, err := b.SeriesExternalIDs(ctx, 5, "yow", models.SeriesECG)
	if err != nil || len(ids) != len(input) {
		t.Fatalf("series: %v %v", ids, err)
	}
	if readings, err := b.ListScaleReadings(ctx, 5); err != nil || len(readings) != 1 {
		t.Fatalf("reading: %+v %v", readings, err)
	}
}

func TestSeriesFailuresRollBackClaimAndUnassign(t *testing.T) {
	ctx := context.Background()
	for _, operation := range []string{"claim", "unassign"} {
		t.Run(operation, func(t *testing.T) {
			b := devBody(t)
			ext := "v1:device:100:e"
			g := devGroup(ext, devMAC)
			x := ecgSeries(ext+"1", t0, 5)
			x.Source, x.Device = "yow", &models.DeviceRef{ID: devMAC}
			g.Series = []models.Series{x}
			id, err := b.InsertUnattributed(ctx, devRef, g, t0, false)
			if err != nil {
				t.Fatal(err)
			}
			if operation == "claim" {
				failOn(t, b, "INSERT", "series")
				if _, err := b.ClaimUnattributed(ctx, devRef, id, devMAC, 5, false); err == nil {
					t.Fatal("claim succeeded")
				}
				if _, err := b.GetUnattributed(ctx, devRef, id); err != nil {
					t.Fatal(err)
				}
				if readings, err := b.ListScaleReadings(ctx, 5); err != nil || len(readings) != 0 {
					t.Fatalf("readings: %+v %v", readings, err)
				}
			} else {
				rid, err := b.ClaimUnattributed(ctx, devRef, id, devMAC, 5, false)
				if err != nil {
					t.Fatal(err)
				}
				failOn(t, b, "DELETE", "series")
				if _, _, err := b.UnassignScaleReading(ctx, devRef, devMAC, 5, rid); err == nil {
					t.Fatal("unassign succeeded")
				}
				if readings, err := b.ListScaleReadings(ctx, 5); err != nil || len(readings) != 1 {
					t.Fatalf("readings: %+v %v", readings, err)
				}
				if ids, err := b.SeriesExternalIDs(ctx, 5, "yow", models.SeriesECG); err != nil || len(ids) != 1 {
					t.Fatalf("series: %v %v", ids, err)
				}
			}
		})
	}
}

func TestAClaimThatDoesNotFitChangesNothing(t *testing.T) {
	ctx := context.Background()
	noExt := devGroup("n", devMAC)
	noExt.Reading.ExternalID = nil
	badMeas := devGroup("b", devMAC)
	badMeas.Measurements[0].Kind = ""
	noDevice := models.UnattributedGroup{Measurements: []models.Measurement{{Source: "yow", ExternalID: "z"}}}
	for name, tc := range map[string]struct {
		g      models.UnattributedGroup
		ref    string
		mac    string
		before func(b *BodyStore)
		want   error
	}{
		"another device":           {g: devGroup("a", devMAC), ref: "device:8", mac: devMAC, want: store.ErrNotFound},
		"another device id":        {g: devGroup("a", devMAC), ref: devRef, mac: "FFFFFFFFFFFF", want: store.ErrNotFound},
		"no device id":             {g: devGroup("a", devMAC), ref: devRef, mac: "", want: store.ErrNotFound},
		"a group without a device": {g: noDevice, ref: devRef, mac: devMAC, want: store.ErrNotFound},
		"no external id":           {g: noExt, ref: devRef, mac: devMAC, want: store.ErrInvalid},
		"a bad measurement":        {g: badMeas, ref: devRef, mac: devMAC, want: store.ErrInvalid},
		"the user has it": {g: devGroup("a", devMAC), ref: devRef, mac: devMAC, want: store.ErrExists, before: func(b *BodyStore) {
			if _, err := b.UpsertScaleReadings(ctx, 5, []models.ScaleReading{devReading("a", t0, devMAC)}); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			b := devBody(t)
			id, err := b.InsertUnattributed(ctx, devRef, tc.g, t0, false)
			if err != nil {
				t.Fatal(err)
			}
			if tc.before != nil {
				tc.before(b)
			}
			rsBefore, _ := b.ListScaleReadings(ctx, 5)
			if _, err := b.ClaimUnattributed(ctx, tc.ref, id, tc.mac, 5, false); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if _, err := b.GetUnattributed(ctx, devRef, id); err != nil {
				t.Errorf("the group is gone: %v", err)
			}
			if rs, _ := b.ListScaleReadings(ctx, 5); len(rs) != len(rsBefore) {
				t.Errorf("the user's readings changed: %+v", rs)
			}
		})
	}

	faults := map[string]func(t *testing.T, b *BodyStore){
		"the group cannot be opened": func(t *testing.T, b *BodyStore) {
			mustExecBody(t, b, `UPDATE unattributed_readings SET data = 'not json'`)
		},
		"the group cannot be selected": func(t *testing.T, b *BodyStore) { mustExecBody(t, b, `DROP TABLE unattributed_readings`) },
		"the reading cannot be stored": func(t *testing.T, b *BodyStore) { failOn(t, b, "INSERT", "scale_readings") },
		"the group cannot be stored":   func(t *testing.T, b *BodyStore) { failOn(t, b, "INSERT", "measurements") },
		"the group cannot be deleted":  func(t *testing.T, b *BodyStore) { failOn(t, b, "DELETE", "unattributed_readings") },
		"the version fails":            func(t *testing.T, b *BodyStore) { mustExecBody(t, b, `DROP TABLE body_user_state`) },
	}
	for name, fault := range faults {
		t.Run(name, func(t *testing.T) {
			b := devBody(t)
			id, _ := b.InsertUnattributed(ctx, devRef, devGroup("f", devMAC), t0, false)
			fault(t, b)
			if _, err := b.ClaimUnattributed(ctx, devRef, id, devMAC, 5, false); err == nil || errors.Is(err, store.ErrNotFound) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestUnattributedGroupsAreEncryptedFoundByTheKeyCheckAndRotated(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "body.db")

	// Written without a key, they are encrypted when a key arrives.
	plain := openBodyFile(t, path)
	id, _ := plain.InsertUnattributed(ctx, devRef, devGroup("p", devMAC), t0, false)
	if raw := rawBody(t, plain, `SELECT data FROM unattributed_readings`); strings.HasPrefix(raw, encPrefix) {
		t.Fatalf("sealed without a key: %q", raw)
	}
	plain.Close()
	keyed := openBodyFile(t, path, WithCipher(cipherWith(t, 7)))
	if raw := rawBody(t, keyed, `SELECT data FROM unattributed_readings`); !strings.HasPrefix(raw, encV2) {
		t.Fatalf("not encrypted on opening: %q", raw)
	}
	if g, err := keyed.GetUnattributed(ctx, devRef, id); err != nil || g.Group.Reading.Device.ID != devMAC {
		t.Fatalf("get: %+v %v", g, err)
	}
	// The key check is found from an unattributed row when body_meta has none.
	if has, _ := keyed.HasEncryptedValues(ctx); !has {
		t.Error("HasEncryptedValues missed the row")
	}
	mustExecBody(t, keyed, `DELETE FROM body_meta`)
	keyed.Close()
	if _, err := OpenBody(ctx, DriverSQLite, "file:"+path, WithCipher(cipherWith(t, 8))); err == nil {
		t.Fatal("a wrong key opened the database")
	}
	again := openBodyFile(t, path, WithCipher(cipherWith(t, 7)))

	// Rotation re-encrypts them.
	again.Close()
	rot := openBodyFile(t, path, WithCipher(cipherWith(t, 8, 7)))
	if dry, err := rot.Rekey(ctx, true); err != nil || dry.Changed != 1 {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if done, err := rot.Rekey(ctx, false); err != nil || done.Changed != 1 {
		t.Fatalf("rekey: %+v %v", done, err)
	}
	if again, _ := rot.Rekey(ctx, false); again.Changed != 0 || again.Current != 1 {
		t.Errorf("second rekey: %+v", again)
	}
	if g, err := rot.GetUnattributed(ctx, devRef, id); err != nil || g.Group.Reading == nil {
		t.Fatalf("after rotation: %+v %v", g, err)
	}
	mustExecBody(t, rot, `UPDATE unattributed_readings SET data = '`+encV2+`garbage'`)
	if _, err := rot.Rekey(ctx, false); err == nil {
		t.Error("rekey of a row that does not open succeeded")
	}
}

func TestEncryptingUnattributedGroupsFailsCleanly(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "body.db")
	plain := openBodyFile(t, path)
	if _, err := plain.InsertUnattributed(ctx, devRef, devGroup("p", devMAC), t0, false); err != nil {
		t.Fatal(err)
	}
	failOn(t, plain, "UPDATE", "unattributed_readings")
	plain.Close()
	if _, err := OpenBody(ctx, DriverSQLite, "file:"+path, WithCipher(cipherWith(t, 7))); err == nil || !strings.Contains(err.Error(), "encrypt existing data") {
		t.Fatalf("got %v", err)
	}
}

func TestRotatingUnattributedGroupsStopsWhenAnUpdateFails(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "body.db")
	old := openBodyFile(t, path, WithCipher(cipherWith(t, 7)))
	if _, err := old.InsertUnattributed(ctx, devRef, devGroup("r", devMAC), t0, false); err != nil {
		t.Fatal(err)
	}
	old.Close()
	rot := openBodyFile(t, path, WithCipher(cipherWith(t, 8, 7)))
	failOn(t, rot, "UPDATE", "unattributed_readings")
	if _, err := rot.Rekey(ctx, false); err == nil {
		t.Fatal("rekey succeeded")
	}
}
