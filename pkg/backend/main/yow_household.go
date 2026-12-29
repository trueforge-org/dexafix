package mainbackend

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
	scalebackend "github.com/trueforge-org/dexafix/pkg/withings/backend"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	matbackend "github.com/trueforge-org/dexafix/pkg/withings/wsm02/backend"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// The YOW side of households (design section 24): who may enrol which scale, what the owners of a
// household and the administrator both do with one, and binding an unbound scale.

// yowEnroller is who enrols a scale. HouseholdID is the household of their bridge, 0 for an
// administrator who names none.
type yowEnroller struct {
	UserID, HouseholdID int64
	Admin               bool
	IP                  string
}

const (
	yowRegisteredMsg  bridgebackend.Refusal = "This scale is already registered on this server. Ask its owner or an administrator to remove it first."
	yowNotOwnerMsg    bridgebackend.Refusal = "Only an owner of the household can add a scale."
	yowTooManyTries   bridgebackend.Refusal = "You tried to add too many scales today. Try again tomorrow."
	yowTooManyNew     bridgebackend.Refusal = "You added too many new scales today. Try again tomorrow."
	yowNoRoomForScale bridgebackend.Refusal = "The household has no room for another scale."

	// The limits of someone who is not an administrator (design sections 24.5 and 24.6).
	maxEnrolAttemptsPerDay        = 20
	maxNewScalesPerDay            = 5
	maxCapturesPerHouseholdPerDay = 3
	maxCapturesPerDay             = 20

	yowCaptureLimitText = "too many captures were asked for; try again later"
)

// reserve records an action only while the caps leave room, and returns the id of the record.
func (s *Backend) reserve(ctx context.Context, by yowEnroller, action, detail string, cp store.AuditCap) (int64, bool, error) {
	e := models.AuditEvent{ActorID: &by.UserID, Action: action, Detail: detail, IP: by.IP}
	ok, err := s.store.AddAuditEventCapped(ctx, &e, cp)
	return e.ID, ok, err
}

func (s *Backend) unreserve(ctx context.Context, id int64) {
	if err := s.store.DeleteAuditEvent(context.WithoutCancel(ctx), id); err != nil {
		log.Warn().Err(err).Msg("could not take back the record of something that did not happen")
	}
}

// yowMayEnrol checks someone who is not an administrator: an owner of the household now, within
// today's attempts.
func (s *Backend) yowMayEnrol(ctx context.Context, by yowEnroller) error {
	m, err := s.activeMembership(ctx, by.HouseholdID, by.UserID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !m.Owner) {
		return yowNotOwnerMsg
	}
	if err != nil {
		return err
	}
	_, ok, err := s.reserve(ctx, by, auditYowAttempt, "", store.AuditCap{Since: time.Now().Add(-deviceDay), Max: maxEnrolAttemptsPerDay})
	if err == nil && !ok {
		return yowTooManyTries
	}
	return err
}

// yowWarnElsewhere tells the owners of a scale that somebody tried to enrol it for another
// household, at most once a day.
func (s *Backend) yowWarnElsewhere(ctx context.Context, by yowEnroller, dev models.SharedDevice) {
	_, first, err := s.reserve(ctx, by, auditYowElsewhere, deviceDetail(dev.ID), store.AuditCap{Since: time.Now().Add(-deviceDay), Max: 1, SameDetail: true, AnyActor: true})
	var members map[int64]models.HouseholdMember
	if err == nil && first {
		members, err = s.activeHouseholdMembers(ctx, dev.HouseholdID)
	}
	if err != nil {
		log.Warn().Err(err).Int64("device", dev.ID).Msg("could not tell the owners about an enrolment elsewhere")
	}
	for id, m := range members {
		if m.Owner {
			s.notify(ctx, id, dev.ID, auditYowElsewhere, "Someone tried to set up "+deviceName(dev)+" for another household. Nothing was changed.")
		}
	}
}

