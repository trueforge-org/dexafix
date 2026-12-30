package sqlstore

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/overlay/content"
	"github.com/trueforge-org/dexafix/pkg/store"
)

func overlayContentOf(t *testing.T, data string) store.OverlayContent {
	t.Helper()
	b := []byte(data)
	return store.OverlayContent{SHA256: content.SHA256(b), MediaType: content.MediaTypeX509CA, Data: b, Source: store.OverlaySourceUpload, UploadedBy: 7}
}

func TestOverlayContentRoundTripAndImmutableDigest(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	c := overlayContentOf(t, "certificate bytes")
	if err := s.PutOverlayContent(ctx, c); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetOverlayContent(ctx, c.SHA256)
	if err != nil || got.SHA256 != c.SHA256 || !bytes.Equal(got.Data, c.Data) || got.Size != int64(len(c.Data)) || got.UploadedBy != 7 || got.UploadedAt.IsZero() ||
		got.Source != store.OverlaySourceUpload || got.DeviceFolder != "" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if err := s.PutOverlayContent(ctx, c); !errors.Is(err, store.ErrExists) {
		t.Fatalf("duplicate: %v", err)
	}
	list, err := s.ListOverlayContents(ctx)
	if err != nil || len(list) != 1 || !bytes.Equal(list[0].Data, c.Data) {
		t.Fatalf("list: %+v %v", list, err)
	}
	if _, err := s.GetOverlayContent(ctx, strings.Repeat("0", 64)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if err := s.DeleteOverlayContent(ctx, c.SHA256); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteOverlayContent(ctx, c.SHA256); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
}

func TestOverlayContentRefusesInvalidValues(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	good := overlayContentOf(t, "certificate")
	badHash := good
	badHash.SHA256 = strings.Repeat("0", 64)
	upper := good
	upper.SHA256 = strings.ToUpper(good.SHA256)
	noType := good
	noType.MediaType = ""
	empty := good
	empty.Data = nil
	tooLarge := overlayContentOf(t, strings.Repeat("x", content.MaxBytes+1))
	noFolder := overlayContentOf(t, "init without folder")
	noFolder.Source = store.OverlaySourceInit
	badSource := overlayContentOf(t, "bad source")
	badSource.Source = "elsewhere"
	for name, c := range map[string]store.OverlayContent{"bad hash": badHash, "upper hash": upper, "no type": noType, "empty": empty,
		"too large": tooLarge, "init without folder": noFolder, "unknown source": badSource} {
		t.Run(name, func(t *testing.T) {
			if err := s.PutOverlayContent(ctx, c); !errors.Is(err, store.ErrInvalid) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestRegisterOverlayContentIsIdempotentAndInitCannotBeDeleted(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	c := overlayContentOf(t, "certificate")
	if err := s.RegisterOverlayContent(ctx, c); err != nil {
		t.Fatal(err)
	}
	first, err := s.GetOverlayContent(ctx, c.SHA256)
	if err != nil || first.Source != store.OverlaySourceUpload {
		t.Fatalf("first: %+v %v", first, err)
	}
	// Registering the same digest as init content changes only its source and folder.
	initC := c
	initC.Source = store.OverlaySourceInit
	initC.DeviceFolder = "WBS13"
	initC.UploadedBy = 0
	if err := s.RegisterOverlayContent(ctx, initC); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetOverlayContent(ctx, c.SHA256)
	if err != nil || got.Source != store.OverlaySourceInit || got.DeviceFolder != "wbs13" || got.UploadedBy != 7 || !got.UploadedAt.Equal(first.UploadedAt) {
		t.Fatalf("init: %+v %v", got, err)
	}
	if err := s.RegisterOverlayContent(ctx, initC); err != nil {
		t.Fatalf("repeat: %v", err)
	}
	if err := s.DeleteOverlayContent(ctx, c.SHA256); !errors.Is(err, store.ErrOverlayContentFromInit) {
		t.Fatalf("delete init: %v", err)
	}
	// Once no longer supplied by init, it becomes upload content and can be deleted.
	got.Source, got.DeviceFolder = store.OverlaySourceUpload, ""
	if err := s.RegisterOverlayContent(ctx, got); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteOverlayContent(ctx, c.SHA256); err != nil {
		t.Fatal(err)
	}
}

func TestOverlayBindingsAndContentInUse(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	c := overlayContentOf(t, "certificate")
	if err := s.PutOverlayContent(ctx, c); err != nil {
		t.Fatal(err)
	}
	o := store.Overlay{PlanID: "ca", PlanVersion: 1, Adapter: "x509-anchor-v1",
		RecipeModel: "WBS13", RecipeStockVersion: 1311, RecipeID: "df", OutputSHA256: strings.Repeat("a", 64),
		ContentSHA256: c.SHA256, CreatedBy: 9}
	if err := s.PutOverlay(ctx, o); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetOverlay(ctx, "ca")
	if err != nil || got.PlanVersion != 1 || got.OutputSHA256 != o.OutputSHA256 || got.ContentSHA256 != c.SHA256 || got.CreatedBy != 9 || got.CreatedAt.IsZero() {
		t.Fatalf("got %+v, %v", got, err)
	}
	list, err := s.ListOverlays(ctx)
	if err != nil || len(list) != 1 || list[0].PlanID != "ca" {
		t.Fatalf("list: %+v %v", list, err)
	}
	if err := s.DeleteOverlayContent(ctx, c.SHA256); !errors.Is(err, store.ErrOverlayContentUsed) {
		t.Fatalf("in use: %v", err)
	}
	// Replacing the binding records the new plan version and recipe output.
	o.PlanVersion = 2
	o.OutputSHA256 = strings.Repeat("b", 64)
	if err := s.PutOverlay(ctx, o); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetOverlay(ctx, "ca"); got.PlanVersion != 2 || got.OutputSHA256 != o.OutputSHA256 {
		t.Fatalf("replace: %+v", got)
	}
	if err := s.DeleteOverlay(ctx, "ca"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteOverlay(ctx, "ca"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
	if err := s.DeleteOverlayContent(ctx, c.SHA256); err != nil {
		t.Fatalf("after unbind: %v", err)
	}
}

func TestOverlayRefusesUnknownContentAndBadValues(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	o := store.Overlay{PlanID: "ca", PlanVersion: 1, Adapter: "a", RecipeModel: "m", RecipeStockVersion: 1, RecipeID: "r",
		OutputSHA256: strings.Repeat("a", 64), ContentSHA256: strings.Repeat("b", 64)}
	if err := s.PutOverlay(ctx, o); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing content: %v", err)
	}
	for name, bad := range map[string]store.Overlay{
		"no plan":        {PlanVersion: 1, Adapter: "a", RecipeModel: "m", RecipeID: "r", OutputSHA256: o.OutputSHA256, ContentSHA256: o.ContentSHA256},
		"no version":     {PlanID: "ca", Adapter: "a", RecipeModel: "m", RecipeID: "r", OutputSHA256: o.OutputSHA256, ContentSHA256: o.ContentSHA256},
		"no adapter":     {PlanID: "ca", PlanVersion: 1, RecipeModel: "m", RecipeID: "r", OutputSHA256: o.OutputSHA256, ContentSHA256: o.ContentSHA256},
		"no recipe":      {PlanID: "ca", PlanVersion: 1, Adapter: "a", OutputSHA256: o.OutputSHA256, ContentSHA256: o.ContentSHA256},
		"bad output":     {PlanID: "ca", PlanVersion: 1, Adapter: "a", RecipeModel: "m", RecipeID: "r", OutputSHA256: "x", ContentSHA256: o.ContentSHA256},
		"bad content id": {PlanID: "ca", PlanVersion: 1, Adapter: "a", RecipeModel: "m", RecipeID: "r", OutputSHA256: o.OutputSHA256, ContentSHA256: "x"},
	} {
		t.Run(name, func(t *testing.T) {
			if err := s.PutOverlay(ctx, bad); !errors.Is(err, store.ErrInvalid) {
				t.Fatalf("got %v", err)
			}
		})
	}
	if _, err := s.GetOverlay(ctx, "gone"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get missing: %v", err)
	}
}

// A database from before the overlay tables upgrades, keeps its users and gains the tables.
func TestMigrationToOverlaysKeepsUsersAndWritesData(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	if _, err := s.MigrateTo(ctx, 16); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO users (id, username, created_at) VALUES (52, 'old', ?)", time.Now().UTC()); err != nil {
		t.Fatalf("insert at version 16: %v", err)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if u, err := s.GetUser(ctx, 52); err != nil || u.Username != "old" {
		t.Fatalf("after the upgrade: %+v %v", u, err)
	}
	if err := s.PutOverlayContent(ctx, overlayContentOf(t, "certificate")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MigrateTo(ctx, 16); err != nil {
		t.Fatalf("down: %v", err)
	}
	for _, table := range []string{"overlay_content", "overlays"} {
		if n := rawColumn(t, s, `SELECT COUNT(*) FROM sqlite_master WHERE name = '`+table+`'`); n != "0" {
			t.Fatalf("%s is still there after the way down", table)
		}
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// db copy carries the overlay library and its bindings.
func TestCopyCarriesOverlays(t *testing.T) {
	ctx := context.Background()
	src := openFile(t, filepath.Join(t.TempDir(), "src.db"))
	dst := openFile(t, filepath.Join(t.TempDir(), "dst.db"))
	c := overlayContentOf(t, "certificate")
	if err := src.PutOverlayContent(ctx, c); err != nil {
		t.Fatal(err)
	}
	initC := overlayContentOf(t, "init certificate")
	initC.Source, initC.DeviceFolder = store.OverlaySourceInit, "wbs13"
	if err := src.RegisterOverlayContent(ctx, initC); err != nil {
		t.Fatal(err)
	}
	o := store.Overlay{PlanID: "ca", PlanVersion: 1, Adapter: "x509-anchor-v1", RecipeModel: "WBS13", RecipeStockVersion: 1311,
		RecipeID: "df", OutputSHA256: strings.Repeat("a", 64), ContentSHA256: c.SHA256}
	if err := src.PutOverlay(ctx, o); err != nil {
		t.Fatal(err)
	}
	stats, err := Copy(ctx, src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if stats.OverlayContents != 2 || stats.Overlays != 1 {
		t.Fatalf("stats: %+v", stats)
	}
	if got, err := dst.GetOverlayContent(ctx, c.SHA256); err != nil || !bytes.Equal(got.Data, c.Data) {
		t.Fatalf("content: %+v %v", got, err)
	}
	if got, err := dst.GetOverlayContent(ctx, initC.SHA256); err != nil || got.Source != store.OverlaySourceInit || got.DeviceFolder != "wbs13" {
		t.Fatalf("init content: %+v %v", got, err)
	}
	if got, err := dst.GetOverlay(ctx, "ca"); err != nil || got.ContentSHA256 != c.SHA256 {
		t.Fatalf("overlay: %+v %v", got, err)
	}
}
