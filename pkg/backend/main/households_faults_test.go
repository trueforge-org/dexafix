package mainbackend

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

// faultRig is a home whose store and YOW tables fail on demand, with a second scale that captures.
type faultRig struct {
	*devRig
	alex, sam, kim person
	body           int64
}

func newFaultRig(t *testing.T) *faultRig {
	t.Helper()
	r, alex, sam, kim := home(t)
	body := r.enroll("WBS06", "02:00:00:00:00:06", "Body").ID
	if err := r.st.BindSharedDevice(context.Background(), body, r.house); err != nil {
		t.Fatal(err)
	}
	r.b.store = devFaults{r.st, r.faults}
	return &faultRig{devRig: r, alex: alex, sam: sam, kim: kim, body: body}
}

// breaks runs call with a store call failing from its k-th time, and expects a server error.
func (r *faultRig) breaks(method string, k int, call func() error) {
	r.t.Helper()
	r.faults.set(method, k)
	defer r.faults.set("", 0)
	if err := call(); !errors.Is(err, apiclient.ErrUnavailable) {
		r.t.Errorf("%s (call %d): %v", method, k, err)
	}
}

// survives runs call with a failure that is only logged.
func (r *faultRig) survives(method string, k int, call func() (apiclient.DeviceResult, error)) {
	r.t.Helper()
	r.faults.set(method, k)
	defer r.faults.set("", 0)
	res, err := call()
	want(r.t, method, res, err, 0, false)
}

func done[T any](_ T, err error) error { return err }

