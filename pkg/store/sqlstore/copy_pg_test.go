package sqlstore

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// A sequence that cannot reach the highest copied id makes the reset after the copy fail, and the copy
// with it (PostgreSQL only: SQLite has no sequences to reset).
func TestCopyFailsWhenASequenceCannotBeReset(t *testing.T) {
	ctx := context.Background()
	dst := newStore(t)
	if dst.driver != DriverPostgres {
		t.Skip("needs PostgreSQL: DEXAFIX_TEST_POSTGRES_DSN is not set")
	}
	src, err := Open(ctx, DriverSQLite, "file:"+filepath.Join(t.TempDir(), "src.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	for i := 0; i < 3; i++ {
		if err := src.AddAuditEvent(ctx, &models.AuditEvent{Action: "login"}); err != nil {
			t.Fatal(err)
		}
	}
	// The copy inserts the ids 1 to 3; setval(..., 3) is out of bounds for this sequence.
	if _, err := dst.db.ExecContext(ctx, `ALTER SEQUENCE audit_log_id_seq MAXVALUE 2`); err != nil {
		t.Fatal(err)
	}
	if _, err := Copy(ctx, src, dst); err == nil || !strings.Contains(err.Error(), "reset sequence audit_log") {
		t.Fatalf("want the failed sequence reset, got %v", err)
	}
	// The copy is one transaction: nothing of it stays.
	if n, err := dst.db.NewSelect().Model((*auditRow)(nil)).Count(ctx); err != nil || n != 0 {
		t.Fatalf("rows left after the failed copy: %d, %v", n, err)
	}
}

// A domain table with a serial column goes on numbering after the copied rows, and a sequence that
// cannot be realigned fails the copy.
func TestCopyToPostgreSQLRealignsTheSequencesOfADomain(t *testing.T) {
	pg := os.Getenv("DEXAFIX_TEST_POSTGRES_DSN")
	if pg == "" {
		t.Skip("needs PostgreSQL: DEXAFIX_TEST_POSTGRES_DSN is not set")
	}
	ctx := context.Background()
	migration := func(id string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte("-- +goose Up\nCREATE TABLE numbered (id " + id + " PRIMARY KEY, note TEXT NOT NULL);\n-- +goose Down\nDROP TABLE numbered;\n")}
	}
	files := fstest.MapFS{"sqlite/00001_numbered.sql": migration("INTEGER"), "postgres/00001_numbered.sql": migration("BIGSERIAL")}
	open := func(driver, dsn, serial string) *Store {
		s, err := Open(ctx, driver, dsn, WithMigrationDomain("numbers", files, "goose_numbers_version"),
			WithDomainTables("numbers", DomainTable{Name: "numbered", OrderBy: "id", Serial: serial}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	src := open(DriverSQLite, "file:"+filepath.Join(t.TempDir(), "s.db"), "id")
	if err := src.ExecForTests(ctx, "INSERT INTO numbered (id, note) VALUES (7, 'seven')"); err != nil {
		t.Fatal(err)
	}

	dst := open(DriverPostgres, newPostgresSchema(t, pg), "id")
	if stats, err := Copy(ctx, src, dst); err != nil || stats.Domains != 1 {
		t.Fatalf("copy: %+v %v", stats, err)
	}
	var next int
	if err := dst.db.QueryRowContext(ctx, "INSERT INTO numbered (note) VALUES ('eight') RETURNING id").Scan(&next); err != nil || next != 8 {
		t.Fatalf("the next id: %d %v", next, err)
	}

	broken := open(DriverPostgres, newPostgresSchema(t, pg), "no_such_column")
	if _, err := Copy(ctx, src, broken); err == nil || !strings.Contains(err.Error(), "reset sequence numbered") {
		t.Fatalf("want the failed sequence reset, got %v", err)
	}
}

// Copying from PostgreSQL reads the source in one repeatable-read, read-only transaction.
func TestCopyFromPostgreSQLReadsASnapshot(t *testing.T) {
	ctx := context.Background()
	src := newStore(t)
	if src.driver != DriverPostgres {
		t.Skip("PostgreSQL only")
	}
	u, err := src.CreateUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	dst, err := Open(ctx, DriverSQLite, "file:"+filepath.Join(t.TempDir(), "dst.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	stats, err := Copy(ctx, src, dst)
	if err != nil || stats.Users != 1 {
		t.Fatalf("%+v %v", stats, err)
	}
	if got, err := dst.GetUser(ctx, u.ID); err != nil || got.Username != "alice" {
		t.Fatalf("%+v %v", got, err)
	}
}
