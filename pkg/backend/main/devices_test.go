package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	bodybackend "github.com/trueforge-org/dexafix/pkg/backend/body"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/shared/inproc"
	"github.com/trueforge-org/dexafix/pkg/store"
	scalebackend "github.com/trueforge-org/dexafix/pkg/withings/backend"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

// The tests of the owners and members of a shared device (design section 14, "owners"). They run
// over a real TCP split: the web process's client against the backend's internal API.

const devScaleMAC = "020000000001"

type person struct {
	models.User
	ctx context.Context
}

type devRig struct {
	*adminRig
	scale int64
}

// newDevRig is an adminRig with one enrolled scale.
func newDevRig(t *testing.T) *devRig {
	t.Helper()
	r := newAdminRig(t)
	return &devRig{adminRig: r, scale: r.enroll("WBS13", devScaleMAC, "Bathroom").ID}
}

// person makes a user who is signed in and has a password.
func (r *devRig) person(name string) person {
	r.t.Helper()
	ctx := context.Background()
	u := r.user(name, false)
	hash, _ := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err := r.st.PutIdentity(ctx, models.Identity{UserID: u.ID, Provider: models.ProviderLocal, Subject: localSubject(u.ID), Secret: string(hash)}); err != nil {
		r.t.Fatal(err)
	}
	token := "session-of-" + name + "-0123456789abcdef"
	if err := r.st.CreateSession(ctx, hashToken(token), u.ID, "test", time.Now().Add(time.Hour)); err != nil {
		r.t.Fatal(err)
	}
	return person{u, apiclient.WithRequest(ctx, apiclient.Request{Cookie: sessionCookie + "=" + token, ClientIP: "203.0.113.8", Host: "dexa.example.com", Secure: true})}
}

func (r *devRig) join(p person, owner bool) {
	r.t.Helper()
	if err := r.st.InviteDeviceMember(context.Background(), models.DeviceMember{DeviceID: r.scale, UserID: p.ID, Owner: owner, State: models.DeviceMemberActive}); err != nil {
		r.t.Fatal(err)
	}
}

// household is an owner and two members of the scale.
func (r *devRig) household() (alex, sam, kim person) {
	alex, sam, kim = r.person("alex"), r.person("sam"), r.person("kim")
	r.join(alex, true)
	r.join(sam, false)
	r.join(kim, false)
	return
}

func devGroupOf(ext string, at time.Time, kg float64) models.UnattributedGroup {
	fat := 20.0
	rd := models.ScaleReading{MeasuredAt: at, WeightKg: &kg, FatRatioPct: &fat, Source: "yow", Method: models.MethodScale, ExternalID: &ext, Device: &models.DeviceRef{ID: devScaleMAC}}
	return models.UnattributedGroup{Reading: &rd, Measurements: []models.Measurement{{
		MeasuredAt: at, Source: "yow", Method: models.MethodScale, ExternalID: ext, Values: map[string]float64{"weight_kg": kg}, Device: &models.DeviceRef{ID: devScaleMAC},
	}}}
}

// weigh imports weigh-ins of the scale for a person and returns the reading ids, newest first.
func (r *devRig) weigh(p person, at time.Time, kg float64, exts ...string) []int64 {
	r.t.Helper()
	req := bodyapi.ReconcileRequest{Source: "yow", DeviceRef: bodyapi.DeviceRef(r.scale)}
	for i, e := range exts {
		g := devGroupOf(e, at.Add(-time.Duration(i)*24*time.Hour), kg)
		req.Fetched = append(req.Fetched, *g.Reading)
		req.Measurements = append(req.Measurements, g.Measurements...)
		req.Seen = append(req.Seen, e)
	}
	if _, err := r.b.body.Reconcile(context.Background(), p.User, req); err != nil {
		r.t.Fatal(err)
	}
	var out []int64
	for _, x := range r.readings(p) {
		out = append(out, x.ID)
	}
	return out
}

func (r *devRig) readings(p person) []models.ScaleReading {
	r.t.Helper()
	rs, _, err := r.b.body.Readings(context.Background(), p.User, bodyapi.Page{})
	if err != nil {
		r.t.Fatal(err)
	}
	return rs
}

// park stores an unassigned weigh-in with its pointer.
func (r *devRig) park(ext string, at time.Time, kg float64, candidates ...person) int64 {
	r.t.Helper()
	ctx := context.Background()
	id, err := r.b.body.c.AddUnattributed(ctx, bodyapi.DeviceRef(r.scale), bodyapi.UnattributedInput{MeasuredAt: at, Group: devGroupOf(ext, at, kg)})
	if err != nil {
		r.t.Fatal(err)
	}
	var ids []int64
	for _, c := range candidates {
		ids = append(ids, c.ID)
	}
	if err := r.st.AddUnattributedRef(ctx, models.UnattributedRef{ID: id, DeviceID: r.scale, MeasuredAt: at, Candidates: ids}); err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *devRig) notices(p person) []string {
	r.t.Helper()
	ns, err := r.st.ListDeviceNotices(context.Background(), p.ID, false, 100)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []string
	for _, n := range ns {
		out = append(out, n.Text)
	}
	return out
}

func (r *devRig) events(action string) []models.AuditEvent {
	r.t.Helper()
	all, err := r.st.ListAuditEvents(context.Background(), store.AuditFilter{Limit: 1000})
	if err != nil {
		r.t.Fatal(err)
	}
	return slices.DeleteFunc(all, func(e models.AuditEvent) bool { return e.Action != action })
}

func (r *devRig) state(p person) string {
	m, err := r.st.GetDeviceMember(context.Background(), r.scale, p.ID)
	if errors.Is(err, store.ErrNotFound) {
		return "none"
	}
	if err != nil {
		r.t.Fatal(err)
	}
	if m.Owner {
		return "owner-" + m.State
	}
	return m.State
}

func (r *devRig) slotOf(p person) *yowstore.Slot {
	r.t.Helper()
	slots, err := r.reg.ListSlots(context.Background(), r.scale)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, s := range slots {
		if s.UserID == p.ID {
			return &s
		}
	}
	return nil
}

// want checks an answer: a status (0 is success) and, on success, whether it was refused.
func want(t *testing.T, what string, res apiclient.DeviceResult, err error, status int, refused bool) {
	t.Helper()
	if apiclient.StatusOf(err) != status || (status == 0 && err != nil) || res.Refused != refused {
		t.Errorf("%s: %+v %v, want status %d refused %v", what, res, err, status, refused)
	}
}

var devNow = time.Now().Add(-48 * time.Hour).UTC().Truncate(time.Second)

func TestAnInvitationNeedsTheAnswerOfTheInvitedAndSaysNothingAboutWhoExists(t *testing.T) {
	r := newDevRig(t)
	alex, sam := r.person("alex"), r.person("sam")
	r.join(alex, true)
	invite := func(login string) (apiclient.DeviceResult, error) {
		return r.api.DeviceMembers(alex.ctx, alex.ID, r.scale, apiclient.DeviceMembersForm{Invite: login})
	}
	existing, err1 := invite("SAM")
	missing, err2 := invite("nobody")
	mail, err3 := invite("nobody@example.com")
	again, err4 := invite("sam")
	member, err5 := invite("alex")
	for _, x := range []struct {
		res apiclient.DeviceResult
		err error
	}{{existing, err1}, {missing, err2}, {mail, err3}, {again, err4}, {member, err5}} {
		if x.err != nil || x.res != (apiclient.DeviceResult{Message: inviteSent}) {
			t.Errorf("invite: %+v %v", x.res, x.err)
		}
	}
	// Nothing the owner can read differs: no pending member, and no target on their audit events.
	view, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
	if err != nil || len(view.Members) != 1 {
		t.Fatalf("view: %+v %v", view, err)
	}
	for _, e := range r.events(auditDeviceInvite) {
		if e.TargetID != nil {
			t.Errorf("the owner's event names a target: %+v", e)
		}
	}
	if n := r.events(auditDeviceInvited); len(n) != 1 || n[0].ActorID != nil || *n[0].TargetID != sam.ID {
		t.Errorf("invitee events: %+v", n)
	}
	if r.state(sam) != models.DeviceMemberPending || len(r.notices(sam)) != 1 || r.slotOf(sam) != nil {
		t.Errorf("sam: %s %v", r.state(sam), r.notices(sam))
	}
	// A pending member sees the invitation only, and can do nothing with the device.
	page, err := r.api.Devices(sam.ctx, sam.ID)
	if err != nil || len(page.Invites) != 1 || page.Invites[0].InvitedBy != "alex" || page.Invites[0].Label != "Bathroom" || len(page.Devices) != 0 || len(page.Notices) != 1 {
		t.Fatalf("page: %+v %v", page, err)
	}
	res, err := r.api.DeviceLeave(sam.ctx, sam.ID, r.scale)
	want(t, "leave while pending", res, err, 404, false)
	res, err = r.api.DeviceInviteAnswer(sam.ctx, sam.ID, r.scale, "maybe")
	want(t, "unknown action", res, err, 0, true)
	res, err = r.api.DeviceInviteAnswer(sam.ctx, sam.ID, r.scale, apiclient.DeviceAccept)
	want(t, "accept", res, err, 0, false)
	if r.state(sam) != models.DeviceMemberActive || r.slotOf(sam) == nil || r.slotOf(sam).ShortName != "SAM" {
		t.Fatalf("after accept: %s %+v", r.state(sam), r.slotOf(sam))
	}
	if e := r.events(auditDeviceAccept); len(e) != 1 || *e[0].ActorID != sam.ID || *e[0].TargetID != alex.ID {
		t.Errorf("accept events: %+v", e)
	}
	res, err = r.api.DeviceInviteAnswer(sam.ctx, sam.ID, r.scale, apiclient.DeviceAccept)
	want(t, "accept twice", res, err, 404, false)
	res, err = r.api.DeviceInviteAnswer(sam.ctx, sam.ID, r.scale, apiclient.DeviceDecline)
	want(t, "decline when active", res, err, 404, false)
	page, err = r.api.Devices(sam.ctx, sam.ID)
	if err != nil || len(page.Devices) != 1 || page.Devices[0].ShortName != "SAM" || page.Devices[0].Owner {
		t.Errorf("page after: %+v %v", page, err)
	}
}

