package extrasbackend

import (
	"context"
	"time"

	"github.com/trueforge-org/dexafix/pkg/sleepnight"
	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	matproto "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
)

// IgnoreReason says why a sleep event or minute sync did not change the bed state.
type IgnoreReason string

// The reasons a sleep observation is ignored.
const (
	IgnoreNone          IgnoreReason = ""
	IgnoreUnknownEvent  IgnoreReason = "unknown_event"
	IgnoreUntrustedTime IgnoreReason = "untrusted_time"
	IgnoreStale         IgnoreReason = "stale"
	IgnoreDuplicate     IgnoreReason = "duplicate"
	IgnoreSettle        IgnoreReason = "settle"
	IgnoreStaleMinute   IgnoreReason = "stale_minute"
)

// TransitionCause says what caused a stored sleep-state transition.
type TransitionCause string

// The causes of a sleep-state transition.
const (
	CausePushInBed    TransitionCause = "push_74"
	CausePushOutOfBed TransitionCause = "push_75"
	CausePushAsleep   TransitionCause = "push_76"
	CausePushAwake    TransitionCause = "push_77"
	CauseMinutes      TransitionCause = "minutes"
)

// SleepState is the last resolved bed state of one mat or sleeper. InBedSince marks when the
// current stay in bed started; it is kept through Unknown and cleared only by leaving the bed.
type SleepState struct {
	State      sleepnight.State
	Since      time.Time
	InBedSince time.Time
	// ObservedAt is the newest minute or push observation applied.
	ObservedAt time.Time
	// LastEventAt and LastEventType are the last applied push event.
	LastEventAt   time.Time
	LastEventType int64
	LastEventWire int64
}

// SleepTransition is one change of the bed state, to be stored as a transition row.
type SleepTransition struct {
	DeviceID int64
	At       time.Time
	From, To sleepnight.State
	Since    time.Time
	Cause    TransitionCause
}

// SleepUpdate is the result of a sleep event or minute sync.
type SleepUpdate struct {
	DeviceID   int64
	State      SleepState
	Transition *SleepTransition
	Ignored    IgnoreReason
}

// SleepRepository stores the resolved sleep state and appends each transition in the same call.
type SleepRepository interface {
	SleepState(ctx context.Context, deviceID int64) (SleepState, bool, error)
	SaveSleepState(ctx context.Context, deviceID int64, state SleepState, transition *SleepTransition) error
}

func canonicalSleep(st SleepState) SleepState {
	if st.State == "" {
		st.State = sleepnight.StateUnknown
	}
	return st
}

func validState(st sleepnight.State) bool {
	switch st {
	case sleepnight.StateUnknown, sleepnight.StateAway, sleepnight.StateAwake,
		sleepnight.StateFallingAsleep, sleepnight.StateAsleep:
		return true
	}
	return false
}

