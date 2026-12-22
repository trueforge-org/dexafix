package yowstore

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

func TestIssuingACodeRemovesTheExpiredOnes(t *testing.T) {
	s, y := open(t)
	for i, c := range []string{"old1", "old2"} {
		if err := y.IssueCode(ctx, "a", c, t0.Add(time.Duration(i)*time.Second), ttl, 5); err != nil {
			t.Fatal(err)
		}
	}
	// old1 again, after it expired: not a duplicate.
	if err := y.IssueCode(ctx, "b", "old1", t0.Add(time.Hour), ttl, 5); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.DB().NewSelect().TableExpr("yow_login_codes").ColumnExpr("COUNT(*)").Scan(ctx, &n); err != nil || n != 1 {
		t.Fatalf("rows: %d %v", n, err)
	}
}

func TestIssuingACodeFailsWhenTheCountFails(t *testing.T) {
	s, y := open(t)
	// The expired codes can still be deleted, the count cannot be made.
	for _, q := range []string{"DROP INDEX idx_yow_login_codes_addr", "ALTER TABLE yow_login_codes RENAME COLUMN addr_key TO gone"} {
		if err := s.ExecForTests(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := y.IssueCode(ctx, "a", "c", t0, ttl, 5); err == nil {
		t.Fatal("no error")
	}
}

// Needs DEXAFIX_TEST_POSTGRES_DSN (a URL): there concurrent issues are serialised by a table lock.
func TestConcurrentIssuingKeepsTheCapOnPostgreSQL(t *testing.T) {
	dsn := os.Getenv("DEXAFIX_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("DEXAFIX_TEST_POSTGRES_DSN is not set")
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("yow_codes_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE")
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	s, err := sqlstore.Open(ctx, sqlstore.DriverPostgres, u.String(), Options()...)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	y := NewSQL(s.DB(), s.Sealer())

	const perAddr = 3
	for round := range 5 {
		addr := fmt.Sprintf("a%d", round)
		var ok atomic.Int32
		var wg sync.WaitGroup
		for i := range 16 {
			wg.Go(func() {
				switch err := y.IssueCode(ctx, addr, fmt.Sprintf("%s-%d", addr, i), t0, ttl, perAddr); {
				case err == nil:
					ok.Add(1)
				case !errors.Is(err, ErrTooManyCodes):
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if ok.Load() != perAddr {
			t.Fatalf("round %d: %d codes issued, cap %d", round, ok.Load(), perAddr)
		}
	}
	breakTable(t, s, "yow_login_codes")
	if err := y.IssueCode(ctx, "a", "c", t0, ttl, perAddr); err == nil {
		t.Fatal("no error without the table")
	}
}

// Needs DEXAFIX_TEST_POSTGRES_DSN: there changes of one scale's slots wait for each other's row lock.
func TestSlotsChangedAtOnceAreAllKeptOnPostgreSQL(t *testing.T) {
	dsn := os.Getenv("DEXAFIX_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("DEXAFIX_TEST_POSTGRES_DSN is not set")
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("yow_slots_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE")
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	s, err := sqlstore.Open(ctx, sqlstore.DriverPostgres, u.String(), Options()...)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	y := NewSQL(s.DB(), s.Sealer())
	if err := y.UpsertScale(ctx, scale(1, macA)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range MaxSlots {
		wg.Go(func() {
			err := y.UpdateSlots(ctx, 1, func(old []Slot) ([]Slot, error) {
				return append(old, Slot{DeviceID: 1, YOWUserID: i + 1, UserID: int64(i + 1)}), nil
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got, err := y.ListSlots(ctx, 1); err != nil || len(got) != MaxSlots {
		t.Fatalf("%+v %v", got, err)
	}
}