func TestADeclinedInvitationLeavesNoMember(t *testing.T) {
	r := newDevRig(t)
	alex, sam := r.person("alex"), r.person("sam")
	r.join(alex, true)
	if _, err := r.api.DeviceMembers(alex.ctx, alex.ID, r.scale, apiclient.DeviceMembersForm{Invite: "sam"}); err != nil {
		t.Fatal(err)
	}
	res, err := r.api.DeviceInviteAnswer(sam.ctx, sam.ID, r.scale, apiclient.DeviceDecline)
	want(t, "decline", res, err, 0, false)
	if r.state(sam) != models.DeviceMemberDeclined || r.slotOf(sam) != nil {
		t.Errorf("state %s", r.state(sam))
	}
	if e := r.events(auditDeviceDecline); len(e) != 1 || e[0].TargetID != nil {
		t.Errorf("events: %+v", e)
	}
	page, err := r.api.Devices(sam.ctx, sam.ID)
	if err != nil || len(page.Invites) != 0 || len(page.Devices) != 0 {
		t.Errorf("page: %+v %v", page, err)
	}
	res, err = r.api.DeviceInviteAnswer(sam.ctx, sam.ID, 999, apiclient.DeviceAccept)
	want(t, "never invited", res, err, 404, false)
}

func TestInvitationsAreLimitedPerDayPerDeviceAndByEight(t *testing.T) {
	t.Run("ten a day per owner", func(t *testing.T) {
		r := newDevRig(t)
		alex := r.person("alex")
		r.join(alex, true)
		for i := range maxInvitesPerDay {
			res, err := r.api.DeviceMembers(alex.ctx, alex.ID, r.scale, apiclient.DeviceMembersForm{Invite: "nobody" + strconv.Itoa(i)})
			want(t, "invite", res, err, 0, false)
		}
		res, err := r.api.DeviceMembers(alex.ctx, alex.ID, r.scale, apiclient.DeviceMembersForm{Invite: "one-more"})
		want(t, "the eleventh", res, err, 429, false)
		res, err = r.api.DeviceMembers(alex.ctx, alex.ID, r.scale, apiclient.DeviceMembersForm{Invite: strings.Repeat("x", 300)})
		want(t, "too long", res, err, 0, true)
	})
	t.Run("twenty waiting per device", func(t *testing.T) {
		r := newDevRig(t)
		alex := r.person("alex")
		r.join(alex, true)
		for i := range maxPendingInvites {
			u := r.user("p"+strconv.Itoa(i), false)
			if err := r.st.InviteDeviceMember(context.Background(), models.DeviceMember{DeviceID: r.scale, UserID: u.ID, State: models.DeviceMemberPending}); err != nil {
				t.Fatal(err)
			}
		}
		res, err := r.api.DeviceMembers(alex.ctx, alex.ID, r.scale, apiclient.DeviceMembersForm{Invite: "nobody"})
		want(t, "the twenty-first", res, err, 0, true)
	})
	t.Run("eight active", func(t *testing.T) {
		r := newDevRig(t)
		alex := r.person("alex")
		r.join(alex, true)
		for i := range store.MaxActiveDeviceMembers - 1 {
			u := r.person("m" + strconv.Itoa(i))
			r.join(u, false)
		}
		late := r.person("late")
		if _, err := r.api.DeviceMembers(alex.ctx, alex.ID, r.scale, apiclient.DeviceMembersForm{Invite: "late"}); err != nil {
			t.Fatal(err)
		}
		res, err := r.api.DeviceInviteAnswer(late.ctx, late.ID, r.scale, apiclient.DeviceAccept)
		want(t, "the ninth", res, err, 0, true)
		if r.state(late) != models.DeviceMemberPending {
			t.Errorf("state %s", r.state(late))
		}
	})
}

func TestOnlyAnOwnerUsesTheOwnerRoutes(t *testing.T) {
	r := newDevRig(t)
	alex, sam, _ := r.household()
	out := r.person("out")
	calls := map[string]func(p person, userID, device int64) (apiclient.DeviceResult, error){
		"view": func(p person, u, d int64) (apiclient.DeviceResult, error) {
			_, err := r.api.OwnerDevice(p.ctx, u, d, "", "")
			return apiclient.DeviceResult{}, err
		},
		"move": func(p person, u, d int64) (apiclient.DeviceResult, error) {
			return r.api.DeviceMove(p.ctx, u, d, apiclient.DeviceMoveForm{ReadingIDs: []int64{1}, ToUserID: alex.ID, Current: testPassword})
		},
		"assign": func(p person, u, d int64) (apiclient.DeviceResult, error) {
			return r.api.DeviceAssign(p.ctx, u, d, 1, alex.ID)
		},
		"members": func(p person, u, d int64) (apiclient.DeviceResult, error) {
			return r.api.DeviceMembers(p.ctx, u, d, apiclient.DeviceMembersForm{Invite: "out"})
		},
	}
	for name, call := range calls {
		res, err := call(sam, sam.ID, r.scale)
		want(t, name+" by a member", res, err, 403, false)
		res, err = call(out, out.ID, r.scale)
		want(t, name+" by a stranger", res, err, 404, false)
		res, err = call(alex, alex.ID, r.scale+1)
		want(t, name+" on another device", res, err, 404, false)
		res, err = call(sam, alex.ID, r.scale)
		want(t, name+" as somebody else", res, err, 404, false)
		res, err = call(person{ctx: context.Background()}, alex.ID, r.scale)
		want(t, name+" without a session", res, err, 401, false)
	}
	for _, path := range []string{"/users/" + strconv.FormatInt(alex.ID, 10) + "/devices/scales/x", "/users/" + strconv.FormatInt(alex.ID, 10) + "/devices/scales/0"} {
		if err := r.api.Get(alex.ctx, path, nil); apiclient.StatusOf(err) != 404 {
			t.Errorf("%s: %v", path, err)
		}
	}
	if r.state(out) != "none" {
		t.Error("a refused call changed something")
	}
}

