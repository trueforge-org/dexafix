package matlive

import (
	"math"
	"testing"
	"time"
)

var t0 = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// step is one frame fed to a tracker: received at t0+at with these counters.
type step struct {
	at     time.Duration
	seq    uint32
	uptime uint32
	want   Verdict
	gap    uint32
}

func play(t *testing.T, steps ...step) *ReplayTracker {
	t.Helper()
	tr := &ReplayTracker{}
	for i, s := range steps {
		v, gap := tr.Observe(s.seq, s.uptime, t0.Add(s.at))
		if v != s.want || gap != s.gap {
			t.Fatalf("step %d (seq %d, uptime %d): verdict %d gap %d, want %d gap %d", i, s.seq, s.uptime, v, gap, s.want, s.gap)
		}
	}
	return tr
}

func TestNewFramesAreAcceptedAndGapsCounted(t *testing.T) {
	tr := play(t,
		step{0, 1, 100000, VerdictAccept, 0},
		step{200 * time.Millisecond, 2, 100200, VerdictAccept, 0},
		step{800 * time.Millisecond, 5, 100800, VerdictAccept, 2},
		step{time.Second, 6, 101000, VerdictAccept, 0},
	)
	if tr.Dropped() != 2 || tr.Reordered() != 0 {
		t.Errorf("dropped %d, reordered %d", tr.Dropped(), tr.Reordered())
	}
}

func TestDuplicatesAndLateFramesAreIgnored(t *testing.T) {
	tr := play(t,
		step{0, 100, 100000, VerdictAccept, 0},
		step{0, 100, 100000, VerdictDuplicate, 0},
		step{0, 100, 100001, VerdictDuplicate, 0},
		step{0, 99, 100001, VerdictDuplicate, 0},
		step{0, 98, 99000, VerdictReordered, 0},
		// Both bounds of the reorder window: the late frames did not move the newest state.
		step{0, 100 - ReorderSeqWindow, 100000 - ReorderMaxAgeMS, VerdictReordered, 0},
		step{0, 101, 100002, VerdictAccept, 0},
	)
	if tr.Dropped() != 0 || tr.Reordered() != 2 {
		t.Errorf("dropped %d, reordered %d", tr.Dropped(), tr.Reordered())
	}
}

func TestARebootedMatIsAcceptedAgain(t *testing.T) {
	for name, after := range map[string]struct{ seq, uptime uint32 }{
		"low sequence number":            {1, 20000},
		"higher sequence number":         {500, 20000},
		"at the edge of the time passed": {1, 65600},
	} {
		t.Run(name, func(t *testing.T) {
			tr := play(t,
				step{0, 100, 3000000, VerdictAccept, 0},
				// A minute later the mat has booted: its uptime fits that minute.
				step{time.Minute, after.seq, after.uptime, VerdictRestart, 0},
				step{time.Minute + time.Second, after.seq + 1, after.uptime + 1000, VerdictAccept, 0},
			)
			if tr.Dropped() != 0 {
				t.Errorf("dropped %d", tr.Dropped())
			}
		})
	}
}

func TestReplayedCapturesAreStale(t *testing.T) {
	play(t,
		step{0, 1000, 600000, VerdictAccept, 0},
		// An old frame of this boot, too far back to be a late packet, with more uptime than
		// has passed: not a restart.
		step{time.Minute, 10, 120000, VerdictStale, 0},
		step{time.Minute, 1000 - ReorderSeqWindow - 1, 599999, VerdictStale, 0},
		step{time.Minute, 999, 600000 - ReorderMaxAgeMS - 1, VerdictStale, 0},
		// A frame of an earlier, longer boot: more uptime than the time that passed.
		step{time.Minute, 2000, 900000, VerdictStale, 0},
		// State did not move: the real stream goes on.
		step{time.Minute, 1001, 660000, VerdictAccept, 0},
	)
}

func TestTheUptimeBoundIncludesSlackAndDrift(t *testing.T) {
	// After 100 s the uptime may have advanced by 100 s + 1 s drift + 5 s slack.
	play(t,
		step{0, 1, 1000, VerdictAccept, 0},
		step{100 * time.Second, 2, 1000 + 106001, VerdictStale, 0},
		step{100 * time.Second, 2, 1000 + 106000, VerdictAccept, 0},
	)
	// A receiver clock that went backwards counts as no time passed.
	play(t,
		step{time.Hour, 1, 1000, VerdictAccept, 0},
		step{0, 2, 6000, VerdictAccept, 0},
		step{0, 3, 11001, VerdictStale, 0},
	)
}

func TestTheUptimeMayWrapAround(t *testing.T) {
	play(t,
		step{0, 1, math.MaxUint32 - 100, VerdictAccept, 0},
		step{time.Second, 2, 900, VerdictAccept, 0},
	)
}

func TestObserveFrameUsesTheFramesCounters(t *testing.T) {
	var tr ReplayTracker
	f := Frame{TxSeq: 10, UptimeMS: 1000}
	if v, gap := tr.ObserveFrame(f, t0); v != VerdictAccept || gap != 0 {
		t.Fatalf("frame: %d gap %d", v, gap)
	}
	f.UptimeMS = 900
	if v, _ := tr.ObserveFrame(f, t0); v != VerdictReordered {
		t.Fatalf("late frame: %d", v)
	}
	if tr.Reordered() != 1 {
		t.Errorf("reordered = %d", tr.Reordered())
	}
}
