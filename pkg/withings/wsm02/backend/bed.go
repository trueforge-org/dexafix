package matbackend

import (
	"context"
	"time"

	"github.com/trueforge-org/dexafix/pkg/sleepnight"
	p "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

const (
	// bedFresh is how long an observation of an empty bed is believed. An empty mat syncs every
	// few minutes; anything older or unknown is treated as occupied (fail closed).
	bedFresh = 20 * time.Minute
	// bedFutureSkew is how far ahead of the server clock a minute may be and still count.
	bedFutureSkew = 5 * time.Minute
)

type bedObservation struct {
	empty bool
	at    time.Time
}

// ObserveBed records the last known bed state of a mat from an accepted upload, event or live
// frame. The latest observation replaces the earlier one.
func (s *Service) ObserveBed(deviceID int64, empty bool, at time.Time) {
	if deviceID <= 0 {
		return
	}
	s.bedMu.Lock()
	if s.beds == nil {
		s.beds = map[int64]bedObservation{}
	}
	if old := s.beds[deviceID]; !at.Before(old.at) {
		s.beds[deviceID] = bedObservation{empty: empty, at: at}
	}
	s.bedMu.Unlock()
}

// BedEmpty reports whether the mat's bed is known to be empty now. It fails closed: an unknown,
// occupied or stale observation is false.
func (s *Service) BedEmpty(deviceID int64) bool {
	s.bedMu.Lock()
	o, ok := s.beds[deviceID]
	s.bedMu.Unlock()
	return ok && recentEmpty(o)
}

func recentEmpty(o bedObservation) bool {
	if !o.empty || o.at.IsZero() {
		return false
	}
	age := time.Since(o.at)
	return age >= -bedFutureSkew && age <= bedFresh
}

// extrasBedEmpty merges persisted events with this process's recent live or minute observations.
func (s *Service) extrasBedEmpty(ctx context.Context, store matstore.Extras, id int64) bool {
	st, found, err := store.SleepState(ctx, id)
	if err != nil {
		return false
	}
	s.bedMu.Lock()
	o := s.beds[id]
	s.bedMu.Unlock()
	if found && (!st.ObservedAt.Before(o.at)) {
		o = bedObservation{empty: st.State == sleepnight.StateAway, at: st.ObservedAt}
	}
	return recentEmpty(o)
}

// latestBedState reads the newest minute with a stage from an upload and returns whether it says
// the bed is empty. A minute older than bedFresh or too far in the future is not a current
// observation.
func latestBedState(rows []p.Minute, now time.Time) (empty bool, ok bool) {
	var at int64
	var stage *int
	for _, m := range rows {
		if m.Stage == nil || stage != nil && m.Time <= at {
			continue
		}
		at, stage = m.Time, m.Stage
	}
	if stage == nil {
		return false, false
	}
	when := time.Unix(at, 0)
	if when.After(now.Add(bedFutureSkew)) || now.Sub(when) > bedFresh {
		return false, false
	}
	return *stage == p.StageEmpty, true
}

// eventBedState says what an event type means for the bed, when it says anything.
func eventBedState(eventType int) (empty bool, ok bool) {
	switch eventType {
	case p.EventOutOfBed:
		return true, true
	case p.EventInBed, p.EventAsleep, p.EventAwake:
		return false, true
	default:
		return false, false
	}
}