func TestTheLastOwnerCannotLeaveAndOwnersManageMembers(t *testing.T) {
	r := newDevRig(t)
	alex, sam, kim := r.household()
	members := func(p person, f apiclient.DeviceMembersForm) (apiclient.DeviceResult, error) {
		return r.api.DeviceMembers(p.ctx, p.ID, r.scale, f)
	}
	owner := func(p, target person, on bool) (apiclient.DeviceResult, error) {
		return members(p, apiclient.DeviceMembersForm{Owner: &apiclient.DeviceOwnerForm{UserID: target.ID, Owner: on}})
	}
	res, err := r.api.DeviceLeave(alex.ctx, alex.ID, r.scale)
	want(t, "the last owner leaves", res, err, 0, true)
	res, err = owner(alex, alex, false)
	want(t, "the last owner steps down", res, err, 0, true)
	res, err = members(alex, apiclient.DeviceMembersForm{Remove: alex.ID})
	want(t, "the last owner removes themselves", res, err, 0, true)
	res, err = members(alex, apiclient.DeviceMembersForm{})
	want(t, "no change", res, err, 0, true)
	res, err = members(alex, apiclient.DeviceMembersForm{Invite: "x", Remove: sam.ID})
	want(t, "two changes", res, err, 0, true)
	res, err = members(alex, apiclient.DeviceMembersForm{Remove: 999})
	want(t, "remove a stranger", res, err, 404, false)
	res, err = owner(alex, person{User: models.User{ID: 999}}, true)
	want(t, "promote a stranger", res, err, 404, false)
	waiting := r.person("waiting")
	if err := r.st.InviteDeviceMember(context.Background(), models.DeviceMember{DeviceID: r.scale, UserID: waiting.ID, State: models.DeviceMemberPending}); err != nil {
		t.Fatal(err)
	}
	res, err = owner(alex, waiting, true)
	want(t, "promote a pending invitation", res, err, 404, false)

	res, err = owner(alex, sam, true)
	want(t, "promote", res, err, 0, false)
	res, err = owner(alex, alex, false)
	want(t, "step down", res, err, 0, false)
	res, err = owner(sam, alex, true)
	want(t, "promote back", res, err, 0, false)
	res, err = owner(sam, alex, false)
	want(t, "demote", res, err, 0, false)
	if got := r.notices(alex); len(got) != 2 || !strings.HasPrefix(got[0], "You are no longer an owner") || !strings.HasPrefix(got[1], "You are now an owner") {
		t.Errorf("alex notices: %q", got)
	}
	res, err = r.api.DeviceLeave(alex.ctx, alex.ID, r.scale)
	want(t, "leave", res, err, 0, false)
	if r.state(alex) != "none" || !slices.ContainsFunc(r.notices(sam), func(s string) bool { return strings.HasPrefix(s, "alex left") }) {
		t.Errorf("after leaving: %s %v", r.state(alex), r.notices(sam))
	}

	// Removing a member takes their place on the scale.
	res, err = members(sam, apiclient.DeviceMembersForm{Slot: &apiclient.DeviceSlotForm{UserID: kim.ID, ShortName: "ki"}})
	want(t, "slot", res, err, 0, false)
	if r.slotOf(kim) == nil || r.slotOf(kim).ShortName != "KI" {
		t.Fatalf("slot: %+v", r.slotOf(kim))
	}
	res, err = members(sam, apiclient.DeviceMembersForm{Remove: kim.ID})
	want(t, "remove", res, err, 0, false)
	if r.state(kim) != "none" || r.slotOf(kim) != nil || len(r.notices(kim)) != 1 {
		t.Errorf("after removal: %s %+v %v", r.state(kim), r.slotOf(kim), r.notices(kim))
	}
	res, err = members(sam, apiclient.DeviceMembersForm{Slot: &apiclient.DeviceSlotForm{UserID: kim.ID, ShortName: "ki"}})
	want(t, "slot of a former member", res, err, 404, false)
	for _, a := range []string{auditDeviceOwner, auditDeviceRemove, auditDeviceLeave, auditDeviceSlot} {
		if len(r.events(a)) == 0 {
			t.Errorf("no %s event", a)
		}
	}
}

func TestOwnersEditSlotsWithinTheRulesOfTheScale(t *testing.T) {
	r := newDevRig(t)
	alex, sam, kim := r.household()
	slot := func(target person, short, screens string) (apiclient.DeviceResult, error) {
		return r.api.DeviceMembers(alex.ctx, alex.ID, r.scale, apiclient.DeviceMembersForm{Slot: &apiclient.DeviceSlotForm{UserID: target.ID, ShortName: short, Screens: screens}})
	}
	r.weigh(sam, devNow, 66, "s1")
	res, err := slot(sam, "sa", "")
	want(t, "a new slot", res, err, 0, false)
	ref := r.slotOf(sam).Reference
	if ref == "" {
		t.Error("the new slot has no recognition weight")
	}
	res, err = slot(kim, "SA", "")
	want(t, "a taken short name", res, err, 0, true)
	res, err = slot(sam, "much too long", "")
	want(t, "a long name", res, err, 0, true)
	res, err = slot(sam, "S", "")
	want(t, "rename", res, err, 0, false)
	if s := r.slotOf(sam); s.ShortName != "S" || s.Reference != ref {
		t.Errorf("slot: %+v", s)
	}
	view, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
	if err != nil || view.Members[2].ShortName != "S" || view.Members[2].Name != "sam" {
		t.Errorf("view: %+v %v", view.Members, err)
	}
	// Eight slots fill the scale: the ninth member gets none.
	var slots []yowstore.Slot
	for i := range yowstore.MaxSlots {
		slots = append(slots, yowstore.Slot{DeviceID: r.scale, YOWUserID: i + 1, UserID: int64(1000 + i), ShortName: "N" + strconv.Itoa(i)})
	}
	if err := r.reg.ReplaceSlots(context.Background(), r.scale, slots); err != nil {
		t.Fatal(err)
	}
	res, err = slot(kim, "K", "")
	want(t, "no room", res, err, 0, true)
	if err := (yowDevices{r.b}).AddMember(context.Background(), r.scale, kim.User); err != nil || r.slotOf(kim) != nil {
		t.Errorf("add without room: %v %+v", err, r.slotOf(kim))
	}
}

func TestAShortNameIsMadeFromTheNameAndIsUnique(t *testing.T) {
	used := map[string]bool{}
	var got []string
	for _, u := range []models.User{{Username: "alex"}, {Username: "alexa"}, {Username: "al", FirstName: "Al", LastName: "Exander"}, {Username: "__", FirstName: "é"}} {
		n := shortName(u, used)
		used[n] = true
		got = append(got, n)
	}
	if want := []string{"ALE", "A1", "A2", "1"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestAnOwnerSeesOnlyWeightAndFatOfReadingsOnTheirDevice(t *testing.T) {
	r := newDevRig(t)
	alex, sam, kim := r.household()
	r.weigh(sam, devNow, 66, "s1")
	r.weigh(sam, devNow.Add(-100*24*time.Hour), 67, "old")
	r.weigh(kim, devNow, 80, "k1")
	out := r.person("out")
	r.weigh(out, devNow, 90, "o1")
	// Sam also has a reading from elsewhere and a scan.
	w := 50.0
	if _, err := r.b.body.UpsertReadings(context.Background(), sam.User, []models.ScaleReading{{MeasuredAt: devNow.Add(-24 * time.Hour), WeightKg: &w}}); err != nil {
		t.Fatal(err)
	}
	r.park("p1", devNow, 70)
	r.park("p2", devNow.Add(-100*24*time.Hour), 71)
	res, err := r.api.DeviceLeave(kim.ctx, kim.ID, r.scale)
	want(t, "kim leaves", res, err, 0, false)

	var raw map[string]any
	if err := r.api.Get(alex.ctx, "/users/"+strconv.FormatInt(alex.ID, 10)+"/devices/scales/"+strconv.FormatInt(r.scale, 10), &raw); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(raw)
	for _, never := range []string{"weight_kg\":67", "weight_kg\":80", "weight_kg\":90", "weight_kg\":50", "weight_kg\":71", "impedance", "dexa", "raw", devScaleMAC, "external_id"} {
		if strings.Contains(string(b), never) {
			t.Errorf("the view holds %q: %s", never, b)
		}
	}
	view, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
	if err != nil || len(view.Readings) != 1 || view.Readings[0].UserID != sam.ID || *view.Readings[0].WeightKg != 66 || *view.Readings[0].FatRatioPct != 20 ||
		len(view.Unassigned) != 1 || *view.Unassigned[0].WeightKg != 70 || view.Next != "" {
		t.Fatalf("view: %+v %v", view, err)
	}
	// Each member's readings were looked at: one event a day, shown to them.
	events := r.events(auditDeviceView)
	if len(events) != 1 || *events[0].ActorID != alex.ID || *events[0].TargetID != sam.ID {
		t.Errorf("view events: %+v", events)
	}
	_, err = r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "garbage", "")
	if apiclient.StatusOf(err) != 400 {
		t.Errorf("a bad page: %v", err)
	}
}

func TestTheOwnerViewHasPages(t *testing.T) {
	r := newDevRig(t)
	alex, sam, _ := r.household()
	var exts []string
	for i := range 55 {
		exts = append(exts, "e"+strconv.Itoa(i))
	}
	r.weigh(sam, devNow, 66, exts...)
	first, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
	if err != nil || len(first.Readings) != 50 || first.Next == "" {
		t.Fatalf("first: %d %v", len(first.Readings), err)
	}
	second, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, first.Next, "")
	if err != nil || len(second.Readings) != 5 || second.Next != "" {
		t.Fatalf("second: %d %v", len(second.Readings), err)
	}
	// A move may name a reading of an older page.
	res, err := r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: []int64{second.Readings[4].ID}, ToUserID: alex.ID, Current: testPassword})
	want(t, "move an old one", res, err, 0, false)
}

