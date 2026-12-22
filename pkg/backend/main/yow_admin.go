package mainbackend

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
	scalebackend "github.com/trueforge-org/dexafix/pkg/withings/backend"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// The backend half of Admin -> Scales: enrolling a scale from a record, its label and time zone,
// the people on it (slots), removing it and asking for a capture. The scale's secret is sealed by
// the YOW store and never leaves the backend.

const (
	yowDeviceKind    = "yow-scale"
	captureEvery     = 10 * time.Minute
	maxScaleLabelLen = 64
	capturePending   = "pending"
)

func validScaleLabel(label string) bool {
	if len(label) > maxScaleLabelLen {
		return false
	}
	for _, r := range label {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// validZone accepts an IANA name, or empty (the scale keeps the settings it has, or UTC).
func validZone(zone string) bool {
	if zone == "" {
		return true
	}
	if zone == "Local" || len(zone) > 64 {
		return false
	}
	_, err := time.LoadLocation(zone)
	return err == nil
}

// yowScaleView builds what the page shows of a scale.
func yowScaleView(sc yowstore.Scale, dev models.SharedDevice, slots []yowstore.Slot, members []models.DeviceMember, names map[int64]models.User) apiclient.YOWScale {
	v := apiclient.YOWScale{
		ID: dev.ID, MAC: sc.MAC, Model: sc.Model, ModelLabel: sc.Model, Label: dev.Label, Firmware: sc.FirmwareVersion,
		OwnerHost: sc.OwnerHost, TimeZone: dev.TimeZone, Battery: dev.BatteryLevel, Enabled: dev.Enabled, Slots: []apiclient.YOWSlot{},
		Capture: apiclient.YOWCapture{State: sc.CaptureState, Error: sc.CaptureError},
	}
	for _, p := range scalebackend.CapturedPeople(sc.Captured) {
		v.Captured = append(v.Captured, apiclient.YOWCaptured{YOWUserID: p.ID, ShortName: p.ShortName, Name: p.Name})
	}
	if m, ok := devicemodel.Lookup(sc.Model); ok {
		v.ModelLabel, v.Transport = m.Label, string(m.Transport)
		v.NeedsCapture, v.CanChoose = scalebackend.NeedsCapture(m), len(m.Screens) > 0
		v.CanCapture = !m.LocalRoster
	}
	if dev.LastSeenAt != nil {
		v.LastSeen = dev.LastSeenAt.UTC().Format("2006-01-02 15:04")
	}
	if !sc.CapturedAt.IsZero() {
		v.Capture.At = sc.CapturedAt.UTC().Format("2006-01-02 15:04")
	}
	for _, m := range members {
		if m.State != models.DeviceMemberActive {
			continue
		}
		u := names[m.UserID]
		v.Members = append(v.Members, apiclient.YOWMember{UserID: m.UserID, Username: u.Username, Name: userDisplayName(u), Owner: m.Owner})
	}
	for _, sl := range slots {
		u := names[sl.UserID]
		v.Slots = append(v.Slots, apiclient.YOWSlot{
			YOWUserID: sl.YOWUserID, UserID: sl.UserID, Username: u.Username, Name: userDisplayName(u), ShortName: sl.ShortName, Screens: sl.Screens,
			Missing: profileGap(u),
		})
	}
	return v
}

// profileGap names what a person's profile lacks: without height and birth date a scale measures no
// body composition.
func profileGap(u models.User) string {
	switch {
	case u.HeightCm == nil && u.BirthDate == nil:
		return "height and birth date"
	case u.HeightCm == nil:
		return "height"
	case u.BirthDate == nil:
		return "birth date"
	}
	return ""
}

// yowOneView loads one scale as the page shows it.
func (s *Backend) yowOneView(ctx context.Context, id int64) (apiclient.YOWScale, error) {
	sc, err := s.yow.stores.ScaleByDevice(ctx, id)
	if err != nil {
		return apiclient.YOWScale{}, yowNotFound(err)
	}
	dev, err := s.store.GetSharedDevice(ctx, id)
	if err != nil {
		return apiclient.YOWScale{}, err
	}
	slots, err := s.yow.stores.ListSlots(ctx, id)
	if err != nil {
		return apiclient.YOWScale{}, err
	}
	names, err := s.userNames(ctx)
	if err != nil {
		return apiclient.YOWScale{}, err
	}
	members, err := s.store.ListDeviceMembers(ctx, id)
	if err != nil {
		return apiclient.YOWScale{}, err
	}
	return yowScaleView(sc, dev, slots, members, names), nil
}

// yowNotFound maps the YOW store's missing row to the store's, so that internalError says 404.
func yowNotFound(err error) error {
	if errors.Is(err, yowstore.ErrNotFound) {
		return store.ErrNotFound
	}
	return err
}

func (s *Backend) yowAdminList(w http.ResponseWriter, r *http.Request, _ models.User) {
	ctx := r.Context()
	scales, err := s.yow.stores.ListScales(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	devs, err := s.store.ListSharedDevices(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	byID := map[int64]models.SharedDevice{}
	for _, d := range devs {
		byID[d.ID] = d
	}
	names, err := s.userNames(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	out := make([]apiclient.YOWScale, 0, len(scales))
	for _, sc := range scales {
		if !sc.CapturedAt.IsZero() { // the list leaves the sealed settings out
			full, err := s.yow.stores.ScaleByDevice(ctx, sc.DeviceID)
			if err != nil {
				internalError(w, err)
				return
			}
			sc.Captured = full.Captured
		}
		slots, err := s.yow.stores.ListSlots(ctx, sc.DeviceID)
		if err != nil {
			internalError(w, err)
			return
		}
		members, err := s.store.ListDeviceMembers(ctx, sc.DeviceID)
		if err != nil {
			internalError(w, err)
			return
		}
		out = append(out, yowScaleView(sc, byID[sc.DeviceID], slots, members, names))
	}
	internalJSON(w, http.StatusOK, out)
}

func (s *Backend) yowAdminEnroll(w http.ResponseWriter, r *http.Request, u models.User) {
	var in apiclient.YOWEnrollForm
	if !internalDecode(w, r, &in) || !s.internalConfirmPassword(w, r, u, in.Current) {
		return
	}
	refuse := func(msg string) { internalJSON(w, http.StatusOK, apiclient.YOWEnrollResult{Message: msg}) }
	ctx := r.Context()
	label, zone := strings.TrimSpace(in.Label), strings.TrimSpace(in.TimeZone)
	if !validScaleLabel(label) {
		refuse("The label has at most 64 characters, without control characters.")
		return
	}
	if !validZone(zone) {
		refuse("The time zone must be an IANA name like Europe/Amsterdam.")
		return
	}
	rec, err := scalebackend.ParseRecord(in.Device, time.Now())
	if err != nil {
		refuse(err.Error() + ".")
		return
	}
	id, known, err := s.yowEnrol(ctx, rec, label, zone)
	if err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditYowEnroll, yowEnrolDetail(id, rec.Model.Name))
	v, err := s.yowOneView(ctx, id)
	if err != nil {
		internalError(w, err)
		return
	}
	msg := "The scale was added."
	if known {
		msg = "The scale was already known: its secret and versions were updated."
	}
	internalJSON(w, http.StatusOK, apiclient.YOWEnrollResult{Scale: &v, Message: msg})
}

func yowEnrolDetail(id int64, model string) string {
	return "device=" + strconv.FormatInt(id, 10) + " model=" + model
}

// yowEnrol adds the scale of a checked record, or updates the one with its MAC; known says which.
// An empty label or zone keeps what a known scale has.
func (s *Backend) yowEnrol(ctx context.Context, rec yowprofile.Record, label, zone string) (id int64, known bool, err error) {
	switch old, err := s.yow.stores.ScaleByMAC(ctx, rec.MAC); {
	case err == nil:
		id, known = old.DeviceID, true
	case !errors.Is(err, yowstore.ErrNotFound):
		return 0, false, err
	}
	if known {
		dev, err := s.store.GetSharedDevice(ctx, id)
		if err != nil {
			return 0, false, err
		}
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
		if label == "" {
			label = rec.Model.Label
		}
		dev, err := s.store.CreateSharedDevice(ctx, models.SharedDevice{Kind: yowDeviceKind, Label: label, TimeZone: zone, Enabled: true})
		if err != nil {
			return 0, false, err
		}
		id = dev.ID
	}
	err = s.yow.stores.UpsertScale(ctx, yowstore.Scale{
		DeviceID: id, MAC: rec.MAC, Model: rec.Model.Name, Secret: rec.Secret, HardwareVersion: rec.HardwareVersion,
		BootloaderVersion: rec.BootloaderVersion, FirmwareVersion: rec.FirmwareVersion, OwnerHost: rec.OwnerHost, OwnerTransport: rec.OwnerTransport,
	})
	if err != nil {
		if !known {
			_ = s.store.DeleteSharedDevice(context.WithoutCancel(ctx), id) // do not leave a device without a scale
		}
		return 0, false, err
	}
	// A new secret ends the sessions the old one opened.
	if err := s.yow.stores.DeleteDeviceSessions(ctx, id); err != nil {
		return 0, false, err
	}
	s.yow.svc.InvalidateRoster(id)
	if model, _ := devicemodel.Lookup(rec.Model.Name); scalebackend.NeedsCapture(model) { // a parsed record has a known model
		if _, err := s.yowQueueCapture(ctx, id, models.JobOriginAdmin); err != nil {
			return 0, false, err
		}
	}
	return id, known, nil
}

// yowTarget reads the scale id of the path and checks that the scale exists.
func (s *Backend) yowTarget(w http.ResponseWriter, r *http.Request) (int64, yowstore.Scale, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return 0, yowstore.Scale{}, false
	}
	sc, err := s.yow.stores.ScaleByDevice(r.Context(), id)
	if err != nil {
		internalError(w, yowNotFound(err))
		return 0, yowstore.Scale{}, false
	}
	return id, sc, true
}

func (s *Backend) yowAdminSave(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, _, ok := s.yowTarget(w, r)
	if !ok {
		return
	}
	var in apiclient.YOWScaleForm
	if !internalDecode(w, r, &in) {
		return
	}
	ctx := r.Context()
	label, zone := strings.TrimSpace(in.Label), strings.TrimSpace(in.TimeZone)
	switch {
	case label == "" || !validScaleLabel(label):
		adminMsg(w, "The label is required, with at most 64 characters and no control characters.")
		return
	case !validZone(zone):
		adminMsg(w, "The time zone must be an IANA name like Europe/Amsterdam.")
		return
	}
	if err := s.store.UpdateSharedDevice(ctx, id, label, zone, in.Enabled); err != nil {
		internalError(w, err)
		return
	}
	if !in.Enabled { // a scale that is switched off keeps no session
		if err := s.yow.stores.DeleteDeviceSessions(ctx, id); err != nil {
			internalError(w, err)
			return
		}
	}
	s.yow.svc.InvalidateRoster(id)
	s.audit(r, 0, auditYowScale, "device="+strconv.FormatInt(id, 10)+" enabled="+strconv.FormatBool(in.Enabled))
	adminMsg(w, "The scale was saved.")
}

func (s *Backend) yowAdminDelete(w http.ResponseWriter, r *http.Request, u models.User) {
	id, _, ok := s.yowTarget(w, r)
	if !ok {
		return
	}
	var in apiclient.YOWDeleteForm
	if !internalDecode(w, r, &in) || !s.internalConfirmPassword(w, r, u, in.Current) {
		return
	}
	ctx := r.Context()
	// The weigh-ins nobody claimed go with the scale: nobody could reach them afterwards. The body
	// service first, so that a failure leaves the scale to be removed again.
	if err := s.deleteUnattributed(ctx, id); err != nil {
		internalError(w, err)
		return
	}
	// The YOW rows first (they refer to the device), then the device. The readings stay: they are in
	// the body service and belong to the people.
	if err := s.yow.stores.DeleteScale(ctx, id); err != nil {
		internalError(w, yowNotFound(err))
		return
	}
	if err := s.store.DeleteSharedDevice(ctx, id); err != nil {
		internalError(w, err)
		return
	}
	s.yow.svc.InvalidateRoster(id)
	s.audit(r, 0, auditYowDeleted, "device="+strconv.FormatInt(id, 10))
	adminMsg(w, "The scale was removed. The readings it uploaded stay with their owners.")
}

// deleteUnattributed removes the unassigned weigh-ins of a device from the body service. The pointers
// to them go with the device.
func (s *Backend) deleteUnattributed(ctx context.Context, deviceID int64) error {
	ref := scalebackend.DeviceRef(deviceID)
	for {
		items, _, err := s.body.c.Unattributed(ctx, ref, bodyapi.Page{})
		if err != nil || len(items) == 0 {
			return bodyErr(err)
		}
		for _, it := range items {
			if err := s.body.c.DeleteUnattributed(ctx, ref, it.ID); err != nil {
				return bodyErr(err)
			}
		}
	}
}

func (s *Backend) yowAdminCapture(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, sc, ok := s.yowTarget(w, r)
	if !ok {
		return
	}
	model, _ := devicemodel.Lookup(sc.Model) // enrolment only stores a known model
	if model.LocalRoster {
		adminMsg(w, "The "+model.Label+" uses its own list of people: there is nothing to capture.")
		return
	}
	// A scale that is waiting may be asked for again: that makes no second job.
	if sc.CaptureState != capturePending && !s.yow.quota.Allow(r.Context(), "capture:"+strconv.FormatInt(id, 10), 1, 1, captureEvery) {
		adminMsg(w, "A capture was asked for a moment ago. Try again in 10 minutes.")
		return
	}
	queued, err := s.yowQueueCapture(r.Context(), id, models.JobOriginAdmin)
	switch {
	case err != nil:
		internalError(w, err)
		return
	case queued.refused != "":
		adminMsg(w, "The capture was not queued: "+queued.refused+".")
		return
	case !queued.created:
		adminMsg(w, "A capture is already waiting for this scale.")
		return
	}
	s.audit(r, 0, auditYowCapture, "device="+strconv.FormatInt(id, 10))
	adminMsg(w, "The capture is queued.")
}

// yowResolveUsers finds the person of each slot, by id or by username.
func (s *Backend) yowResolveUsers(ctx context.Context, in []apiclient.YOWSlot) ([]scalebackend.SlotInput, string, error) {
	names, err := s.userNames(ctx)
	if err != nil {
		return nil, "", err
	}
	byName := make(map[string]models.User, len(names))
	for _, u := range names {
		byName[strings.ToLower(u.Username)] = u
	}
	out := make([]scalebackend.SlotInput, 0, len(in))
	for _, sl := range in {
		uid := sl.UserID
		if uid == 0 {
			u, ok := byName[strings.ToLower(strings.TrimSpace(sl.Username))]
			if !ok {
				return nil, "There is no user named " + strconv.Quote(sl.Username) + ".", nil
			}
			uid = u.ID
		} else if _, ok := names[uid]; !ok {
			return nil, "There is no user with id " + strconv.FormatInt(uid, 10) + ".", nil
		}
		out = append(out, scalebackend.SlotInput{YOWUserID: sl.YOWUserID, UserID: uid, ShortName: sl.ShortName, Screens: sl.Screens, ReferenceKg: sl.ReferenceKg})
	}
	return out, "", nil
}

func (s *Backend) yowAdminSlots(w http.ResponseWriter, r *http.Request, admin models.User) {
	id, sc, ok := s.yowTarget(w, r)
	if !ok {
		return
	}
	var in []apiclient.YOWSlot
	if !internalDecode(w, r, &in) {
		return
	}
	ctx := r.Context()
	refuse := func(msg string) { internalJSON(w, http.StatusOK, apiclient.YOWSlotsResult{Message: msg}) }
	model, _ := devicemodel.Lookup(sc.Model) // enrolment only stores a known model
	inputs, msg, err := s.yowResolveUsers(ctx, in)
	if err != nil {
		internalError(w, err)
		return
	}
	if msg != "" {
		refuse(msg)
		return
	}
	old, err := s.yow.stores.ListSlots(ctx, id)
	if err != nil {
		internalError(w, err)
		return
	}
	// Captured people who are on no slot keep their place and number; one whose person is taken off
	// the scale now does not come back.
	var removed []int
	for _, o := range old {
		if !slices.ContainsFunc(inputs, func(i scalebackend.SlotInput) bool { return i.UserID == o.UserID }) {
			removed = append(removed, o.YOWUserID)
		}
	}
	capturedNow, _ := scalebackend.ForgetCaptured(sc.Captured, removed)
	slots, err := scalebackend.CheckSlots(model, id, inputs, scalebackend.KeptIDs(model, capturedNow, nil)...)
	if err != nil {
		refuse(err.Error())
		return
	}
	if kept := len(scalebackend.KeptIDs(model, capturedNow, slotNumbers(slots))); len(slots)+kept > yowstore.MaxSlots {
		refuse("This scale also keeps " + strconv.Itoa(kept) + " people from Withings who are on no slot, and has room for at most 8 people. Give a member the number of one of them, or use fewer slots.")
		return
	}
	members, err := s.store.ListDeviceMembers(ctx, id)
	if err != nil {
		internalError(w, err)
		return
	}
	state, haveOwner := map[int64]string{}, false
	for _, m := range members {
		state[m.UserID] = m.State
		haveOwner = haveOwner || (m.Owner && m.State == models.DeviceMemberActive)
	}
	var add []int64
	for _, sl := range slots {
		switch st, member := state[sl.UserID]; {
		case !member:
			add = append(add, sl.UserID)
		case st != models.DeviceMemberActive:
			refuse("A person on a slot must have accepted the scale first: " + strconv.FormatInt(sl.UserID, 10) + " is " + st + ".")
			return
		}
	}
	const full = "A scale has at most 8 members: remove one first."
	active := 0
	for _, m := range members {
		if m.State == models.DeviceMemberActive {
			active++
		}
	}
	if len(add) > 0 && active+len(add) > store.MaxActiveDeviceMembers {
		refuse(full)
		return
	}
	for i := range slots {
		for _, o := range old { // keep the recognition weight of a person who stays in their slot
			if slots[i].Reference == "" && o.UserID == slots[i].UserID && o.YOWUserID == slots[i].YOWUserID {
				slots[i].Reference = o.Reference
			}
		}
	}
	now := time.Now()
	for _, uid := range add { // an administrator may add active members directly (audited)
		m := models.DeviceMember{DeviceID: id, UserID: uid, Owner: !haveOwner, State: models.DeviceMemberActive, InvitedBy: &admin.ID, InvitedAt: now}
		if err := s.store.InviteDeviceMember(ctx, m); errors.Is(err, store.ErrDeviceFull) {
			refuse(full) // someone joined while this was being saved
			return
		} else if err != nil {
			internalError(w, err)
			return
		}
		haveOwner = true
		label := "a shared scale"
		if dev, err := s.store.GetSharedDevice(ctx, id); err == nil && dev.Label != "" {
			label = "the scale " + strconv.Quote(dev.Label)
		}
		if _, err := s.store.AddDeviceNotice(ctx, models.DeviceNotice{
			UserID: uid, DeviceID: id, Kind: auditYowMember, Text: "An administrator added you to " + label + ".",
		}); err != nil {
			internalError(w, err)
			return
		}
		s.audit(r, uid, auditYowMember, "device="+strconv.FormatInt(id, 10))
	}
	// The scale recognises people by weight: a slot without one starts with the person's latest.
	for i := range slots {
		if slots[i].Reference != "" {
			continue
		}
		kg, at, ok, err := yowReadings{s}.LatestWeight(ctx, slots[i].UserID)
		if err != nil { // the next login tries again
			log.Warn().Err(err).Int64("user", slots[i].UserID).Msg("could not read the latest weight of a person on a scale")
		} else if ok {
			slots[i].Reference = scalebackend.Reference(kg, at.Unix())
		}
	}
	if err := s.yow.stores.ReplaceSlots(ctx, id, slots); err != nil {
		internalError(w, err)
		return
	}
	if err := s.yowForgetCaptured(ctx, id, removed); err != nil {
		internalError(w, err)
		return
	}
	s.yow.svc.InvalidateRoster(id)
	s.audit(r, 0, auditYowSlots, "device="+strconv.FormatInt(id, 10)+" slots="+strconv.Itoa(len(slots)))
	v, err := s.yowOneView(ctx, id)
	if err != nil {
		internalError(w, err)
		return
	}
	res := apiclient.YOWSlotsResult{Scale: &v, Message: "The people on the scale were saved."}
	if len(add) > 0 {
		res.Message += " " + strconv.Itoa(len(add)) + " of them were added as members of the scale."
	}
	for _, sl := range v.Slots {
		if sl.Missing != "" {
			res.Message += " Warning: " + sl.Name + " has no " + sl.Missing + ", so the scale cannot measure their body composition."
		}
	}
	internalJSON(w, http.StatusOK, res)
}
