package mainbackend

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
)

func setupForm(imt, f, g int64) apiclient.ScaleSetupForm {
	return apiclient.ScaleSetupForm{Values: &apiclient.ScaleSetupInput{IMT: &imt, F: &f, G: &g}}
}

func adminScaleByID(t *testing.T, r *adminRig, id int64) apiclient.YOWScale {
	t.Helper()
	list, err := r.api.AdminYOWScales(r.ctx())
	if err != nil {
		t.Fatal(err)
	}
	for _, sc := range list {
		if sc.ID == id {
			return sc
		}
	}
	t.Fatalf("scale %d is not in the admin list", id)
	return apiclient.YOWScale{}
}

func ownerMemberByID(t *testing.T, v apiclient.OwnerDeviceView, id int64) apiclient.DevicePerson {
	t.Helper()
	for _, m := range v.Members {
		if m.UserID == id {
			return m
		}
	}
	t.Fatalf("member %d is not in the owner view", id)
	return apiclient.DevicePerson{}
}

func hasScreenID(ids []apiclient.ScreenOption, id int) bool {
	for _, x := range ids {
		if x.ID == id {
			return true
		}
	}
	return false
}

func hasFeatureID(ids []apiclient.ScaleFeature, id int) bool {
	for _, x := range ids {
		if x.ID == id {
			return true
		}
	}
	return false
}

