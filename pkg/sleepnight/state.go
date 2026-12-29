package sleepnight

import "time"

// State is what is going on in the bed now.
type State string

// The bed states.
const (
	StateUnknown       State = "unknown" // no minute, or the newest is too old
	StateAway          State = "away"
	StateAwake         State = "in_bed_awake"
	StateFallingAsleep State = "falling_asleep"
	StateAsleep        State = "asleep"
)

const (
	// A sleeping mat syncs about every half hour, an empty or awake one every few minutes, and
	// minutes are released late.
	staleOccupied = 45 * time.Minute
	staleEmpty    = 20 * time.Minute
	// futureSkew is how far a mat's clock may run ahead.
	futureSkew = 5 * time.Minute
	// asleepRun is the number of minutes asleep in a row that makes the state "asleep".
	asleepRun = 5
)

// BedState is the state and the first minute it rests on. Since is zero when unknown.
type BedState struct {
	State State
	Since time.Time
}

// CurrentState derives the bed state at now from the newest minutes.
func CurrentState(minutes []Minute, now time.Time) BedState {
	all := timeline(minutes)
	for len(all) > 0 && all[len(all)-1].Time.After(now.Add(futureSkew)) {
		all = all[:len(all)-1]
	}
	if len(all) == 0 {
		return BedState{State: StateUnknown}
	}
	newest := all[len(all)-1]
	limit := staleEmpty
	if newest.occupied() {
		limit = staleOccupied
	}
	if now.Sub(newest.Time) > limit {
		return BedState{State: StateUnknown}
	}
	state := classify(newest)
	since, run := newest.Time, 1
	for i := len(all) - 2; i >= 0 && classify(all[i]) == state && since.Sub(all[i].Time) == time.Minute; i-- {
		since = all[i].Time
		run++
	}
	if state == StateAsleep && run < asleepRun {
		state = StateFallingAsleep
	}
	return BedState{State: state, Since: since}
}

// classify reads one minute. A sleep stage the mat still flags as awake is falling asleep.
func classify(m Minute) State {
	switch {
	case !m.occupied():
		return StateAway
	case !m.asleep():
		return StateAwake
	case m.StillAwake != nil && *m.StillAwake == 1:
		return StateFallingAsleep
	}
	return StateAsleep
}