func TestTheHouseholdPagesFailCleanly(t *testing.T) {
	r := newFaultRig(t)
	alex := r.alex
	page := func() error { return done(r.api.Households(alex.ctx, alex.ID)) }
	for _, m := range []string{"ListUsers", "ListUserHouseholdMemberships", "GetHousehold"} {
		r.breaks(m, 1, page)
	}
	view := func() error { return done(r.api.Household(alex.ctx, alex.ID, r.house)) }
	for _, m := range []string{"GetHouseholdMember", "GetHousehold", "ListHouseholdMembers", "ListUsers", "ListHouseholdDevices", "ScaleByDevice", "ListSlots"} {
		r.breaks(m, 1, view)
	}
	r.breaks("ScaleByDevice", 3, view) // after the two scales are listed, who is left off them
	r.breaks("ScaleByDevice", 1, func() error { return done(r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")) })
	list := func() error { return done(r.api.AdminHouseholds(r.ctx())) }
	for _, m := range []string{"ListHouseholds", "ListUsers", "ListHouseholdMembers", "ListHouseholdDevices"} {
		r.breaks(m, 1, list)
	}
	rename := func() error { return done(r.api.RenameHousehold(alex.ctx, alex.ID, r.house, "x")) }
	r.breaks("RenameHousehold", 1, rename)
	r.breaks("GetHousehold", 1, func() error { return done(r.api.AdminRenameHousehold(r.ctx(), r.house, "x")) })

	del := func() error { return done(r.api.DeleteHousehold(alex.ctx, alex.ID, r.house, testPassword)) }
	for _, m := range []string{"GetTOTP", "ListHouseholdMembers", "ListHouseholdDevices", "DeleteSharedDevice", "GetSharedDevice"} {
		r.breaks(m, 1, del)
	}

	save := func() error {
		return done(r.api.HouseholdSaveScale(alex.ctx, alex.ID, r.house, r.scale, apiclient.YOWScaleForm{Label: "x", Enabled: true}))
	}
	r.breaks("GetSharedDevice", 1, save)
	r.breaks("UpdateSharedDevice", 1, save)
	r.breaks("DeleteDeviceSessions", 1, func() error {
		return done(r.api.HouseholdSaveScale(alex.ctx, alex.ID, r.house, r.scale, apiclient.YOWScaleForm{Label: "x"}))
	})
	remove := func() error {
		return done(r.api.HouseholdDeleteScale(alex.ctx, alex.ID, r.house, r.scale, testPassword))
	}
	r.breaks("DeleteScale", 1, remove)

	if err := r.reg.SetCaptured(context.Background(), r.body, "{}", time.Now()); err != nil {
		t.Fatal(err)
	}
	capture := func() error { return done(r.api.HouseholdCapture(alex.ctx, alex.ID, r.house, r.body)) }
	r.breaks("ScaleByDevice", 1, capture)
	r.breaks("AddAuditEventCapped", 1, capture)
	r.breaks("SetCaptureState", 1, capture)

	// The administrator owns it too: their captures are counted in the quota, not against these limits.
	r.join(person{User: r.admin}, true)
	res, err := r.api.HouseholdCapture(r.ctx(), r.admin.ID, r.house, r.body)
	want(t, "an administrator who owns it", res, err, 0, true)

	r.breaks("DeleteHousehold", 1, del)
}

func TestMembershipChangesFailCleanly(t *testing.T) {
	r := newFaultRig(t)
	alex, sam, kim := r.alex, r.sam, r.kim
	members := func(f apiclient.HouseholdMembersForm) func() error {
		return func() error { return done(r.members(alex, f)) }
	}
	pat := r.person("pat")
	invite := members(apiclient.HouseholdMembersForm{Invite: "pat"})
	for _, m := range []string{"AddAuditEventCapped", "ListUsers", "InviteHouseholdMember"} {
		r.breaks(m, 1, invite)
	}
	res, err := r.members(alex, apiclient.HouseholdMembersForm{Invite: "pat"})
	want(t, "invite", res, err, 0, false)
	cancel := members(apiclient.HouseholdMembersForm{Cancel: "pat"})
	r.breaks("ListUsers", 1, cancel)
	r.breaks("CancelHouseholdInvite", 1, cancel)
	answer := func(a string) func() error {
		return func() error { return done(r.answer(pat, a)) }
	}
	for _, m := range []string{"GetHouseholdMember", "GetHousehold", "DeclineHouseholdInvite"} {
		r.breaks(m, 1, answer(apiclient.HouseholdDecline))
	}
	r.breaks("AcceptHouseholdInvite", 1, answer(apiclient.HouseholdAccept))
	// What follows the joining is only logged: the membership stands.
	r.survives("ListHouseholdDevices", 1, func() (apiclient.DeviceResult, error) { return r.answer(pat, apiclient.HouseholdAccept) })
	again := func(method string, k int) {
		t.Helper()
		if err := r.st.RemoveHouseholdMember(context.Background(), r.admin.ID, r.house, pat.ID); err != nil {
			t.Fatal(err)
		}
		if err := r.st.InviteHouseholdMember(context.Background(), r.admin.ID, models.HouseholdMember{HouseholdID: r.house, UserID: pat.ID, State: models.HouseholdMemberPending}); err != nil {
			t.Fatal(err)
		}
		r.survives(method, k, func() (apiclient.DeviceResult, error) { return r.answer(pat, apiclient.HouseholdAccept) })
	}
	again("UpdateSlots", 1)
	again("ListHouseholdMembers", 1)
	again("AddDeviceNotice", 1)

	leave := func() error { return done(r.api.HouseholdLeave(sam.ctx, sam.ID, r.house)) }
	for _, m := range []string{"ListHouseholdDevices", "RemoveHouseholdMember"} {
		r.breaks(m, 1, leave)
	}
	// What follows the removal is only logged: a place left behind is not sent to the scale.
	r.survives("UpdateSlots", 1, func() (apiclient.DeviceResult, error) { return r.api.HouseholdLeave(sam.ctx, sam.ID, r.house) })
	if r.state(sam) != "none" {
		t.Error("the membership should be gone", r.state(sam))
	}

	owner := members(apiclient.HouseholdMembersForm{Owner: &apiclient.HouseholdOwnerForm{UserID: kim.ID, Owner: true}, Current: testPassword})
	r.breaks("GetHouseholdMember", 2, owner)
	r.breaks("GetTOTP", 1, owner)
	r.breaks("SetHouseholdMemberOwner", 1, owner)
	r.breaks("GetHouseholdMember", 2, members(apiclient.HouseholdMembersForm{Remove: kim.ID}))

	add := func() error {
		return done(r.api.AdminHouseholdMembers(r.ctx(), r.house, apiclient.HouseholdMembersForm{Add: "sam"}))
	}
	r.breaks("ListUsers", 1, add)
	r.breaks("InviteHouseholdMember", 1, add)

}

func TestCreatingHouseholdsAndSettingsFailCleanly(t *testing.T) {
	r := newFaultRig(t)
	create := func() error {
		return done(r.api.AdminCreateHousehold(r.ctx(), apiclient.HouseholdForm{Name: "x", FirstOwner: "sam"}))
	}
	r.breaks("ListUsers", 1, create)
	r.breaks("CreateHousehold", 1, create)
	settings := func() error {
		return done(r.api.AdminHouseholdSettings(r.ctx(), apiclient.HouseholdSettingsForm{Creation: apiclient.HouseholdsByUsers}))
	}
	r.breaks("PutSetting", 1, settings)
	r.breaks("GetSetting", 1, settings)
	// Every setting read by a reload can fail it, the household one too.
	for k := 2; ; k++ {
		r.faults.set("GetSetting", k)
		err := settings()
		r.faults.set("", 0)
		if err == nil {
			break
		}
		if !errors.Is(err, apiclient.ErrUnavailable) || k > 200 {
			t.Fatal(k, err)
		}
	}
	if page, err := r.api.AdminHouseholds(r.ctx()); err != nil || page.Creation != apiclient.HouseholdsByUsers {
		t.Fatal(page, err)
	}
	pat := r.person("pat")
	mine := func() error { return done(r.api.CreateHousehold(pat.ctx, pat.ID, "Mine")) }
	r.breaks("CreateHousehold", 1, mine)
	r.breaks("ListUserHouseholdMemberships", 1, mine)
	r.breaks("ListHouseholds", 1, mine)
	r.usersMayCreate(t)
	r.breaks("ListHouseholds", 1, func() error { return done(r.api.Households(pat.ctx, pat.ID)) })
	// Taking it back fails too: only logged.
	r.faults.set("ListUserHouseholdMemberships", 1)
	r.faults.from["DeleteHousehold"] = 1
	if err := mine(); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Error(err)
	}
	r.faults.set("", 0)
}

func TestEnrolmentFailsCleanly(t *testing.T) {
	r := newFaultRig(t)
	ctx := context.Background()
	alex := r.asked(r.alex.User, r.house)
	n := 0
	fresh := func(model string) func() error {
		return func() error {
			n++
			// Today's limits are not what is tested here.
			if err := r.st.ExecForTests(ctx, "DELETE FROM audit_log"); err != nil {
				t.Fatal(err)
			}
			_, _, err := r.b.yowEnrol(ctx, alex, parsedRecord(t, model, "02:00:00:00:02:"+strconv.Itoa(10+n)), "", "")
			return err
		}
	}
	fails := func(method string, k int, call func() error) {
		t.Helper()
		r.faults.set(method, k)
		defer r.faults.set("", 0)
		if err := call(); !errors.Is(err, errFault) {
			t.Errorf("%s (call %d): %v", method, k, err)
		}
	}
	fails("GetHouseholdMember", 1, fresh("WBS13"))
	fails("AddAuditEventCapped", 2, fresh("WBS13"))
	fails("CreateSharedDevice", 1, fresh("WBS13"))
	r.faults.set("CreateSharedDevice", 1)
	r.faults.from["DeleteAuditEvent"] = 1
	if err := fresh("WBS13")(); !errors.Is(err, errFault) {
		t.Error(err)
	}
	r.faults.set("", 0)
	fails("ScaleByDevice", 1, fresh("WBS06"))
	fails("AddAuditEventCapped", 3, fresh("WBS06"))
	// The places of a new scale are only logged: the next weigh-in or a binding gives them.
	for _, m := range []string{"ListHouseholdMembers", "GetUser", "UpdateSlots"} {
		r.faults.set(m, 1)
		if err := fresh("WBS13")(); err != nil {
			t.Error(m, err)
		}
		r.faults.set("", 0)
	}
	// Telling the owners of a scale about another household's try is only logged.
	bo, other := r.ownerOfAHome("bo")
	rec := parsedRecord(t, "WBS13", devScaleMAC)
	for _, m := range []string{"ListHouseholdMembers", "AddDeviceNotice"} {
		r.faults.set(m, 1)
		if _, _, err := r.b.yowEnrol(ctx, r.asked(bo, other), rec, "", ""); !errors.Is(err, yowRegisteredMsg) {
			t.Error(m, err)
		}
		r.faults.set("", 0)
		if err := r.st.ExecForTests(ctx, "DELETE FROM audit_log WHERE action = '"+auditYowElsewhere+"'"); err != nil {
			t.Fatal(err)
		}
	}
	r.faults.set("AddAuditEventCapped", 2)
	if _, _, err := r.b.yowEnrol(ctx, r.asked(bo, other), rec, "", ""); !errors.Is(err, yowRegisteredMsg) {
		t.Error(err)
	}
	r.faults.set("", 0)
}

func TestOwnerViewsOfOddScales(t *testing.T) {
	r := newFaultRig(t)
	ctx := context.Background()
	// A device of the household that is no YOW scale has nothing more to show and cannot be captured.
	d, err := r.st.CreateSharedDevice(ctx, models.SharedDevice{Kind: "other", Label: "Plain", HouseholdID: r.house})
	if err != nil {
		t.Fatal(err)
	}
	v, err := r.api.Household(r.alex.ctx, r.alex.ID, r.house)
	if err != nil || len(v.Scales) != 3 || v.Scales[2].CaptureState != "" {
		t.Fatal(v.Scales, err)
	}
	res, err := r.api.HouseholdCapture(r.alex.ctx, r.alex.ID, r.house, d.ID)
	want(t, "capture of no scale", res, err, 404, false)
	// The members of a device that is gone are none.
	if got, err := (yowMembers{r.b}).Active(ctx, 999); err != nil || len(got) != 0 {
		t.Error(got, err)
	}
	// Telling the members about a removed scale is only logged.
	r.survives("ListHouseholdMembers", 1, func() (apiclient.DeviceResult, error) {
		return r.api.HouseholdDeleteScale(r.alex.ctx, r.alex.ID, r.house, r.scale, testPassword)
	})
	// Without the YOW tables a household has no scales to look after.
	yow := r.b.yow
	r.b.yow = nil
	defer func() { r.b.yow = yow }()
	res, err = r.api.HouseholdSaveScale(r.alex.ctx, r.alex.ID, r.house, r.body, apiclient.YOWScaleForm{Label: "x"})
	want(t, "no yow", res, err, 404, false)
	if v, err = r.api.Household(r.alex.ctx, r.alex.ID, r.house); err != nil || len(v.Scales) != 2 {
		t.Error(v.Scales, err)
	}
}

func TestBindingAndTheAdministratorsViewFailCleanly(t *testing.T) {
	r := newFaultRig(t)
	ctx := context.Background()
	sc := r.enroll("WBS13", "02:00:00:00:00:71", "Free").ID
	stranger := r.user("stranger", false)
	if err := r.reg.ReplaceSlots(ctx, sc, []yowstore.Slot{{DeviceID: sc, YOWUserID: 1, UserID: stranger.ID, ShortName: "S"}}); err != nil {
		t.Fatal(err)
	}
	bind := func() error { return done(r.api.AdminYOWBind(r.ctx(), sc, r.house)) }
	for _, m := range []string{"GetSharedDevice", "GetHousehold", "TrimUnattributedRefs", "BindSharedDevice"} {
		r.breaks(m, 1, bind)
	}
	// Bound by now if these fail: binding again repairs it.
	for _, m := range []string{"ListHouseholdMembers", "ListSlots", "UpdateSlots", "GetUser"} {
		k := 1
		if m == "GetUser" {
			k = 2
		}
		r.breaks(m, k, bind)
	}
	for k := 2; k <= 3; k++ { // the reads of the sweep before the places are filled, and of the filling
		r.breaks("ListHouseholdMembers", k, bind)
	}
	if err := bind(); err != nil {
		t.Fatal(err)
	}
	r.breaks("GetSharedDevice", 2, func() error { return done(r.api.AdminYOWSaveSlots(r.ctx(), sc, nil)) })
	// A pending invitation is not a member on the administrator's page.
	r.invite(r.alex, "stranger")
	list, err := r.api.AdminYOWScales(r.ctx())
	if err != nil || len(list[0].Members) != 3 {
		t.Fatal(list, err)
	}
	page, err := r.api.Devices(apiclient.WithRequest(ctx, apiclient.Request{Cookie: r.cookie}), r.admin.ID)
	if err != nil || len(page.Devices) != 0 {
		t.Fatal(page, err)
	}
	pat := r.person("pat")
	r.invite(r.alex, "pat")
	if page, err = r.api.Devices(pat.ctx, pat.ID); err != nil || len(page.Devices) != 0 {
		t.Fatal(page, err)
	}
	// A scale that somebody else enrolled a moment ago is refused to the administrator too.
	r.b.yow.stores.Registry = late{r.b.yow.stores.Registry}
	res, err := r.api.AdminYOWEnroll(r.ctx(), apiclient.YOWEnrollForm{Device: yowRecord(t, "WBS13", devScaleMAC, nil), Current: testPassword})
	if err != nil || res.Scale != nil || res.Message != string(yowRegisteredMsg) {
		t.Fatal(res, err)
	}
	w := httptest.NewRecorder()
	r.b.internalAdminSaveFirmware(w, httptest.NewRequest("POST", "/", nil), r.admin)
	if w.Code != http.StatusBadRequest {
		t.Error(w.Code)
	}
}
