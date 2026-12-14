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

func TestASexIsEncryptedAtRestAndCanBeCleared(t *testing.T) {
	ctx := context.Background()
	s := openFile(t, filepath.Join(t.TempDir(), "a.db"), WithCipher(cipherWith(t, 1)))
	u, err := s.CreateUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetUser(ctx, u.ID); got.Sex != "" {
		t.Fatalf("a new user has a sex: %q", got.Sex)
	}
	if err := s.UpdateUserSex(ctx, u.ID, "intersex"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetUser(ctx, u.ID); err != nil || got.Sex != "intersex" {
		t.Fatalf("read back: %q %v", got.Sex, err)
	}
	if raw := rawColumn(t, s, `SELECT sex FROM users LIMIT 1`); !strings.HasPrefix(raw, encV2) || strings.Contains(raw, "intersex") {
		t.Fatalf("the sex is not encrypted at rest: %q", raw)
	}
	if err := s.UpdateUserSex(ctx, u.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetUser(ctx, u.ID); got.Sex != "" {
		t.Fatalf("not cleared: %q", got.Sex)
	}
	if raw := rawColumn(t, s, `SELECT sex FROM users LIMIT 1`); raw != "" {
		t.Fatalf("a cleared sex left %q", raw)
	}
}

func TestAnInvalidSexOrAMissingUserIsRefused(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, err := s.CreateUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateUserSex(ctx, u.ID, "other"); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("invalid: %v", err)
	}
	if err := s.UpdateUserSex(ctx, u.ID+12345, "male"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing user: %v", err)
	}
	if err := s.UpdateUserSex(ctx, u.ID, "female"); err != nil {
		t.Fatal(err)
	}
	if raw := rawColumn(t, s, `SELECT sex FROM users LIMIT 1`); raw != "female" {
		t.Fatalf("plain value: %q", raw)
	}
}

func TestASexIsSealedWhenAKeyArrivesAndFollowsARekey(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "a.db")
	plain := openFile(t, path)
	u, err := plain.CreateUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if err := plain.UpdateUserSex(ctx, u.ID, "male"); err != nil {
		t.Fatal(err)
	}
	plain.Close()

	s := openFile(t, path, WithCipher(cipherWith(t, 1)))
	if raw := rawColumn(t, s, `SELECT sex FROM users LIMIT 1`); !strings.HasPrefix(raw, encV2) {
		t.Fatalf("a key that arrives later did not seal it: %q", raw)
	}
	s.Close()

	s = openFile(t, path, WithCipher(cipherWith(t, 2, 1)))
	dry, err := s.Rekey(ctx, true)
	if err != nil || dry.Sexes != 1 {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if done, err := s.Rekey(ctx, false); err != nil || done.Sexes != 1 {
		t.Fatalf("rekey: %+v %v", done, err)
	}
	s.Close()

	only := openFile(t, path, WithCipher(cipherWith(t, 2)))
	if got, err := only.GetUser(ctx, u.ID); err != nil || got.Sex != "male" {
		t.Fatalf("after the rekey: %q %v", got.Sex, err)
	}
	if again, err := only.Rekey(ctx, false); err != nil || again.Changed() != 0 {
		t.Fatalf("second run: %+v %v", again, err)
	}
}

func TestAnUnknownSexIsNotEnteredAndASealedOneNoKeyOpensIsAnError(t *testing.T) {
	ctx := context.Background()
	s := openFile(t, filepath.Join(t.TempDir(), "a.db"), WithCipher(cipherWith(t, 1)))
	u, err := s.CreateUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ExecForTests(ctx, `UPDATE users SET sex = 'robot'`); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetUser(ctx, u.ID); err != nil || got.Sex != "" {
		t.Fatalf("an unknown value: %q %v", got.Sex, err)
	}
	if err := s.ExecForTests(ctx, `UPDATE users SET sex = 'enc:garbage'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetUser(ctx, u.ID); err == nil {
		t.Fatal("a sealed value no key opens was read")
	}
	if _, err := s.Rekey(ctx, false); err == nil {
		t.Fatal("rekey went on over a sex no key opens")
	}
}

// A database from before the sex keeps its users, who have not entered one, and loses the column
// again on the way down.
func TestMigrationToSexKeepsUsersWhoHaveNone(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	if _, err := s.MigrateTo(ctx, 9); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO users (id, username, created_at, height_cm) VALUES (41, 'old', ?, 181)", time.Now().UTC()); err != nil {
		t.Fatalf("insert at version 9: %v", err)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	u, err := s.GetUser(ctx, 41)
	if err != nil || u.Sex != "" || u.HeightCm == nil || *u.HeightCm != 181 {
		t.Fatalf("after the upgrade: %+v %v", u, err)
	}
	if err := s.UpdateUserSex(ctx, 41, "female"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MigrateTo(ctx, 9); err != nil {
		t.Fatalf("down: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, "SELECT sex FROM users"); err == nil {
		t.Fatal("the column is still there after the way down")
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
