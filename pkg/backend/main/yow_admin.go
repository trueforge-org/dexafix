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
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
)

// The backend half of Admin -> Scales: enrolling a scale from a record, its label and time zone,
// the people on it (slots), removing it and asking for a capture. What the owners of its household
// may do with it too is in yow_household.go. The scale's secret is sealed by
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
func yowScaleView(sc yowstore.Scale, dev models.SharedDevice, household string, slots []yowstore.Slot, members []models.HouseholdMember, names map[int64]models.User) apiclient.YOWScale {
	v := apiclient.YOWScale{
		ID: dev.ID, MAC: sc.MAC, Model: sc.Model, ModelLabel: sc.Model, Label: dev.Label, Firmware: sc.FirmwareVersion,
		OwnerHost: sc.OwnerHost, TimeZone: dev.TimeZone, Battery: dev.BatteryLevel, Enabled: dev.Enabled, Slots: []apiclient.YOWSlot{},
		Capture:     apiclient.YOWCapture{State: sc.CaptureState, Error: sc.CaptureError},
		HouseholdID: dev.HouseholdID, Household: household,
	}
	for _, p := range scalebackend.CapturedPeople(sc.Captured) {
		v.Captured = append(v.Captured, apiclient.YOWCaptured{YOWUserID: p.ID, ShortName: p.ShortName, Name: p.Name})
	}
	if m, ok := devicemodel.Lookup(sc.Model); ok {
		v.ModelLabel, v.Transport = m.Label, string(m.Transport)
		v.NeedsCapture = scalebackend.NeedsCapture(m)
		v.CanBodyType = m.BodyTypes
		v.CanPacemaker = m.Features
		v.CanCapture = !m.LocalRoster
	}
	if dev.LastSeenAt != nil {
		v.LastSeen = dev.LastSeenAt.UTC().Format("2006-01-02 15:04")
	}
	if !sc.CapturedAt.IsZero() {
		v.Capture.At = sc.CapturedAt.UTC().Format("2006-01-02 15:04")
	}
	for _, m := range members {
		if m.State != models.HouseholdMemberActive {
			continue
		}
		u := names[m.UserID]
		v.Members = append(v.Members, apiclient.YOWMember{UserID: m.UserID, Username: u.Username, Name: userDisplayName(u), Owner: m.Owner})
	}
	for _, sl := range slots {
		u := names[sl.UserID]
		v.Slots = append(v.Slots, apiclient.YOWSlot{
			YOWUserID: sl.YOWUserID, UserID: sl.UserID, Username: u.Username, Name: userDisplayName(u), ShortName: sl.ShortName, Screens: sl.Screens,
			BodyType: sl.BodyType, Pacemaker: sl.Pacemaker,
		})
	}
	return v
}

// yowMarkLeftOut says on each slot what keeps its person from being sent to the scale.
func (s *Backend) yowMarkLeftOut(ctx context.Context, v *apiclient.YOWScale) error {
	options, people, err := s.devices.Options(ctx, v.ID)
	if err != nil {
		return err
	}
	v.ScaleOptions = options
	leftOut, err := s.yow.svc.LeftOut(ctx, v.ID)
	for i := range v.Slots {
		v.Slots[i].Missing = leftOut[v.Slots[i].UserID]
		v.Slots[i].SlotOptions = people[v.Slots[i].UserID].SlotOptions
	}
	return err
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
	household, members, err := s.yowHousehold(ctx, dev.HouseholdID)
	if err != nil {
		return apiclient.YOWScale{}, err
	}
	v := yowScaleView(sc, dev, household, slots, members, names)
	return v, s.yowMarkLeftOut(ctx, &v)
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
		dev := byID[sc.DeviceID]
		household, members, err := s.yowHousehold(ctx, dev.HouseholdID)
		if err != nil {
			internalError(w, err)
			return
		}
		v := yowScaleView(sc, dev, household, slots, members, names)
		if err := s.yowMarkLeftOut(ctx, &v); err != nil {
			internalError(w, err)
			return
		}
		out = append(out, v)
	}
	internalJSON(w, http.StatusOK, out)
}

