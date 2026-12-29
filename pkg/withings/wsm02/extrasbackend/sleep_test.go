package extrasbackend

import (
	"errors"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/sleepnight"
	matproto "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
)

func TestSleepPushEventsResolveToTransitions(t *testing.T) {
	repo := newFakeRepo()
	now := time.Unix(1_800_000_000, 0).UTC()
	s := serviceAt(repo, now)
	t0 := now.Add(-30 * time.Minute)
	ev := func(typ int64, at time.Time) matproto.Event {
		return matproto.Event{Type: typ, Time: at.Unix()}
	}

	if u, err := s.HandleSleepEvent(t.Context(), 1, ev(99, t0)); err != nil || u.Ignored != IgnoreUnknownEvent || len(repo.transitions) != 0 {
		t.Fatalf("unknown event: %+v, %v", u, err)
	}
	if u, err := s.HandleSleepEvent(t.Context(), 1, matproto.Event{Type: 76, Time: 0}); err != nil || u.Ignored != IgnoreUntrustedTime {
		t.Fatalf("untrusted event: %+v, %v", u, err)
	}

	u, err := s.HandleSleepEvent(t.Context(), 1, ev(matproto.EventOutOfBed, t0))
	if err != nil || u.Ignored != IgnoreNone || u.State.State != sleepnight.StateAway ||
		u.Transition == nil || u.Transition.From != sleepnight.StateUnknown || u.Transition.To != sleepnight.StateAway ||
		u.Transition.Cause != CausePushOutOfBed || !u.State.Since.Equal(t0) || !u.State.InBedSince.IsZero() {
		t.Fatalf("out of bed: %+v, %v", u, err)
	}
	if len(repo.transitions) != 1 {
		t.Fatalf("transitions %d", len(repo.transitions))
	}

	awakeAt := t0.Add(30 * time.Second)
	u, err = s.HandleSleepEvent(t.Context(), 1, ev(matproto.EventAwake, awakeAt))
	if err != nil || u.State.State != sleepnight.StateAwake || !u.State.InBedSince.Equal(awakeAt) ||
		!u.State.Since.Equal(awakeAt) || u.Transition == nil || u.Transition.Cause != CausePushAwake {
		t.Fatalf("awake: %+v, %v", u, err)
	}

	u, err = s.HandleSleepEvent(t.Context(), 1, ev(matproto.EventAsleep, awakeAt.Add(30*time.Second)))
	if err != nil || u.Ignored != IgnoreSettle || u.State.State != sleepnight.StateAwake {
		t.Fatalf("settle: %+v, %v", u, err)
	}

	asleepAt := awakeAt.Add(180 * time.Second)
	u, err = s.HandleSleepEvent(t.Context(), 1, ev(matproto.EventAsleep, asleepAt))
	if err != nil || u.State.State != sleepnight.StateAsleep || !u.State.Since.Equal(asleepAt) ||
		!u.State.InBedSince.Equal(awakeAt) || u.Transition == nil || u.Transition.Cause != CausePushAsleep {
		t.Fatalf("asleep: %+v, %v", u, err)
	}

	if u, err = s.HandleSleepEvent(t.Context(), 1, ev(matproto.EventAsleep, asleepAt)); err != nil || u.Ignored != IgnoreDuplicate {
		t.Fatalf("duplicate: %+v, %v", u, err)
	}
	if u, err = s.HandleSleepEvent(t.Context(), 1, ev(matproto.EventAwake, asleepAt.Add(-10*time.Second))); err != nil || u.Ignored != IgnoreStale {
		t.Fatalf("stale: %+v, %v", u, err)
	}

	later := asleepAt.Add(60 * time.Second)
	u, err = s.HandleSleepEvent(t.Context(), 1, ev(matproto.EventAsleep, later))
	if err != nil || u.State.State != sleepnight.StateAsleep || !u.State.Since.Equal(asleepAt) || u.Transition != nil {
		t.Fatalf("still asleep: %+v, %v", u, err)
	}

	awakeAgain := later.Add(60 * time.Second)
	u, err = s.HandleSleepEvent(t.Context(), 1, ev(matproto.EventAwake, awakeAgain))
	if err != nil || u.State.State != sleepnight.StateAwake || !u.State.Since.Equal(awakeAgain) || u.Transition == nil {
		t.Fatalf("awake again: %+v, %v", u, err)
	}
	u, err = s.HandleSleepEvent(t.Context(), 1, ev(matproto.EventAwake, awakeAgain.Add(60*time.Second)))
	if err != nil || u.State.State != sleepnight.StateAwake || !u.State.Since.Equal(awakeAgain) || u.Transition != nil {
		t.Fatalf("still awake: %+v, %v", u, err)
	}

	left := awakeAgain.Add(120 * time.Second)
	u, err = s.HandleSleepEvent(t.Context(), 1, ev(matproto.EventOutOfBed, left))
	if err != nil || u.State.State != sleepnight.StateAway || !u.State.Since.Equal(left) || !u.State.InBedSince.IsZero() {
		t.Fatalf("leave: %+v, %v", u, err)
	}
	u, err = s.HandleSleepEvent(t.Context(), 1, ev(matproto.EventOutOfBed, left.Add(30*time.Second)))
	if err != nil || u.State.State != sleepnight.StateAway || !u.State.Since.Equal(left) || u.Transition != nil {
		t.Fatalf("still away: %+v, %v", u, err)
	}
}

