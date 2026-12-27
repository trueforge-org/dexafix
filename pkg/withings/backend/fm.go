package scalebackend

import (
	"context"
	"encoding/json"
	"errors"

	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

// maxFMHistory is the most changes of a person's "fm" that are kept. A weigh-in older than the oldest
// one kept has no known fm.
const maxFMHistory = 16

// fmDelivery is one entry of yow_slots.fm_sent: from At (unix seconds) the scale had FM for the
// person (nil: a roster entry without one).
type fmDelivery struct {
	FM *int  `json:"fm"`
	At int64 `json:"at"`
}

func fmHistory(stored string) []fmDelivery {
	var h []fmDelivery
	_ = json.Unmarshal([]byte(stored), &h) // none, or unreadable: nothing is known
	return h
}

// fmAt is the "fm" the scale had for a person when it weighed them at measTime: that of the last
// session that delivered one before then, nil when none did. An upload does not say which calculation
// the scale used, and a change only counts from the weigh-in after the session that brought it. The
// answer for one time never changes, so a group that is sent again keeps its label.
func fmAt(stored string, measTime int64) *int {
	h := fmHistory(stored)
	for i := len(h) - 1; i >= 0; i-- {
		if h[i].At < measTime {
			return h[i].FM
		}
	}
	return nil
}

// sentFM is the person and the "fm" of a roster entry as it is sent, ours or copied.
func sentFM(e scaleproto.RosterEntry) (id int64, fm *int) {
	b, _ := e.MarshalJSON()
	var sent struct {
		FM *int `json:"fm"`
	}
	if json.Unmarshal(b, &sent) != nil || sent.FM == nil || *sent.FM < 0 {
		return e.ID, nil
	}
	return e.ID, sent.FM
}

func sameFM(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// recordFM notes what a session reply gives the scale for each person with a slot, where it differs
// from what the scale had.
func (s *Service) recordFM(ctx context.Context, deviceID int64, entries []scaleproto.RosterEntry, at int64) error {
	slots, err := s.c.Store.ListSlots(ctx, deviceID)
	if err != nil {
		return err
	}
	for _, e := range entries {
		id, fm := sentFM(e)
		for _, sl := range slots {
			if int64(sl.YOWUserID) != id {
				continue
			}
			h := fmHistory(sl.FMSent)
			var last *int
			if len(h) > 0 {
				last = h[len(h)-1].FM
			}
			if sameFM(last, fm) {
				continue
			}
			h = append(h, fmDelivery{FM: fm, At: at})
			h = h[max(0, len(h)-maxFMHistory):]
			b, _ := json.Marshal(h) // numbers always marshal
			// A slot that was removed meanwhile has nothing to keep.
			if err := s.c.Store.UpdateFMSent(ctx, deviceID, sl.YOWUserID, string(b)); err != nil && !errors.Is(err, yowstore.ErrNotFound) {
				return err
			}
		}
	}
	return nil
}
