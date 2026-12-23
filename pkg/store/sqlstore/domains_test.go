package sqlstore

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/trueforge-org/dexafix/pkg/shared/must"
)

// fakeDomain is a migration domain of a made-up module: fake_items has a sealed column, fake_tags
// has none.
func fakeFS() fs.FS {
	mk := func(idType string) fstest.MapFS {
		return fstest.MapFS{
			"00001_items.sql": {Data: []byte("-- +goose Up\nCREATE TABLE fake_items (id " + idType + " PRIMARY KEY, owner TEXT NOT NULL, secret TEXT, note TEXT);\n-- +goose Down\nDROP TABLE fake_items;\n")},
			"00002_tags.sql":  {Data: []byte("-- +goose Up\nCREATE TABLE fake_tags (name TEXT PRIMARY KEY);\n-- +goose Down\nDROP TABLE fake_tags;\n")},
		}
	}
	return fstest.MapFS{"sqlite": &fstest.MapFile{Mode: fs.ModeDir}, "postgres": &fstest.MapFile{Mode: fs.ModeDir},
		"sqlite/00001_items.sql": mk("INTEGER")["00001_items.sql"], "sqlite/00002_tags.sql": mk("INTEGER")["00002_tags.sql"],
		"postgres/00001_items.sql": mk("BIGINT")["00001_items.sql"], "postgres/00002_tags.sql": mk("BIGINT")["00002_tags.sql"]}
}

func fakeContext(key map[string]any) string { return fmt.Sprintf("fake:%v", key["id"]) }

func fakeOptions(opts ...Option) []Option {
	return append([]Option{
		WithMigrationDomain("fake", fakeFS(), "goose_fake_version"),
		WithDomainTables("fake", DomainTable{Name: "fake_items", OrderBy: "id", Serial: "id"}, DomainTable{Name: "fake_tags", OrderBy: "name"}),
		WithSealedColumns("fake", SealedColumn{Table: "fake_items", Column: "secret", Key: []string{"id"}, Context: fakeContext}),
	}, opts...)
}