// yowEnrol adds the scale of a checked record, or updates the one with its MAC; known says which.
// An empty label or zone keeps what a known scale has. A record proves nothing about who owns the
// scale, so one of another household is left alone. A refusal is a bridgebackend.Refusal.
func (s *Backend) yowEnrol(ctx context.Context, by yowEnroller, rec yowprofile.Record, label, zone string) (id int64, known bool, err error) {
	if !by.Admin {
		if err := s.yowMayEnrol(ctx, by); err != nil {
			return 0, false, err
		}
	}
	switch old, err := s.yow.stores.ScaleByMAC(ctx, rec.MAC); {
	case err == nil:
		id, known = old.DeviceID, true
	case !errors.Is(err, yowstore.ErrNotFound):
		return 0, false, err
	}
	var reserved int64
	household, name := by.HouseholdID, ""
	if known {
		dev, err := s.store.GetSharedDevice(ctx, id)
		if err != nil {
			return 0, false, err
		}
		if by.HouseholdID != 0 && dev.HouseholdID != 0 && dev.HouseholdID != by.HouseholdID {
			s.yowWarnElsewhere(ctx, by, dev)
			return 0, false, yowRegisteredMsg
		}
		if !by.Admin && dev.HouseholdID == 0 {
			return 0, false, yowRegisteredMsg
		}
		household, name = dev.HouseholdID, deviceName(dev)
		if label == "" {
			label = dev.Label
		}
		if zone == "" {
			zone = dev.TimeZone
		}
		if err := s.store.UpdateSharedDevice(ctx, id, label, zone, dev.Enabled); err != nil {
			return 0, false, err
		}
	} else {
		if !by.Admin {
			var ok bool
			reserved, ok, err = s.reserve(ctx, by, auditYowNewScale, "", store.AuditCap{Since: time.Now().Add(-deviceDay), Max: maxNewScalesPerDay})
			if err != nil {
				return 0, false, err
			}
			if !ok {
				return 0, false, yowTooManyNew
			}
		}
		if label == "" {
			label = rec.Model.Label
		}
		dev, err := s.store.CreateSharedDevice(ctx, models.SharedDevice{Kind: yowDeviceKind, Label: label, TimeZone: zone, Enabled: true, HouseholdID: by.HouseholdID})
		if err != nil {
			s.unreserve(ctx, reserved)
			switch {
			case errors.Is(err, store.ErrHouseholdDevicesFull):
				return 0, false, yowNoRoomForScale
			case errors.Is(err, store.ErrNotFound): // the household was deleted meanwhile
				return 0, false, yowNotOwnerMsg
			}
			return 0, false, err
		}
		id, name = dev.ID, deviceName(dev)
	}
	err = s.yow.stores.UpsertScale(ctx, yowstore.Scale{
		DeviceID: id, MAC: rec.MAC, Model: rec.Model.Name, Secret: rec.Secret, HardwareVersion: rec.HardwareVersion,
		BootloaderVersion: rec.BootloaderVersion, FirmwareVersion: rec.FirmwareVersion, OwnerHost: rec.OwnerHost, OwnerTransport: rec.OwnerTransport,
	})
	if err != nil {
		if !known {
			_ = s.store.DeleteSharedDevice(context.WithoutCancel(ctx), id) // do not leave a device without a scale
			s.unreserve(ctx, reserved)
		}
		if errors.Is(err, yowstore.ErrDeviceMismatch) { // somebody else enrolled it a moment ago
			err = yowRegisteredMsg
		}
		return 0, false, err
	}
	// A new secret ends the sessions the old one opened.
	if err := s.yow.stores.DeleteDeviceSessions(ctx, id); err != nil {
		return 0, false, err
	}
	s.yow.svc.InvalidateRoster(id)
	s.yowTellCoOwners(ctx, household, by.UserID, auditYowEnroll, func(who, h string) string {
		if known {
			return who + " set up " + name + " of " + h + " again."
		}
		return who + " added " + name + " to " + h + "."
	})
	if !known {
		if err := s.yowFillSlots(ctx, id, by.HouseholdID); err != nil {
			log.Warn().Err(err).Int64("device", id).Msg("could not give the household places on a new scale")
		}
	}
	if model, _ := devicemodel.Lookup(rec.Model.Name); scalebackend.NeedsCapture(model) { // a parsed record has a known model
		if err := s.yowEnrolCapture(ctx, by, id); err != nil {
			return 0, false, err
		}
	}
	return id, known, nil
}