func TestAdminAndOwnerSetSetupSettings(t *testing.T) {
	admin := newAdminRig(t)
	r := &devRig{adminRig: admin, scale: admin.enroll("WBS05", devScaleMAC, "Bathroom").ID}
	alex, sam, _ := r.household()
	const saved = "Saved. The scale receives these settings the next time it connects."
	beforeAudit := len(r.events(auditDeviceSetup))

	res, err := r.api.AdminYOWSetup(r.ctx(), r.scale, setupForm(0, 123, 98000))
	if err != nil || res.Refused || res.Message != saved {
		t.Fatalf("admin save: %+v %v", res, err)
	}
	if got := len(r.events(auditDeviceSetup)); got != beforeAudit+1 {
		t.Fatalf("audit entries after the admin save: %d, want %d", got, beforeAudit+1)
	}
	sc := adminScaleByID(t, r.adminRig, r.scale)
	if sc.Setup == nil || sc.Setup.Source != "Set here" || !sc.Setup.Override || !sc.Setup.Editable || sc.Setup.Values == nil ||
		sc.Setup.Values.IMT != 0 || sc.Setup.Values.F != 123 || sc.Setup.Values.G != 98000 {
		t.Fatalf("admin view setup: %+v", sc.Setup)
	}

	for name, f := range map[string]apiclient.ScaleSetupForm{
		"imt out of range": setupForm(2, 0, 98000),
		"f negative":       setupForm(1, -1, 98000),
		"g too low":        setupForm(1, 0, 97599),
		"g too high":       setupForm(1, 0, 98401),
		"missing values":   {},
		"both save and reset": {
			Values: setupForm(1, 0, 98000).Values, Reset: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := r.api.AdminYOWSetup(r.ctx(), r.scale, f)
			want(t, name, got, err, 0, true)
			if got.Message == "" {
				t.Fatal("a refusal has no message")
			}
		})
	}
	if got := adminScaleByID(t, r.adminRig, r.scale).Setup.Values; got == nil || got.IMT != 0 || got.F != 123 || got.G != 98000 {
		t.Fatalf("a refused change altered the saved setup: %+v", got)
	}

	res, err = r.api.DeviceSetup(alex.ctx, alex.ID, r.house, r.scale, setupForm(1, 456, 97800))
	if err != nil || res.Refused || res.Message != saved {
		t.Fatalf("owner save: %+v %v", res, err)
	}
	if got := len(r.events(auditDeviceSetup)); got != beforeAudit+2 {
		t.Fatalf("audit entries after the owner save: %d, want %d", got, beforeAudit+2)
	}
	view, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
	if err != nil || view.Setup == nil || view.Setup.Source != "Set here" || !view.Setup.Override || view.Setup.Values == nil ||
		view.Setup.Values.IMT != 1 || view.Setup.Values.F != 456 || view.Setup.Values.G != 97800 {
		t.Fatalf("owner view setup: %+v %v", view.Setup, err)
	}

	// Only the owner of the scale's household may change it.
	got, err := r.api.DeviceSetup(sam.ctx, sam.ID, r.house, r.scale, setupForm(1, 0, 98000))
	want(t, "a member is refused", got, err, 403, false)
	stranger := r.person("zoe")
	got, err = r.api.DeviceSetup(stranger.ctx, stranger.ID, r.house, r.scale, setupForm(1, 0, 98000))
	want(t, "a stranger is refused", got, err, 404, false)
	got, err = r.api.DeviceSetup(alex.ctx, alex.ID, r.house+1000, r.scale, setupForm(1, 0, 98000))
	want(t, "another household is refused", got, err, 404, false)
	got, err = r.api.AdminYOWSetup(sam.ctx, r.scale, setupForm(1, 0, 98000))
	want(t, "a non-admin is refused the admin route", got, err, 403, false)
	got, err = r.api.AdminYOWSetup(r.ctx(), 9999, setupForm(1, 0, 98000))
	want(t, "an unknown scale is refused", got, err, 404, false)

	// Reset goes back to the model default without a capture.
	res, err = r.api.DeviceSetup(alex.ctx, alex.ID, r.house, r.scale, apiclient.ScaleSetupForm{Reset: true})
	if err != nil || res.Refused {
		t.Fatalf("owner reset: %+v %v", res, err)
	}
	view, err = r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
	if err != nil || view.Setup == nil || view.Setup.Source != "Model default" || view.Setup.Override || view.Setup.Values == nil ||
		*view.Setup.Values != (apiclient.ScaleSetupValues{IMT: 1, F: 0, G: 98067}) {
		t.Fatalf("owner view after reset: %+v %v", view.Setup, err)
	}

	// A capture is used until an override is saved, and again after a reset.
	if err := r.reg.SetCaptured(context.Background(), r.scale, `{"ind":{"imt":0,"f":10,"g":97700}}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	sc = adminScaleByID(t, r.adminRig, r.scale)
	if sc.Setup.Source != "Captured from Withings" || sc.Setup.Values == nil || sc.Setup.Values.F != 10 {
		t.Fatalf("captured setup: %+v", sc.Setup)
	}
	if res, err = r.api.AdminYOWSetup(r.ctx(), r.scale, setupForm(1, 20, 97900)); err != nil || res.Refused {
		t.Fatalf("override over a capture: %+v %v", res, err)
	}
	if sc = adminScaleByID(t, r.adminRig, r.scale); sc.Setup.Source != "Set here" || sc.Setup.Values.F != 20 {
		t.Fatalf("override over a capture: %+v", sc.Setup)
	}
	if res, err = r.api.AdminYOWSetup(r.ctx(), r.scale, apiclient.ScaleSetupForm{Reset: true}); err != nil || res.Refused {
		t.Fatalf("reset over a capture: %+v %v", res, err)
	}
	if sc = adminScaleByID(t, r.adminRig, r.scale); sc.Setup.Source != "Captured from Withings" || sc.Setup.Values.F != 10 {
		t.Fatalf("reset over a capture: %+v", sc.Setup)
	}
	if err := r.reg.SetCaptured(context.Background(), r.scale, `{"ind":{"imt":1}}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	if sc = adminScaleByID(t, r.adminRig, r.scale); sc.Setup.Source != "Capture incomplete; no setup values are sent" || sc.Setup.Values != nil {
		t.Fatalf("incomplete capture: %+v", sc.Setup)
	}

	// A model without setup settings refuses them.
	plain := newDevRig(t) // WBS13
	got, err = plain.api.AdminYOWSetup(plain.ctx(), plain.scale, setupForm(1, 0, 98000))
	want(t, "a model without setup settings", got, err, 0, true)
	if got.Message != "This scale has no editable setup settings." {
		t.Fatalf("message: %q", got.Message)
	}
}