func openFake(t *testing.T, path string, opts ...Option) *Store {
	t.Helper()
	s, err := Open(context.Background(), DriverSQLite, "file:"+path, fakeOptions(opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestADomainIsMigratedAfterTheMainSchemaAndShownWithIt(t *testing.T) {
	ctx := context.Background()
	s := openFake(t, filepath.Join(t.TempDir(), "a.db"))
	if got := s.MigrationDomains(); len(got) != 1 || got[0] != "fake" {
		t.Fatalf("domains: %v", got)
	}
	all, err := s.MigrationStatusAll(ctx)
	if err != nil || len(all) != 2 || all[0].Domain != "main" || all[1].Domain != "fake" || len(all[1].Migrations) != 2 || all[1].Migrations[1].State != "applied" {
		t.Fatalf("status: %+v %v", all, err)
	}
	if pending, err := s.HasPending(ctx); err != nil || pending {
		t.Fatalf("pending after open: %v %v", pending, err)
	}

	// One domain step down leaves a pending migration, which Migrate applies again.
	if r, err := s.MigrateDomainDown(ctx, "fake"); err != nil || !strings.Contains(r.Source.Path, "00002") {
		t.Fatalf("domain down: %+v %v", r, err)
	}
	if pending, err := s.HasPending(ctx); err != nil || !pending {
		t.Fatalf("pending after a rollback: %v %v", pending, err)
	}
	res, err := s.Migrate(ctx)
	if err != nil || len(res) != 1 || !strings.Contains(res[0].Source.Path, "00002") {
		t.Fatalf("migrate: %+v %v", res, err)
	}
	if res, err := s.MigrateDomainTo(ctx, "fake", 1); err != nil || len(res) != 1 {
		t.Fatalf("to 1: %+v %v", res, err)
	}
	if res, err := s.MigrateDomainTo(ctx, "fake", 2); err != nil || len(res) != 1 {
		t.Fatalf("to 2: %+v %v", res, err)
	}
	if res, err := s.MigrateDomainTo(ctx, "fake", 2); err != nil || res != nil {
		t.Fatalf("to 2 again: %+v %v", res, err)
	}
	if _, err := s.MigrateDomainDown(ctx, "nope"); err == nil {
		t.Fatal("an unknown domain was accepted")
	}
	if _, err := s.MigrateDomainTo(ctx, "nope", 1); err == nil {
		t.Fatal("an unknown domain was accepted")
	}

	// Rolling the main schema back takes the domains down first (their tables may refer to it).
	if _, err := s.MigrateTo(ctx, 0); err != nil {
		t.Fatalf("main to 0: %v", err)
	}
	if err := s.ExecForTests(ctx, "SELECT 1 FROM fake_items"); err == nil {
		t.Fatal("the domain's table survived the rollback of the main schema")
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("migrate again: %v", err)
	}
	if err := s.ExecForTests(ctx, "INSERT INTO fake_items (id, owner) VALUES (1, 'a')"); err != nil {
		t.Fatal(err)
	}
}

func TestADomainFromANewerReleaseIsRefused(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "n.db")
	s := openFake(t, path)
	if err := s.ExecForTests(ctx, "INSERT INTO goose_fake_version (version_id, is_applied) VALUES (9999, 1)"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	_, err := Open(ctx, DriverSQLite, "file:"+path, fakeOptions(RequireMigrated())...)
	if err == nil || !strings.Contains(err.Error(), "fake database schema version 9999") {
		t.Fatalf("newer domain: %v", err)
	}
}

func TestADomainWithADamagedVersionTableFailsEverywhere(t *testing.T) {
	ctx := context.Background()
	s := openFake(t, filepath.Join(t.TempDir(), "d.db"))
	for _, q := range []string{"DROP TABLE goose_fake_version", "CREATE TABLE goose_fake_version (x TEXT)"} {
		if err := s.ExecForTests(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.checkDomainVersions(ctx); err == nil {
		t.Error("version check")
	}
	if _, err := s.HasPending(ctx); err == nil {
		t.Error("has pending")
	}
	if _, err := s.MigrationStatusAll(ctx); err == nil {
		t.Error("status")
	}
	if _, err := s.Migrate(ctx); err == nil {
		t.Error("migrate")
	}
	if _, err := s.MigrateDomainTo(ctx, "fake", 1); err == nil {
		t.Error("to")
	}
	if err := s.rollBackDomains(ctx); err == nil {
		t.Error("roll back")
	}
	if _, err := s.MigrateTo(ctx, 0); err == nil {
		t.Error("main to 0")
	}
}

func TestDomainRegistrationsAreChecked(t *testing.T) {
	ctx := context.Background()
	dsn := func() string { return "file:" + filepath.Join(t.TempDir(), "r.db") }
	sealed := WithSealedColumns("x", SealedColumn{Table: "t", Column: "c"})
	cases := map[string][]Option{
		"empty name":        {WithMigrationDomain("", fakeFS(), "v1")},
		"reserved name":     {WithMigrationDomain("body", fakeFS(), "v1")},
		"main name":         {WithMigrationDomain("main", fakeFS(), "v1")},
		"twice":             {WithMigrationDomain("x", fakeFS(), "v1"), WithMigrationDomain("x", fakeFS(), "v2")},
		"no version table":  {WithMigrationDomain("x", fakeFS(), "")},
		"main version":      {WithMigrationDomain("x", fakeFS(), "goose_db_version")},
		"shared version":    {WithMigrationDomain("x", fakeFS(), "v1"), WithMigrationDomain("y", fakeFS(), "v1")},
		"no migrations":     {WithMigrationDomain("x", fstest.MapFS{}, "v1")},
		"sealed w/o key":    {WithMigrationDomain("x", fakeFS(), "v1"), sealed},
		"options w/o owner": {WithDomainTables("zz", DomainTable{Name: "t"}), WithSealedColumns("zz", SealedColumn{})},
	}
	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			s, err := Open(ctx, DriverSQLite, dsn(), opts...)
			if name == "options w/o owner" {
				if err != nil {
					t.Fatal(err)
				}
				s.Close()
				return
			}
			if err == nil {
				s.Close()
				t.Fatal("accepted")
			}
		})
	}
}

func TestTheSealerSealsWithTheMainKey(t *testing.T) {
	plain := newStore(t)
	if v := plain.Sealer().Seal("c", "secret"); v != "secret" {
		t.Fatalf("without a key: %q", v)
	}
	s := openFake(t, filepath.Join(t.TempDir(), "k.db"), WithCipher(cipherWith(t, 1)))
	sealed := s.Sealer().Seal("ctx", "secret")
	if !strings.HasPrefix(sealed, encPrefix) {
		t.Fatalf("not sealed: %q", sealed)
	}
	if got, err := s.Sealer().Open("ctx", sealed); err != nil || got != "secret" {
		t.Fatalf("open: %q %v", got, err)
	}
	if _, err := s.Sealer().Open("other", sealed); err == nil {
		t.Fatal("opened under another context")
	}
}

func fakeRows(t *testing.T, s *Store, sealed bool, n int) {
	t.Helper()
	for i := 1; i <= n; i++ {
		secret := "plain"
		if sealed {
			secret = s.Sealer().Seal(fmt.Sprintf("fake:%d", i), fmt.Sprintf("s%d", i))
		}
		if err := s.ExecForTests(context.Background(), "INSERT INTO fake_items (id, owner, secret) VALUES (?, ?, ?)", i, "o", secret); err != nil {
			t.Fatal(err)
		}
	}
}

func rawOf(t *testing.T, s *Store, id int) string {
	t.Helper()
	var v *string
	if err := s.db.QueryRowContext(context.Background(), "SELECT secret FROM fake_items WHERE id = ?", id).Scan(&v); err != nil || v == nil {
		t.Fatalf("raw: %v", err)
	}
	return *v
}

func TestRekeyReEncryptsTheSealedColumnsOfADomain(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "rk.db")
	s := openFake(t, path, WithCipher(cipherWith(t, 1)))
	fakeRows(t, s, true, 501) // more than one page
	for _, q := range []string{
		"INSERT INTO fake_items (id, owner, secret) VALUES (900, 'o', NULL)", // nothing to seal
		"INSERT INTO fake_items (id, owner, secret) VALUES (901, 'o', 'plain')",
	} {
		if err := s.ExecForTests(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()

	// The start seals the plain row (under the current key); the rekey has the other 501 to do.
	s = openFake(t, path, WithCipher(cipherWith(t, 2, 1)))
	dry, err := s.Rekey(ctx, true)
	if err != nil || dry.Domains != 501 || dry.Changed() < 501 {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if !strings.Contains(rawOf(t, s, 1), cipherWith(t, 1).current.id) {
		t.Fatal("a dry run changed data")
	}
	done, err := s.Rekey(ctx, false)
	if err != nil || done.Domains != 501 {
		t.Fatalf("rekey: %+v %v", done, err)
	}
	s.Close()

	only := openFake(t, path, WithCipher(cipherWith(t, 2)))
	for _, id := range []int{1, 501, 901} {
		got, err := only.Sealer().Open(fmt.Sprintf("fake:%d", id), rawOf(t, only, id))
		if err != nil || (id != 901 && got != fmt.Sprintf("s%d", id)) || (id == 901 && got != "plain") {
			t.Fatalf("row %d: %q %v", id, got, err)
		}
		if !strings.HasPrefix(rawOf(t, only, id), encV2+only.cipher.current.id+":") {
			t.Fatalf("row %d not under the new key", id)
		}
	}
	if again, err := only.Rekey(ctx, false); err != nil || again.Domains != 0 {
		t.Fatalf("second run: %+v %v", again, err)
	}
}

func TestRekeyOfADomainFailsCleanly(t *testing.T) {
	ctx := context.Background()
	open := func(t *testing.T, extra ...Option) *Store {
		return openFake(t, filepath.Join(t.TempDir(), "f.db"), append([]Option{WithCipher(cipherWith(t, 1))}, extra...)...)
	}
	t.Run("a value no key opens", func(t *testing.T) {
		s := open(t)
		fakeRows(t, s, true, 1)
		if err := s.ExecForTests(ctx, "UPDATE fake_items SET secret = ?", encV2+"nokey:AAAA"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Rekey(ctx, true); err == nil || !strings.Contains(err.Error(), "fake_items.secret") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("the table is gone", func(t *testing.T) {
		s := open(t)
		if err := s.ExecForTests(ctx, "DROP TABLE fake_items"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Rekey(ctx, false); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("the update fails", func(t *testing.T) {
		s := open(t)
		fakeRows(t, s, false, 1)
		if err := s.ExecForTests(ctx, "CREATE TRIGGER no_update BEFORE UPDATE ON fake_items BEGIN SELECT RAISE(ABORT, 'no'); END"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Rekey(ctx, false); err == nil || !strings.Contains(err.Error(), "no") {
			t.Fatalf("got %v", err)
		}
		if rawOf(t, s, 1) != "plain" {
			t.Fatal("data changed")
		}
	})
	t.Run("the key does not name one row", func(t *testing.T) {
		s := open(t, WithSealedColumns("fake", SealedColumn{Table: "fake_items", Column: "note", Key: []string{"owner"}, Context: fakeContext}))
		for i := 1; i <= 2; i++ {
			if err := s.ExecForTests(ctx, "INSERT INTO fake_items (id, owner, note) VALUES (?, 'same', 'n')", i); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.Rekey(ctx, false); err == nil || !strings.Contains(err.Error(), "changed while the keys") {
			t.Fatalf("got %v", err)
		}
	})
}

func TestCopyMovesTheTablesOfADomain(t *testing.T) {
	ctx := context.Background()
	src := openFake(t, filepath.Join(t.TempDir(), "s.db"), WithCipher(cipherWith(t, 1)))
	fakeRows(t, src, true, 501)
	if err := src.ExecForTests(ctx, "UPDATE fake_items SET note = 'n' WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 500; i++ { // exactly one batch
		if err := src.ExecForTests(ctx, "INSERT INTO fake_tags (name) VALUES (?)", fmt.Sprintf("t%04d", i)); err != nil {
			t.Fatal(err)
		}
	}
	dst := openFake(t, filepath.Join(t.TempDir(), "d.db"), WithCipher(cipherWith(t, 1)))
	stats, err := Copy(ctx, src, dst)
	if err != nil || stats.Domains != 1001 {
		t.Fatalf("copy: %+v %v", stats, err)
	}
	for _, id := range []int{1, 501} {
		if got, err := dst.Sealer().Open(fmt.Sprintf("fake:%d", id), rawOf(t, dst, id)); err != nil || got != fmt.Sprintf("s%d", id) {
			t.Fatalf("row %d: %q %v", id, got, err)
		}
	}
	var note *string
	var other *string
	if err := dst.db.QueryRowContext(ctx, "SELECT note FROM fake_items WHERE id = 1").Scan(&note); err != nil || note == nil || *note != "n" {
		t.Fatalf("note: %v %v", note, err)
	}
	if err := dst.db.QueryRowContext(ctx, "SELECT note FROM fake_items WHERE id = 2").Scan(&other); err != nil || other != nil {
		t.Fatalf("null note: %v %v", other, err)
	}
}

func TestCopyOfADomainRefusesWhatItCannotDo(t *testing.T) {
	ctx := context.Background()
	mk := func(t *testing.T, opts ...Option) *Store {
		return openFake(t, filepath.Join(t.TempDir(), "x.db"), opts...)
	}
	plainStore := func(t *testing.T) *Store {
		s, err := Open(ctx, DriverSQLite, "file:"+filepath.Join(t.TempDir(), "p.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	t.Run("another set of domains", func(t *testing.T) {
		if _, err := Copy(ctx, mk(t), plainStore(t)); err == nil || !strings.Contains(err.Error(), "different migration domains") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("another domain name", func(t *testing.T) {
		other, err := Open(ctx, DriverSQLite, "file:"+filepath.Join(t.TempDir(), "o.db"), WithMigrationDomain("other", fakeFS(), "goose_other_version"))
		if err != nil {
			t.Fatal(err)
		}
		defer other.Close()
		if _, err := Copy(ctx, mk(t), other); err == nil || !strings.Contains(err.Error(), "different migration domains") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("another version", func(t *testing.T) {
		dst := mk(t)
		if _, err := dst.MigrateDomainTo(ctx, "fake", 1); err != nil {
			t.Fatal(err)
		}
		if _, err := Copy(ctx, mk(t), dst); err == nil || !strings.Contains(err.Error(), "fake schema versions differ") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("a target that is not empty", func(t *testing.T) {
		dst := mk(t)
		if err := dst.ExecForTests(ctx, "INSERT INTO fake_tags (name) VALUES ('x')"); err != nil {
			t.Fatal(err)
		}
		if _, err := Copy(ctx, mk(t), dst); err == nil || !strings.Contains(err.Error(), "not empty") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("a damaged version table", func(t *testing.T) {
		for _, side := range []string{"source", "target"} {
			src, dst := mk(t), mk(t)
			broken := map[string]*Store{"source": src, "target": dst}[side]
			// The main versions still match: only the domain's table is damaged.
			for _, q := range []string{"DROP TABLE goose_fake_version", "CREATE TABLE goose_fake_version (x TEXT)"} {
				if err := broken.ExecForTests(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := Copy(ctx, src, dst); err == nil || !strings.Contains(err.Error(), side) {
				t.Fatalf("%s: %v", side, err)
			}
		}
	})
	t.Run("a target table that is gone", func(t *testing.T) {
		dst := mk(t)
		if err := dst.ExecForTests(ctx, "DROP TABLE fake_tags"); err != nil {
			t.Fatal(err)
		}
		if _, err := Copy(ctx, mk(t), dst); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("a source table that is gone", func(t *testing.T) {
		src := mk(t)
		if err := src.ExecForTests(ctx, "DROP TABLE fake_items"); err != nil {
			t.Fatal(err)
		}
		if _, err := Copy(ctx, src, mk(t)); err == nil || !strings.Contains(err.Error(), "fake_items") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("an insert the target refuses", func(t *testing.T) {
		src, dst := mk(t), mk(t)
		fakeRows(t, src, false, 1)
		if err := dst.ExecForTests(ctx, "CREATE TRIGGER no_insert BEFORE INSERT ON fake_items BEGIN SELECT RAISE(ABORT, 'no'); END"); err != nil {
			t.Fatal(err)
		}
		if _, err := Copy(ctx, src, dst); err == nil || !strings.Contains(err.Error(), "fake_items") {
			t.Fatalf("got %v", err)
		}
	})
}

func TestDomainFoldersAgreeSaysWhenTheyDoNot(t *testing.T) {
	if err := DomainFoldersAgree(fakeFS()); err != nil {
		t.Fatal(err)
	}
	if err := DomainFoldersAgree(fs.FS(must.Value(fs.Sub(migrationsFS, "migrations")))); err != nil {
		t.Fatalf("main: %v", err)
	}
	missing := fakeFS().(fstest.MapFS)
	delete(missing, "postgres/00002_tags.sql")
	noSQLite := fstest.MapFS{"postgres/00001_x.sql": {}}
	noPostgres := fstest.MapFS{"sqlite/00001_x.sql": {}}
	for name, f := range map[string]fs.FS{"different": missing, "no sqlite": noSQLite, "no postgres": noPostgres, "empty": fstest.MapFS{}} {
		if DomainFoldersAgree(f) == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestADomainWhoseMigrationFailsStopsTheRun(t *testing.T) {
	ctx := context.Background()
	bad := func(up, down string) fs.FS {
		f := "-- +goose Up\n" + up + "\n-- +goose Down\n" + down + "\n"
		return fstest.MapFS{"sqlite/00001_b.sql": {Data: []byte(f)}, "postgres/00001_b.sql": {Data: []byte(f)}}
	}
	_, err := Open(ctx, DriverSQLite, "file:"+filepath.Join(t.TempDir(), "b.db"), WithMigrationDomain("bad", bad("THIS IS NOT SQL;", "SELECT 1;"), "goose_bad_version"))
	if err == nil || !strings.Contains(err.Error(), "bad") {
		t.Fatalf("up: %v", err)
	}
	s, err := Open(ctx, DriverSQLite, "file:"+filepath.Join(t.TempDir(), "c.db"), WithMigrationDomain("bad", bad("CREATE TABLE b (x TEXT);", "THIS IS NOT SQL;"), "goose_bad_version"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.MigrateTo(ctx, 0); err == nil || !strings.Contains(err.Error(), "roll back bad") {
		t.Fatalf("down: %v", err)
	}
}

func TestStatusAndRollbackWorkWhenAParticularPartIsAlreadyGone(t *testing.T) {
	ctx := context.Background()
	s := openFake(t, filepath.Join(t.TempDir(), "g.db"))
	if _, err := s.MigrateDomainTo(ctx, "fake", 0); err != nil {
		t.Fatal(err)
	}
	if err := s.rollBackDomains(ctx); err != nil { // the domain is at 0 already
		t.Fatal(err)
	}
	for _, q := range []string{"DROP TABLE goose_db_version", "CREATE TABLE goose_db_version (x TEXT)"} {
		if err := s.ExecForTests(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.MigrationStatusAll(ctx); err == nil {
		t.Fatal("a damaged main version table was not reported")
	}
}

func TestADomainsSealedColumnsAreEncryptedWhenAKeyIsFirstSet(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "first.db")
	s := openFake(t, path)
	fakeRows(t, s, false, 501) // plain, more than one page
	if err := s.ExecForTests(ctx, "INSERT INTO fake_items (id, owner, secret) VALUES (900, 'o', NULL), (901, 'o', '')"); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s = openFake(t, path, WithCipher(cipherWith(t, 1)))
	for _, id := range []int{1, 501} {
		raw := rawOf(t, s, id)
		if got, err := s.Sealer().Open(fmt.Sprintf("fake:%d", id), raw); err != nil || !strings.HasPrefix(raw, encV2) || got != "plain" {
			t.Fatalf("row %d: %q %q %v", id, raw, got, err)
		}
	}
	first := rawOf(t, s, 1)
	if rawOf(t, s, 901) != "" {
		t.Fatal("an empty value was sealed")
	}
	s.Close()
	s = openFake(t, path, WithCipher(cipherWith(t, 1)))
	if rawOf(t, s, 1) != first {
		t.Fatal("sealed again at the next start")
	}
	s.Close()

	// A failure stops the start.
	_, err := Open(ctx, DriverSQLite, "file:"+path, fakeOptions(WithCipher(cipherWith(t, 1)),
		WithSealedColumns("fake", SealedColumn{Table: "nowhere", Column: "c", Key: []string{"id"}, Context: fakeContext}))...)
	if err == nil || !strings.Contains(err.Error(), "encrypt existing data: nowhere.c") {
		t.Fatalf("got %v", err)
	}
}