// yowEnrolCapture queues the capture of an enrolled scale, within the limits for someone who is not
// an administrator.
func (s *Backend) yowEnrolCapture(ctx context.Context, by yowEnroller, id int64) error {
	origin := models.JobOriginAdmin
	if !by.Admin {
		origin = models.JobOriginUser
		sc, err := s.yow.stores.ScaleByDevice(ctx, id)
		if err != nil {
			return err
		}
		if sc.CaptureState != capturePending {
			ok, err := s.yowAllowCapture(ctx, by, id, by.HouseholdID)
			if err != nil {
				return err
			}
			if !ok {
				return s.yow.stores.SetCaptureState(ctx, id, captureFailed, yowCaptureLimitText)
			}
		}
	}
	_, err := s.yowQueueCapture(ctx, id, origin)
	return err
}

// yowAllowCapture counts a capture against the limits of the scale, the household and the server.
func (s *Backend) yowAllowCapture(ctx context.Context, by yowEnroller, deviceID, householdID int64) (bool, error) {
	now := time.Now()
	house := "household=" + strconv.FormatInt(householdID, 10) + " "
	_, ok, err := s.reserve(ctx, by, auditYowCaptureAsk, house+deviceDetail(deviceID), store.AuditCap{
		Since: now.Add(-captureEvery), Max: 1, SameDetail: true, AnyActor: true,
		Also: []store.AuditCap{
			{Since: now.Add(-deviceDay), Max: maxCapturesPerHouseholdPerDay, DetailPrefix: house, AnyActor: true},
			{Since: now.Add(-deviceDay), Max: maxCapturesPerDay, AnyActor: true},
		},
	})
	return ok, err
}

// captureAnswer is what a request for a capture says, and whether a new job was queued.
type captureAnswer struct {
	text   string
	queued bool
}

// yowAskCapture queues a capture somebody asked for, when allow leaves room for one.
func (s *Backend) yowAskCapture(r *http.Request, id int64, sc yowstore.Scale, allow func() (bool, error)) (captureAnswer, error) {
	model, _ := devicemodel.Lookup(sc.Model) // enrolment only stores a known model
	if model.LocalRoster {
		return captureAnswer{text: "The " + model.Label + " uses its own list of people: there is nothing to capture."}, nil
	}
	// A scale that is waiting may be asked for again: that makes no second job.
	if sc.CaptureState != capturePending {
		ok, err := allow()
		if err != nil {
			return captureAnswer{}, err
		}
		if !ok {
			return captureAnswer{text: "A capture was asked for a moment ago. Try again in 10 minutes."}, nil
		}
	}
	origin := models.JobOriginAdmin
	if u := currentUser(r); u != nil && !u.IsAdmin() {
		origin = models.JobOriginUser
	}
	queued, err := s.yowQueueCapture(r.Context(), id, origin)
	switch {
	case err != nil:
		return captureAnswer{}, err
	case queued.refused != "":
		return captureAnswer{text: "The capture was not queued: " + queued.refused + "."}, nil
	case !queued.created:
		return captureAnswer{text: "A capture is already waiting for this scale."}, nil
	}
	s.audit(r, 0, auditYowCapture, deviceDetail(id))
	return captureAnswer{text: "The capture is queued.", queued: true}, nil
}