func TestMovingAReadingNeedsEveryRuleAndTellsBothUsers(t *testing.T) {
	r := newDevRig(t)
	alex, sam, kim := r.household()
	out := r.person("out")
	ids := r.weigh(sam, devNow, 66, "s1")
	old := r.weigh(kim, devNow.Add(-100*24*time.Hour), 80, "old")
	strangers := r.weigh(out, devNow, 90, "o1")
	move := func(to person, current string, readings ...int64) (apiclient.DeviceResult, error) {
		return r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: readings, ToUserID: to.ID, Current: current})
	}
	res, err := move(kim, testPassword)
	want(t, "nothing chosen", res, err, 0, true)
	res, err = move(kim, testPassword, ids[0], ids[0])
	want(t, "twice the same", res, err, 0, true)
	many := make([]int64, maxMovesPerRequest+1)
	for i := range many {
		many[i] = int64(i + 1)
	}
	res, err = move(kim, testPassword, many...)
	want(t, "too many", res, err, 0, true)
	res, err = move(out, testPassword, ids[0])
	want(t, "to a stranger", res, err, 0, true)
	res, err = move(kim, "", ids[0])
	want(t, "without a step-up", res, err, 422, false)
	res, err = move(kim, "wrong", ids[0])
	want(t, "with a wrong password", res, err, 422, false)
	res, err = move(sam, testPassword, ids[0])
	want(t, "to where it is", res, err, 0, true)
	res, err = move(kim, testPassword, old[0])
	want(t, "older than 90 days", res, err, 404, false)
	res, err = move(kim, testPassword, strangers[0])
	want(t, "of a stranger", res, err, 404, false)
	res, err = move(kim, testPassword, 9999)
	want(t, "unknown", res, err, 404, false)
	if len(r.readings(sam)) != 1 || len(r.events(auditDeviceMove)) != 0 {
		t.Fatal("a refused move changed something")
	}

	r.slot(t, alex, sam, "S")
	r.slot(t, alex, kim, "K")
	before := r.slotOf(kim).Reference
	res, err = move(kim, testPassword, ids[0])
	want(t, "move", res, err, 0, false)
	if res.Done != 1 || len(r.readings(sam)) != 0 || len(r.readings(kim)) != 2 {
		t.Fatalf("after the move: %+v", res)
	}
	if r.slotOf(kim).Reference == before || r.slotOf(kim).Reference == "" {
		t.Error("the recognition weight of the target was not recomputed")
	}
	if n := r.notices(sam); len(n) != 1 || !strings.Contains(n[0], "from you") {
		t.Errorf("sam: %q", n)
	}
	if n := r.notices(kim); len(n) != 1 || !strings.Contains(n[0], "alex moved a reading of") || !strings.Contains(n[0], "to you") {
		t.Errorf("kim: %q", n)
	}
	if e := r.events(auditDeviceMove); len(e) != 1 || *e[0].TargetID != sam.ID {
		t.Errorf("move events: %+v", e)
	}
	if e := r.events(auditDeviceReceived); len(e) != 1 || *e[0].TargetID != kim.ID {
		t.Errorf("received events: %+v", e)
	}
	// The history can be undone by moving it back, which the view offers.
	view, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
	if err != nil || len(view.Readings) != 1 || view.Readings[0].MovedFrom != sam.ID {
		t.Fatalf("view: %+v %v", view.Readings, err)
	}
	page, err := r.api.Devices(kim.ctx, kim.ID)
	if err != nil || len(page.Received) != 1 || page.Received[0].By != "alex" || *page.Received[0].WeightKg != 66 {
		t.Fatalf("received: %+v %v", page.Received, err)
	}
	res, err = move(sam, testPassword, view.Readings[0].ID)
	want(t, "undo", res, err, 0, false)
	moves, _ := r.st.ListDeviceMoves(context.Background(), r.scale, 0)
	if len(moves) != 2 || moves[1].UndoneAt == nil || moves[0].UndoneAt != nil {
		t.Errorf("history: %+v", moves)
	}
	if page, _ := r.api.Devices(kim.ctx, kim.ID); len(page.Received) != 0 {
		t.Errorf("kim still has it: %+v", page.Received)
	}
}

func (r *devRig) slot(t *testing.T, owner, target person, short string) {
	t.Helper()
	res, err := r.api.DeviceMembers(owner.ctx, owner.ID, r.scale, apiclient.DeviceMembersForm{Slot: &apiclient.DeviceSlotForm{UserID: target.ID, ShortName: short}})
	want(t, "slot", res, err, 0, false)
}

func TestMovesAreLimitedPerDayAndSkipAReadingTheTargetHas(t *testing.T) {
	r := newDevRig(t)
	alex, sam, kim := r.household()
	ids := r.weigh(sam, devNow, 66, "a", "b")
	r.weigh(kim, devNow, 66, "a") // Kim has the same weigh-in already
	res, err := r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: ids, ToUserID: kim.ID, Current: testPassword})
	want(t, "one is theirs", res, err, 0, true)
	if res.Done != 1 || !strings.Contains(res.Message, alreadyHasMsg) {
		t.Errorf("result: %+v", res)
	}
	ctx := context.Background()
	if n := len(r.events(auditDeviceMove)); n != 1 {
		t.Errorf("%d moves in the log, want only the one that happened", n)
	}
	for range maxMovesPerDay - 1 {
		if err := r.st.AddAuditEvent(ctx, &models.AuditEvent{ActorID: &alex.ID, Action: auditDeviceMove}); err != nil {
			t.Fatal(err)
		}
	}
	ids = r.weigh(sam, devNow.Add(-72*time.Hour), 66, "c", "d")
	res, err = r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: ids, ToUserID: kim.ID, Current: testPassword})
	want(t, "over the daily limit", res, err, 0, true)
	if res.Done != 0 || !strings.Contains(res.Message, "at most 200") {
		t.Errorf("result: %+v", res)
	}
}

func TestAnOwnerMovingToOrFromThemselvesGetsNoNotice(t *testing.T) {
	r := newDevRig(t)
	alex, sam, _ := r.household()
	ids := r.weigh(sam, devNow, 66, "a", "b")
	res, err := r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: ids, ToUserID: alex.ID, Current: testPassword})
	want(t, "move to oneself", res, err, 0, false)
	res, err = r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: []int64{r.readings(alex)[0].ID}, ToUserID: sam.ID, Current: testPassword})
	want(t, "move away", res, err, 0, false)
	if len(r.notices(alex)) != 0 || len(r.notices(sam)) != 2 || !strings.Contains(r.notices(sam)[1], "2 readings") {
		t.Errorf("notices: %q %q", r.notices(alex), r.notices(sam))
	}
	// A reading an owner moved to themselves cannot be sent back by them: they move it.
	res, err = r.api.DeviceSendBack(alex.ctx, alex.ID, r.scale, r.readings(alex)[0].ID)
	want(t, "send back one's own move", res, err, 404, false)
}