func TestSleepPushAcceptsFirstAsleepWithoutKnownInBed(t *testing.T) {
	repo := newFakeRepo()
	now := time.Unix(1_800_000_000, 0).UTC()
	s := serviceAt(repo, now)
	at := now.Add(-5 * time.Minute)
	u, err := s.HandleSleepEvent(t.Context(), 2, matproto.Event{Type: matproto.EventAsleep, Time: at.Unix()})
	if err != nil || u.State.State != sleepnight.StateAsleep || !u.State.InBedSince.Equal(at) ||
		u.Transition == nil || u.Transition.From != sleepnight.StateUnknown {
		t.Fatalf("first asleep: %+v, %v", u, err)
	}
}

func TestSleepPushAcceptsAsleepAtSettleBoundary(t *testing.T) {
	repo := newFakeRepo()
	now := time.Unix(1_800_000_000, 0).UTC()
	s := serviceAt(repo, now)
	start := now.Add(-10 * time.Minute)
	repo.sleep[1] = SleepState{State: sleepnight.StateAwake, Since: start, InBedSince: start, ObservedAt: start, LastEventAt: start, LastEventType: matproto.EventAwake}
	at := start.Add(120 * time.Second)
	u, err := s.HandleSleepEvent(t.Context(), 1, matproto.Event{Type: matproto.EventAsleep, Time: at.Unix()})
	if err != nil || u.Ignored != IgnoreNone || u.State.State != sleepnight.StateAsleep {
		t.Fatalf("boundary: %+v, %v", u, err)
	}
}

func TestSleepPushErrorsPropagate(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	repo := newFakeRepo()
	s := serviceAt(repo, now)
	repo.fail("sleepState", errBoom)
	if _, err := s.HandleSleepEvent(t.Context(), 1, matproto.Event{Type: matproto.EventAsleep, Time: now.Unix()}); !errors.Is(err, errBoom) {
		t.Fatalf("load: %v", err)
	}
	repo.fail("sleepState", nil)
	repo.fail("saveSleep", errBoom)
	if _, err := s.HandleSleepEvent(t.Context(), 1, matproto.Event{Type: matproto.EventAsleep, Time: now.Unix()}); !errors.Is(err, errBoom) {
		t.Fatalf("save: %v", err)
	}
}

