package cmd

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

// withFakeDomain registers a migration domain for the db commands, as a mount file does.
func withFakeDomain(t *testing.T) {
	t.Helper()
	m := func(id string) fstest.MapFS {
		return fstest.MapFS{"00001_x.sql": {Data: []byte("-- +goose Up\nCREATE TABLE fake_x (id " + id + " PRIMARY KEY);\n-- +goose Down\nDROP TABLE fake_x;\n")}}
	}
	var f fs.FS = fstest.MapFS{"sqlite/00001_x.sql": m("INTEGER")["00001_x.sql"], "postgres/00001_x.sql": m("BIGINT")["00001_x.sql"]}
	old := dbDomainOptions
	dbDomainOptions = []sqlstore.Option{
		sqlstore.WithMigrationDomain("fake", f, "goose_fake_version"),
		sqlstore.WithDomainTables("fake", sqlstore.DomainTable{Name: "fake_x", OrderBy: "id"}),
	}
	t.Cleanup(func() {
		dbDomainOptions = old
		dbMigrateCmd.Flags().Set("domain", "")
	})
}

func TestDBMigrateShowsAndRollsBackARegisteredDomain(t *testing.T) {
	withFakeDomain(t)
	dsn := newDSN(t)
	migrate := func(args ...string) (string, string, error) {
		return run(t, append([]string{"db", "migrate", "--dsn", dsn}, args...)...)
	}
	if out, _, err := migrate("up"); err != nil || !strings.Contains(out, "00001_x.sql") {
		t.Fatalf("up: %q %v", out, err)
	}
	out, _, err := migrate("status")
	if err != nil || !strings.Contains(out, "[main]") || !strings.Contains(out, "[fake]") || strings.Count(out, "00001_x.sql") != 1 {
		t.Fatalf("status: %q %v", out, err)
	}
	if _, _, err := migrate("down", "--domain", "fake"); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("domain down without --yes: %v", err)
	}
	if out, _, err := migrate("down", "--domain", "fake", "--yes"); err != nil || !strings.Contains(out, "rolled back 00001_x.sql (fake)") {
		t.Fatalf("domain down: %q %v", out, err)
	}
	if _, _, err := migrate("down", "--domain", "nope", "--yes"); err == nil {
		t.Fatal("an unknown domain was accepted")
	}
}

func TestDBCopyCarriesTheTablesOfARegisteredDomain(t *testing.T) {
	withFakeDomain(t)
	from, to := newDSN(t), newDSN(t)
	src := openForTests(t, from, dbDomainOptions...)
	if err := src.ExecForTests(t.Context(), "INSERT INTO fake_x (id) VALUES (7)"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := run(t, "db", "copy", "--from-dsn", from, "--to-driver", "sqlite", "--to-dsn", to); err != nil {
		t.Fatal(err)
	}
	dst := openForTests(t, to, dbDomainOptions...)
	if err := dst.ExecForTests(t.Context(), "INSERT INTO fake_x (id) VALUES (7)"); err == nil {
		t.Fatal("the row did not arrive")
	}
}
