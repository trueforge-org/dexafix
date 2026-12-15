package sqlstore

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

func TestDevicesAreStoredListedAndUpdatedByTheirExternalID(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, err := s.CreateUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateUser(ctx, "bob")
	if err != nil {
		t.Fatal(err)
	}
	model := 7
	first := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	older := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newer := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)

	t.Run("an empty list stores nothing", func(t *testing.T) {
		n, err := s.UpsertDevices(ctx, u.ID, nil)
		if err != nil || n != 0 {
			t.Fatalf("stored %d, %v", n, err)
		}
	})
	t.Run("a new device is inserted and the last of one external id in a call wins", func(t *testing.T) {
		n, err := s.UpsertDevices(ctx, u.ID, []models.Device{
			{Source: "withings", ExternalID: "a", Model: "stale", LastSeen: older},
			{Source: "withings", ExternalID: "b", Type: "Scale", Model: "Body Scan", ModelID: &model, Battery: "high", Firmware: "1.2",
				Timezone: "Europe/Berlin", FirstSession: &first, LastSeen: older},
			{Source: "withings", ExternalID: "a", Model: "fresh", LastSeen: newer},
		})
		if err != nil || n != 2 {
			t.Fatalf("stored %d, %v", n, err)
		}
		ds, err := s.ListDevices(ctx, u.ID)
		if err != nil || len(ds) != 2 {
			t.Fatalf("listed %+v, %v", ds, err)
		}
		if ds[0].ExternalID != "a" || ds[0].Model != "fresh" || !ds[0].LastSeen.Equal(newer) {
			t.Errorf("the most recently seen device must come first and carry the last of its call: %+v", ds[0])
		}
		b := ds[1]
		if b.ExternalID != "b" || b.Type != "Scale" || b.Model != "Body Scan" || b.ModelID == nil || *b.ModelID != 7 || b.Battery != "high" ||
			b.Firmware != "1.2" || b.Timezone != "Europe/Berlin" || b.FirstSession == nil || !b.FirstSession.Equal(first) || b.UserID != u.ID || b.Source != "withings" {
			t.Errorf("device did not round-trip: %+v", b)
		}
	})
	t.Run("a device that is listed again is updated in place", func(t *testing.T) {
		before, _ := s.ListDevices(ctx, u.ID)
		var idOfB int64
		for _, d := range before {
			if d.ExternalID == "b" {
				idOfB = d.ID
			}
		}
		if _, err := s.UpsertDevices(ctx, u.ID, []models.Device{{Source: "withings", ExternalID: "b", Battery: "low", LastSeen: newer.Add(time.Hour)}}); err != nil {
			t.Fatal(err)
		}
		after, err := s.ListDevices(ctx, u.ID)
		if err != nil || len(after) != 2 {
			t.Fatalf("listed %+v, %v", after, err)
		}
		if after[0].ExternalID != "b" || after[0].ID != idOfB || after[0].Battery != "low" || after[0].Model != "" {
			t.Errorf("update did not replace the description in place: %+v", after[0])
		}
	})
	t.Run("a device without a last seen time is seen now", func(t *testing.T) {
		before := time.Now().Add(-time.Minute)
		if _, err := s.UpsertDevices(ctx, u.ID, []models.Device{{Source: "csv", ExternalID: "c"}}); err != nil {
			t.Fatal(err)
		}
		ds, _ := s.ListDevices(ctx, u.ID)
		if len(ds) != 3 || ds[0].ExternalID != "c" || ds[0].LastSeen.Before(before) {
			t.Errorf("unexpected list: %+v", ds)
		}
	})
	t.Run("the devices of another user are not listed", func(t *testing.T) {
		ds, err := s.ListDevices(ctx, other.ID)
		if err != nil || len(ds) != 0 {
			t.Fatalf("listed %+v, %v", ds, err)
		}
	})
}

func TestADeviceWithoutASourceOrAnExternalIDIsRefused(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	for name, d := range map[string]models.Device{
		"without a source":       {ExternalID: "x"},
		"without an external id": {Source: "withings"},
	} {
		t.Run(name, func(t *testing.T) {
			n, err := s.UpsertDevices(ctx, 1, []models.Device{d})
			if !errors.Is(err, store.ErrInvalid) || n != 0 {
				t.Fatalf("stored %d, %v", n, err)
			}
		})
	}
}

func TestADeviceThatCannotBeWrittenAsJSONIsRefusedAndNothingIsStored(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, _ := s.CreateUser(ctx, "alice")
	beyond := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) // JSON has no year 10000
	n, err := s.UpsertDevices(ctx, u.ID, []models.Device{
		{Source: "csv", ExternalID: "ok"}, {Source: "csv", ExternalID: "bad", FirstSession: &beyond},
	})
	if err == nil || n != 0 {
		t.Fatalf("stored %d, %v", n, err)
	}
	if ds, _ := s.ListDevices(ctx, u.ID); len(ds) != 0 {
		t.Errorf("the transaction left %+v", ds)
	}
}