func TestSleepMinutesReconcileAndCheckALostPush(t *testing.T) {
	repo := newFakeRepo()
	now := time.Unix(1_800_000_000, 0).UTC()
	s := serviceAt(repo, now)
	t0 := now.Add(-20 * time.Minute)

	if _, err := s.SyncSleepMinutes(t.Context(), 1, sleepnight.BedState{State: "bogus"}, t0); !errors.Is(err, ErrBadSleepState) {
		t.Fatalf("bad state: %v", err)
	}
	u, err := s.SyncSleepMinutes(t.Context(), 1, sleepnight.BedState{State: sleepnight.StateAway, Since: t0}, t0)
	if err != nil || u.State.State != sleepnight.StateAway || u.Transition == nil || u.Transition.Cause != CauseMinutes ||
		u.Transition.From != sleepnight.StateUnknown {
		t.Fatalf("away: %+v, %v", u, err)
	}

	awakeAt := t0.Add(time.Minute)
	u, err = s.SyncSleepMinutes(t.Context(), 1, sleepnight.BedState{State: sleepnight.StateAwake, Since: awakeAt}, awakeAt)
	if err != nil || u.State.State != sleepnight.StateAwake || !u.State.InBedSince.Equal(awakeAt) || u.Transition == nil {
		t.Fatalf("awake: %+v, %v", u, err)
	}
	if u, err = s.SyncSleepMinutes(t.Context(), 1, sleepnight.BedState{State: sleepnight.StateAwake, Since: awakeAt}, awakeAt); err != nil || u.Ignored != IgnoreStaleMinute {
		t.Fatalf("same time: %+v, %v", u, err)
	}
	if u, err = s.SyncSleepMinutes(t.Context(), 1, sleepnight.BedState{State: sleepnight.StateAwake, Since: awakeAt}, awakeAt.Add(-time.Minute)); err != nil || u.Ignored != IgnoreStaleMinute {
		t.Fatalf("old minute: %+v, %v", u, err)
	}

	asleepAt := awakeAt.Add(time.Minute)
	u, err = s.SyncSleepMinutes(t.Context(), 1, sleepnight.BedState{State: sleepnight.StateAsleep, Since: asleepAt}, asleepAt)
	if err != nil || u.State.State != sleepnight.StateAsleep || !u.State.InBedSince.Equal(awakeAt) || u.Transition == nil {
		t.Fatalf("asleep: %+v, %v", u, err)
	}
	nextAt := asleepAt.Add(time.Minute)
	u, err = s.SyncSleepMinutes(t.Context(), 1, sleepnight.BedState{State: sleepnight.StateAsleep, Since: asleepAt}, nextAt)
	if err != nil || u.State.State != sleepnight.StateAsleep || u.Transition != nil {
		t.Fatalf("still asleep: %+v, %v", u, err)
	}

	zone := time.FixedZone("x", 3600)
	unknownAt := nextAt.Add(time.Minute)
	u, err = s.SyncSleepMinutes(t.Context(), 1, sleepnight.BedState{State: sleepnight.StateUnknown, Since: nextAt.In(zone)}, unknownAt)
	if err != nil || u.State.State != sleepnight.StateUnknown || !u.State.InBedSince.Equal(awakeAt) || u.Transition == nil {
		t.Fatalf("unknown keeps in-bed: %+v, %v", u, err)
	}

	awayAt := unknownAt.Add(time.Minute)
	u, err = s.SyncSleepMinutes(t.Context(), 1, sleepnight.BedState{State: sleepnight.StateAway, Since: awayAt}, awayAt)
	if err != nil || u.State.State != sleepnight.StateAway || !u.State.InBedSince.IsZero() {
		t.Fatalf("away clears in-bed: %+v, %v", u, err)
	}
}

func TestSleepMinutesUseNewestWhenSinceIsZero(t *testing.T) {
	repo := newFakeRepo()
	now := time.Unix(1_800_000_000, 0).UTC()
	s := serviceAt(repo, now)
	prev := now.Add(-10 * time.Minute)
	repo.sleep[1] = SleepState{State: sleepnight.StateUnknown, ObservedAt: prev}
	at := now.Add(-5 * time.Minute)
	u, err := s.SyncSleepMinutes(t.Context(), 1, sleepnight.BedState{State: sleepnight.StateFallingAsleep}, at)
	if err != nil || !u.State.InBedSince.Equal(at) || u.State.State != sleepnight.StateFallingAsleep {
		t.Fatalf("zero since: %+v, %v", u, err)
	}
}

func TestSleepMinutesErrorBranches(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	repo := newFakeRepo()
	s := serviceAt(repo, now)
	repo.fail("sleepState", errBoom)
	if _, err := s.SyncSleepMinutes(t.Context(), 1, sleepnight.BedState{State: sleepnight.StateAway}, now); !errors.Is(err, errBoom) {
		t.Fatalf("load: %v", err)
	}
	repo.fail("sleepState", nil)
	repo.fail("saveSleep", errBoom)
	if _, err := s.SyncSleepMinutes(t.Context(), 1, sleepnight.BedState{State: sleepnight.StateAway}, now); !errors.Is(err, errBoom) {
		t.Fatalf("save: %v", err)
	}
}

func TestSleepPushInBedRecordsWireSleeperAndTransition(t *testing.T) {
	repo := newFakeRepo()
	now := time.Unix(1_800_000_000, 0).UTC()
	s := serviceAt(repo, now)
	at := now.Add(-2 * time.Minute)
	wire := int64(7)
	u, err := s.HandleSleepEvent(t.Context(), 4, matproto.Event{Type: matproto.EventInBed, Time: at.Unix(), UserID: &wire})
	if err != nil || u.Ignored != IgnoreNone || u.State.State != sleepnight.StateAwake ||
		!u.State.InBedSince.Equal(at) || !u.State.Since.Equal(at) || u.State.LastEventWire != wire ||
		u.Transition == nil || u.Transition.Cause != CausePushInBed {
		t.Fatalf("in bed: %+v %v", u, err)
	}
	if len(repo.transitions) != 1 {
		t.Fatalf("transitions: %d", len(repo.transitions))
	}
}
