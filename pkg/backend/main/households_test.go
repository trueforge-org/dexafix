package mainbackend

import (
	"context"
	"net/http"
	"net/http/httptest"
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

// The tests of the households (design section 24). Like those of the devices they run over a real TCP
// split.

// home is a devRig whose scale is in a household of alex (owner), sam and kim.
func home(t *testing.T) (r *devRig, alex, sam, kim person) {
	t.Helper()
	r = newDevRig(t)
	alex, sam, kim = r.household()
	return r, alex, sam, kim
}

func (r *devRig) members(p person, f apiclient.HouseholdMembersForm) (apiclient.DeviceResult, error) {
	return r.api.HouseholdMembers(p.ctx, p.ID, r.house, f)
}

func (r *devRig) answer(p person, action string) (apiclient.DeviceResult, error) {
	return r.api.HouseholdInviteAnswer(p.ctx, p.ID, r.house, action)
}

func (r *devRig) invite(p person, login string) {
	r.t.Helper()
	res, err := r.members(p, apiclient.HouseholdMembersForm{Invite: login})
	want(r.t, "invite "+login, res, err, 0, false)
}

func (r *devRig) usersMayCreate(t *testing.T) {
	t.Helper()
	if res, err := r.api.AdminHouseholdSettings(r.ctx(), apiclient.HouseholdSettingsForm{Creation: apiclient.HouseholdsByUsers}); err != nil || res.Message != "The household settings were saved." {
		t.Fatal(res, err)
	}
}

func created(res apiclient.HouseholdResult) apiclient.DeviceResult {
	return apiclient.DeviceResult{Message: res.Message, Refused: res.Refused}
}

func TestWhoMayCreateAHouseholdAndHowMany(t *testing.T) {
	r := newDevRig(t)
	pat := r.person("pat")
	page, err := r.api.Households(pat.ctx, pat.ID)
	if err != nil || page.CanCreate || len(page.Households) != 0 || len(page.Invites) != 0 {
		t.Fatalf("%+v %v", page, err)
	}
	create := func(name string) (apiclient.DeviceResult, error) {
		res, err := r.api.CreateHousehold(pat.ctx, pat.ID, name)
		return created(res), err
	}
	res, err := create("Home")
	want(t, "while only administrators may", res, err, 403, false)
	bad, err := r.api.AdminHouseholdSettings(r.ctx(), apiclient.HouseholdSettingsForm{Creation: "anybody"})
	if err != nil || bad.Message != "Choose who may create a household." {
		t.Fatal(bad, err)
	}
	r.usersMayCreate(t)
	for _, name := range []string{"", "  ", strings.Repeat("x", 65), "a\nb"} {
		res, err = create(name)
		want(t, "name "+strconv.Quote(name), res, err, 0, true)
	}
	for i := range maxOwnedHouseholds {
		res, err = create("Home " + strconv.Itoa(i))
		want(t, "create", res, err, 0, false)
	}
	res, err = create("one more")
	want(t, "over the limit", res, err, 0, true)
	page, err = r.api.Households(pat.ctx, pat.ID)
	if err != nil || page.CanCreate || len(page.Households) != maxOwnedHouseholds || !page.Households[0].Owner || page.Households[0].Name != "Home 0" {
		t.Fatalf("%+v %v", page, err)
	}
	if all, err := r.st.ListHouseholds(context.Background()); err != nil || len(all) != maxOwnedHouseholds {
		t.Fatalf("a refused household stayed: %+v %v", all, err)
	}
	if len(r.events(auditHouseholdCreate)) != maxOwnedHouseholds {
		t.Error("audit events")
	}
	// An administrator has no limit.
	for i := range maxOwnedHouseholds + 1 {
		got, err := r.api.CreateHousehold(r.ctx(), r.admin.ID, "Admin "+strconv.Itoa(i))
		if err != nil || got.Refused || got.ID == 0 {
			t.Fatal(got, err)
		}
	}
}

func TestAnInvitationNeedsTheAnswerOfTheInvitedAndSaysNothingAboutWhoExists(t *testing.T) {
	r := newDevRig(t)
	alex, sam := r.person("alex"), r.person("sam")
	olga := r.person("olga")
	r.join(alex, true)
	r.join(olga, true)
	for _, login := range []string{"SAM", "nobody", "nobody@example.com", "sam", "alex"} {
		res, err := r.members(alex, apiclient.HouseholdMembersForm{Invite: login})
		if err != nil || res != (apiclient.DeviceResult{Message: inviteSent}) {
			t.Errorf("invite %s: %+v %v", login, res, err)
		}
	}
	for _, e := range r.events(auditHouseholdInvite) {
		if e.TargetID != nil {
			t.Errorf("the owner's event names a target: %+v", e)
		}
	}
	if n := r.events(auditHouseholdInvited); len(n) != 1 || n[0].ActorID != nil || *n[0].TargetID != sam.ID {
		t.Errorf("invitee events: %+v", n)
	}
	if n := r.notices(sam); r.state(sam) != models.HouseholdMemberPending || len(n) != 1 || !strings.Contains(n[0], `invited you to the household "Home"`) || !strings.Contains(n[0], "all its scales") {
		t.Errorf("sam: %s %q", r.state(sam), n)
	}
	// A pending member sees the invitation only.
	page, err := r.api.Households(sam.ctx, sam.ID)
	if err != nil || len(page.Invites) != 1 || page.Invites[0].InvitedBy != "alex" || page.Invites[0].Name != "Home" || len(page.Households) != 0 {
		t.Fatalf("page: %+v %v", page, err)
	}
	if _, err := r.api.Household(sam.ctx, sam.ID, r.house); apiclient.StatusOf(err) != 404 {
		t.Error("a pending member sees the household", err)
	}
	res, err := r.api.HouseholdLeave(sam.ctx, sam.ID, r.house)
	want(t, "leave while pending", res, err, 404, false)
	res, err = r.answer(sam, "maybe")
	want(t, "unknown action", res, err, 0, true)
	res, err = r.answer(sam, apiclient.HouseholdAccept)
	want(t, "accept", res, err, 0, false)
	if r.state(sam) != models.HouseholdMemberActive || r.slotOf(sam) == nil || r.slotOf(sam).ShortName != "SAM" {
		t.Fatalf("after accept: %s %+v", r.state(sam), r.slotOf(sam))
	}
	if e := r.events(auditHouseholdAccept); len(e) != 1 || *e[0].ActorID != sam.ID || *e[0].TargetID != alex.ID {
		t.Errorf("accept events: %+v", e)
	}
	for _, o := range []person{alex, olga} {
		if n := r.notices(o); len(n) != 1 || !strings.Contains(n[0], "sam accepted the invitation") {
			t.Errorf("%s: %q", o.Username, n)
		}
	}
	res, err = r.answer(sam, apiclient.HouseholdAccept)
	want(t, "accept twice", res, err, 404, false)
	res, err = r.answer(sam, apiclient.HouseholdDecline)
	want(t, "decline when active", res, err, 404, false)
	res, err = r.api.HouseholdInviteAnswer(sam.ctx, sam.ID, 999, apiclient.HouseholdAccept)
	want(t, "never invited", res, err, 404, false)
}

func TestADeclinedInvitationCannotBeRepeatedRightAway(t *testing.T) {
	r := newDevRig(t)
	alex, sam := r.person("alex"), r.person("sam")
	r.join(alex, true)
	r.invite(alex, "sam")
	res, err := r.answer(sam, apiclient.HouseholdDecline)
	want(t, "decline", res, err, 0, false)
	if e := r.events(auditHouseholdDecline); len(e) != 1 || e[0].TargetID != nil {
		t.Errorf("events: %+v", e)
	}
	r.invite(alex, "sam")
	if r.state(sam) != models.HouseholdMemberDeclined || len(r.notices(sam)) != 1 || r.slotOf(sam) != nil {
		t.Errorf("%s %q", r.state(sam), r.notices(sam))
	}
	page, err := r.api.Households(sam.ctx, sam.ID)
	if err != nil || len(page.Invites) != 0 || len(page.Households) != 0 {
		t.Errorf("%+v %v", page, err)
	}
}

func TestAnOwnerWithdrawsAnInvitationWithoutLearningWhoExists(t *testing.T) {
	r, alex, sam, kim := home(t)
	pat := r.person("pat")
	r.invite(alex, "pat")
	var answers []string
	for _, login := range []string{"pat", "pat", "nobody", "sam", "nobody@example.com"} {
		res, err := r.members(alex, apiclient.HouseholdMembersForm{Cancel: login})
		want(t, "cancel "+login, res, err, 0, false)
		answers = append(answers, res.Message)
	}
	if slices.ContainsFunc(answers, func(a string) bool { return a != inviteWithdrawn }) {
		t.Errorf("answers differ: %q", answers)
	}
	if r.state(pat) != "none" || r.state(sam) != models.HouseholdMemberActive || r.state(kim) != models.HouseholdMemberActive {
		t.Errorf("states: %s %s", r.state(pat), r.state(sam))
	}
	if e := r.events(auditHouseholdCancel); len(e) != 1 || e[0].ActorID != nil || *e[0].TargetID != pat.ID {
		t.Errorf("events: %+v", e)
	}
	for _, f := range []apiclient.HouseholdMembersForm{{Cancel: strings.Repeat("x", 300)}, {Invite: strings.Repeat("x", 300)}} {
		res, err := r.members(alex, f)
		want(t, "too long", res, err, 0, true)
	}
}

func TestInvitationsAreLimitedPerDayPerHouseholdAndByEight(t *testing.T) {
	t.Run("ten a day per owner", func(t *testing.T) {
		r := newDevRig(t)
		alex := r.person("alex")
		r.join(alex, true)
		for i := range maxInvitesPerDay {
			r.invite(alex, "nobody"+strconv.Itoa(i))
		}
		res, err := r.members(alex, apiclient.HouseholdMembersForm{Invite: "one-more"})
		want(t, "the eleventh", res, err, 429, false)
	})
	t.Run("twenty attempts per household, whether the account exists or not", func(t *testing.T) {
		for _, login := range []string{"hit", "miss"} {
			t.Run(login, func(t *testing.T) {
				r := newDevRig(t)
				alex, olga, max := r.person("alex"), r.person("olga"), r.person("max")
				r.join(alex, true)
				r.join(olga, true)
				r.join(max, true)
				name := func(i int) string {
					if login == "hit" {
						u := r.user("p"+strconv.Itoa(i), false)
						return u.Username
					}
					return "nobody" + strconv.Itoa(i)
				}
				for i := range maxPendingInvites {
					r.invite([]person{alex, olga}[i/maxInvitesPerDay], name(i))
				}
				res, err := r.members(max, apiclient.HouseholdMembersForm{Invite: name(maxPendingInvites)})
				want(t, "the twenty-first", res, err, 0, true)
				if res.Message != tooManyWaitingMsg || len(r.events(auditHouseholdInvite)) != maxPendingInvites {
					t.Error(res.Message, len(r.events(auditHouseholdInvite)))
				}
				// The person's own limit is named first: it is theirs in every household.
				res, err = r.members(alex, apiclient.HouseholdMembersForm{Invite: "again"})
				want(t, "over both", res, err, 429, false)
			})
		}
	})
	t.Run("eight active", func(t *testing.T) {
		r := newDevRig(t)
		alex := r.person("alex")
		r.join(alex, true)
		for i := range store.MaxHouseholdMembers - 1 {
			r.join(r.person("m"+strconv.Itoa(i)), false)
		}
		late := r.person("late")
		r.invite(alex, "late")
		res, err := r.answer(late, apiclient.HouseholdAccept)
		want(t, "the ninth", res, err, 0, true)
		if r.state(late) != models.HouseholdMemberPending {
			t.Errorf("state %s", r.state(late))
		}
		r.person("later")
		res, err = r.api.AdminHouseholdMembers(r.ctx(), r.house, apiclient.HouseholdMembersForm{Add: "later"})
		want(t, "the administrator adds a ninth", res, err, 0, true)
	})
}

func TestOnlyOwnersManageAHouseholdAndOnlyAdministratorsTheAdminRoutes(t *testing.T) {
	r, alex, sam, _ := home(t)
	out := r.person("out")
	other, err := r.st.CreateHousehold(context.Background(), models.Household{Name: "Other", CreatedBy: out.ID}, out.ID)
	if err != nil {
		t.Fatal(err)
	}
	form := apiclient.YOWScaleForm{Label: "x", Enabled: true}
	calls := map[string]func(p person, u, h int64) (apiclient.DeviceResult, error){
		"rename": func(p person, u, h int64) (apiclient.DeviceResult, error) {
			return r.api.RenameHousehold(p.ctx, u, h, "Mine")
		},
		"delete": func(p person, u, h int64) (apiclient.DeviceResult, error) {
			return r.api.DeleteHousehold(p.ctx, u, h, testPassword)
		},
		"members": func(p person, u, h int64) (apiclient.DeviceResult, error) {
			return r.api.HouseholdMembers(p.ctx, u, h, apiclient.HouseholdMembersForm{Invite: "out"})
		},
		"save scale": func(p person, u, h int64) (apiclient.DeviceResult, error) {
			return r.api.HouseholdSaveScale(p.ctx, u, h, r.scale, form)
		},
		"delete scale": func(p person, u, h int64) (apiclient.DeviceResult, error) {
			return r.api.HouseholdDeleteScale(p.ctx, u, h, r.scale, testPassword)
		},
		"capture": func(p person, u, h int64) (apiclient.DeviceResult, error) {
			return r.api.HouseholdCapture(p.ctx, u, h, r.scale)
		},
	}
	for name, call := range calls {
		res, err := call(sam, sam.ID, r.house)
		want(t, name+" by a member", res, err, 403, false)
		res, err = call(out, out.ID, r.house)
		want(t, name+" by a stranger", res, err, 404, false)
		res, err = call(alex, alex.ID, other.ID)
		want(t, name+" in another household", res, err, 404, false)
		res, err = call(sam, alex.ID, r.house)
		want(t, name+" as somebody else", res, err, 404, false)
		res, err = call(person{ctx: context.Background()}, alex.ID, r.house)
		want(t, name+" without a session", res, err, 401, false)
	}
	// The scale is not the other household's.
	res, err := r.api.HouseholdSaveScale(out.ctx, out.ID, other.ID, r.scale, form)
	want(t, "another household's scale", res, err, 404, false)
	res, err = r.api.HouseholdLeave(out.ctx, out.ID, r.house)
	want(t, "leave a household one is not in", res, err, 404, false)
	if _, err := r.api.AdminHouseholds(alex.ctx); apiclient.StatusOf(err) != 403 {
		t.Error("admin list", err)
	}
	for name, call := range map[string]func() (apiclient.DeviceResult, error){
		"create": func() (apiclient.DeviceResult, error) {
			res, err := r.api.AdminCreateHousehold(alex.ctx, apiclient.HouseholdForm{Name: "x"})
			return created(res), err
		},
		"rename": func() (apiclient.DeviceResult, error) { return r.api.AdminRenameHousehold(alex.ctx, r.house, "x") },
		"delete": func() (apiclient.DeviceResult, error) {
			return r.api.AdminDeleteHousehold(alex.ctx, r.house, testPassword)
		},
		"members": func() (apiclient.DeviceResult, error) {
			return r.api.AdminHouseholdMembers(alex.ctx, r.house, apiclient.HouseholdMembersForm{Add: "out"})
		},
		"settings": func() (apiclient.DeviceResult, error) {
			_, err := r.api.AdminHouseholdSettings(alex.ctx, apiclient.HouseholdSettingsForm{Creation: apiclient.HouseholdsByUsers})
			return apiclient.DeviceResult{}, err
		},
	} {
		res, err := call()
		want(t, "admin "+name+" by an owner", res, err, 403, false)
	}
	// An owner cannot add somebody without asking them, and a change is exactly one.
	for _, f := range []apiclient.HouseholdMembersForm{{Add: "out"}, {Add: "out", Invite: "out"}, {}, {Invite: "x", Remove: sam.ID}} {
		res, err := r.members(alex, f)
		want(t, "not one change", res, err, 0, true)
	}
	if r.state(out) != "none" {
		t.Error("a refused call changed something")
	}
}

func TestOwnersManageMembersAndTheLastOwnerStays(t *testing.T) {
	r, alex, sam, kim := home(t)
	owner := func(p, target person, on bool, current string) (apiclient.DeviceResult, error) {
		return r.members(p, apiclient.HouseholdMembersForm{Owner: &apiclient.HouseholdOwnerForm{UserID: target.ID, Owner: on}, Current: current})
	}
	view := func(p person) apiclient.HouseholdView {
		t.Helper()
		v, err := r.api.Household(p.ctx, p.ID, r.house)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	// A member sees the owners and themselves, an owner everybody.
	if v := view(sam); v.Owner || len(v.Members) != 2 || v.Members[0].Name != "alex" || v.Members[1].Name != "sam" || len(v.Scales) != 1 || v.Scales[0].CaptureState != "" {
		t.Errorf("sam sees %+v", v)
	}
	if v := view(alex); !v.Owner || len(v.Members) != 3 || v.Scales[0].Label != "Bathroom" {
		t.Errorf("alex sees %+v", v)
	}
	res, err := r.api.HouseholdLeave(alex.ctx, alex.ID, r.house)
	want(t, "the last owner leaves", res, err, 0, true)
	res, err = owner(alex, alex, false, testPassword)
	want(t, "the last owner steps down", res, err, 0, true)
	res, err = r.members(alex, apiclient.HouseholdMembersForm{Remove: alex.ID, Current: testPassword})
	want(t, "the last owner removes themselves", res, err, 0, true)
	res, err = r.members(alex, apiclient.HouseholdMembersForm{Remove: 999})
	want(t, "remove a stranger", res, err, 404, false)
	res, err = owner(alex, person{User: models.User{ID: 999}}, true, testPassword)
	want(t, "promote a stranger", res, err, 404, false)
	waiting := r.person("waiting")
	r.invite(alex, "waiting")
	res, err = owner(alex, waiting, true, testPassword)
	want(t, "promote a pending invitation", res, err, 404, false)
	res, err = r.members(alex, apiclient.HouseholdMembersForm{Remove: waiting.ID})
	want(t, "remove a pending invitation by id", res, err, 404, false)

	res, err = owner(alex, sam, true, "")
	want(t, "promote without the password", res, err, 422, false)
	res, err = owner(alex, sam, true, testPassword)
	want(t, "promote", res, err, 0, false)
	res, err = owner(alex, alex, false, testPassword)
	want(t, "step down", res, err, 0, false)
	res, err = owner(sam, alex, true, testPassword)
	want(t, "promote back", res, err, 0, false)
	// Invitations of an owner who is demoted are dropped.
	pat := r.person("pat")
	r.invite(alex, "pat")
	res, err = owner(sam, alex, false, testPassword)
	want(t, "demote", res, err, 0, false)
	if r.state(pat) != "none" {
		t.Errorf("pat: %s", r.state(pat))
	}
	if got := r.notices(alex); len(got) != 2 || !strings.HasPrefix(got[0], "You are no longer an owner") || !strings.HasPrefix(got[1], "You are now an owner") {
		t.Errorf("alex notices: %q", got)
	}
	res, err = r.api.HouseholdLeave(alex.ctx, alex.ID, r.house)
	want(t, "leave", res, err, 0, false)
	if r.state(alex) != "none" || !slices.ContainsFunc(r.notices(sam), func(s string) bool { return strings.HasPrefix(s, "alex left") }) {
		t.Errorf("after leaving: %s %v", r.state(alex), r.notices(sam))
	}

	// Removing a member takes their place on the scale.
	res, err = r.api.DeviceSlot(sam.ctx, sam.ID, r.scale, apiclient.DeviceSlotForm{UserID: kim.ID, ShortName: "ki"})
	want(t, "slot", res, err, 0, false)
	res, err = r.members(sam, apiclient.HouseholdMembersForm{Remove: kim.ID})
	want(t, "remove", res, err, 0, false)
	if r.state(kim) != "none" || r.slotOf(kim) != nil || len(r.notices(kim)) != 1 {
		t.Errorf("after removal: %s %+v %v", r.state(kim), r.slotOf(kim), r.notices(kim))
	}
	res, err = r.api.DeviceSlot(sam.ctx, sam.ID, r.scale, apiclient.DeviceSlotForm{UserID: kim.ID, ShortName: "ki"})
	want(t, "slot of a former member", res, err, 404, false)
	// An owner removes another owner with the password, and can remove themselves then.
	r.join(kim, true)
	res, err = r.members(sam, apiclient.HouseholdMembersForm{Remove: kim.ID, Current: "wrong"})
	want(t, "remove an owner with a wrong password", res, err, 422, false)
	res, err = r.members(sam, apiclient.HouseholdMembersForm{Remove: sam.ID, Current: testPassword})
	want(t, "remove oneself", res, err, 0, false)
	for _, a := range []string{auditHouseholdOwner, auditHouseholdRemove, auditHouseholdLeave, auditDeviceSlot} {
		if len(r.events(a)) == 0 {
			t.Errorf("no %s event", a)
		}
	}
	res, err = r.api.RenameHousehold(kim.ctx, kim.ID, r.house, " The Smiths ")
	want(t, "rename", res, err, 0, false)
	res, err = r.api.RenameHousehold(kim.ctx, kim.ID, r.house, "")
	want(t, "rename to nothing", res, err, 0, true)
	if v := view(kim); v.Name != "The Smiths" {
		t.Errorf("name %q", v.Name)
	}
}

func TestOwnersLookAfterTheScales(t *testing.T) {
	r, alex, sam, _ := home(t)
	ctx := context.Background()
	save := func(f apiclient.YOWScaleForm) (apiclient.DeviceResult, error) {
		return r.api.HouseholdSaveScale(alex.ctx, alex.ID, r.house, r.scale, f)
	}
	res, err := save(apiclient.YOWScaleForm{Label: "", Enabled: true})
	want(t, "no label", res, err, 0, true)
	res, err = save(apiclient.YOWScaleForm{Label: "x", TimeZone: "Nowhere/x", Enabled: true})
	want(t, "bad zone", res, err, 0, true)
	res, err = save(apiclient.YOWScaleForm{Label: "Upstairs", TimeZone: "UTC"})
	want(t, "save", res, err, 0, false)
	if d, err := r.st.GetSharedDevice(ctx, r.scale); err != nil || d.Label != "Upstairs" || d.Enabled {
		t.Errorf("%+v %v", d, err)
	}
	body := r.enroll("WS30", "02:00:00:00:00:06", "Body").ID
	if err := r.st.BindSharedDevice(ctx, body, r.house); err != nil {
		t.Fatal(err)
	}
	capture := func(d int64) (apiclient.DeviceResult, error) {
		return r.api.HouseholdCapture(alex.ctx, alex.ID, r.house, d)
	}
	res, err = capture(body)
	want(t, "capture", res, err, 0, false)
	res, err = capture(body)
	want(t, "capture while one waits", res, err, 0, true)
	if err := r.reg.SetCaptured(ctx, body, "{}", time.Now()); err != nil {
		t.Fatal(err)
	}
	res, err = capture(body)
	want(t, "capture again at once", res, err, 0, true)
	if !strings.Contains(res.Message, "10 minutes") {
		t.Error(res.Message)
	}
	res, err = capture(r.scale)
	want(t, "a scale with its own list", res, err, 0, true)
	v, err := r.api.Household(alex.ctx, alex.ID, r.house)
	if err != nil || len(v.Scales) != 2 || !v.Scales[1].CanCapture || v.Scales[1].CaptureState != "captured" || v.Scales[0].CanCapture {
		t.Errorf("%+v %v", v.Scales, err)
	}

	res, err = r.api.HouseholdDeleteScale(alex.ctx, alex.ID, r.house, r.scale, "wrong")
	want(t, "delete with a wrong password", res, err, 422, false)
	res, err = r.api.HouseholdDeleteScale(alex.ctx, alex.ID, r.house, r.scale, testPassword)
	want(t, "delete", res, err, 0, false)
	if _, err := r.st.GetSharedDevice(ctx, r.scale); err == nil {
		t.Error("the device is still there")
	}
	if n := r.notices(sam); len(n) != 1 || n[0] != "alex removed Upstairs." && !strings.Contains(n[0], "Upstairs") {
		t.Errorf("sam: %q", n)
	}
	res, err = r.api.HouseholdDeleteScale(alex.ctx, alex.ID, r.house, r.scale, testPassword)
	want(t, "delete twice", res, err, 404, false)

	// Deleting the household removes its other scale.
	res, err = r.api.DeleteHousehold(alex.ctx, alex.ID, r.house, "wrong")
	want(t, "delete the household with a wrong password", res, err, 422, false)
	res, err = r.api.DeleteHousehold(alex.ctx, alex.ID, r.house, testPassword)
	want(t, "delete the household", res, err, 0, false)
	if _, err := r.st.GetSharedDevice(ctx, body); err == nil {
		t.Error("the scale of the household stayed")
	}
	if !slices.ContainsFunc(r.notices(sam), func(s string) bool { return strings.HasPrefix(s, "alex deleted") }) || len(r.events(auditHouseholdDelete)) != 1 {
		t.Errorf("%q", r.notices(sam))
	}
}

func TestTheAdministratorManagesEveryHousehold(t *testing.T) {
	r := newDevRig(t)
	sam, kim := r.person("sam"), r.person("kim")
	ctx := context.Background()
	res, err := r.api.AdminCreateHousehold(r.ctx(), apiclient.HouseholdForm{Name: ""})
	want(t, "no name", created(res), err, 0, true)
	res, err = r.api.AdminCreateHousehold(r.ctx(), apiclient.HouseholdForm{Name: "Sam's", FirstOwner: "nobody"})
	want(t, "unknown owner", created(res), err, 0, true)
	res, err = r.api.AdminCreateHousehold(r.ctx(), apiclient.HouseholdForm{Name: "Sam's", FirstOwner: "sam"})
	want(t, "create", created(res), err, 0, false)
	r.house = res.ID
	if r.state(sam) != "owner-active" || len(r.notices(sam)) != 1 {
		t.Errorf("sam: %s %q", r.state(sam), r.notices(sam))
	}
	own, err := r.api.AdminCreateHousehold(r.ctx(), apiclient.HouseholdForm{Name: "Admin's"})
	want(t, "own", created(own), err, 0, false)
	members := func(f apiclient.HouseholdMembersForm) (apiclient.DeviceResult, error) {
		return r.api.AdminHouseholdMembers(r.ctx(), r.house, f)
	}
	if err := r.st.BindSharedDevice(ctx, r.scale, r.house); err != nil {
		t.Fatal(err)
	}
	got, err := members(apiclient.HouseholdMembersForm{Add: "kim"})
	want(t, "add", got, err, 0, false)
	if r.state(kim) != models.HouseholdMemberActive || r.slotOf(kim) == nil || len(r.notices(kim)) != 1 {
		t.Errorf("kim: %s %+v", r.state(kim), r.slotOf(kim))
	}
	for _, login := range []string{"kim", "nobody", ""} {
		got, err = members(apiclient.HouseholdMembersForm{Add: " " + login})
		want(t, "add "+login, got, err, 0, true)
	}
	pat := r.person("pat")
	got, err = members(apiclient.HouseholdMembersForm{Invite: "pat"})
	want(t, "invite", got, err, 0, false)
	page, err := r.api.AdminHouseholds(r.ctx())
	if err != nil || page.Creation != apiclient.HouseholdsByAdmins || len(page.Households) != 2 {
		t.Fatalf("%+v %v", page, err)
	}
	h := page.Households[0]
	if h.Name != "Sam's" || h.NoOwner || len(h.Members) != 3 || len(h.Scales) != 1 || h.Scales[0].PlacesTaken != 1 {
		t.Errorf("%+v", h)
	}
	got, err = members(apiclient.HouseholdMembersForm{Remove: pat.ID})
	want(t, "remove an invitation", got, err, 0, false)
	got, err = members(apiclient.HouseholdMembersForm{Owner: &apiclient.HouseholdOwnerForm{UserID: kim.ID, Owner: true}, Current: testPassword})
	want(t, "make an owner", got, err, 0, false)
	got, err = members(apiclient.HouseholdMembersForm{Remove: sam.ID, Current: testPassword})
	want(t, "remove an owner", got, err, 0, false)
	if n := r.notices(sam); !slices.ContainsFunc(n, func(s string) bool { return strings.HasPrefix(s, "An administrator removed you") }) {
		t.Errorf("sam: %q", n)
	}
	got, err = r.api.AdminRenameHousehold(r.ctx(), r.house, "Kim's")
	want(t, "rename", got, err, 0, false)
	got, err = r.api.AdminRenameHousehold(r.ctx(), 999, "x")
	want(t, "rename nothing", got, err, 404, false)
	got, err = r.api.AdminDeleteHousehold(r.ctx(), r.house, testPassword)
	want(t, "delete", got, err, 0, false)
	if !slices.ContainsFunc(r.notices(kim), func(s string) bool { return strings.HasPrefix(s, "An administrator deleted") }) {
		t.Errorf("kim: %q", r.notices(kim))
	}
	got, err = r.api.AdminDeleteHousehold(r.ctx(), r.house, testPassword)
	want(t, "delete twice", got, err, 404, false)
}

func TestTheHouseholdRoutesRefuseBadRequests(t *testing.T) {
	r := newDevRig(t)
	r.join(person{User: r.admin}, true)
	own := "/users/" + strconv.FormatInt(r.admin.ID, 10) + "/households"
	h := "/" + strconv.FormatInt(r.house, 10)
	d := "/devices/" + strconv.FormatInt(r.scale, 10)
	for _, p := range []string{own, own + h, own + h + "/members", own + h + "/answer", own + h + d,
		"/admin/households", "/admin/households/settings", "/admin/households" + h, "/admin/households" + h + "/members"} {
		if code, body, err := r.rawDo("POST", p, "{"); err != nil || code != 400 {
			t.Errorf("POST %s: %d %s %v", p, code, body, err)
		}
	}
	for _, p := range []string{own + h, own + h + d, "/admin/households" + h} {
		if code, body, err := r.rawDo("DELETE", p, "{"); err != nil || code != 400 {
			t.Errorf("DELETE %s: %d %s %v", p, code, body, err)
		}
	}
	for _, p := range []string{own + "/x", own + "/x/members", own + "/x/answer", own + "/x/leave", own + h + "/devices/x", own + h + "/devices/x/capture", "/admin/households/x", "/admin/households/x/members"} {
		if code, body, err := r.rawDo("POST", p, `{}`); err != nil || code != 404 {
			t.Errorf("%s: %d %s %v", p, code, body, err)
		}
	}
}

// Risky changes by someone with two-step verification need a recent code, which the step-up routes
// give to an owner who is not an administrator.
func TestAnOwnerWithTwoStepVerificationEntersACodeFirst(t *testing.T) {
	r, alex, sam, _ := home(t)
	ctx := context.Background()
	const secret = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	if err := r.st.PutPendingTOTP(ctx, alex.ID, secret); err != nil {
		t.Fatal(err)
	}
	if err := r.st.ConfirmTOTP(ctx, alex.ID, 1); err != nil {
		t.Fatal(err)
	}
	promote := apiclient.HouseholdMembersForm{Owner: &apiclient.HouseholdOwnerForm{UserID: sam.ID, Owner: true}, Current: testPassword}
	if _, err := r.members(alex, promote); !apiclient.IsCode(err, apiclient.CodeStepUp) {
		t.Fatal("promoted without a code", err)
	}
	if need, err := r.api.StepUp(alex.ctx, alex.ID); err != nil || !need {
		t.Fatal(need, err)
	}
	if o, err := r.api.StepUpVerify(alex.ctx, alex.ID, "000000x"); err != nil || o.Status != http.StatusUnauthorized {
		t.Fatalf("%+v %v", o, err)
	}
	if _, err := r.api.StepUpVerify(sam.ctx, alex.ID, "1"); apiclient.StatusOf(err) != 404 {
		t.Fatal("somebody else's step-up", err)
	}
	code, err := totpCode(secret, totpStep(time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := apiclient.Request{Cookie: sessionCookie + "=session-of-alex-0123456789abcdef", ClientIP: "203.0.113.8", Host: "dexa.example.com", Secure: true, Relay: rec}
	o, err := r.api.StepUpVerify(apiclient.WithRequest(ctx, req), alex.ID, code)
	if err != nil || o.Redirect != "/u/"+strconv.FormatInt(alex.ID, 10)+"/households" {
		t.Fatalf("%+v %v", o, err)
	}
	proof := relayedCookie(rec, adminCookie)
	if proof == nil || proof.Path != "/" {
		t.Fatalf("proof cookie %+v", proof)
	}
	req.Cookie += "; " + adminCookie + "=" + proof.Value
	alex.ctx = apiclient.WithRequest(ctx, req)
	res, err := r.members(alex, promote)
	want(t, "with the code", res, err, 0, false)
}

func TestThePagesSayWhoIsLeftOffAScaleForAnIncompleteProfile(t *testing.T) {
	r, alex, sam, _ := home(t)
	if err := r.reg.ReplaceSlots(context.Background(), r.scale, []yowstore.Slot{
		{DeviceID: r.scale, YOWUserID: 1, UserID: alex.ID, ShortName: "A"}, {DeviceID: r.scale, YOWUserID: 2, UserID: sam.ID, ShortName: "S"},
	}); err != nil {
		t.Fatal(err)
	}
	const gap = "height, birth date, sex and weight"
	missing := func(p person) map[int64]string {
		t.Helper()
		v, err := r.api.Household(p.ctx, p.ID, r.house)
		if err != nil {
			t.Fatal(err)
		}
		out := map[int64]string{}
		for _, m := range v.Members {
			out[m.UserID] = m.Missing
		}
		return out
	}
	if got := missing(alex); got[alex.ID] != gap || got[sam.ID] != gap {
		t.Fatalf("the owner: %v", got)
	}
	if got := missing(sam); got[alex.ID] != "" || got[sam.ID] != gap { // a member is not told about others
		t.Fatalf("a member: %v", got)
	}
	v, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
	if err != nil || len(v.Members) != 3 || v.Members[0].Missing != gap || v.Members[1].Missing != "" || v.Members[2].Missing != gap { // kim has no slot
		t.Fatal(v.Members, err)
	}
	scales, err := r.api.AdminYOWScales(r.ctx())
	if err != nil || len(scales) != 1 || len(scales[0].Slots) != 2 || scales[0].Slots[0].Missing != gap {
		t.Fatal(scales, err)
	}
}
