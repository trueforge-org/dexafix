package yowstore

import (
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

// A database from before the body types keeps its slots, without one, and can be written to.
func TestSlotsFromBeforeTheBodyTypeAreKept(t *testing.T) {
	old := fstest.MapFS{"postgres": &fstest.MapFile{Mode: fs.ModeDir}}
	first := "sqlite/00001_init.sql"
	b, err := fs.ReadFile(Migrations(), first)
	if err != nil {
		t.Fatal(err)
	}
	old[first] = &fstest.MapFile{Data: b}
	path := "file:" + filepath.Join(t.TempDir(), "y.db")
	s, err := sqlstore.Open(ctx, sqlstore.DriverSQLite, path, sqlstore.WithMigrationDomain(DomainName, old, VersionTable))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ExecForTests(ctx, "INSERT INTO yow_slots (device_id, yow_user_id, user_id, short_name) VALUES (7, 1, 10, 'ANN')"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	_, y := openAt(t, path[len("file:"):], cipherOf(t, 1))
	got, err := y.ListSlots(ctx, 7)
	if err != nil || len(got) != 1 || got[0].ShortName != "ANN" || got[0].BodyType != "" {
		t.Fatalf("%+v %v", got, err)
	}
	if err := y.UpsertScale(ctx, scale(7, macA)); err != nil {
		t.Fatal(err)
	}
	got[0].BodyType = "standard"
	if err := y.ReplaceSlots(ctx, 7, got); err != nil {
		t.Fatal(err)
	}
}
