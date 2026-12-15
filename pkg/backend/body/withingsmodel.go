package bodybackend

import (
	"net/http"
	"time"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// The Withings model: how Withings turns what the scale measures into body composition, fitted on
// the Withings readings of the users the main backend names (pkg/estimate/withingsmodel.go). It is
// about the scale's own numbers only; DEXA scans play no part in it.

const (
	// withingsSource is the source name the Withings worker stores its measurements under.
	withingsSource = "withings"
	// withingsPage is how many measurements are read at a time.
	withingsPage = 2000
	// maxModelUsers is the most users one call may name.
	maxModelUsers = 100000
)

func (s *Service) withingsModelHandler(w http.ResponseWriter, r *http.Request, _ bodyapi.Claims) {
	var req bodyapi.WithingsModelRequest
	if !decode(w, r, maxBulkBody, &req) {
		return
	}
	if req.MinUsers < 1 || len(req.Users) > maxModelUsers {
		fail(w, bodyapi.CodeInvalid, "invalid request")
		return
	}
	release, ok := acquire(w, r, s.estimateSlots)
	if !ok {
		return
	}
	defer release()

	var all []estimate.WithingsPoint
	out := bodyapi.WithingsModelResult{Own: []bodyapi.WithingsModelOwn{}}
	for _, u := range req.Users {
		pts, err := s.withingsPoints(r, u)
		if err != nil {
			storeError(w, err)
			return
		}
		all = append(all, pts...)
		if u.OwnRows {
			out.Own = append(out.Own, bodyapi.WithingsModelOwn{User: u.ID, Model: estimate.FitWithingsModel(pts, 1)})
		}
	}
	out.Aggregate = estimate.FitWithingsModel(all, req.MinUsers)
	writeJSON(w, http.StatusOK, out)
}

// withingsPoints reads the user's readings that a Withings device took and that have a weight and a
// water value, and gives each its age on the day it was taken. Manual entries are left out: nothing
// calculated them.
func (s *Service) withingsPoints(r *http.Request, u bodyapi.WithingsModelUser) ([]estimate.WithingsPoint, error) {
	var height float64
	if u.HeightCm != nil {
		height = *u.HeightCm / 100
	}
	var sex float64
	switch u.Sex {
	case models.SexMale:
		sex = 1
	case models.SexFemale:
		sex = 2
	}
	var pts []estimate.WithingsPoint
	f := store.ListFilter{Limit: withingsPage}
	for {
		ms, next, err := s.store.ListMeasurementsPage(r.Context(), u.ID, models.KindScale, f)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			if m.Source != withingsSource || m.Method != models.MethodDevice || m.Values["weight_kg"] <= 0 || m.Values["hydration_kg"] <= 0 {
				continue
			}
			pts = append(pts, estimate.WithingsPointFromValues(u.ID, m.MeasuredAt, m.Values, height, ageOn(u.BirthDate, m.MeasuredAt), sex))
		}
		if next == nil {
			return pts, nil
		}
		f.After = next
	}
}

// ageOn is the age in years on a day, with the part of the year; 0 when the birth date is unknown or
// lies after the day.
func ageOn(birth *time.Time, day time.Time) float64 {
	if birth == nil || !day.After(*birth) {
		return 0
	}
	return day.Sub(*birth).Hours() / 24 / 365.2425
}