func TestAReceivedReadingCanBeSentBack(t *testing.T) {
	r := newDevRig(t)
	alex, sam, kim := r.household()
	ids := r.weigh(sam, devNow, 66, "a")
	res, err := r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: ids, ToUserID: kim.ID, Current: testPassword})
	want(t, "move", res, err, 0, false)
	got := r.readings(kim)[0].ID
	res, err = r.api.DeviceSendBack(sam.ctx, sam.ID, r.scale, got)
	want(t, "by somebody else", res, err, 404, false)
	res, err = r.api.DeviceSendBack(kim.ctx, kim.ID, r.scale, got+1)
	want(t, "another reading", res, err, 404, false)
	res, err = r.api.DeviceSendBack(kim.ctx, kim.ID, r.scale, got)
	want(t, "send back", res, err, 0, false)
	res, err = r.api.DeviceSendBack(kim.ctx, kim.ID, r.scale, got)
	want(t, "twice", res, err, 404, false)
	if len(r.readings(kim)) != 0 {
		t.Error("kim kept it")
	}
	refs, _ := r.st.ListUnattributedRefs(context.Background(), r.scale)
	if len(refs) != 1 || !slices.Equal(refs[0].Candidates, []int64{sam.ID}) {
		t.Fatalf("refs: %+v", refs)
	}
	for _, p := range []person{alex, sam} {
		if !slices.ContainsFunc(r.notices(p), func(s string) bool { return strings.Contains(s, "kim says") }) {
			t.Errorf("%s was not told: %q", p.Username, r.notices(p))
		}
	}
	if len(r.events(auditDeviceReject)) != 1 {
		t.Error("no audit event")
	}
	// Sam claims it again.
	res, err = r.api.DeviceWeighInAnswer(sam.ctx, sam.ID, refs[0].ID, apiclient.DeviceClaim)
	want(t, "claim", res, err, 0, false)
	if len(r.readings(sam)) != 1 {
		t.Error("sam has no reading")
	}
}

func TestAnUnassignedWeighInIsClaimedRejectedOrAssigned(t *testing.T) {
	r := newDevRig(t)
	alex, sam, kim := r.household()
	out := r.person("out")
	r.slot(t, alex, sam, "S")
	id := r.park("p1", devNow, 70, sam, alex, out)

	// The weight shows to an owner only.
	page, err := r.api.Devices(sam.ctx, sam.ID)
	if err != nil || len(page.Unassigned) != 1 || page.Unassigned[0].WeightKg != nil || page.Unassigned[0].Label != "Bathroom" {
		t.Fatalf("sam: %+v %v", page.Unassigned, err)
	}
	page, err = r.api.Devices(alex.ctx, alex.ID)
	if err != nil || len(page.Unassigned) != 1 || *page.Unassigned[0].WeightKg != 70 {
		t.Fatalf("alex: %+v %v", page.Unassigned, err)
	}
	for _, p := range []person{kim, out} { // not named, and not a member
		page, err = r.api.Devices(p.ctx, p.ID)
		if err != nil || len(page.Unassigned) != 0 {
			t.Errorf("%s: %+v %v", p.Username, page.Unassigned, err)
		}
		res, err := r.api.DeviceWeighInAnswer(p.ctx, p.ID, id, apiclient.DeviceClaim)
		want(t, p.Username+" claims", res, err, 404, false)
	}
	res, err := r.api.DeviceWeighInAnswer(sam.ctx, sam.ID, id+1, apiclient.DeviceClaim)
	want(t, "unknown id", res, err, 404, false)
	res, err = r.api.DeviceWeighInAnswer(sam.ctx, sam.ID, id, "eat")
	want(t, "unknown action", res, err, 0, true)
	res, err = r.api.DeviceWeighInAnswer(sam.ctx, sam.ID, id, apiclient.DeviceReject)
	want(t, "reject", res, err, 0, false)
	res, err = r.api.DeviceWeighInAnswer(sam.ctx, sam.ID, id, apiclient.DeviceClaim)
	want(t, "claim after reject", res, err, 404, false)
	res, err = r.api.DeviceWeighInAnswer(alex.ctx, alex.ID, id, apiclient.DeviceClaim)
	want(t, "an owner claims", res, err, 0, false)
	if len(r.readings(alex)) != 1 || len(r.events(auditDeviceClaim)) != 1 {
		t.Error("the claim did not happen")
	}

	// Assigning.
	assign := func(uid int64, to person) (apiclient.DeviceResult, error) {
		return r.api.DeviceAssign(alex.ctx, alex.ID, r.scale, uid, to.ID)
	}
	id = r.park("p2", devNow.Add(-72*time.Hour), 66)
	res, err = assign(id, out)
	want(t, "to a stranger", res, err, 0, true)
	res, err = assign(id+9, sam)
	want(t, "unknown", res, err, 404, false)
	other := r.enroll("WBS13", "020000000002", "Other").ID
	if err := r.st.AddUnattributedRef(context.Background(), models.UnattributedRef{ID: 500, DeviceID: other, MeasuredAt: devNow}); err != nil {
		t.Fatal(err)
	}
	res, err = assign(500, sam)
	want(t, "of another device", res, err, 404, false)
	before := r.slotOf(sam).Reference
	res, err = assign(id, sam)
	want(t, "assign", res, err, 0, false)
	if len(r.readings(sam)) != 1 || r.slotOf(sam).Reference == before {
		t.Error("the assignment did not happen, or the weight was not recomputed")
	}
	if n := r.notices(sam); len(n) != 1 || !strings.Contains(n[0], "assigned you a weigh-in") {
		t.Errorf("notices: %q", n)
	}
	res, err = r.api.DeviceSendBack(sam.ctx, sam.ID, r.scale, r.readings(sam)[0].ID)
	want(t, "send back an assigned one", res, err, 0, false)
	refs, _ := r.st.ListUnattributedRefs(context.Background(), r.scale)
	if len(refs) != 1 || len(refs[0].Candidates) != 0 {
		t.Fatalf("refs: %+v", refs)
	}

	// A claim the target cannot take.
	r.weigh(sam, devNow, 66, "dup")
	id = r.park("dup", devNow, 66)
	res, err = assign(id, sam)
	want(t, "they have it", res, err, 0, true)
	// A weigh-in with a clock that cannot be right is kept, but cannot be claimed.
	at := time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
	bad, err := r.b.body.c.AddUnattributed(context.Background(), bodyapi.DeviceRef(r.scale), bodyapi.UnattributedInput{MeasuredAt: at, UntrustedTime: true, Group: devGroupOf("bad", at, 66)})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.st.AddUnattributedRef(context.Background(), models.UnattributedRef{ID: bad, DeviceID: r.scale, MeasuredAt: at}); err != nil {
		t.Fatal(err)
	}
	res, err = assign(bad, sam)
	want(t, "a bad clock", res, err, 0, true)
	// The owner's view lists it, however old it looks.
	view, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
	if err != nil || !slices.ContainsFunc(view.Unassigned, func(x apiclient.DeviceWeighIn) bool { return x.ID == bad }) {
		t.Errorf("view: %+v %v", view.Unassigned, err)
	}
}

func TestAnAdministratorSetsAndRemovesOwners(t *testing.T) {
	r := newDevRig(t)
	sam, kim := r.person("sam"), r.person("kim")
	r.join(sam, false)
	r.join(kim, false)
	set := func(target int64, on bool) (apiclient.DeviceResult, error) {
		return r.api.AdminDeviceOwner(r.ctx(), r.scale, apiclient.DeviceOwnerForm{UserID: target, Owner: on})
	}
	res, err := set(sam.ID, true)
	want(t, "set", res, err, 0, false)
	if r.state(sam) != "owner-active" || len(r.notices(sam)) != 1 {
		t.Errorf("sam: %s", r.state(sam))
	}
	res, err = set(sam.ID, false)
	want(t, "the last owner", res, err, 0, true)
	res, err = set(999, true)
	want(t, "a stranger", res, err, 404, false)
	res, err = r.api.AdminDeviceOwner(r.ctx(), 999, apiclient.DeviceOwnerForm{UserID: sam.ID})
	want(t, "no device", res, err, 404, false)
	res, err = r.api.AdminDeviceOwner(sam.ctx, r.scale, apiclient.DeviceOwnerForm{UserID: kim.ID, Owner: true})
	want(t, "not an administrator", res, err, 403, false)
	if err := r.api.Post(r.ctx(), "/admin/devices/x/owners", apiclient.DeviceOwnerForm{}, nil); apiclient.StatusOf(err) != 404 {
		t.Errorf("bad id: %v", err)
	}
}

