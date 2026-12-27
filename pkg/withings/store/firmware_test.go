package yowstore

import (
	"bytes"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

func image(fill byte, size int) Firmware {
	data := bytes.Repeat([]byte{fill}, size)
	return Firmware{SHA256: firmwareHash(data), Model: "WBS13", Version: 103, Kind: FirmwarePatched, Origin: OriginBridge,
		Verified: VerifiedPinned, SourceURL: "https://cdnfw.withings.net/x", StoredAt: t0, StoredBy: 3, Data: data}
}

func TestFirmwareIsStoredReadListedAndRemoved(t *testing.T) {
	s, y := open(t)
	f := image(0, 100)
	f.Data[1] = '\'' // bytes that a text column or a quoted literal would not keep
	f.Data[2] = 0xff
	f.SHA256 = firmwareHash(f.Data)
	if err := y.PutFirmware(ctx, f); err != nil {
		t.Fatal(err)
	}
	got, err := y.Firmware(ctx, f.SHA256)
	if err != nil || !bytes.Equal(got.Data, f.Data) || got.Size != 100 || got.Model != "WBS13" || got.Version != 103 ||
		got.Kind != FirmwarePatched || got.Origin != OriginBridge || got.Verified != VerifiedPinned || got.StoredBy != 3 ||
		got.SourceURL != f.SourceURL || !got.StoredAt.Equal(t0) {
		t.Fatalf("%+v %v", got, err)
	}
	// Stored again: only the date is renewed.
	again := f
	again.StoredAt, again.Origin = t0.Add(time.Hour), OriginURL
	if err := y.PutFirmware(ctx, again); err != nil {
		t.Fatal(err)
	}
	list, err := y.ListFirmware(ctx)
	if err != nil || len(list) != 1 || list[0].Data != nil || !list[0].StoredAt.Equal(again.StoredAt) || list[0].Origin != OriginBridge {
		t.Fatalf("%+v %v", list, err)
	}
	if n, err := y.PurgeFirmware(ctx, again.StoredAt); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if n, err := y.PurgeFirmware(ctx, again.StoredAt.Add(time.Second)); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if _, err := y.Firmware(ctx, f.SHA256); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := y.PutFirmware(ctx, f); err != nil {
		t.Fatal(err)
	}
	if err := s.ExecForTests(ctx, "UPDATE yow_firmware SET data = ?", []byte("changed")); err != nil {
		t.Fatal(err)
	}
	if _, err := y.Firmware(ctx, f.SHA256); !errors.Is(err, ErrFirmwareHash) {
		t.Fatal("a changed image was returned:", err)
	}
	if err := y.DeleteFirmware(ctx, f.SHA256); err != nil {
		t.Fatal(err)
	}
	if err := y.DeleteFirmware(ctx, f.SHA256); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestFirmwareThatIsNotWhatItSaysIsRefused(t *testing.T) {
	_, y := open(t)
	for name, edit := range map[string]func(*Firmware){
		"no model": func(f *Firmware) { f.Model = "" },
		"kind":     func(f *Firmware) { f.Kind = "other" },
		"origin":   func(f *Firmware) { f.Origin = "other" },
		"verified": func(f *Firmware) { f.Verified = "" },
		"empty":    func(f *Firmware) { f.Data = nil },
		"too big":  func(f *Firmware) { f.Data = make([]byte, MaxFirmwareBytes+1) },
	} {
		f := image(1, 10)
		edit(&f)
		if err := y.PutFirmware(ctx, f); !errors.Is(err, ErrBadFirmware) {
			t.Errorf("%s: %v", name, err)
		}
	}
	f := image(1, 10)
	f.SHA256 = firmwareHash([]byte("other"))
	if err := y.PutFirmware(ctx, f); !errors.Is(err, ErrFirmwareHash) {
		t.Fatal(err)
	}
}

func TestAFullFirmwareStoreRefuses(t *testing.T) {
	t.Run("images", func(t *testing.T) {
		_, y := open(t)
		for i := range MaxFirmwareImages {
			if err := y.PutFirmware(ctx, image(byte(i), 4)); err != nil {
				t.Fatal(err)
			}
		}
		if err := y.PutFirmware(ctx, image(200, 4)); !errors.Is(err, ErrFirmwareFull) {
			t.Fatal(err)
		}
		if err := y.PutFirmware(ctx, image(0, 4)); err != nil {
			t.Fatal("a full store did not renew:", err)
		}
	})
	t.Run("bytes", func(t *testing.T) {
		_, y := open(t)
		for i := range MaxFirmwareTotal / MaxFirmwareBytes {
			if err := y.PutFirmware(ctx, image(byte(i), MaxFirmwareBytes)); err != nil {
				t.Fatal(err)
			}
		}
		if err := y.PutFirmware(ctx, image(200, 1)); !errors.Is(err, ErrFirmwareFull) {
			t.Fatal(err)
		}
		if list, err := y.ListFirmware(ctx); err != nil || len(list) != MaxFirmwareTotal/MaxFirmwareBytes {
			t.Fatal(len(list), err)
		}
	})
}

func TestADatabaseCopyTakesTheFirmwareImages(t *testing.T) {
	src, y := open(t)
	f := image(0, 1<<16)
	for i := range f.Data {
		f.Data[i] = byte(i)
	}
	f.SHA256 = firmwareHash(f.Data)
	if err := y.PutFirmware(ctx, f); err != nil {
		t.Fatal(err)
	}
	if err := y.PairBridge(ctx, Bridge{HelperID: "h", CredentialHash: "c", UserID: 4, HouseholdID: 5, CreatedAt: t0, ExpiresAt: t0}, t0); err != nil {
		t.Fatal(err)
	}
	dst, z := openAt(t, filepath.Join(t.TempDir(), "copy.db"), cipherOf(t, 1))
	if _, err := sqlstore.Copy(ctx, src, dst); err != nil {
		t.Fatal(err)
	}
	got, err := z.Firmware(ctx, f.SHA256)
	if err != nil || !bytes.Equal(got.Data, f.Data) {
		t.Fatal(err)
	}
	bridges, err := z.ListBridges(ctx)
	if err != nil || !slices.ContainsFunc(bridges, func(b Bridge) bool { return b.UserID == 4 && b.HouseholdID == 5 && b.CreatedAt.Equal(t0) }) {
		t.Fatal(bridges, err)
	}
}

func TestFirmwareBuiltByTheServerKeepsItsOrigin(t *testing.T) {
	_, y := open(t)
	for i, origin := range []string{OriginPatch, OriginCustom} {
		f := image(byte(i+1), 10)
		f.Origin = origin
		if err := y.PutFirmware(ctx, f); err != nil {
			t.Fatal(origin, err)
		}
		if got, err := y.Firmware(ctx, f.SHA256); err != nil || got.Origin != origin {
			t.Fatal(got.Origin, err)
		}
	}
}