// yowOwnerCapture is yowAskCapture for an owner of the scale's household.
func (s *Backend) yowOwnerCapture(w http.ResponseWriter, r *http.Request, u models.User, d models.SharedDevice) {
	ctx := r.Context()
	sc, err := s.yow.stores.ScaleByDevice(ctx, d.ID)
	if err != nil {
		internalError(w, yowNotFound(err))
		return
	}
	got, err := s.yowAskCapture(r, d.ID, sc, func() (bool, error) {
		if u.IsAdmin() {
			return s.yow.quota.Allow(ctx, "capture:"+strconv.FormatInt(d.ID, 10), 1, 1, captureEvery), nil
		}
		return s.yowAllowCapture(ctx, yowEnroller{UserID: u.ID, IP: clientIP(r)}, d.ID, d.HouseholdID)
	})
	switch {
	case err != nil:
		internalError(w, err)
	case got.queued:
		deviceDone(w, got.text)
	default:
		deviceRefused(w, got.text)
	}
}

// yowSaveScale changes the label, time zone and enabled flag of a scale; refused is a message for
// the person.
func (s *Backend) yowSaveScale(r *http.Request, id int64, in apiclient.YOWScaleForm) (refused string, err error) {
	ctx := r.Context()
	label, zone := strings.TrimSpace(in.Label), strings.TrimSpace(in.TimeZone)
	switch {
	case label == "" || !validScaleLabel(label):
		return "The label is required, with at most 64 characters and no control characters.", nil
	case !validZone(zone):
		return "The time zone must be an IANA name like Europe/Amsterdam.", nil
	}
	if err := s.store.UpdateSharedDevice(ctx, id, label, zone, in.Enabled); err != nil {
		return "", err
	}
	if !in.Enabled { // a scale that is switched off keeps no session
		if mat, err := s.isWSM02(ctx, id); err != nil {
			return "", err
		} else if mat {
			if err := s.deleteWSM02Sessions(ctx, id); err != nil {
				return "", err
			}
		}
		if err := s.yow.stores.DeleteDeviceSessions(ctx, id); err != nil {
			return "", err
		}
	}
	s.yow.svc.InvalidateRoster(id)
	s.audit(r, 0, auditYowScale, deviceDetail(id)+" enabled="+strconv.FormatBool(in.Enabled))
	return "", nil
}

// removeScale removes a scale and its device, and returns the device as it was. The readings stay:
// they are in the body service and belong to the people.
func (s *Backend) removeScale(ctx context.Context, id int64) (models.SharedDevice, error) {
	dev, err := s.store.GetSharedDevice(ctx, id)
	if err != nil {
		return dev, err
	}
	// The weigh-ins nobody claimed go with the scale: nobody could reach them afterwards. The body
	// service first, so that a failure leaves the scale to be removed again.
	if err := s.deleteUnattributed(ctx, id); err != nil {
		return dev, err
	}
	// The YOW rows first (they refer to the device), then the device.
	if s.yow != nil {
		if dev.Kind == matbackend.DeviceKind {
			if err := s.deleteWSM02Sessions(ctx, id); err != nil {
				return dev, err
			}
		}
		if err := s.yow.stores.DeleteScale(ctx, id); err != nil && !errors.Is(err, yowstore.ErrNotFound) {
			return dev, err
		}
		defer s.yow.svc.InvalidateRoster(id)
	}
	return dev, s.store.DeleteSharedDevice(ctx, id)
}

// tellScaleRemoved tells the other members of a removed scale's household.
func (s *Backend) tellScaleRemoved(ctx context.Context, except int64, who string, dev models.SharedDevice) {
	members, err := s.activeHouseholdMembers(ctx, dev.HouseholdID)
	if err != nil {
		log.Warn().Err(err).Int64("household", dev.HouseholdID).Msg("could not tell the members that a scale was removed")
		return
	}
	for id := range members {
		if id != except {
			s.notifyHousehold(ctx, id, dev.HouseholdID, auditYowDeleted, who+" removed "+deviceName(dev)+".")
		}
	}
}