func TestNoticesAreMarkedReadByTheirOwnerOnly(t *testing.T) {
	r := newDevRig(t)
	alex, sam := r.person("alex"), r.person("sam")
	r.join(alex, true)
	r.join(sam, false)
	r.b.notify(context.Background(), sam.ID, r.scale, "k", "a"+strings.Repeat("é", 400))
	r.b.notify(context.Background(), sam.ID, r.scale, "k", "two")
	page, err := r.api.Devices(sam.ctx, sam.ID)
	if err != nil || len(page.Notices) != 2 || page.Notices[0].Read || len(page.Notices[1].Text) != 499 {
		t.Fatalf("page: %+v %v", page.Notices, err)
	}
	res, err := r.api.DeviceNoticesMarkRead(alex.ctx, alex.ID, []int64{page.Notices[0].ID})
	want(t, "another's notice", res, err, 0, false)
	res, err = r.api.DeviceNoticesMarkRead(sam.ctx, sam.ID, []int64{page.Notices[0].ID})
	want(t, "one", res, err, 0, false)
	page, _ = r.api.Devices(sam.ctx, sam.ID)
	if !page.Notices[0].Read || page.Notices[1].Read {
		t.Errorf("after one: %+v", page.Notices)
	}
	res, err = r.api.DeviceNoticesMarkRead(sam.ctx, sam.ID, make([]int64, maxShownNotices+1))
	want(t, "too many", res, err, 0, true)
	res, err = r.api.DeviceNoticesMarkRead(sam.ctx, sam.ID, nil)
	want(t, "all", res, err, 0, false)
	page, _ = r.api.Devices(sam.ctx, sam.ID)
	if !page.Notices[1].Read {
		t.Errorf("after all: %+v", page.Notices)
	}
}

func TestEveryDeviceRouteRefusesABodyThatIsNotJSON(t *testing.T) {
	r := newDevRig(t)
	alex, sam, _ := r.household()
	_ = sam
	base := "/users/" + strconv.FormatInt(r.admin.ID, 10) + "/devices"
	_ = alex
	r.join(person{User: r.admin}, true)
	d := strconv.FormatInt(r.scale, 10)
	for _, p := range []string{"/notices/read", "/invites/" + d, "/unassigned/1", "/scales/" + d + "/move", "/scales/" + d + "/unassigned/1/assign", "/scales/" + d + "/members"} {
		if code, body, err := r.rawDo("POST", base+p, "{"); err != nil || code != 400 {
			t.Errorf("%s: %d %s %v", p, code, body, err)
		}
	}
	if code, _, _ := r.rawDo("POST", "/admin/devices/"+d+"/owners", "{"); code != 400 {
		t.Errorf("admin: %d", code)
	}
	for _, p := range []string{"/invites/x", "/unassigned/x", "/scales/x/leave", "/scales/x/readings/1/reject", "/scales/" + d + "/readings/x/reject", "/scales/" + d + "/unassigned/x/assign"} {
		if code, body, err := r.rawDo("POST", base+p, `{"action":"claim"}`); err != nil || code != 404 {
			t.Errorf("%s: %d %s %v", p, code, body, err)
		}
	}
}

// ---- failures ----

// devFaults is the store with chosen methods failing from their k-th call.
type devFaults struct {
	store.Store
	f *adminFaults
}

func (s devFaults) hit(n string) error { return s.f.hit(n) }

func (s devFaults) ListUsers(ctx context.Context) ([]models.User, error) {
	if err := s.hit("ListUsers"); err != nil {
		return nil, err
	}
	return s.Store.ListUsers(ctx)
}
func (s devFaults) GetUser(ctx context.Context, id int64) (models.User, error) {
	if err := s.hit("GetUser"); err != nil {
		return models.User{}, err
	}
	return s.Store.GetUser(ctx, id)
}
func (s devFaults) ListUserMemberships(ctx context.Context, id int64) ([]models.DeviceMember, error) {
	if err := s.hit("ListUserMemberships"); err != nil {
		return nil, err
	}
	return s.Store.ListUserMemberships(ctx, id)
}
func (s devFaults) GetSharedDevice(ctx context.Context, id int64) (models.SharedDevice, error) {
	if err := s.hit("GetSharedDevice"); err != nil {
		return models.SharedDevice{}, err
	}
	return s.Store.GetSharedDevice(ctx, id)
}
func (s devFaults) ListDeviceMembers(ctx context.Context, id int64) ([]models.DeviceMember, error) {
	if err := s.hit("ListDeviceMembers"); err != nil {
		return nil, err
	}
	return s.Store.ListDeviceMembers(ctx, id)
}
func (s devFaults) GetDeviceMember(ctx context.Context, d, u int64) (models.DeviceMember, error) {
	if err := s.hit("GetDeviceMember"); err != nil {
		return models.DeviceMember{}, err
	}
	return s.Store.GetDeviceMember(ctx, d, u)
}
func (s devFaults) InviteDeviceMember(ctx context.Context, m models.DeviceMember) error {
	if err := s.hit("InviteDeviceMember"); err != nil {
		return err
	}
	return s.Store.InviteDeviceMember(ctx, m)
}
func (s devFaults) DeclineDeviceInvite(ctx context.Context, d, u int64) error {
	if err := s.hit("DeclineDeviceInvite"); err != nil {
		return err
	}
	return s.Store.DeclineDeviceInvite(ctx, d, u)
}
func (s devFaults) AcceptDeviceInvite(ctx context.Context, d, u int64) error {
	if err := s.hit("AcceptDeviceInvite"); err != nil {
		return err
	}
	return s.Store.AcceptDeviceInvite(ctx, d, u)
}
func (s devFaults) RemoveDeviceMember(ctx context.Context, d, u int64) error {
	if err := s.hit("RemoveDeviceMember"); err != nil {
		return err
	}
	return s.Store.RemoveDeviceMember(ctx, d, u)
}
func (s devFaults) SetDeviceMemberOwner(ctx context.Context, d, u int64, o bool) error {
	if err := s.hit("SetDeviceMemberOwner"); err != nil {
		return err
	}
	return s.Store.SetDeviceMemberOwner(ctx, d, u, o)
}
func (s devFaults) ListUnattributedRefsForUser(ctx context.Context, u int64) ([]models.UnattributedRef, error) {
	if err := s.hit("ListUnattributedRefsForUser"); err != nil {
		return nil, err
	}
	return s.Store.ListUnattributedRefsForUser(ctx, u)
}
func (s devFaults) GetUnattributedRef(ctx context.Context, id int64) (models.UnattributedRef, error) {
	if err := s.hit("GetUnattributedRef"); err != nil {
		return models.UnattributedRef{}, err
	}
	return s.Store.GetUnattributedRef(ctx, id)
}
func (s devFaults) AddUnattributedRef(ctx context.Context, ref models.UnattributedRef) error {
	if err := s.hit("AddUnattributedRef"); err != nil {
		return err
	}
	return s.Store.AddUnattributedRef(ctx, ref)
}
func (s devFaults) DeleteUnattributedRef(ctx context.Context, id int64) error {
	if err := s.hit("DeleteUnattributedRef"); err != nil {
		return err
	}
	return s.Store.DeleteUnattributedRef(ctx, id)
}
func (s devFaults) RemoveUnattributedCandidate(ctx context.Context, id, u int64) error {
	if err := s.hit("RemoveUnattributedCandidate"); err != nil {
		return err
	}
	return s.Store.RemoveUnattributedCandidate(ctx, id, u)
}
func (s devFaults) TrimUnattributedRefs(ctx context.Context, d int64, k int) error {
	if err := s.hit("TrimUnattributedRefs"); err != nil {
		return err
	}
	return s.Store.TrimUnattributedRefs(ctx, d, k)
}
func (s devFaults) AddDeviceNotice(ctx context.Context, n models.DeviceNotice) (models.DeviceNotice, error) {
	if err := s.hit("AddDeviceNotice"); err != nil {
		return n, err
	}
	return s.Store.AddDeviceNotice(ctx, n)
}
func (s devFaults) ListDeviceNotices(ctx context.Context, u int64, unread bool, l int) ([]models.DeviceNotice, error) {
	if err := s.hit("ListDeviceNotices"); err != nil {
		return nil, err
	}
	return s.Store.ListDeviceNotices(ctx, u, unread, l)
}
func (s devFaults) MarkDeviceNoticesRead(ctx context.Context, u int64, ids []int64) (int64, error) {
	if err := s.hit("MarkDeviceNoticesRead"); err != nil {
		return 0, err
	}
	return s.Store.MarkDeviceNoticesRead(ctx, u, ids)
}
func (s devFaults) RecordDeviceMove(ctx context.Context, m models.DeviceMove) (models.DeviceMove, error) {
	if err := s.hit("RecordDeviceMove"); err != nil {
		return m, err
	}
	return s.Store.RecordDeviceMove(ctx, m)
}
func (s devFaults) ListDeviceMoves(ctx context.Context, d int64, l int) ([]models.DeviceMove, error) {
	if err := s.hit("ListDeviceMoves"); err != nil {
		return nil, err
	}
	return s.Store.ListDeviceMoves(ctx, d, l)
}
func (s devFaults) ListUserDeviceMoves(ctx context.Context, u int64) ([]models.DeviceMove, error) {
	if err := s.hit("ListUserDeviceMoves"); err != nil {
		return nil, err
	}
	return s.Store.ListUserDeviceMoves(ctx, u)
}
func (s devFaults) MarkDeviceMoveUndone(ctx context.Context, id int64) error {
	if err := s.hit("MarkDeviceMoveUndone"); err != nil {
		return err
	}
	return s.Store.MarkDeviceMoveUndone(ctx, id)
}
func (s devFaults) AddAuditEventCapped(ctx context.Context, e *models.AuditEvent, cp store.AuditCap) (bool, error) {
	if err := s.hit("AddAuditEventCapped"); err != nil {
		return false, err
	}
	return s.Store.AddAuditEventCapped(ctx, e, cp)
}

