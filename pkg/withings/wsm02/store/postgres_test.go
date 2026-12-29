package matstore

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

// openPostgres opens the stores in a schema of their own of DEXAFIX_TEST_POSTGRES_DSN (a URL).
func openPostgres(t *testing.T) (*sqlstore.Store, *SQL) {
	t.Helper()
	s := openPostgresAt(t, postgresSchema(t))
	return s, NewSQL(s.DB(), s.Sealer())
}

func openPostgresAt(t *testing.T, dsn string) *sqlstore.Store {
	t.Helper()
	s, err := sqlstore.Open(ctx, sqlstore.DriverPostgres, dsn, append(Options(), sqlstore.WithCipher(cipherOf(t, 1)))...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// postgresSchema makes an empty schema and returns the address of it.
func postgresSchema(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("DEXAFIX_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("DEXAFIX_TEST_POSTGRES_DSN is not set")
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	schema := fmt.Sprintf("wsm02_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec("DROP SCHEMA " + schema + " CASCADE") })
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

func TestTheDomainRoundTripsOnPostgreSQL(t *testing.T) {
	s := openPostgresAt(t, postgresSchema(t))
	exists := func() bool { return s.ExecForTests(ctx, "SELECT 1 FROM wsm02_devices") == nil }
	if !exists() {
		t.Fatal("the tables are missing after Open")
	}
	if _, err := s.MigrateDomainTo(ctx, DomainName, 0); err != nil || exists() {
		t.Fatalf("down: %v exists=%v", err, exists())
	}
	if _, err := s.MigrateDomainTo(ctx, DomainName, 1); err != nil || !exists() {
		t.Fatalf("up: %v exists=%v", err, exists())
	}
}

// Needs DEXAFIX_TEST_POSTGRES_DSN (a URL): there concurrent issues are serialised by a table lock.
func TestConcurrentIssuingKeepsTheCapOnPostgreSQL(t *testing.T) {
	dsn := postgresSchema(t)
	s, err := sqlstore.Open(ctx, sqlstore.DriverPostgres, dsn, Options()...)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	y := NewSQL(s.DB(), s.Sealer())
	for round := range 3 {
		addr := fmt.Sprintf("a%d", round)
		var ok atomic.Int32
		var wg sync.WaitGroup
		for i := range MaxCodesPerAddr + 8 {
			wg.Go(func() {
				switch err := y.IssueCode(ctx, addr, fmt.Sprintf("%s-%d", addr, i), t0); {
				case err == nil:
					ok.Add(1)
				case !errors.Is(err, ErrTooManyCodes):
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if ok.Load() != MaxCodesPerAddr {
			t.Fatalf("round %d: %d codes issued, cap %d", round, ok.Load(), MaxCodesPerAddr)
		}
	}
	breakTable(t, s, "wsm02_once")
	if err := y.IssueCode(ctx, "a", "c", t0); err == nil {
		t.Fatal("no error without the table")
	}
}

// Needs DEXAFIX_TEST_POSTGRES_DSN: changes of one mat's sleeper wait for each other's row lock.
func TestSleeperChangesAtOnceOnPostgreSQL(t *testing.T) {
	s, y := openPostgres(t)
	newMat(t, s, y, 7)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			if err := y.SetSleeper(ctx, 7, int64(i+1), t0.Add(time.Duration(i)*time.Second)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	rows, err := y.Sleepers(ctx, 7)
	if err != nil || len(rows) != 8 {
		t.Fatalf("sleepers: %+v %v", rows, err)
	}
	open := 0
	for i, r := range rows {
		if r.WireID != i+1 {
			t.Fatalf("wire ids are not 1..8: %+v", rows)
		}
		if r.ValidUntil.IsZero() {
			open++
		}
	}
	if open != 1 {
		t.Fatalf("%d open sleepers", open)
	}
}

// Needs DEXAFIX_TEST_POSTGRES_DSN: the table lock keeps the session count of one mat bounded.
func TestSessionCapOnPostgreSQL(t *testing.T) {
	s, y := openPostgres(t)
	newMat(t, s, y, 7)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			h := fmt.Sprintf("t%d", i)
			if err := y.CreateSession(ctx, Session{TokenHash: h, DeviceID: 7, ExpiresAt: t0.Add(time.Hour)}, t0); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	live := 0
	for i := range 16 {
		if _, err := y.Session(ctx, fmt.Sprintf("t%d", i), t0); err == nil {
			live++
		} else if !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
	}
	if live != MaxSessionsPerDevice {
		t.Fatalf("%d sessions live", live)
	}
	breakTable(t, s, "wsm02_sessions")
	if err := y.CreateSession(ctx, Session{TokenHash: "x", DeviceID: 7, ExpiresAt: t0.Add(time.Hour)}, t0); err == nil {
		t.Fatal("no error without the table")
	}
}

func TestTheDomainCopiesOnPostgreSQL(t *testing.T) {
	s, y := openPostgres(t)
	newMat(t, s, y, 7)
	if err := y.SetSleeper(ctx, 7, 100, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := y.IssueCode(ctx, "a", "c1", t0); err != nil {
		t.Fatal(err)
	}
	if err := y.CreateSession(ctx, Session{TokenHash: "h1", DeviceID: 7, ExpiresAt: t0.Add(2 * time.Hour)}, t0); err != nil {
		t.Fatal(err)
	}
	lite, z := open(t)
	stats, err := sqlstore.Copy(ctx, s, lite)
	if err != nil || stats.Domains != 4 {
		t.Fatalf("copy: %+v %v", stats, err)
	}
	if got, err := z.DeviceByID(ctx, 7); err != nil || got.Secret != "s3cret-"+macOf(7) || got.AccountSecret != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("device after copy: %+v %v", got, err)
	}
	if sl, err := z.Sleepers(ctx, 7); err != nil || len(sl) != 1 || sl[0].UserID != 100 {
		t.Fatalf("sleepers after copy: %+v %v", sl, err)
	}
	if sess, err := z.Session(ctx, "h1", t0); err != nil || sess.DeviceID != 7 {
		t.Fatalf("session after copy: %+v %v", sess, err)
	}
}

// A copy from SQLite to PostgreSQL carries the booleans and the empty timestamps.
func TestTheDomainCopiesToPostgreSQL(t *testing.T) {
	dst, z := openPostgres(t)
	lite, y := open(t)
	newMat(t, lite, y, 7)
	newMat(t, lite, y, 8)
	if err := y.UpdateAfterLogin(ctx, 8, 6201, true, t0); err != nil {
		t.Fatal(err)
	}
	if err := y.SetSleeper(ctx, 7, 100, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlstore.Copy(ctx, lite, dst); err != nil {
		t.Fatal(err)
	}
	if got, err := z.DeviceByID(ctx, 7); err != nil || got.LastSecure || !got.LastUploadAt.IsZero() {
		t.Fatalf("first: %+v %v", got, err)
	}
	if got, err := z.DeviceByID(ctx, 8); err != nil || !got.LastSecure || got.State != StateActive {
		t.Fatalf("second: %+v %v", got, err)
	}
	if sl, err := z.Sleepers(ctx, 7); err != nil || len(sl) != 1 || !sl[0].ValidUntil.IsZero() {
		t.Fatalf("sleepers: %+v %v", sl, err)
	}
}
