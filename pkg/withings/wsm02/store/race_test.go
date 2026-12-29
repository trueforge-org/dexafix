package matstore

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Of several uses of one code at once, exactly one wins.
func TestOneCodeIsConsumedOnce(t *testing.T) {
	check := func(t *testing.T, st State) {
		if err := st.IssueCode(ctx, "a", "c", t0); err != nil {
			t.Fatal(err)
		}
		var wins atomic.Int32
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				switch err := st.ConsumeCode(ctx, "c", t0); {
				case err == nil:
					wins.Add(1)
				case !errors.Is(err, ErrNotFound):
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if wins.Load() != 1 {
			t.Fatalf("%d winners", wins.Load())
		}
	}
	t.Run("sql", func(t *testing.T) {
		_, y := open(t)
		check(t, y)
	})
	t.Run("valkey", func(t *testing.T) {
		v, _ := openValkey(t)
		check(t, v)
	})
}

// Sleeper changes of one mat made at once leave one open row and the wire ids 1 to n.
func TestSleeperChangesAtOnceKeepOneOpenRow(t *testing.T) {
	s, y := open(t)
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
			t.Fatalf("wire ids are not 1 to 8: %+v", rows)
		}
		if r.ValidUntil.IsZero() {
			open++
		}
	}
	if open != 1 {
		t.Fatalf("%d open sleepers", open)
	}
}
