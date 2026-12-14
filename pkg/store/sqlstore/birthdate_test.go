package sqlstore

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/store"
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func TestABirthDateIsKeptAsADayAndEncryptedAtRest(t *testing.T) {
	ctx := context.Background()
	s := openFile(t, filepath.Join(t.TempDir(), "a.db"), WithCipher(cipherWith(t, 1)))
	u, err := s.CreateUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetUser(ctx, u.ID); got.BirthDate != nil {
		t.Fatalf("a new user has a birth date: %v", got.BirthDate)
	}
	// The time of day and the zone do not count: only the calendar day is kept.
	late := time.Date(1985, 3, 9, 23, 30, 0, 0, time.FixedZone("x", 3600))
	if err := s.UpdateUserBirthDate(ctx, u.ID, &late); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetUser(ctx, u.ID)
	if err != nil || got.BirthDate == nil || !got.BirthDate.Equal(day(1985, 3, 9)) {
		t.Fatalf("read back: %v %v", got.BirthDate, err)
	}
	raw := rawColumn(t, s, `SELECT birth_date FROM users LIMIT 1`)
	if !strings.HasPrefix(raw, encV2) || strings.Contains(raw, "1985") {
		t.Fatalf("the birth date is not encrypted at rest: %q", raw)
	}
	if err := s.UpdateUserBirthDate(ctx, u.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetUser(ctx, u.ID); got.BirthDate != nil {
		t.Fatalf("not cleared: %v", got.BirthDate)
	}
	if raw := rawColumn(t, s, `SELECT birth_date FROM users LIMIT 1`); raw != "" {
		t.Fatalf("a cleared birth date left %q", raw)
	}
}

func TestABirthDateInTheFutureOrOfAMissingUserIsRefused(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, err := s.CreateUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	tomorrow := time.Now().UTC().AddDate(0, 0, 1)
	if err := s.UpdateUserBirthDate(ctx, u.ID, &tomorrow); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("future: %v", err)
	}
	past := day(1990, 1, 1)
	if err := s.UpdateUserBirthDate(ctx, u.ID+12345, &past); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing user: %v", err)
	}
	// Without a key the value stays readable.
	if err := s.UpdateUserBirthDate(ctx, u.ID, &past); err != nil {
		t.Fatal(err)
	}
	if raw := rawColumn(t, s, `SELECT birth_date FROM users LIMIT 1`); raw != "1990-01-01" {
		t.Fatalf("plain value: %q", raw)
	}
}

func TestABirthDateIsSealedWhenAKeyArrivesAndFollowsARekey(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "a.db")
	plain := openFile(t, path)
	u, err := plain.CreateUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	born := day(1985, 3, 9)
	if err := plain.UpdateUserBirthDate(ctx, u.ID, &born); err != nil {
		t.Fatal(err)
	}
	plain.Close()

	s := openFile(t, path, WithCipher(cipherWith(t, 1)))
	if raw := rawColumn(t, s, `SELECT birth_date FROM users LIMIT 1`); !strings.HasPrefix(raw, encV2) {
		t.Fatalf("a key that arrives later did not seal it: %q", raw)
	}
	s.Close()

	s = openFile(t, path, WithCipher(cipherWith(t, 2, 1)))
	dry, err := s.Rekey(ctx, true)
	if err != nil || dry.BirthDates != 1 {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if done, err := s.Rekey(ctx, false); err != nil || done.BirthDates != 1 {
		t.Fatalf("rekey: %+v %v", done, err)
	}
	s.Close()

	only := openFile(t, path, WithCipher(cipherWith(t, 2)))
	if got, err := only.GetUser(ctx, u.ID); err != nil || got.BirthDate == nil || !got.BirthDate.Equal(born) {
		t.Fatalf("after the rekey: %v %v", got.BirthDate, err)
	}
	if again, err := only.Rekey(ctx, false); err != nil || again.Changed() != 0 {
		t.Fatalf("second run: %+v %v", again, err)
	}
}

func TestAnUnreadableBirthDateIsNotEnteredAndASealedOneNoKeyOpensIsAnError(t *testing.T) {
	ctx := context.Background()
	s := openFile(t, filepath.Join(t.TempDir(), "a.db"), WithCipher(cipherWith(t, 1)))
	u, err := s.CreateUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ExecForTests(ctx, `UPDATE users SET birth_date = 'not a date'`); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetUser(ctx, u.ID); err != nil || got.BirthDate != nil {
		t.Fatalf("garbage: %v %v", got.BirthDate, err)
	}
	if err := s.ExecForTests(ctx, `UPDATE users SET birth_date = 'enc:garbage'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetUser(ctx, u.ID); err == nil {
		t.Fatal("a sealed value no key opens was read")
	}
	if _, err := s.Rekey(ctx, false); err == nil {
		t.Fatal("rekey went on over a birth date no key opens")
	}
}

// A database from before the birth date keeps its users, who have not entered one, and loses the
// column again on the way down.
func TestMigrationToBirthDateKeepsUsersWhoHaveNone(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	if _, err := s.MigrateTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO users (id, username, created_at, height_cm) VALUES (41, 'old', ?, 181)", time.Now().UTC()); err != nil {
		t.Fatalf("insert at version 7: %v", err)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	u, err := s.GetUser(ctx, 41)
	if err != nil || u.BirthDate != nil || u.HeightCm == nil || *u.HeightCm != 181 {
		t.Fatalf("after the upgrade: %+v %v", u, err)
	}
	born := day(1985, 3, 9)
	if err := s.UpdateUserBirthDate(ctx, 41, &born); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MigrateTo(ctx, 7); err != nil {
		t.Fatalf("down: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, "SELECT birth_date FROM users"); err == nil {
		t.Fatal("the column is still there after the way down")
	}
	if h := rawColumn(t, s, "SELECT CAST(height_cm AS TEXT) FROM users WHERE id = 41"); !strings.HasPrefix(h, "181") {
		t.Fatalf("the user lost the height: %q", h)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