func TestScaleOptionsViewsExposeScreensAndFeatures(t *testing.T) {
	admin := newAdminRig(t)
	r := &devRig{adminRig: admin, scale: admin.enroll("WBS08", devScaleMAC, "Bathroom").ID}
	alex, sam, _ := r.household()
	r.adminRig.profile(alex.User)
	r.adminRig.profile(sam.User)
	res, err := r.api.AdminYOWSaveSlots(r.ctx(), r.scale, []apiclient.YOWSlot{{UserID: sam.ID, ShortName: "SA", Screens: "2,20,1,23", BodyType: "athlete", Pacemaker: true, ReferenceKg: 70}})
	if err != nil || res.Scale == nil || len(res.Scale.Slots) != 1 {
		t.Fatalf("save: %+v %v", res, err)
	}
	slotID := res.Scale.Slots[0].YOWUserID
	sc := adminScaleByID(t, r.adminRig, r.scale)
	if !sc.CanChoose || sc.CompositionNeedsScreen || sc.NewScreenChoice == nil || sc.NewScreenChoice.Fixed.ID != 2 || sc.NewScreenChoice.Fixed.Name != "Weight + BMI" {
		t.Fatalf("admin scale options: %+v", sc.ScaleOptions)
	}
	for _, id := range []int{1, 20, 19, 23} {
		if !hasScreenID(sc.Catalogue, id) {
			t.Fatalf("the catalogue lacks screen %d: %+v", id, sc.Catalogue)
		}
	}
	slot := sc.Slots[0]
	if slot.ScreenChoice == nil || slot.ScreenChoice.UseDefaults || slot.ScreenChoice.Stored != "2,20,1,23" || len(slot.ScreenChoice.Shown) != 3 ||
		slot.ScreenChoice.Shown[0].ID != 20 || slot.ScreenChoice.Shown[1].ID != 1 || slot.ScreenChoice.Shown[2].ID != 23 {
		t.Fatalf("admin slot choice: %+v", slot.ScreenChoice)
	}
	if slot.BodyType != "athlete" || !slot.Pacemaker {
		t.Fatalf("admin slot settings: %+v", slot)
	}
	for _, id := range []int{4, 30, 67, 50} {
		if !hasFeatureID(slot.Features, id) {
			t.Fatalf("admin slot features lack %d: %+v", id, slot.Features)
		}
	}

	view, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
	if err != nil || !view.CanChoose || view.Setup != nil {
		t.Fatalf("owner view options: %+v %v", view.ScaleOptions, err)
	}
	member := ownerMemberByID(t, view, sam.ID)
	if member.ScreenChoice == nil || len(member.ScreenChoice.Shown) != 3 || member.ScreenChoice.Shown[0].ID != 20 || member.BodyType != "athlete" || !member.Pacemaker {
		t.Fatalf("owner member: %+v", member)
	}
	if !hasFeatureID(member.Features, 4) || !hasFeatureID(member.Features, 30) || !hasFeatureID(member.Features, 67) || !hasFeatureID(member.Features, 50) {
		t.Fatalf("owner member features: %+v", member.Features)
	}

	mine, err := r.api.Devices(sam.ctx, sam.ID)
	if err != nil || len(mine.Devices) != 1 {
		t.Fatalf("member summary: %+v %v", mine, err)
	}
	d := mine.Devices[0]
	if len(d.ScreenNames) != 4 || d.ScreenNames[0] != (apiclient.ScreenOption{ID: 2, Name: "Weight + BMI"}) ||
		d.ScreenNames[1].ID != 20 || d.ScreenNames[2].ID != 1 || d.ScreenNames[3].ID != 23 {
		t.Fatalf("member screen names: %+v", d.ScreenNames)
	}
	if d.BodyType != "athlete" || d.Pacemaker == nil || !*d.Pacemaker || !hasFeatureID(d.Features, 4) || !hasFeatureID(d.Features, 30) {
		t.Fatalf("member summary: %+v", d)
	}
	_ = slotID
}

func TestCompositionLockKeepsTheSavedChoiceUntilThePersonQualifies(t *testing.T) {
	r := newDevRig(t) // WBS13
	alex, sam, _ := r.household()
	res, err := r.api.AdminYOWSaveSlots(r.ctx(), r.scale, []apiclient.YOWSlot{{UserID: sam.ID, ShortName: "SA", Screens: "2,3"}})
	if err != nil || res.Scale == nil || len(res.Scale.Slots) != 1 {
		t.Fatalf("save locked: %+v %v", res, err)
	}
	slotID := res.Scale.Slots[0].YOWUserID
	if c := res.Scale.Slots[0].ScreenChoice; c == nil || !c.Locked || c.Stored != "2,3" || len(c.Shown) != 0 {
		t.Fatalf("locked slot choice: %+v", c)
	}
	view, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if m := ownerMemberByID(t, view, sam.ID); m.ScreenChoice == nil || !m.ScreenChoice.Locked || m.ScreenChoice.Stored != "2,3" {
		t.Fatalf("owner locked choice: %+v", m.ScreenChoice)
	}

	r.adminRig.profile(sam.User)
	res, err = r.api.AdminYOWSaveSlots(r.ctx(), r.scale, []apiclient.YOWSlot{{UserID: sam.ID, YOWUserID: slotID, ShortName: "SA", Screens: "2,3", ReferenceKg: 70}})
	if err != nil || res.Scale == nil || len(res.Scale.Slots) != 1 {
		t.Fatalf("save eligible: %+v %v", res, err)
	}
	if c := res.Scale.Slots[0].ScreenChoice; c == nil || c.Locked || c.Stored != "2,3" || len(c.Shown) != 1 || c.Shown[0].ID != 3 {
		t.Fatalf("eligible slot choice: %+v", c)
	}
	mine, err := r.api.Devices(sam.ctx, sam.ID)
	if err != nil || len(mine.Devices) != 1 || len(mine.Devices[0].ScreenNames) != 2 || mine.Devices[0].ScreenNames[1].ID != 3 {
		t.Fatalf("eligible member summary: %+v %v", mine, err)
	}
}

