package bodybackend

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// Readings taken on a shared device: listing them for its owner, moving one to another user, and the
// weigh-ins that nobody owns yet. The service knows nothing about who owns a device or who may move
// what: the main backend decided that, and signs a token for one device (bodyapi.ScopeDeviceMove and
// ScopeDeviceUnattributed). This file only checks that the token is for the device in the path.

const (
	// devicePage is the page size of the listings of a device.
	devicePage = 50
	// maxGroupMeasurements is the most measurements one weigh-in group carries.
	maxGroupMeasurements = 32
	maxPurgeDays         = 3650
)

// deviceGuard lets a call about one device through: the secret, a token of this scope for exactly the
// device in the path (the segment "{device}"), and a subject that is 0 (userSubject false) or a user
// (true). A call with a target also needs a second token of the move scope for the same device and
// another user, in bodyapi.HeaderTargetToken. Every failure answers like guard.
func (s *Service) deviceGuard(scope bodyapi.Scope, userSubject, withTarget bool, h func(http.ResponseWriter, *http.Request, bodyapi.Claims, bodyapi.Claims)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.secretOK(r.Header.Get(bodyapi.HeaderSecret)) {
			fail(w, bodyapi.CodeUnauthorized, "unauthorized")
			return
		}
		device := r.PathValue("device")
		c, err := s.verify.Verify(r.Header.Get(bodyapi.HeaderToken), s.now())
		if err != nil {
			fail(w, bodyapi.CodeUnauthorized, "unauthorized")
			return
		}
		if len(device) > bodyapi.MaxDeviceRef || !c.AllowsDevice(scope, device) || (c.Subject > 0) != userSubject || c.Subject < 0 {
			fail(w, bodyapi.CodeForbidden, "forbidden")
			return
		}
		var target bodyapi.Claims
		if withTarget {
			if target, err = s.verify.Verify(r.Header.Get(bodyapi.HeaderTargetToken), s.now()); err != nil {
				fail(w, bodyapi.CodeUnauthorized, "unauthorized")
				return
			}
			if !target.AllowsDevice(bodyapi.ScopeDeviceMove, device) || target.Subject <= 0 || target.Subject == c.Subject {
				fail(w, bodyapi.CodeForbidden, "forbidden")
				return
			}
		}
		h(w, r, c, target)
	}
}

// devicePageFilter is listFilter with the page size of the device listings.
func devicePageFilter(w http.ResponseWriter, r *http.Request) (store.ListFilter, bool) {
	f, ok := listFilter(w, r)
	if !ok {
		return f, false
	}
	if f.Limit <= 0 || f.Limit > devicePage {
		f.Limit = devicePage
	}
	return f, true
}

// listDeviceReadings lists the readings taken on the device, of every user, without their raw groups.
func (s *Service) listDeviceReadings(w http.ResponseWriter, r *http.Request, _, _ bodyapi.Claims) {
	f, ok := devicePageFilter(w, r)
	if !ok {
		return
	}
	rs, next, err := s.store.ListDeviceReadings(r.Context(), r.PathValue("device"), f)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": orEmpty(rs), "next": nextString(next)})
}

// moveDeviceReading moves a reading of the token's subject to the target's, both bound to the device.
func (s *Service) moveDeviceReading(w http.ResponseWriter, r *http.Request, c, target bodyapi.Claims) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	var req bodyapi.DeviceMoveRequest
	if !decode(w, r, maxSmallBody, &req) {
		return
	}
	if req.DeviceID == "" || len(req.DeviceID) > maxDeviceText {
		fail(w, bodyapi.CodeInvalid, "invalid request: device_id is required")
		return
	}
	newID, err := s.store.MoveScaleReading(r.Context(), r.PathValue("device"), req.DeviceID, c.Subject, target.Subject, id)
	if err != nil {
		storeError(w, err)
		return
	}
	s.est.drop(c.Subject)
	s.est.drop(target.Subject)
	writeJSON(w, http.StatusOK, map[string]int64{"id": newID})
}

// validGroup checks a group of a device the way an import is checked. A group with an untrusted time
// is stored whatever its time is (the device would resend it forever); then only the rest is checked.
func validGroup(g *models.UnattributedGroup, at time.Time, untrusted bool) error {
	if g.Reading == nil && len(g.Measurements) == 0 && len(g.Series) == 0 {
		return errors.New("a group needs a reading, a measurement or a series")
	}
	if len(g.Measurements) > maxGroupMeasurements {
		return fmt.Errorf("a group holds at most %d measurements", maxGroupMeasurements)
	}
	if len(g.Series) > models.MaxSeriesChannels {
		return fmt.Errorf("a group holds at most %d series", models.MaxSeriesChannels)
	}
	timeOf := func(t time.Time) time.Time {
		if untrusted {
			return time.Now()
		}
		return t
	}
	if g.Reading != nil {
		r := *g.Reading
		r.MeasuredAt = timeOf(r.MeasuredAt)
		if err := validScaleReading(&r); err != nil {
			return err
		}
		if r.ExternalID == nil || *r.ExternalID == "" || r.Source == "" {
			return errors.New("a reading needs a source and an external id")
		}
	}
	for i := range g.Measurements {
		m := g.Measurements[i]
		m.MeasuredAt = timeOf(m.MeasuredAt)
		if m.Source == "" || m.ExternalID == "" {
			return errors.New("a measurement needs a source and an external id")
		}
		if err := validMeasurement(&m); err != nil {
			return err
		}
		g.Measurements[i].Kind = models.MeasurementKind(m.Values)
	}
	for i := range g.Series {
		x := g.Series[i]
		x.MeasuredAt = timeOf(x.MeasuredAt)
		if x.Source == "" {
			return errors.New("a series needs a source and an external id")
		}
		if err := validSeries(&x, x.Source); err != nil {
			return err
		}
		if x.Kind != models.SeriesECG {
			return errors.New("a group may only hold ECG series")
		}
	}
	return nil
}

