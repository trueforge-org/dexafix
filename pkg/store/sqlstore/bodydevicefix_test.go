package sqlstore

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

func TestAClaimKeepsAMeasurementTheUserAlreadyHas(t *testing.T) {
	ctx := context.Background()
	b := devBody(t)
	if _, err := b.UpsertMeasurements(ctx, 5, []models.Measurement{devMeasurement("a", t0, devMAC)}); err != nil {
		t.Fatal(err)
	}
	id, err := b.InsertUnattributed(ctx, devRef, devGroup("a", devMAC), t0, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.ClaimUnattributed(ctx, devRef, id, devMAC, 5, false); err != nil {
		t.Fatal(err)
	}
	if rs, _ := b.ListScaleReadings(ctx, 5); len(rs) != 1 {
		t.Fatalf("the reading was not claimed: %+v", rs)
	}
	if _, err := b.GetUnattributed(ctx, devRef, id); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the group is still there: %v", err)
	}
}

func TestTheSameGroupAgainReplacesTheUnassignedOne(t *testing.T) {
	ctx := context.Background()
	b := devBody(t)
	first, err := b.InsertUnattributed(ctx, devRef, devGroup("a", devMAC), t0, false)
	if err != nil {
		t.Fatal(err)
	}
	g := devGroup("a", devMAC)
	g.Reason = "day_taken"
	again, err := b.InsertUnattributed(ctx, devRef, g, t0, false)
	if err != nil || again != first {
		t.Fatal(again, first, err)
	}
	other, err := b.InsertUnattributed(ctx, "device:99", g, t0, false) // another device keeps its own
	if err != nil || other == first {
		t.Fatal(other, err)
	}
	items, _, err := b.ListUnattributed(ctx, devRef, store.ListFilter{})
	if err != nil || len(items) != 1 || items[0].Group.Reason != "day_taken" {
		t.Fatal(items, err)
	}
	// A group without any id is kept each time: there is nothing to know it by.
	bare, _ := b.InsertUnattributed(ctx, devRef, models.UnattributedGroup{}, t0, false)
	if more, err := b.InsertUnattributed(ctx, devRef, models.UnattributedGroup{}, t0, false); err != nil || more == bare {
		t.Fatal(bare, more, err)
	}
	// A group of measurements alone is known by the id of its first one.
	g = devGroup("b", devMAC)
	g.Reading = nil
	one, _ := b.InsertUnattributed(ctx, devRef, g, t0, false)
	two, err := b.InsertUnattributed(ctx, devRef, g, t0, false)
	if err != nil || one != two {
		t.Fatal(one, two, err)
	}
}

// A delete that finds nothing is what another transaction that took the row first looks like
// (PostgreSQL lets both read it): the claim or move must not go through.
func TestAClaimOrMoveWhoseSourceRowIsGoneChangesNothing(t *testing.T) {
	ctx := context.Background()
	for _, table := range []string{"unattributed_readings", "scale_readings", "measurements"} {
		t.Run(table, func(t *testing.T) {
			b := devBody(t)
			var run func() error
			if table == "unattributed_readings" {
				id, err := b.InsertUnattributed(ctx, devRef, devGroup("a", devMAC), t0, false)
				if err != nil {
					t.Fatal(err)
				}
				run = func() error { _, e := b.ClaimUnattributed(ctx, devRef, id, devMAC, 5, false); return e }
			} else {
				if _, err := b.UpsertScaleReadingsOnDevice(ctx, 4, devRef, []models.ScaleReading{devReading("a", t0, devMAC)}); err != nil {
					t.Fatal(err)
				}
				if _, err := b.UpsertMeasurementsOnDevice(ctx, 4, devRef, []models.Measurement{devMeasurement("a", t0, devMAC)}); err != nil {
					t.Fatal(err)
				}
				rs, _ := b.ListScaleReadings(ctx, 4)
				run = func() error {
					_, err := b.MoveScaleReading(ctx, devRef, devMAC, 4, 5, rs[0].ID)
					return err
				}
			}
			if _, err := b.db.ExecContext(ctx, "CREATE TRIGGER keep BEFORE DELETE ON "+table+" BEGIN SELECT RAISE(IGNORE); END"); err != nil {
				t.Fatal(err)
			}
			if err := run(); !errors.Is(err, store.ErrNotFound) {
				t.Fatal(err)
			}
			if rs, _ := b.ListScaleReadings(ctx, 5); len(rs) != 0 {
				t.Fatalf("the target got the reading: %+v", rs)
			}
		})
	}
}

func TestParallelClaimsGiveAWeighInToOneUserOnly(t *testing.T) {
	ctx := context.Background()
	var b store.BodyStore = devBody(t)
	if os.Getenv("DEXAFIX_TEST_POSTGRES_DSN") != "" {
		b = newStore(t) // the server that lets two transactions read the same row
	}
	for round := range 5 {
		id, err := b.InsertUnattributed(ctx, devRef, devGroup(string(rune('a'+round)), devMAC), t0, false)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		won := make(chan int64, 4)
		for u := range int64(4) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := b.ClaimUnattributed(ctx, devRef, id, devMAC, 10+u, false); err == nil {
					won <- u
				}
			}()
		}
		wg.Wait()
		if len(won) != 1 {
			t.Fatalf("round %d: %d winners", round, len(won))
		}
	}
}

func TestTrimKeepsTheNewestPointersOfOneDevice(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	var devs []int64
	for range 2 {
		d, err := s.CreateSharedDevice(ctx, models.SharedDevice{Kind: "scale", Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		devs = append(devs, d.ID)
	}
	for i := int64(1); i <= 5; i++ {
		if err := s.AddUnattributedRef(ctx, models.UnattributedRef{ID: i, DeviceID: devs[i%2], MeasuredAt: t0}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.TrimUnattributedRefs(ctx, devs[1], 2); err != nil {
		t.Fatal(err)
	}
	mine, _ := s.ListUnattributedRefs(ctx, devs[1])
	theirs, _ := s.ListUnattributedRefs(ctx, devs[0])
	if len(mine) != 2 || mine[0].ID != 5 || mine[1].ID != 3 || len(theirs) != 2 {
		t.Fatal(mine, theirs)
	}
}