func (s devFaults) CancelDeviceInvite(ctx context.Context, d, u int64) error {
	if err := s.hit("CancelDeviceInvite"); err != nil {
		return err
	}
	return s.Store.CancelDeviceInvite(ctx, d, u)
}
func (s devFaults) ListUnattributedRefs(ctx context.Context, d int64) ([]models.UnattributedRef, error) {
	if err := s.hit("ListUnattributedRefs"); err != nil {
		return nil, err
	}
	return s.Store.ListUnattributedRefs(ctx, d)
}
func (s devFaults) SetUnattributedCandidates(ctx context.Context, d, id int64, c []int64) error {
	if err := s.hit("SetUnattributedCandidates"); err != nil {
		return err
	}
	return s.Store.SetUnattributedCandidates(ctx, d, id, c)
}
func (s devFaults) DeleteAuditEvent(ctx context.Context, id int64) error {
	if err := s.hit("DeleteAuditEvent"); err != nil {
		return err
	}
	return s.Store.DeleteAuditEvent(ctx, id)
}

func (y faultYow) SlotsOfUser(ctx context.Context, id int64) ([]yowstore.Slot, error) {
	if err := y.f.hit("SlotsOfUser"); err != nil {
		return nil, err
	}
	return y.YOWStore.SlotsOfUser(ctx, id)
}

// brokenBody is a body service of its own over the same data, which answers 500 to the requests whose
// "METHOD path" holds one of the failing texts.
type brokenBody struct {
	mu   sync.Mutex
	fail string
	next http.RoundTripper
}

func (b *brokenBody) set(fail string) { b.mu.Lock(); b.fail = fail; b.mu.Unlock() }

func (b *brokenBody) RoundTrip(req *http.Request) (*http.Response, error) {
	b.mu.Lock()
	fail := b.fail
	b.mu.Unlock()
	if fail != "" && strings.Contains(req.Method+" "+req.URL.Path, fail) {
		rec := &http.Response{StatusCode: 500, Header: http.Header{}, Body: http.NoBody, Request: req}
		return rec, nil
	}
	return b.next.RoundTrip(req)
}

func (r *devRig) breakBody() *brokenBody {
	r.t.Helper()
	secret := strings.Repeat("s", 40)
	_, pub, priv := bodyapi.GenerateKey()
	svc, err := bodybackend.New(r.st.BodyStore, secret, bodyapi.NewVerifier(pub))
	if err != nil {
		r.t.Fatal(err)
	}
	b := &brokenBody{next: inproc.Transport(svc.Handler())}
	c, err := bodyapi.New("http://body.internal", &http.Client{Transport: b}, secret, bodyapi.NewSigner(priv))
	if err != nil {
		r.t.Fatal(err)
	}
	r.b.body = bodyService{c: c}
	return b
}

// failing runs call with the k-th call of a store method failing, and expects a server error.
func (r *devRig) failing(method string, k int, call func() (apiclient.DeviceResult, error)) {
	r.t.Helper()
	r.faults.set(method, k)
	defer r.faults.set("", 0)
	if _, err := call(); !errors.Is(err, apiclient.ErrUnavailable) {
		r.t.Errorf("%s (call %d): %v", method, k, err)
	}
}