func (s *Service) addUnattributed(w http.ResponseWriter, r *http.Request, _, _ bodyapi.Claims) {
	var in bodyapi.UnattributedInput
	if !decode(w, r, maxSmallBody, &in) {
		return
	}
	if in.MeasuredAt.IsZero() {
		fail(w, bodyapi.CodeInvalid, "measured_at is required")
		return
	}
	if err := validGroup(&in.Group, in.MeasuredAt, in.UntrustedTime); err != nil {
		fail(w, bodyapi.CodeInvalid, err.Error())
		return
	}
	id, err := s.store.InsertUnattributed(r.Context(), r.PathValue("device"), in.Group, in.MeasuredAt, in.UntrustedTime)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (s *Service) listUnattributed(w http.ResponseWriter, r *http.Request, _, _ bodyapi.Claims) {
	f, ok := devicePageFilter(w, r)
	if !ok {
		return
	}
	items, next, err := s.store.ListUnattributed(r.Context(), r.PathValue("device"), f)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": orEmpty(items), "next": nextString(next)})
}

func (s *Service) getUnattributed(w http.ResponseWriter, r *http.Request, _, _ bodyapi.Claims) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	u, err := s.store.GetUnattributed(r.Context(), r.PathValue("device"), id)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Service) deleteUnattributed(w http.ResponseWriter, r *http.Request, _, _ bodyapi.Claims) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteUnattributed(r.Context(), r.PathValue("device"), id); err != nil {
		storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// claimUnattributed moves a group into the readings of the user of the target token. The group is
// checked again as an import would be (a group with an untrusted time that is out of range cannot be
// claimed), and the claim does not go through plan(): a day that already has a reading does not stop it.
func (s *Service) claimUnattributed(w http.ResponseWriter, r *http.Request, _, target bodyapi.Claims) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	var req bodyapi.DeviceMoveRequest
	if !decode(w, r, maxSmallBody, &req) {
		return
	}
	if req.DeviceID == "" || len(req.DeviceID) > maxDeviceText {
		fail(w, bodyapi.CodeInvalid, "invalid request: device_id is required")
		return
	}
	device := r.PathValue("device")
	u, err := s.store.GetUnattributed(r.Context(), device, id)
	if err != nil {
		storeError(w, err)
		return
	}
	if err := validGroup(&u.Group, u.MeasuredAt, false); err != nil {
		fail(w, bodyapi.CodeInvalid, err.Error())
		return
	}
	athlete := target.Params != nil && target.Params.AthleteDefault
	newID, err := s.store.ClaimUnattributed(r.Context(), device, id, req.DeviceID, target.Subject, athlete)
	if err != nil {
		storeError(w, err)
		return
	}
	s.est.drop(target.Subject)
	writeJSON(w, http.StatusOK, map[string]int64{"id": newID})
}

// unassignDeviceReading takes a reading of the token's subject back into the unassigned list of the
// device.
func (s *Service) unassignDeviceReading(w http.ResponseWriter, r *http.Request, c, _ bodyapi.Claims) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	var req bodyapi.DeviceMoveRequest
	if !decode(w, r, maxSmallBody, &req) {
		return
	}
	if req.DeviceID == "" || len(req.DeviceID) > maxDeviceText {
		fail(w, bodyapi.CodeInvalid, "invalid request: device_id is required")
		return
	}
	newID, at, err := s.store.UnassignScaleReading(r.Context(), r.PathValue("device"), req.DeviceID, c.Subject, id)
	if err != nil {
		storeError(w, err)
		return
	}
	s.est.drop(c.Subject)
	writeJSON(w, http.StatusOK, bodyapi.UnassignResult{ID: newID, MeasuredAt: at})
}

// purgeUnattributed deletes the groups older than the number of days in the request (admin, subject 0).
func (s *Service) purgeUnattributed(w http.ResponseWriter, r *http.Request, _ bodyapi.Claims) {
	var req bodyapi.PurgeRequest
	if !decode(w, r, maxSmallBody, &req) {
		return
	}
	if req.Days < 1 || req.Days > maxPurgeDays {
		fail(w, bodyapi.CodeInvalid, "invalid request: days must be between 1 and 3650")
		return
	}
	n, err := s.store.PurgeUnattributed(r.Context(), s.now().AddDate(0, 0, -req.Days))
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"deleted": n})
}
