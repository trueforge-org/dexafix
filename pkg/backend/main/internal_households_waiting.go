package mainbackend

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// The unassigned weigh-ins of a household (design section 24.9): the owners see those of all its
// scales in one list and assign them, under the rules of the page of one scale.

// waitingPageSize is how many weigh-ins a page of a household's list holds, as that of one scale.
const waitingPageSize = 50

// countWaiting counts the weigh-ins of the household's scales that its owners can still assign. It
// reads the pointers only, never the body service.
func (s *Backend) countWaiting(ctx context.Context, householdID int64) (int, error) {
	devices, err := s.store.ListHouseholdDevices(ctx, householdID)
	if err != nil {
		return 0, err
	}
	since, n := time.Now().Add(-ownerWindow), 0
	for _, d := range devices {
		refs, err := s.store.ListUnattributedRefs(ctx, d.ID)
		if err != nil {
			return 0, err
		}
		for _, ref := range refs {
			// A time before 2000 is one the scale could not vouch for: it stays in the list.
			if ref.MeasuredAt.After(since) || ref.MeasuredAt.Year() < 2000 {
				n++
			}
		}
	}
	return n, nil
}

func (s *Backend) internalHouseholdWaiting(w http.ResponseWriter, r *http.Request, u models.User) {
	h, ok := s.ownerHousehold(w, r, u)
	if !ok {
		return
	}
	ctx := r.Context()
	before := r.URL.Query().Get("before")
	if _, err := store.ParseCursor(before); before != "" && err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid page")
		return
	}
	// A household holds at most store.MaxHouseholdDevices devices, which bounds the work.
	devices, err := s.store.ListHouseholdDevices(ctx, h.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	view := apiclient.HouseholdWaiting{Weighins: []apiclient.DeviceWeighIn{}}
	since := time.Now().Add(-ownerWindow)
	more := false
	for _, d := range devices {
		// Ids are unique over all devices, so one cursor fits each of them.
		items, next, err := s.waitingOf(ctx, d.ID, since, bodyapi.Page{Before: before, Limit: waitingPageSize}, waitingPageSize)
		if err != nil {
			log.Warn().Err(err).Int64("device", d.ID).Msg("could not read the unassigned weigh-ins of a device")
			view.Unread = append(view.Unread, d.Label)
			continue
		}
		more = more || next != ""
		for _, it := range items {
			x := deviceWeighIn(d.ID, it)
			x.Label, x.Reason = d.Label, it.Group.Reason
			view.Weighins = append(view.Weighins, x)
		}
	}
	slices.SortFunc(view.Weighins, func(a, b apiclient.DeviceWeighIn) int {
		return cmp.Or(b.MeasuredAt.Compare(a.MeasuredAt), cmp.Compare(b.ID, a.ID))
	})
	if len(view.Weighins) > waitingPageSize {
		view.Weighins, more = view.Weighins[:waitingPageSize], true
	}
	if more {
		last := view.Weighins[len(view.Weighins)-1]
		view.Next = store.Cursor{MeasuredAt: last.MeasuredAt, ID: last.ID}.String()
	}
	internalJSON(w, http.StatusOK, view)
}

// householdScale loads the scale of the path for an owner of the household of the path: the device
// must be bound to that household.
func (s *Backend) householdScale(w http.ResponseWriter, r *http.Request, u models.User) (models.SharedDevice, bool) {
	var d models.SharedDevice
	h, ok := s.ownerHousehold(w, r, u)
	if !ok {
		return d, false
	}
	id, ok := pathID(w, r, "device")
	if !ok {
		return d, false
	}
	d, err := s.store.GetSharedDevice(r.Context(), id)
	if err == nil && (d.HouseholdID != h.ID || isSleepMat(d)) {
		err = store.ErrNotFound
	}
	if err != nil {
		internalError(w, err)
		return d, false
	}
	return d, true
}

// internalHouseholdAssign is internalDeviceAssign from the household's page.
func (s *Backend) internalHouseholdAssign(w http.ResponseWriter, r *http.Request, u models.User) {
	if d, ok := s.householdScale(w, r, u); ok {
		s.assignWeighIn(w, r, u, d)
	}
}

// internalHouseholdDiscard is internalDeviceDiscard from the household's page.
func (s *Backend) internalHouseholdDiscard(w http.ResponseWriter, r *http.Request, u models.User) {
	if d, ok := s.householdScale(w, r, u); ok {
		s.discardWeighIn(w, r, d)
	}
}