// rawWBS08Replies plays a login of the simulated scale by hand so the test can read the actual
// /v2/screen and /v2/feature bodies for one user.
func rawWBS08Replies(t *testing.T, addr string, userID int64) (screenIDs, featureIDs []int) {
	t.Helper()
	s, err := scalesim.New(scalesim.WBS08, flowMAC, flowSecret)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.NewClient(addr, scalesim.ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	ctx := context.Background()
	post := func(path, action string, extra url.Values) []byte {
		t.Helper()
		v := url.Values{"action": {action}}
		for k, vs := range extra {
			v[k] = vs
		}
		resp, err := c.Do(ctx, path, "", v.Encode())
		if err != nil {
			t.Fatalf("%s %s: %v", path, action, err)
		}
		return resp.Body
	}
	var once struct {
		Status int `json:"status"`
		Body   struct {
			Once string `json:"once"`
		} `json:"body"`
	}
	if err := json.Unmarshal(post("/once", "get", nil), &once); err != nil || once.Status != 0 || once.Body.Once == "" {
		t.Fatalf("once: %+v %v", once, err)
	}
	m, ok := devicemodel.Lookup("WBS08")
	if !ok {
		t.Fatal("the WBS08 model is missing")
	}
	login := url.Values{
		"action": {"new"}, "auth": {flowMAC}, "hash": {scaleproto.LoginHash(m, flowMAC, flowSecret, once.Body.Once)},
		"hashmethod": {"sha256"}, "mfgid": {"0"}, "currentfw": {"3201"}, "batterylvl": {"50"}, "duration": {"600"},
	}
	var ses struct {
		Status int `json:"status"`
		Body   struct {
			SessionID string `json:"sessionid"`
		} `json:"body"`
	}
	resp, err := c.Do(ctx, "/session", "", login.Encode())
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(resp.Body, &ses); err != nil || ses.Status != 0 || ses.Body.SessionID == "" {
		t.Fatalf("session: %s %v", resp.Body, err)
	}
	sid := ses.Body.SessionID
	t.Cleanup(func() {
		_, _ = c.Do(context.Background(), "/session", "", url.Values{"action": {"delete"}, "sessionid": {sid}}.Encode())
	})

	var screen struct {
		Status int `json:"status"`
		Body   struct {
			User []struct {
				UserID  int64 `json:"userid"`
				Screens []struct {
					ID int `json:"id"`
					Rk int `json:"rk"`
				} `json:"screens"`
			} `json:"user"`
		} `json:"body"`
	}
	if err := json.Unmarshal(post("/v2/screen", "getbydeviceid", url.Values{"sessionid": {sid}}), &screen); err != nil || screen.Status != 0 {
		t.Fatalf("screen reply: %+v %v", screen, err)
	}
	found := false
	for _, u := range screen.Body.User {
		if u.UserID == userID {
			found = true
			for i, s := range u.Screens {
				if s.Rk != i+1 {
					t.Fatalf("screen %d has rank %d, want %d", s.ID, s.Rk, i+1)
				}
				screenIDs = append(screenIDs, s.ID)
			}
		}
	}
	if !found {
		t.Fatalf("the screen reply lacks user %d: %+v", userID, screen.Body.User)
	}

	var feature struct {
		Status int `json:"status"`
		Body   struct {
			UserFeatures []struct {
				UserID     int64 `json:"userid"`
				FeatureIDs []struct {
					ID     int  `json:"id"`
					Active bool `json:"active"`
				} `json:"featureids"`
			} `json:"user_features"`
		} `json:"body"`
	}
	if err := json.Unmarshal(post("/v2/feature", "getbydevice", url.Values{"sessionid": {sid}}), &feature); err != nil || feature.Status != 0 {
		t.Fatalf("feature reply: %+v %v", feature, err)
	}
	found = false
	for _, u := range feature.Body.UserFeatures {
		if u.UserID == userID {
			found = true
			for _, f := range u.FeatureIDs {
				if f.Active {
					featureIDs = append(featureIDs, f.ID)
				}
			}
		}
	}
	if !found {
		t.Fatalf("the feature reply lacks user %d: %+v", userID, feature.Body.UserFeatures)
	}
	return screenIDs, featureIDs
}

func TestWBS08SavedOptionsReachTheScaleSessionAndMemberSummary(t *testing.T) {
	admin := newAdminRig(t)
	r := &devRig{adminRig: admin, scale: admin.enroll("WBS08", flowMAC, "Bathroom").ID}
	alex, sam, _ := r.household()
	r.adminRig.profile(alex.User)
	r.adminRig.profile(sam.User)
	addr := r.gateway()

	res, err := r.api.AdminYOWSaveSlots(r.ctx(), r.scale, []apiclient.YOWSlot{{UserID: sam.ID, ShortName: "SA", Screens: "2,20,1,23", BodyType: "athlete", Pacemaker: true, ReferenceKg: 70}})
	if err != nil || res.Scale == nil || len(res.Scale.Slots) != 1 {
		t.Fatalf("save: %+v %v", res, err)
	}
	slotID := int64(res.Scale.Slots[0].YOWUserID)
	login := scaleLogin(t, addr, scalesim.WBS08)
	var roster *scalesim.RosterUser
	for i := range login.Roster {
		if int64(login.Roster[i].ID) == slotID {
			roster = &login.Roster[i]
		}
	}
	if roster == nil || roster.Cs != "2,20,1,23" || roster.Fm != 4 {
		t.Fatalf("session roster: %+v", login.Roster)
	}
	screens, features := rawWBS08Replies(t, addr, slotID)
	if got := joinInts(screens, ","); got != "2,20,1,23" {
		t.Fatalf("screen reply: %s", got)
	}
	for _, id := range []int{4, 30, 67, 50} {
		if !containsInt(features, id) {
			t.Fatalf("feature reply lacks %d: %v", id, features)
		}
	}
	view, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
	if err != nil {
		t.Fatal(err)
	}
	member := ownerMemberByID(t, view, sam.ID)
	if member.ScreenChoice == nil || len(member.ScreenChoice.Shown) != 3 || member.BodyType != "athlete" || !member.Pacemaker {
		t.Fatalf("owner view before clearing: %+v", member)
	}
	mine, err := r.api.Devices(sam.ctx, sam.ID)
	if err != nil || len(mine.Devices) != 1 || len(mine.Devices[0].ScreenNames) != 4 || mine.Devices[0].ScreenNames[1].ID != 20 {
		t.Fatalf("member summary before clearing: %+v %v", mine, err)
	}

	// Clearing the choices brings the session, the replies and the member summary back to defaults.
	res, err = r.api.AdminYOWSaveSlots(r.ctx(), r.scale, []apiclient.YOWSlot{{UserID: sam.ID, YOWUserID: int(slotID), ShortName: "SA", ReferenceKg: 70}})
	if err != nil || res.Scale == nil {
		t.Fatalf("clear: %+v %v", res, err)
	}
	login = scaleLogin(t, addr, scalesim.WBS08)
	roster = nil
	for i := range login.Roster {
		if int64(login.Roster[i].ID) == slotID {
			roster = &login.Roster[i]
		}
	}
	if roster == nil || roster.Cs != "2,1,3" || roster.Fm != 3 {
		t.Fatalf("session roster after clearing: %+v", login.Roster)
	}
	screens, features = rawWBS08Replies(t, addr, slotID)
	if got := joinInts(screens, ","); got != "2,1,3" {
		t.Fatalf("screen reply after clearing: %s", got)
	}
	if len(features) != 0 {
		t.Fatalf("feature reply after clearing: %v", features)
	}
	mine, err = r.api.Devices(sam.ctx, sam.ID)
	if err != nil || len(mine.Devices) != 1 {
		t.Fatalf("member summary after clearing: %+v %v", mine, err)
	}
	d := mine.Devices[0]
	if len(d.ScreenNames) != 3 || d.ScreenNames[0] != (apiclient.ScreenOption{ID: 2, Name: "Weight + BMI"}) ||
		d.ScreenNames[1].ID != 1 || d.ScreenNames[2].ID != 3 || d.BodyType != "standard" || d.Pacemaker == nil || *d.Pacemaker || len(d.Features) != 0 {
		t.Fatalf("member summary after clearing: %+v", d)
	}
}

func joinInts(ids []int, sep string) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.Itoa(id)
	}
	return strings.Join(parts, sep)
}

func containsInt(ids []int, id int) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}