// yowScaleState adds what an owner sees of a scale: its capture and how many places are taken (never
// by whom: the scale may still hold the people of a previous owner).
func (s *Backend) yowScaleState(ctx context.Context, x *apiclient.HouseholdScale) error {
	sc, err := s.yow.stores.ScaleByDevice(ctx, x.DeviceID)
	if errors.Is(err, yowstore.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	slots, err := s.yow.stores.ListSlots(ctx, x.DeviceID)
	if err != nil {
		return err
	}
	model, _ := devicemodel.Lookup(sc.Model) // enrolment only stores a known model
	x.CanCapture, x.CaptureState, x.CaptureError = !model.LocalRoster, sc.CaptureState, sc.CaptureError
	x.PlacesTaken = len(slots) + len(scalebackend.KeptIDs(model, sc.Captured, slotNumbers(slots)))
	return nil
}

// yowHousehold is the name and the members of the household of a scale, none for household 0.
func (s *Backend) yowHousehold(ctx context.Context, id int64) (string, []models.HouseholdMember, error) {
	if id == 0 {
		return "", nil, nil
	}
	h, err := s.store.GetHousehold(ctx, id)
	if err != nil {
		return "", nil, err
	}
	members, err := s.store.ListHouseholdMembers(ctx, id)
	return h.Name, members, err
}

// yowFillSlots gives every active member of the household a place on the scale and takes away the
// places of everyone else. It may be repeated.
func (s *Backend) yowFillSlots(ctx context.Context, deviceID, householdID int64) error {
	return s.withMemberSlotsOnly(ctx, deviceID, householdID, func() error {
		members, err := s.activeHouseholdMembers(ctx, householdID)
		if err != nil {
			return err
		}
		for id := range members {
			u, err := s.store.GetUser(ctx, id)
			if err != nil {
				return err
			}
			if err := s.devices.AddMember(ctx, deviceID, u); err != nil {
				return err
			}
		}
		return nil
	})
}

// yowAdminBind puts an unbound scale in a household. A scale of a household never moves to another.
func (s *Backend) yowAdminBind(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, _, ok := s.yowTarget(w, r)
	if !ok {
		return
	}
	var in apiclient.YOWBindForm
	if !internalDecode(w, r, &in) {
		return
	}
	const (
		elsewhere = "This scale is in a household already. Remove it and add it again to move it."
		full      = string(yowNoRoomForScale)
	)
	ctx := r.Context()
	dev, err := s.store.GetSharedDevice(ctx, id)
	if err != nil {
		internalError(w, err)
		return
	}
	if dev.HouseholdID != 0 && dev.HouseholdID != in.HouseholdID {
		adminMsg(w, elsewhere)
		return
	}
	h, err := s.store.GetHousehold(ctx, in.HouseholdID)
	if err != nil {
		internalError(w, err)
		return
	}
	if dev.HouseholdID == 0 {
		// What waits for an owner was weighed before the household had the scale: it is not theirs.
		err := s.deleteUnattributed(ctx, id)
		if err == nil {
			err = s.store.TrimUnattributedRefs(ctx, id, 0)
		}
		if err != nil {
			internalError(w, err)
			return
		}
		switch err := s.store.BindSharedDevice(ctx, id, h.ID); {
		case errors.Is(err, store.ErrHouseholdDevicesFull):
			adminMsg(w, full)
			return
		case errors.Is(err, store.ErrExists):
			adminMsg(w, elsewhere)
			return
		case err != nil:
			internalError(w, err)
			return
		}
		s.audit(r, 0, auditYowBound, deviceDetail(id)+" "+householdDetail(h.ID))
	}
	// Binding the same household again repairs the places after a failure.
	members, err := s.activeHouseholdMembers(ctx, h.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	if err := s.yowFillSlots(ctx, id, h.ID); err != nil {
		internalError(w, err)
		return
	}
	s.yow.svc.InvalidateRoster(id)
	for uid := range members {
		s.notify(ctx, uid, id, auditYowBound, "An administrator put "+deviceName(dev)+" in "+householdQuoted(h)+".")
	}
	adminMsg(w, "The scale is in the household now.")
}