func TestADeviceIsSealedWithTheBodyKeyAndBoundToItsRow(t *testing.T) {
	ctx := context.Background()
	s := openFile(t, t.TempDir()+"/d.db", WithCipher(testCipher(t, 1)))
	u, _ := s.CreateUser(ctx, "alice")
	if _, err := s.UpsertDevices(ctx, u.ID, []models.Device{{Source: "csv", ExternalID: "d", Model: "Secret Scale"}}); err != nil {
		t.Fatal(err)
	}
	raw := rawColumn(t, s, `SELECT data FROM devices`)
	if !strings.HasPrefix(raw, encPrefix) || strings.Contains(raw, "Secret Scale") {
		t.Fatalf("the description is not sealed: %q", raw)
	}
	uid := rawColumn(t, s, `SELECT row_uid FROM devices`)
	if _, _, err := s.BodyStore.cipher.open(raw, deviceContext(u.ID, uid)); err != nil {
		t.Fatalf("the body key does not open the device with its own context: %v", err)
	}
	if _, _, err := s.BodyStore.cipher.open(raw, deviceContext(u.ID, "another-row")); err == nil {
		t.Error("the sealed device opens under the context of another row")
	}
}

func TestAnUnreadableDeviceIsReportedByTheListWithItsRow(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name    string
		keyed   bool
		corrupt string
	}{
		{"a value no key opens", true, `UPDATE devices SET data = '` + unknownKeyValue + `'`},
		{"a document that is not JSON", false, `UPDATE devices SET data = 'not json'`},
	} {
		t.Run(c.name, func(t *testing.T) {
			var s *Store
			if c.keyed {
				s, _ = newFaultyStore(t, testCipher(t, 1))
			} else {
				s, _ = newFaultyStore(t, nil)
			}
			u, _ := s.CreateUser(ctx, "alice")
			if _, err := s.UpsertDevices(ctx, u.ID, []models.Device{{Source: "csv", ExternalID: "d"}}); err != nil {
				t.Fatal(err)
			}
			if err := s.ExecForTests(ctx, c.corrupt); err != nil {
				t.Fatal(err)
			}
			if _, err := s.ListDevices(ctx, u.ID); err == nil || !strings.Contains(err.Error(), "device ") {
				t.Fatalf("answered %v, want an error naming the device", err)
			}
		})
	}
}

func TestDevicesFollowTheEncryptionOfExistingRowsAndTheSearchForEncryptedValues(t *testing.T) {
	ctx := context.Background()
	t.Run("a device that is already sealed is left alone when the store starts with a key", func(t *testing.T) {
		s, _ := newFaultyStore(t, testCipher(t, 1))
		u, _ := s.CreateUser(ctx, "alice")
		if _, err := s.UpsertDevices(ctx, u.ID, []models.Device{{Source: "csv", ExternalID: "d", Model: "M"}}); err != nil {
			t.Fatal(err)
		}
		before := rawColumn(t, s, `SELECT data FROM devices`)
		if err := s.BodyStore.encryptExisting(ctx); err != nil {
			t.Fatal(err)
		}
		if after := rawColumn(t, s, `SELECT data FROM devices`); after != before {
			t.Errorf("a sealed device was sealed again: %q became %q", before, after)
		}
	})
	t.Run("a body database whose only sealed rows are devices says it holds encrypted values", func(t *testing.T) {
		s, _ := newFaultyStore(t, testCipher(t, 1))
		u, _ := s.CreateUser(ctx, "alice")
		if _, err := s.UpsertDevices(ctx, u.ID, []models.Device{{Source: "csv", ExternalID: "d"}}); err != nil {
			t.Fatal(err)
		}
		_, sealCtx, found, err := firstEncryptedBody(ctx, s.db)
		if err != nil || !found || !strings.HasPrefix(sealCtx, "device:") {
			t.Fatalf("found %v, context %q, %v", found, sealCtx, err)
		}
		if has, err := s.BodyStore.HasEncryptedValues(ctx); err != nil || !has {
			t.Fatalf("has %v, %v", has, err)
		}
	})
}

func TestRekeyNamesADeviceNoKeyOpens(t *testing.T) {
	ctx := context.Background()
	s, _ := newFaultyStore(t, testCipher(t, 1))
	keyedSeed(t, s)
	if err := s.ExecForTests(ctx, `UPDATE devices SET data = '`+unknownKeyValue+`'`); err != nil {
		t.Fatal(err)
	}
	for _, dry := range []bool{false, true} {
		if _, err := s.BodyStore.Rekey(ctx, dry); err == nil || !strings.Contains(err.Error(), "device ") {
			t.Errorf("body rekey (dry run %v) answered %v, want an error naming the device", dry, err)
		}
	}
}

func TestADeviceUnderThePreviousKeyIsMovedToTheCurrentOneByRekey(t *testing.T) {
	ctx := context.Background()
	s, _ := newFaultyStore(t, testCipher(t, 1))
	u, _ := s.CreateUser(ctx, "alice")
	if _, err := s.UpsertDevices(ctx, u.ID, []models.Device{{Source: "csv", ExternalID: "d", Model: "M"}}); err != nil {
		t.Fatal(err)
	}
	withKeys(t, s, 2, 1)
	stats, err := s.BodyStore.Rekey(ctx, false)
	if err != nil || stats.Changed != 1 {
		t.Fatalf("rekey: %+v %v", stats, err)
	}
	if v := rawColumn(t, s, `SELECT data FROM devices`); !strings.HasPrefix(v, encV2+s.BodyStore.cipher.current.id+":") {
		t.Errorf("the device is not under the new key: %q", v)
	}
	if ds, err := s.ListDevices(ctx, u.ID); err != nil || len(ds) != 1 || ds[0].Model != "M" {
		t.Fatalf("after rekey: %+v %v", ds, err)
	}
}
