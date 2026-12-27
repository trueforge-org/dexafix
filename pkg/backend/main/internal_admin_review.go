package mainbackend

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/reviewdata"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// A review user is an account filled with made-up health data, for the reviewers of an app store. Its
// password is given to them, so it is never an administrator, and it must never hold a person's real
// data when it is made. Removing the made-up data removes only that (the body service decides by the
// source models.SourceReview and the scan facility), so whatever else arrives later stays.

func (s *Backend) internalAdminReviewRoutes(mux *http.ServeMux) {
	p := apiclient.Prefix + "/admin/users/{id}/review"
	mux.HandleFunc("POST "+p, s.internalAdmin(s.internalAdminMakeReview))
	mux.HandleFunc("POST "+p+"/refresh", s.internalAdmin(s.internalAdminRefreshReview))
	mux.HandleFunc("POST "+p+"/stop", s.internalAdmin(s.internalAdminStopReview))
}

func (s *Backend) internalAdminMakeReview(w http.ResponseWriter, r *http.Request, _ models.User) {
	s.reviewMu.Lock()
	defer s.reviewMu.Unlock()
	t, ok := s.internalTarget(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	switch {
	case t.IsAdmin():
		adminMsg(w, "An administrator cannot be a review user: the password of a review user is given to Apple.")
		return
	case t.ReviewUser:
		adminMsg(w, t.Username+" is a review user already. Use Refresh review data.")
		return
	}
	has, err := s.hasBodyData(ctx, t)
	if err != nil {
		internalError(w, err)
		return
	}
	if has {
		adminMsg(w, t.Username+" has data of their own. Only an account without scale readings, scans and measurements can become a review user.")
		return
	}
	waiting, err := s.store.ListUnattributedRefsForUser(ctx, t.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	if len(waiting) > 0 {
		adminMsg(w, "Weigh-ins of a shared scale are waiting that may be of "+t.Username+". They cannot become a review user.")
		return
	}
	// The password goes to strangers: nothing of other people, and no login at a provider, may be
	// behind it.
	memberships, err := s.store.ListUserHouseholdMemberships(ctx, t.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	if slices.ContainsFunc(memberships, func(m models.HouseholdMember) bool { return m.State != models.HouseholdMemberDeclined }) {
		adminMsg(w, t.Username+" is in a household, or invited to one. They cannot become a review user.")
		return
	}
	for _, p := range s.providers {
		switch _, err := s.store.GetIntegration(ctx, t.ID, p.Name); {
		case err == nil:
			adminMsg(w, t.Username+" has connected an account at "+p.Name+". Disconnect it first.")
			return
		case !errors.Is(err, store.ErrNotFound):
			internalError(w, err)
			return
		}
	}
	// The mark first: a write that fails halfway is then repaired by a refresh.
	switch err := s.store.SetUserReview(ctx, t.ID, true); {
	case errors.Is(err, store.ErrInvalid): // made an administrator just now
		adminMsg(w, "An administrator cannot be a review user.")
		return
	case err != nil:
		internalError(w, err)
		return
	}
	s.audit(r, t.ID, auditReviewStarted, "made-up data; exempt from two-step verification for everyone while it has a password")
	if err := s.writeReviewData(ctx, t); err != nil {
		log.Error().Err(err).Int64("user", t.ID).Msg("could not write the data of a review user")
		adminMsg(w, t.Username+" is a review user now, but not all of the data could be written. Press Refresh review data.")
		return
	}
	adminMsg(w, t.Username+" is a review user now, with made-up data. Set a password for it here if it has none.")
}

// reviewTarget is the review user of the path, once the administrator typed their user name.
func (s *Backend) reviewTarget(w http.ResponseWriter, r *http.Request) (models.User, bool) {
	t, ok := s.internalTarget(w, r)
	if !ok {
		return t, false
	}
	var in struct{ Username string }
	if !internalDecode(w, r, &in) {
		return t, false
	}
	switch {
	case !t.ReviewUser:
		adminMsg(w, t.Username+" is not a review user.")
		return t, false
	case !strings.EqualFold(strings.TrimSpace(in.Username), t.Username):
		adminMsg(w, "Type the user name "+t.Username+" to confirm.")
		return t, false
	}
	return t, true
}

func (s *Backend) internalAdminRefreshReview(w http.ResponseWriter, r *http.Request, _ models.User) {
	s.reviewMu.Lock()
	defer s.reviewMu.Unlock()
	t, ok := s.reviewTarget(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if err := s.body.DeleteReviewData(ctx, t.ID); err != nil {
		internalError(w, err)
		return
	}
	if err := s.writeReviewData(ctx, t); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, t.ID, auditReviewRefreshed, "")
	adminMsg(w, "The review data of "+t.Username+" now runs up to today.")
}

func (s *Backend) internalAdminStopReview(w http.ResponseWriter, r *http.Request, _ models.User) {
	s.reviewMu.Lock()
	defer s.reviewMu.Unlock()
	t, ok := s.reviewTarget(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	// The data first: while the mark is there, stopping can be tried again.
	if err := s.body.DeleteReviewData(ctx, t.ID); err != nil {
		internalError(w, err)
		return
	}
	if err := s.store.SetUserReview(ctx, t.ID, false); err != nil {
		internalError(w, err)
		return
	}
	// Another api process may have written between the two: it looks at the mark after writing, and
	// what it wrote before the mark went is removed here.
	if err := s.body.DeleteReviewData(ctx, t.ID); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, t.ID, auditReviewStopped, "")
	adminMsg(w, t.Username+" is no longer a review user, and the made-up data is removed. Apple knows the password: set a new one or delete the account.")
}

// hasBodyData says whether the user has any scan, scale reading, measurement or series.
func (s *Backend) hasBodyData(ctx context.Context, u models.User) (bool, error) {
	one := bodyapi.Page{Limit: 1}
	scans, _, err := s.body.Scans(ctx, u, one)
	if err != nil || len(scans) > 0 {
		return len(scans) > 0, err
	}
	readings, _, err := s.body.Readings(ctx, u, one)
	if err != nil || len(readings) > 0 {
		return len(readings) > 0, err
	}
	measurements, next, err := s.body.Measurements(ctx, u, one)
	if err != nil || len(measurements) > 0 || next != "" {
		return err == nil, err
	}
	for _, kind := range []string{models.SeriesECG, models.SeriesHRIntraday} {
		series, _, err := s.body.Series(ctx, u, bodyapi.Page{Limit: 1, Kind: kind})
		if err != nil || len(series) > 0 {
			return len(series) > 0, err
		}
	}
	return false, nil
}

// writeReviewData fills in the height, birth date and sex where they are empty and writes the made-up
// readings, measurements and scans, up to today in the user's time zone. The caller removed what an
// earlier call wrote.
func (s *Backend) writeReviewData(ctx context.Context, u models.User) error {
	d := reviewdata.Generate(time.Now(), u.Location())
	if u.HeightCm == nil {
		height := reviewdata.HeightCm
		if err := s.store.UpdateUserProfile(ctx, u.ID, u.Username, u.FirstName, u.LastName, u.Email, &height); err != nil {
			return err
		}
		u.HeightCm = &height
	}
	if u.BirthDate == nil {
		birth := reviewdata.BirthDate()
		if err := s.store.UpdateUserBirthDate(ctx, u.ID, &birth); err != nil {
			return err
		}
	}
	if u.Sex == "" {
		if err := s.store.UpdateUserSex(ctx, u.ID, reviewdata.Sex); err != nil {
			return err
		}
	}
	if _, err := s.body.Reconcile(ctx, u, bodyapi.ReconcileRequest{Source: models.SourceReview, Fetched: d.Readings, Measurements: d.Measurements}); err != nil {
		return err
	}
	for i := range d.Scans {
		if err := s.body.CreateScan(ctx, u, &d.Scans[i]); err != nil {
			return err
		}
	}
	// Stopped meanwhile by another api process: leave nothing behind.
	switch now, err := s.store.GetUser(ctx, u.ID); {
	case err != nil:
		return err
	case !now.ReviewUser:
		return s.body.DeleteReviewData(ctx, u.ID)
	}
	return nil
}
