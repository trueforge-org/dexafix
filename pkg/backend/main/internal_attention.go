package mainbackend

import (
	"net/http"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// internalAttention counts what waits for the person, for the badge on every page. It counts what the
// Households, Scales and Friends pages
// show, from the main store only: the body service is not asked.
func (s *Backend) internalAttention(w http.ResponseWriter, r *http.Request, u models.User) {
	ctx := r.Context()
	var out apiclient.Attention
	memberships, err := s.store.ListUserHouseholdMemberships(ctx, u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	for _, m := range memberships {
		if m.State == models.HouseholdMemberPending {
			out.Invites++
		}
	}
	scales, err := s.scalesOf(ctx, memberships)
	if err != nil {
		internalError(w, err)
		return
	}
	refs, err := s.claimableWeighIns(ctx, u.ID, scales)
	if err != nil {
		internalError(w, err)
		return
	}
	out.WeighIns = len(refs)
	notices, err := s.store.ListDeviceNotices(ctx, u.ID, false, maxShownNotices)
	if err != nil {
		internalError(w, err)
		return
	}
	for _, n := range notices {
		// An invitation's notice is not counted: the invitation itself already is.
		if n.ReadAt == nil && n.Kind != auditHouseholdInvite {
			out.Notices++
		}
	}
	shares, err := s.receivedShares(ctx, u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	for _, sh := range shares {
		if sh.State == models.SharePending {
			out.Shares++
		}
	}
	internalJSON(w, http.StatusOK, out)
}
