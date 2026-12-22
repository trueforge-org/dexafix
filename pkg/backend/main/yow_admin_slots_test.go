package mainbackend

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

func TestAdminPutsPeopleOnASlotAndAddsThemAsMembers(t *testing.T) {
	r := newAdminRig(t)
	sc := r.enroll("WBS04", "02:00:00:00:00:04", "Gym")
	ana, ben := r.user("ana", false), r.user("ben", false)
	ctx := context.Background()
	if err := r.st.UpdateUserProfile(ctx, ana.ID, "ana", "Ana", "Jones", "", nil); err != nil {
		t.Fatal(err)
	}
	res, err := r.api.AdminYOWSaveSlots(r.ctx(), sc.ID, []apiclient.YOWSlot{
		{Username: "Ana", ShortName: "an", Screens: "2,3,12"},
		{UserID: ben.ID, YOWUserID: 5, ShortName: "BEN"},
	})
	if err != nil || res.Scale == nil || len(res.Scale.Slots) != 2 || !strings.Contains(res.Message, "2 of them were added") {
		t.Fatal(res, err)
	}
	s := res.Scale.Slots
	if s[0].YOWUserID != 1 && s[1].YOWUserID != 1 || res.Scale.Slots[0].Name == "" || !hasName(s, "Ana Jones") || !hasName(s, "ben") {
		t.Fatalf("%+v", s)
	}
	// The first member is the owner, the next is not; both are active and the admin added them.
	ma, _ := r.st.GetDeviceMember(ctx, sc.ID, ana.ID)
	mb, _ := r.st.GetDeviceMember(ctx, sc.ID, ben.ID)
	if !ma.Owner || mb.Owner || ma.State != models.DeviceMemberActive || mb.State != models.DeviceMemberActive || ma.InvitedBy == nil || *ma.InvitedBy != r.admin.ID {
		t.Fatalf("%+v %+v", ma, mb)
	}
	events, _ := r.st.ListAuditEvents(ctx, store.AuditFilter{})
	var added int
	for _, e := range events {
		if e.Action == auditYowMember {
			added++
		}
	}
	if added != 2 {
		t.Fatalf("%d member events", added)
	}
	// A recognition weight survives a save that keeps the person in the same slot.
	if err := r.reg.UpdateReference(ctx, sc.ID, 1, `{"kg":80,"at":1}`); err != nil {
		t.Fatal(err)
	}
	res, err = r.api.AdminYOWSaveSlots(r.ctx(), sc.ID, []apiclient.YOWSlot{{UserID: ana.ID, YOWUserID: 1, ShortName: "AN"}})
	if err != nil || strings.Contains(res.Message, "added") || len(res.Scale.Slots) != 1 {
		t.Fatal(res, err)
	}
	sl, _ := r.reg.ListSlots(ctx, sc.ID)
	if len(sl) != 1 || sl[0].Reference == "" {
		t.Fatalf("%+v", sl)
	}
	// Emptying the slots keeps the members.
	if res, err = r.api.AdminYOWSaveSlots(r.ctx(), sc.ID, nil); err != nil || len(res.Scale.Slots) != 0 {
		t.Fatal(res, err)
	}
	if _, err := r.st.GetDeviceMember(ctx, sc.ID, ben.ID); err != nil {
		t.Fatal("a member was removed with the slot", err)
	}
}