func (s *Backend) yowAdminEnroll(w http.ResponseWriter, r *http.Request, u models.User) {
	var in apiclient.YOWEnrollForm
	if !internalDecode(w, r, &in) {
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
	id, known, err := s.yowEnrol(ctx, yowEnroller{UserID: u.ID, Admin: true, IP: clientIP(r)}, rec, label, zone)
	var refused bridgebackend.Refusal
	if errors.As(err, &refused) {
		refuse(string(refused))
		return
	}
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
	refused, err := s.yowSaveScale(r, id, in)
	switch {
	case err != nil:
		internalError(w, err)
	case refused != "":
		adminMsg(w, refused)
	default:
		adminMsg(w, "The scale was saved.")
	}
}

func (s *Backend) yowAdminDelete(w http.ResponseWriter, r *http.Request, u models.User) {
	id, _, ok := s.yowTarget(w, r)
	if !ok {
		return
	}
	dev, err := s.removeScale(r.Context(), id)
	if err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditYowDeleted, "device="+strconv.FormatInt(id, 10))
	s.tellScaleRemoved(r.Context(), u.ID, "An administrator", dev)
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
	msg, err := s.yowAskCapture(r, id, sc, func() (bool, error) {
		return s.yow.quota.Allow(r.Context(), "capture:"+strconv.FormatInt(id, 10), 1, 1, captureEvery), nil
	})
	if err != nil {
		internalError(w, err)
		return
	}
	adminMsg(w, msg.text)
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
		out = append(out, scalebackend.SlotInput{YOWUserID: sl.YOWUserID, UserID: uid, ShortName: sl.ShortName, Screens: sl.Screens, BodyType: sl.BodyType, Pacemaker: sl.Pacemaker,
			ReferenceKg: sl.ReferenceKg})
	}
	return out, "", nil
}

func (s *Backend) yowAdminSlots(w http.ResponseWriter, r *http.Request, _ models.User) {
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
	slots, err := scalebackend.CheckSlotsWithCapture(model, id, inputs, capturedNow, scalebackend.KeptIDs(model, capturedNow, nil)...)
	if err != nil {
		refuse(err.Error())
		return
	}
	if kept := len(scalebackend.KeptIDs(model, capturedNow, slotNumbers(slots))); len(slots)+kept > yowstore.MaxSlots {
		refuse("This scale also keeps " + strconv.Itoa(kept) + " people from Withings who are on no slot, and has room for at most 8 people. Give a member the number of one of them, or use fewer slots.")
		return
	}
	dev, err := s.store.GetSharedDevice(ctx, id)
	if err != nil {
		internalError(w, err)
		return
	}
	// The slot editor makes no members: a person is added to the household first.
	members, err := s.activeHouseholdMembers(ctx, dev.HouseholdID)
	if err != nil {
		internalError(w, err)
		return
	}
	if dev.HouseholdID == 0 && len(slots) > 0 {
		refuse("Put the scale in a household first.")
		return
	}
	for _, sl := range slots {
		if _, member := members[sl.UserID]; !member {
			refuse("A person on a slot must be a member of the scale's household first: " + strconv.FormatInt(sl.UserID, 10) + " is not.")
			return
		}
	}
	for i := range slots {
		for _, o := range old { // keep the recognition weight of a person who stays in their slot
			if o.UserID == slots[i].UserID && o.YOWUserID == slots[i].YOWUserID {
				if slots[i].Reference == "" {
					slots[i].Reference = o.Reference
				}
				slots[i].FMSent = o.FMSent
			}
		}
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
	for _, sl := range v.Slots {
		if sl.Missing != "" {
			res.Message += " Warning: " + sl.Name + " has no " + sl.Missing + ", so the scale is not told about them."
		}
	}
	internalJSON(w, http.StatusOK, res)
}
