package sqlstore

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/store"
)

func TestTheUncertaintyOfTheEstimatesIsShownUntilTheUserHidesIt(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, _ := s.CreateUser(ctx, "alice")
	got := func() (bool, bool) {
		x, err := s.GetUser(ctx, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return x.HideSDChart, x.HideSDTiles
	}
	if c, tl := got(); c || tl {
		t.Fatalf("a new user hides the uncertainty: %v %v", c, tl)
	}
	for _, c := range []struct{ chart, tiles bool }{{false, true}, {true, false}, {false, false}, {true, true}} {
		if err := s.UpdateUserUncertaintyDisplay(ctx, u.ID, c.chart, c.tiles); err != nil {
			t.Fatal(err)
		}
		if hc, ht := got(); hc != !c.chart || ht != !c.tiles {
			t.Fatalf("saved chart %v, tiles %v: hidden chart %v, tiles %v", c.chart, c.tiles, hc, ht)
		}
	}
	if err := s.UpdateUserUncertaintyDisplay(ctx, u.ID+1000, true, true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("an unknown user: %v", err)
	}
}

// A database from before the uncertainty options keeps its users, who see everything, and loses the
// columns again on the way down.
func TestMigrationToTheUncertaintyDisplayKeepsUsersAndShowsEverything(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	if _, err := s.MigrateTo(ctx, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO users (id, username, created_at, height_cm) VALUES (51, 'old', ?, 175)", time.Now().UTC()); err != nil {
		t.Fatalf("insert at version 10: %v", err)
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	u, err := s.GetUser(ctx, 51)
	if err != nil || u.HideSDChart || u.HideSDTiles || u.HeightCm == nil || *u.HeightCm != 175 {
		t.Fatalf("after the upgrade: %+v %v", u, err)
	}
	if err := s.UpdateUserUncertaintyDisplay(ctx, 51, false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MigrateTo(ctx, 10); err != nil {
		t.Fatalf("down: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, "SELECT hide_sd_chart FROM users"); err == nil {
		t.Fatal("the column is still there after the way down")
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