// HandleSleepEvent resolves a /v2/event push (74 in bed, 75 out of bed, 76 asleep, 77 awake) against
// the stored state. An asleep push within SettleAfterGettingIn of getting in is ignored, a stale
// or duplicate event changes nothing, and a transition that changes the state is saved with the
// state. The event's epoch is the minute it describes.
func (s *Service) HandleSleepEvent(ctx context.Context, deviceID int64, ev matproto.Event) (SleepUpdate, error) {
	update := SleepUpdate{DeviceID: deviceID}
	switch ev.Type {
	case matproto.EventInBed, matproto.EventOutOfBed, matproto.EventAsleep, matproto.EventAwake:
	default:
		update.Ignored = IgnoreUnknownEvent
		return update, nil
	}
	now := s.now()
	if !matproto.TrustedTime(ev.Time, now) {
		update.Ignored = IgnoreUntrustedTime
		return update, nil
	}
	at := time.Unix(ev.Time, 0).UTC()
	st, found, err := s.o.Repo.SleepState(ctx, deviceID)
	if err != nil {
		return update, err
	}
	st = canonicalSleep(st)
	update.State = st
	if found {
		if at.Equal(st.LastEventAt) && ev.Type == st.LastEventType {
			update.Ignored = IgnoreDuplicate
			return update, nil
		}
		if at.Before(st.ObservedAt) {
			update.Ignored = IgnoreStale
			return update, nil
		}
	}
	if ev.Type == matproto.EventAsleep && !st.InBedSince.IsZero() && st.InBedSince.Before(at) &&
		at.Sub(st.InBedSince) < matextras.SettleAfterGettingIn {
		update.Ignored = IgnoreSettle
		return update, nil
	}

	next := st
	cause := TransitionCause("")
	switch ev.Type {
	case matproto.EventInBed:
		cause = CausePushInBed
		if next.InBedSince.IsZero() {
			next.InBedSince = at
		}
		if next.State != sleepnight.StateAwake {
			next.Since = at
		}
		next.State = sleepnight.StateAwake
	case matproto.EventOutOfBed:
		cause = CausePushOutOfBed
		if next.State != sleepnight.StateAway {
			next.Since = at
		}
		next.State = sleepnight.StateAway
		next.InBedSince = time.Time{}
	case matproto.EventAsleep:
		cause = CausePushAsleep
		if next.InBedSince.IsZero() {
			next.InBedSince = at
		}
		if next.State != sleepnight.StateAsleep {
			next.Since = at
		}
		next.State = sleepnight.StateAsleep
	case matproto.EventAwake:
		cause = CausePushAwake
		if next.InBedSince.IsZero() {
			next.InBedSince = at
		}
		if next.State != sleepnight.StateAwake {
			next.Since = at
		}
		next.State = sleepnight.StateAwake
	}
	next.ObservedAt = at
	next.LastEventAt = at
	next.LastEventType = ev.Type
	next.LastEventWire = 0
	if ev.UserID != nil {
		next.LastEventWire = *ev.UserID
	}
	if st.State != next.State {
		update.Transition = &SleepTransition{
			DeviceID: deviceID, At: at, From: st.State, To: next.State, Since: next.Since, Cause: cause,
		}
	}
	if !found || next != st {
		if err := s.o.Repo.SaveSleepState(ctx, deviceID, next, update.Transition); err != nil {
			return update, err
		}
	}
	update.State = next
	return update, nil
}

// SyncSleepMinutes reconciles the stored state with a state derived from synced minute rows
// (sleepnight.CurrentState). The newly synced minutes are the check for a lost push. A push or
// minute at the same time or later wins; a minute strictly newer becomes the state.
func (s *Service) SyncSleepMinutes(ctx context.Context, deviceID int64, bed sleepnight.BedState, newest time.Time) (SleepUpdate, error) {
	update := SleepUpdate{DeviceID: deviceID}
	if !validState(bed.State) {
		return update, ErrBadSleepState
	}
	newest = newest.UTC()
	st, found, err := s.o.Repo.SleepState(ctx, deviceID)
	if err != nil {
		return update, err
	}
	st = canonicalSleep(st)
	update.State = st
	if found && !newest.After(st.ObservedAt) {
		update.Ignored = IgnoreStaleMinute
		return update, nil
	}

	next := st
	next.State = bed.State
	next.Since = bed.Since.UTC()
	next.ObservedAt = newest
	switch bed.State {
	case sleepnight.StateAway:
		next.InBedSince = time.Time{}
	case sleepnight.StateAwake, sleepnight.StateFallingAsleep, sleepnight.StateAsleep:
		if next.InBedSince.IsZero() || st.State == sleepnight.StateAway {
			since := bed.Since.UTC()
			if since.IsZero() {
				since = newest
			}
			next.InBedSince = since
		}
	}
	if st.State != next.State {
		update.Transition = &SleepTransition{
			DeviceID: deviceID, At: newest, From: st.State, To: next.State, Since: next.Since, Cause: CauseMinutes,
		}
	}
	if !found || next != st {
		if err := s.o.Repo.SaveSleepState(ctx, deviceID, next, update.Transition); err != nil {
			return update, err
		}
	}
	update.State = next
	return update, nil
}