func TestTheDeviceRoutesFailCleanly(t *testing.T) {
	r := newDevRig(t)
	alex, sam, kim := r.household()
	r.b.store = devFaults{r.b.store, r.faults}
	inviteeless := r.person("new")
	ids := r.weigh(sam, devNow, 66, "a", "b")
	wid := r.park("p", devNow.Add(-96*time.Hour), 70, alex)
	view := func() (apiclient.DeviceResult, error) {
		_, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
		return apiclient.DeviceResult{}, err
	}
	devices := func(p person) func() (apiclient.DeviceResult, error) {
		return func() (apiclient.DeviceResult, error) {
			_, err := r.api.Devices(p.ctx, p.ID)
			return apiclient.DeviceResult{}, err
		}
	}
	move := func() (apiclient.DeviceResult, error) {
		return r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: ids[:1], ToUserID: kim.ID, Current: testPassword})
	}
	members := func(f apiclient.DeviceMembersForm) func() (apiclient.DeviceResult, error) {
		return func() (apiclient.DeviceResult, error) { return r.api.DeviceMembers(alex.ctx, alex.ID, r.scale, f) }
	}
	invite := members(apiclient.DeviceMembersForm{Invite: "new"})
	owner := members(apiclient.DeviceMembersForm{Owner: &apiclient.DeviceOwnerForm{UserID: sam.ID, Owner: true}})
	slot := members(apiclient.DeviceMembersForm{Slot: &apiclient.DeviceSlotForm{UserID: sam.ID, ShortName: "S"}})
	remove := members(apiclient.DeviceMembersForm{Remove: kim.ID})
	claim := func() (apiclient.DeviceResult, error) {
		return r.api.DeviceWeighInAnswer(alex.ctx, alex.ID, wid, apiclient.DeviceClaim)
	}
	reject := func() (apiclient.DeviceResult, error) {
		return r.api.DeviceWeighInAnswer(alex.ctx, alex.ID, wid, apiclient.DeviceReject)
	}
	assign := func() (apiclient.DeviceResult, error) {
		return r.api.DeviceAssign(alex.ctx, alex.ID, r.scale, wid, sam.ID)
	}
	leave := func() (apiclient.DeviceResult, error) { return r.api.DeviceLeave(kim.ctx, kim.ID, r.scale) }
	read := func() (apiclient.DeviceResult, error) { return r.api.DeviceNoticesMarkRead(alex.ctx, alex.ID, nil) }

	for _, m := range []string{"ListUsers", "ListUserMemberships", "GetSharedDevice", "ListUnattributedRefsForUser", "ListUserDeviceMoves", "ListDeviceNotices"} {
		r.failing(m, 1, devices(alex))
	}
	r.failing("ListDeviceMoves", 1, move)
	r.faults.set("ListSlots", 1)
	for name, call := range map[string]func() (apiclient.DeviceResult, error){"page": devices(alex), "view": view, "slot": slot} {
		if _, err := call(); !errors.Is(err, apiclient.ErrUnavailable) {
			t.Errorf("slots unreadable, %s: %v", name, err)
		}
	}
	r.faults.set("", 0)
	for _, m := range []string{"ListDeviceMembers", "ListUsers", "AddAuditEventCapped"} {
		r.failing(m, 1, view)
	}
	r.failing("GetDeviceMember", 1, view)
	r.failing("GetSharedDevice", 1, view)
	for _, m := range []string{"ListDeviceMembers", "AddAuditEventCapped"} {
		r.failing(m, 1, move)
	}
	r.failing("ScaleByDevice", 1, move)
	r.failing("ListDeviceMembers", 1, invite)
	r.failing("AddAuditEventCapped", 1, invite)
	r.failing("ListUsers", 1, invite)
	r.failing("InviteDeviceMember", 1, invite)
	r.failing("GetDeviceMember", 2, owner)
	r.failing("SetDeviceMemberOwner", 1, owner)
	r.failing("GetUser", 1, slot)
	r.failing("ScaleByDevice", 1, slot)
	r.failing("UpdateSlots", 1, slot)
	r.failing("RemoveDeviceMember", 1, remove)
	r.failing("GetDeviceMember", 1, leave)
	r.failing("GetUnattributedRef", 1, claim)
	r.failing("GetDeviceMember", 1, claim)
	r.failing("ScaleByDevice", 1, claim)
	r.failing("RemoveUnattributedCandidate", 1, reject)
	r.failing("ListDeviceMembers", 1, assign)
	r.failing("GetUser", 1, assign)
	r.failing("MarkDeviceNoticesRead", 1, read)
	r.failing("GetDeviceMember", 1, func() (apiclient.DeviceResult, error) {
		return r.api.DeviceInviteAnswer(inviteeless.ctx, inviteeless.ID, r.scale, apiclient.DeviceAccept)
	})
	r.failing("GetSharedDevice", 1, func() (apiclient.DeviceResult, error) {
		return r.api.AdminDeviceOwner(r.ctx(), r.scale, apiclient.DeviceOwnerForm{UserID: sam.ID, Owner: true})
	})
	res, err := invite()
	want(t, "invite", res, err, 0, false)
	for _, x := range []struct{ method, action string }{{"DeclineDeviceInvite", apiclient.DeviceDecline}, {"AcceptDeviceInvite", apiclient.DeviceAccept}} {
		r.failing(x.method, 1, func() (apiclient.DeviceResult, error) {
			return r.api.DeviceInviteAnswer(inviteeless.ctx, inviteeless.ID, r.scale, x.action)
		})
	}
	// Failures that are only logged: the change still happens.
	r.faults.set("UpdateSlots", 1)
	res, err = r.api.DeviceInviteAnswer(inviteeless.ctx, inviteeless.ID, r.scale, apiclient.DeviceAccept)
	want(t, "no slot", res, err, 0, false)
	res, err = remove()
	want(t, "remove with a broken slot table", res, err, 0, false)
	r.faults.set("ListDeviceMembers", 1)
	res, err = r.api.DeviceLeave(inviteeless.ctx, inviteeless.ID, r.scale)
	want(t, "leave without telling", res, err, 0, false)
	r.faults.set("AddDeviceNotice", 1)
	res, err = owner()
	want(t, "no notice", res, err, 0, false)

	// The body service fails.
	r.join(kim, false)
	broken := r.breakBody()
	for what, call := range map[string]func() (apiclient.DeviceResult, error){"/readings": view, "/unattributed": view, "GET /body/v1/devices": move, "/claim": claim} {
		broken.set(what)
		if _, err := call(); !errors.Is(err, apiclient.ErrUnavailable) {
			t.Errorf("body failing at %s: %v", what, err)
		}
	}
	broken.set("/move")
	if _, err := move(); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Errorf("move fails: %v", err)
	}
	broken.set("/unattributed/")
	if page, err := r.api.Devices(alex.ctx, alex.ID); err != nil || len(page.Unassigned) != 1 || page.Unassigned[0].WeightKg != nil {
		t.Errorf("a weight that cannot be read is left out: %+v %v", page.Unassigned, err)
	}
	broken.set("")
	r.faults.set("RecordDeviceMove", 1)
	res, err = move()
	want(t, "move without history", res, err, 0, false)
	r.faults.set("", 0)

	// A move whose history then fails in every other way still happens.
	res, err = r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: ids[1:], ToUserID: kim.ID, Current: testPassword})
	want(t, "move the second", res, err, 0, false)
	latest := func() int64 {
		moves, err := r.st.ListDeviceMoves(context.Background(), r.scale, 1)
		if err != nil || len(moves) != 1 {
			t.Fatalf("moves: %+v %v", moves, err)
		}
		return moves[0].ReadingID
	}
	got := latest()
	back := func() (apiclient.DeviceResult, error) { return r.api.DeviceSendBack(kim.ctx, kim.ID, r.scale, got) }
	for _, m := range []string{"ListDeviceMoves", "GetSharedDevice", "ListDeviceMembers"} {
		r.failing(m, 1, back)
	}
	r.failing("ScaleByDevice", 1, back)
	broken.set("/unassign")
	if _, err := back(); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Errorf("unassign fails: %v", err)
	}
	broken.set("GET /body/v1/devices")
	if page, err := r.api.Devices(kim.ctx, kim.ID); err != nil || len(page.Received) != 0 {
		t.Errorf("received with the body down: %+v %v", page.Received, err)
	}
	broken.set("")
	r.failing("AddUnattributedRef", 1, back)

	// The reading is gone from the body now; another one is sent back with the rest failing.
	ids = r.weigh(sam, devNow.Add(-240*time.Hour), 66, "c")
	res, err = r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: ids[len(ids)-1:], ToUserID: kim.ID, Current: testPassword})
	want(t, "move another", res, err, 0, false)
	got = latest()
	r.faults.set("TrimUnattributedRefs", 1)
	res, err = back()
	want(t, "trim fails", res, err, 0, false)
	r.faults.set("", 0)

	// A claim whose pointer cannot be removed still succeeds, and a closing of an old move may fail.
	r.faults.set("DeleteUnattributedRef", 1)
	res, err = claim()
	want(t, "pointer stays", res, err, 0, false)
	r.faults.set("SlotsOfUser", 1)
	r.b.devices.ReadingsChanged(context.Background(), sam.ID)
	r.faults.set("", 0)
	ids = r.weigh(sam, devNow.Add(-480*time.Hour), 66, "d")
	last := ids[len(ids)-1]
	res, err = r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: []int64{last}, ToUserID: kim.ID, Current: testPassword})
	want(t, "move d", res, err, 0, false)
	r.faults.set("MarkDeviceMoveUndone", 1)
	res, err = r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: []int64{latest()}, ToUserID: sam.ID, Current: testPassword})
	want(t, "move d back", res, err, 0, false)
	res, err = r.api.DeviceSendBack(sam.ctx, sam.ID, r.scale, latest())
	want(t, "send back, move not closed", res, err, 0, false)
	ids = r.weigh(sam, devNow.Add(-720*time.Hour), 66, "e")
	r.faults.set("ListUsers", 2) // the second is the one that names who to tell
	res, err = r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: ids[len(ids)-1:], ToUserID: kim.ID, Current: testPassword})
	want(t, "nobody to name", res, err, 0, false)
	r.faults.set("GetSharedDevice", 3) // the label of the device of the moved reading (two layers count each call)
	if _, err := r.api.Devices(kim.ctx, kim.ID); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Errorf("label of a move: %v", err)
	}
	r.faults.set("", 0)

	// A slot for a member whose weight cannot be read, or whose slots cannot, or who has one.
	late := r.person("late")
	r.join(late, false)
	hooks := yowDevices{r.b}
	r.faults.set("ListSlots", 1)
	if err := hooks.AddMember(context.Background(), r.scale, late.User); err == nil {
		t.Error("a slot was added to unreadable slots")
	}
	r.faults.set("", 0)
	broken.set("GET /body/v1/users")
	if err := hooks.AddMember(context.Background(), r.scale, late.User); err != nil || r.slotOf(late) == nil || r.slotOf(late).Reference != "" {
		t.Errorf("a slot without a weight: %v %+v", err, r.slotOf(late))
	}
	broken.set("")
	if err := hooks.AddMember(context.Background(), r.scale, late.User); err != nil {
		t.Errorf("a second slot: %v", err)
	}
}

func TestWithoutAFeatureThereAreNoDevicesToChange(t *testing.T) {
	var h noDeviceHooks
	ctx := context.Background()
	if _, err := h.DeviceID(ctx, 1); !errors.Is(err, store.ErrNotFound) {
		t.Error(err)
	}
	if s, err := h.Slots(ctx, 1); err != nil || len(s) != 0 {
		t.Error(s, err)
	}
	if _, err := h.SetSlot(ctx, 1, models.User{}, deviceSlot{}); !errors.Is(err, store.ErrNotFound) {
		t.Error(err)
	}
	if h.AddMember(ctx, 1, models.User{}) != nil || h.RemoveMember(ctx, 1, 1) != nil {
		t.Error("changes of nothing failed")
	}
	h.ReadingsChanged(ctx, 1)
	if bodyapi.DeviceRef(3) != scalebackend.DeviceRef(3) {
		t.Error("the device references differ")
	}
	if got := noticeTime(time.Date(2026, 12, 18, 7, 12, 0, 0, time.UTC), models.User{Timezone: "nowhere"}); got != "18 Dec, 07:12" {
		t.Error(got)
	}
	if got := deviceName(models.SharedDevice{}); got != "a shared scale" {
		t.Error(got)
	}
}
