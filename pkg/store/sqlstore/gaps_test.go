package sqlstore

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

func TestClearJobResultEmptiesOnlyTheResultOfAJobThatHasEnded(t *testing.T) {
	s, ctx, us := jobFixture(t, 1)
	done := enqueue(t, s, ctx, us[1].ID, testKind, false, "done")
	running := enqueue(t, s, ctx, us[1].ID, testKind, false, "running")
	if j, ok := lease(t, s, ctx, time.Now(), "w1", testKind); !ok || j.PublicID != done.PublicID {
		t.Fatalf("leased %v %v", j.PublicID, ok)
	}
	if _, err := s.CompleteJob(ctx, done.PublicID, "tok-w1", models.Completion{Outcome: models.OutcomeOK, Result: `{"a":1}`}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if j, ok := lease(t, s, ctx, time.Now(), "w2", testKind); !ok || j.PublicID != running.PublicID {
		t.Fatalf("leased %v %v", j.PublicID, ok)
	}
	if err := s.ExecForTests(ctx, `UPDATE worker_jobs SET result = 'keep' WHERE state = 'running'`); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{done.PublicID, running.PublicID} {
		if err := s.ClearJobResult(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if v := rawColumn(t, s, `SELECT result FROM worker_jobs WHERE state = 'succeeded'`); v != "" {
		t.Errorf("the result of the finished job is still %q", v)
	}
	if v := rawColumn(t, s, `SELECT result FROM worker_jobs WHERE state = 'running'`); v != "keep" {
		t.Errorf("the result of a running job became %q", v)
	}
}

func TestLeaseJobGivesNothingWhenEveryKindIsPausedOrFull(t *testing.T) {
	s, ctx, us := jobFixture(t, 1)
	enqueue(t, s, ctx, us[1].ID, testKind, false, "queued")
	_, ok, err := s.LeaseJob(ctx, models.LeaseRequest{Kinds: []string{testKind}, Paused: []string{testKind}, Owner: "w", TokenHash: "h", LeaseFor: time.Minute}, time.Now())
	if err != nil || ok {
		t.Fatalf("a paused kind was leased: %v %v", ok, err)
	}
	if _, ok := lease(t, s, ctx, time.Now(), "w1", testKind); !ok {
		t.Fatal("the job was not leased once the kind was no longer paused")
	}
	enqueue(t, s, ctx, us[1].ID, testKind, false, "second")
	_, ok, err = s.LeaseJob(ctx, models.LeaseRequest{Kinds: []string{testKind}, MaxRunning: map[string]int{testKind: 1}, Owner: "w", TokenHash: "h", LeaseFor: time.Minute}, time.Now())
	if err != nil || ok {
		t.Fatalf("a kind at its limit was leased: %v %v", ok, err)
	}
}

func TestAPageOfScaleReadingsWithoutReadingsIsAnEmptyListAndHasNoCursor(t *testing.T) {
	s := newStore(t)
	rs, next, err := s.ListScaleReadingsPage(context.Background(), 1, store.ListFilter{Limit: 5})
	if err != nil || rs == nil || len(rs) != 0 || next != nil {
		t.Fatalf("got %#v %v %v", rs, next, err)
	}
}

func TestTheChartFieldsOfAUserKeepTheDifferenceBetweenNeverChosenAndNone(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, _ := s.CreateUser(ctx, "alice")
	chart := func() []string {
		got, err := s.GetUser(ctx, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.ChartFields
	}
	if c := chart(); c != nil {
		t.Fatalf("a new user has %#v", c)
	}
	if err := s.UpdateUserChartFields(ctx, u.ID, []string{"weight", "fat"}); err != nil {
		t.Fatal(err)
	}
	if c := chart(); !slices.Equal(c, []string{"weight", "fat"}) {
		t.Fatalf("got %#v", c)
	}
	if err := s.UpdateUserChartFields(ctx, u.ID, nil); err != nil {
		t.Fatal(err)
	}
	if c := chart(); c == nil || len(c) != 0 {
		t.Fatalf("no graphs must read as an empty list, got %#v", c)
	}
	if err := s.UpdateUserChartFields(ctx, u.ID+1000, nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("an unknown user: %v", err)
	}
}

func TestForbiddingStrengthLevelSyncDeletesTheStoredLoginAndTheBulkSwitchNeedsTheSync(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	if _, err := s.CreateUser(ctx, "admin"); err != nil {
		t.Fatal(err)
	}
	u, _ := s.CreateUser(ctx, "alice")
	t.Run("the bulk switch is refused while the sync is not allowed", func(t *testing.T) {
		if err := s.SetUserStrengthLevelBulk(ctx, u.ID, true); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("answered %v", err)
		}
	})
	t.Run("the bulk switch of an unknown user is refused", func(t *testing.T) {
		if err := s.SetUserStrengthLevelBulk(ctx, u.ID+1000, true); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("answered %v", err)
		}
	})
	t.Run("forbidding the sync deletes the login and keeps the other integrations", func(t *testing.T) {
		if err := s.SetUserStrengthLevelAuto(ctx, u.ID, true); err != nil {
			t.Fatal(err)
		}
		if err := s.SetUserStrengthLevelBulk(ctx, u.ID, true); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{"strengthlevel", "withings"} {
			if err := s.PutIntegration(ctx, u.ID, p, []byte(`{"a":1}`)); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.SetUserStrengthLevelAuto(ctx, u.ID, false); err != nil {
			t.Fatal(err)
		}
		if _, err := s.GetIntegration(ctx, u.ID, "strengthlevel"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("the login is still stored: %v", err)
		}
		if _, err := s.GetIntegration(ctx, u.ID, "withings"); err != nil {
			t.Errorf("another integration went with it: %v", err)
		}
		if got, _ := s.GetUser(ctx, u.ID); got.StrengthLevelAuto || got.StrengthLevelBulk {
			t.Errorf("the switches stayed on: %+v", got)
		}
	})
}

func TestDeletingAnAccessTokenOfAnotherUserOrOneThatIsGoneIsNotFound(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	u, _ := s.CreateUser(ctx, "alice")
	tok := &models.AccessToken{UserID: u.ID, Name: "t", Prefix: "dx_", Hash: "h"}
	if err := s.CreateAccessToken(ctx, tok); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAccessToken(ctx, u.ID+1, tok.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another user's delete: %v", err)
	}
	if err := s.DeleteAccessToken(ctx, u.ID, tok.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAccessToken(ctx, u.ID, tok.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a second delete: %v", err)
	}
}

func TestTheSequentialUserIDSwitchCanBeTurnedOffAndRestored(t *testing.T) {
	was := sequentialUserIDs.Load()
	t.Cleanup(func() { SetSequentialUserIDsForTests(was) })
	SetSequentialUserIDsForTests(false)
	if sequentialUserIDs.Load() {
		t.Error("the switch stayed on")
	}
	SetSequentialUserIDsForTests(true)
	if !sequentialUserIDs.Load() {
		t.Error("the switch stayed off")
	}
}

func TestTheMeasurementUpgradeReportsAReadingTableThatCannotBeRead(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	if err := s.ExecForTests(ctx, `ALTER TABLE scale_readings RENAME TO scale_readings_gone`); err != nil {
		t.Fatal(err)
	}
	if err := s.BodyStore.upgradeMeasurements(ctx); err == nil {
		t.Fatal("the upgrade went on without the scale readings")
	}
}