func TestSlotRefusalsAreMessagesAndChangeNothing(t *testing.T) {
	r := newAdminRig(t)
	sc := r.enroll("WBS13", "02:00:00:00:00:01", "Bathroom")
	ana, pen, dec := r.user("ana", false), r.user("pen", false), r.user("dec", false)
	ctx := context.Background()
	if err := r.st.InviteDeviceMember(ctx, models.DeviceMember{DeviceID: sc.ID, UserID: pen.ID, State: models.DeviceMemberPending, InvitedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.InviteDeviceMember(ctx, models.DeviceMember{DeviceID: sc.ID, UserID: dec.ID, State: models.DeviceMemberPending, InvitedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.DeclineDeviceInvite(ctx, sc.ID, dec.ID); err != nil {
		t.Fatal(err)
	}
	cases := map[string][]apiclient.YOWSlot{
		"unknown name": {{Username: "nobody", ShortName: "N"}},
		"no name":      {{ShortName: "N"}},
		"unknown id":   {{UserID: 9999, ShortName: "N"}},
		"pending":      {{UserID: pen.ID, ShortName: "P"}},
		"declined":     {{UserID: dec.ID, ShortName: "D"}},
		"bad short":    {{UserID: ana.ID, ShortName: "LONG"}},
		"duplicate":    {{UserID: ana.ID, ShortName: "A"}, {Username: "ana", ShortName: "B"}},
		"screens":      {{UserID: ana.ID, ShortName: "A", Screens: "2,3"}},
		"nine people":  make([]apiclient.YOWSlot, 9),
	}
	for name, in := range cases {
		res, err := r.api.AdminYOWSaveSlots(r.ctx(), sc.ID, in)
		if err != nil || res.Scale != nil || res.Message == "" {
			t.Errorf("%s: %+v %v", name, res, err)
		}
	}
	if _, err := r.st.GetDeviceMember(ctx, sc.ID, ana.ID); err == nil {
		t.Fatal("a refused change added a member")
	}
	if _, err := r.api.AdminYOWSaveSlots(r.ctx(), 9999, nil); !apiclient.IsCode(err, apiclient.CodeNotFound) {
		t.Fatalf("unknown scale: %v", err)
	}
	if code, _, err := r.rawDo("POST", "/admin/yow/scales/1/slots", "{"); err != nil || code != 400 {
		t.Fatal(code, err)
	}
}

func TestCaptureIsQueuedOnceAndNotAgainWithinTenMinutes(t *testing.T) {
	r := newAdminRig(t)
	sc := r.enroll("WS30", "02:00:00:00:00:01", "Bathroom")
	ctx := context.Background()
	res, err := r.api.AdminYOWCapture(r.ctx(), sc.ID)
	if err != nil || !strings.Contains(res.Message, "queued") {
		t.Fatal(res, err)
	}
	if got, _ := r.reg.ScaleByDevice(ctx, sc.ID); got.CaptureState != "pending" {
		t.Fatalf("%q", got.CaptureState)
	}
	if res, _ = r.api.AdminYOWCapture(r.ctx(), sc.ID); !strings.Contains(res.Message, "already waiting") {
		t.Fatal(res)
	}
	if err := r.reg.SetCaptured(ctx, sc.ID, "{}", time.Now()); err != nil {
		t.Fatal(err)
	}
	if res, _ = r.api.AdminYOWCapture(r.ctx(), sc.ID); !strings.Contains(res.Message, "10 minutes") {
		t.Fatal(res)
	}
	list, _ := r.api.AdminYOWScales(r.ctx())
	if list[0].Capture.State != "captured" || list[0].Capture.At == "" {
		t.Fatalf("%+v", list[0].Capture)
	}
	if _, err := r.api.AdminYOWCapture(r.ctx(), 9999); !apiclient.IsCode(err, apiclient.CodeNotFound) {
		t.Fatalf("unknown: %v", err)
	}
}

func TestDeletingAScaleNeedsThePasswordAndKeepsTheReadings(t *testing.T) {
	r := newAdminRig(t)
	sc := r.enroll("WBS13", "02:00:00:00:00:01", "Bathroom")
	ctx := context.Background()
	if _, err := r.api.AdminYOWDeleteScale(r.ctx(), sc.ID, apiclient.YOWDeleteForm{Current: "wrong"}); err == nil {
		t.Fatal("deleted with a wrong password")
	}
	if _, err := r.reg.ScaleByDevice(ctx, sc.ID); err != nil {
		t.Fatal("the scale went away anyway")
	}
	res, err := r.api.AdminYOWDeleteScale(r.ctx(), sc.ID, apiclient.YOWDeleteForm{Current: testPassword})
	if err != nil || !strings.Contains(res.Message, "removed") {
		t.Fatal(res, err)
	}
	if _, err := r.reg.ScaleByDevice(ctx, sc.ID); err == nil {
		t.Fatal("the scale is still there")
	}
	if _, err := r.st.GetSharedDevice(ctx, sc.ID); err == nil {
		t.Fatal("the device is still there")
	}
	if _, err := r.api.AdminYOWDeleteScale(r.ctx(), sc.ID, apiclient.YOWDeleteForm{Current: testPassword}); !apiclient.IsCode(err, apiclient.CodeNotFound) {
		t.Fatalf("twice: %v", err)
	}
}

func TestAScaleOfAnUnknownModelStillListsAndAScaleWithoutADeviceDoesNot(t *testing.T) {
	r := newAdminRig(t)
	dev, _ := r.st.CreateSharedDevice(context.Background(), models.SharedDevice{Kind: yowDeviceKind, Label: "Old", Enabled: true})
	if err := r.reg.UpsertScale(context.Background(), yowstore.Scale{DeviceID: dev.ID, MAC: "AABBCCDDEEFF", Model: "XYZ", Secret: "0123456789abcdef"}); err != nil {
		t.Fatal(err)
	}
	list, err := r.api.AdminYOWScales(r.ctx())
	if err != nil || len(list) != 1 || list[0].ModelLabel != "XYZ" || list[0].Transport != "" {
		t.Fatal(list, err)
	}
}

// Every store call of a handler that can fail answers an error and changes nothing the page shows.
func TestStoreFailuresOfTheScalePagesAreErrors(t *testing.T) {
	r := newAdminRig(t)
	sc := r.enroll("WBS13", "02:00:00:00:00:01", "Bathroom")
	r.user("ana", false)
	body := r.enroll("WBS06", "02:00:00:00:00:06", "Body")
	good := yowRecord(t, "WBS13", "02:00:00:00:00:09", nil)
	known := yowRecord(t, "WBS13", "02:00:00:00:00:01", nil)
	wbs06 := yowRecord(t, "WBS06", "02:00:00:00:00:0a", nil)
	enrolNew := func(rec []byte) func() error {
		return func() error {
			_, err := r.api.AdminYOWEnroll(r.ctx(), apiclient.YOWEnrollForm{Device: rec, Current: testPassword})
			return err
		}
	}
	slots := func() error {
		_, err := r.api.AdminYOWSaveSlots(r.ctx(), sc.ID, []apiclient.YOWSlot{{Username: "ana", ShortName: "A"}})
		return err
	}
	cases := []struct {
		name  string
		fault string
		from  int
		do    func() error
	}{
		{"list scales", "ListScales", 1, func() error { _, err := r.api.AdminYOWScales(r.ctx()); return err }},
		{"list devices", "ListSharedDevices", 1, func() error { _, err := r.api.AdminYOWScales(r.ctx()); return err }},
		{"list users", "ListUsers", 1, func() error { _, err := r.api.AdminYOWScales(r.ctx()); return err }},
		{"list slots", "ListSlots", 1, func() error { _, err := r.api.AdminYOWScales(r.ctx()); return err }},
		{"list members", "ListDeviceMembers", 1, func() error { _, err := r.api.AdminYOWScales(r.ctx()); return err }},
		{"enrol: find by mac", "ScaleByMAC", 1, enrolNew(good)},
		{"enrol: known device", "GetSharedDevice", 1, enrolNew(known)},
		{"enrol: update device", "UpdateSharedDevice", 1, enrolNew(known)},
		{"enrol: create device", "CreateSharedDevice", 1, enrolNew(good)},
		{"enrol: upsert", "UpsertScale", 1, enrolNew(good)},
		{"enrol: sessions", "DeleteDeviceSessions", 1, enrolNew(good)},
		{"enrol: queue capture", "SetCaptureState", 1, enrolNew(wbs06)},
		{"enrol: view scale", "ScaleByDevice", 1, enrolNew(good)},
		{"enrol: view device", "GetSharedDevice", 1, enrolNew(good)},
		{"enrol: view slots", "ListSlots", 1, enrolNew(good)},
		{"enrol: view users", "ListUsers", 1, enrolNew(good)},
		{"enrol: view members", "ListDeviceMembers", 1, enrolNew(good)},
		{"save: find", "ScaleByDevice", 1, func() error {
			_, err := r.api.AdminYOWSaveScale(r.ctx(), sc.ID, apiclient.YOWScaleForm{Label: "x", Enabled: true})
			return err
		}},
		{"save: update", "UpdateSharedDevice", 1, func() error {
			_, err := r.api.AdminYOWSaveScale(r.ctx(), sc.ID, apiclient.YOWScaleForm{Label: "x", Enabled: true})
			return err
		}},
		{"save: sessions", "DeleteDeviceSessions", 1, func() error {
			_, err := r.api.AdminYOWSaveScale(r.ctx(), sc.ID, apiclient.YOWScaleForm{Label: "x"})
			return err
		}},
		{"capture: queue", "SetCaptureState", 1, func() error { _, err := r.api.AdminYOWCapture(r.ctx(), body.ID); return err }},
		{"slots: find", "ScaleByDevice", 1, slots},
		{"slots: users", "ListUsers", 1, slots},
		{"slots: members", "ListDeviceMembers", 1, slots},
		{"slots: old slots", "ListSlots", 1, slots},
		{"slots: add member", "InviteDeviceMember", 1, slots},
		{"slots: replace", "ReplaceSlots", 1, slots},
		{"slots: view scale", "ScaleByDevice", 2, slots},
		{"slots: view device", "GetSharedDevice", 1, slots},
		{"slots: view slots", "ListSlots", 2, slots},
		{"slots: view users", "ListUsers", 2, slots},
		{"delete: scale", "DeleteScale", 1, func() error {
			_, err := r.api.AdminYOWDeleteScale(r.ctx(), sc.ID, apiclient.YOWDeleteForm{Current: testPassword})
			return err
		}},
		{"delete: device", "DeleteSharedDevice", 1, func() error {
			_, err := r.api.AdminYOWDeleteScale(r.ctx(), sc.ID, apiclient.YOWDeleteForm{Current: testPassword})
			return err
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before, _ := r.st.ListSharedDevices(context.Background())
			r.faults.set(c.fault, c.from)
			err := c.do()
			r.faults.set("none", 1)
			if err == nil {
				t.Fatal("the failure was not reported")
			}
			if c.name == "enrol: upsert" { // a failed insert of the scale leaves no device without a scale behind
				if after, _ := r.st.ListSharedDevices(context.Background()); len(after) != len(before) {
					t.Fatalf("%d devices before, %d after", len(before), len(after))
				}
			}
		})
	}
}

func hasName(slots []apiclient.YOWSlot, name string) bool {
	for _, s := range slots {
		if s.Name == name {
			return true
		}
	}
	return false
}

func TestAnAdministratorCannotPutANinthMemberOnAScale(t *testing.T) {
	r := newDevRig(t)
	for i := range store.MaxActiveDeviceMembers {
		r.join(r.person("m"+strconv.Itoa(i)), i == 0)
	}
	late := r.person("late")
	res, err := r.api.AdminYOWSaveSlots(r.ctx(), r.scale, []apiclient.YOWSlot{{Username: "late", ShortName: "L"}})
	if err != nil || res.Scale != nil || !strings.Contains(res.Message, "at most 8 members") || r.state(late) != "none" {
		t.Fatalf("%+v %v %s", res, err, r.state(late))
	}
	// Somebody joined between the count and the insert: the store refuses.
	r.b.store = fullStore{r.b.store}
	if err := r.st.RemoveDeviceMember(context.Background(), r.scale, r.user("m7b", false).ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	scale2 := r.enroll("WBS13", "020000000002", "Attic").ID
	res, err = r.api.AdminYOWSaveSlots(r.ctx(), scale2, []apiclient.YOWSlot{{Username: "late", ShortName: "L"}})
	if err != nil || res.Scale != nil || !strings.Contains(res.Message, "at most 8 members") {
		t.Fatalf("%+v %v", res, err)
	}
	v, err := r.api.AdminYOWScales(r.ctx())
	if err != nil || len(v[0].Members) != store.MaxActiveDeviceMembers || !slices.ContainsFunc(v[0].Members, func(m apiclient.YOWMember) bool { return m.Owner && m.Username == "m0" }) {
		t.Fatalf("%+v %v", v, err)
	}
}

type fullStore struct{ store.Store }

func (fullStore) InviteDeviceMember(context.Context, models.DeviceMember) error {
	return store.ErrDeviceFull
}
