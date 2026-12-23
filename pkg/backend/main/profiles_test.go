package mainbackend

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/frontend"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// Guest and child profiles of a household, over a real TCP split.

var kidForm = apiclient.HouseholdProfileForm{Name: "Robin", HeightCm: "120,5", BirthDate: "2018-03-04", Sex: models.SexFemale}

// profile adds a profile as p, an owner, and returns its row.
func (r *devRig) profile(p person, f apiclient.HouseholdProfileForm) models.User {
	r.t.Helper()
	res, err := r.api.CreateProfile(p.ctx, p.ID, r.house, f)
	want(r.t, "add a profile", res, err, 0, false)
	all, err := r.st.ListProfiles(context.Background(), r.house)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, u := range all {
		if u.FirstName == f.Name {
			return u
		}
	}
	r.t.Fatal("no profile", f.Name)
	return models.User{}
}

func (r *devRig) bodyReadings(u models.User) []models.ScaleReading {
	r.t.Helper()
	return r.readings(person{User: u})
}

func (r *devRig) isThere(id int64) bool {
	r.t.Helper()
	_, err := r.st.GetUser(context.Background(), id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		r.t.Fatal(err)
	}
	return err == nil
}

// nothingOf checks that neither the store, a scale nor the body service keeps anything of the profile.
func (r *devRig) nothingOf(p models.User) {
	r.t.Helper()
	if r.isThere(p.ID) {
		r.t.Error("the profile is still there")
	}
	if r.slotOf(person{User: p}) != nil {
		r.t.Error("it has a slot")
	}
	if rs := r.bodyReadings(p); len(rs) != 0 {
		r.t.Error("its readings are kept", len(rs))
	}
}

func TestOwnersLookAfterTheProfilesOfTheirHousehold(t *testing.T) {
	r := newDevRig(t)
	ctx := context.Background()
	alex, _, kim := r.household()
	out := r.person("out")
	kid := r.profile(alex, kidForm)
	if !kid.IsProfile() || *kid.HeightCm != 120.5 || kid.Sex != models.SexFemale {
		t.Fatalf("%+v", kid)
	}
	if r.slotOf(person{User: kid}) == nil {
		t.Error("no slot on the household's scale")
	}

	// The members page: owners see the profile, marked; a member does not see it at all.
	v, err := r.api.Household(alex.ctx, alex.ID, r.house)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(v.Members, func(m apiclient.HouseholdPerson) bool { return m.UserID == kid.ID })
	if i < 0 || !v.Members[i].Profile || v.Members[i].Name != "Robin" || v.Members[i].Missing == "" {
		t.Fatalf("%+v", v.Members)
	}
	if v, err := r.api.Household(kim.ctx, kim.ID, r.house); err != nil || slices.ContainsFunc(v.Members, func(m apiclient.HouseholdPerson) bool { return m.Profile }) {
		t.Fatal(v.Members, err)
	}

	// A weigh-in is assigned to the profile, moved away and back, and listed for the owners.
	id := r.park("p", devNow, 25)
	res, err := r.api.DeviceAssign(alex.ctx, alex.ID, r.scale, id, kid.ID)
	want(t, "assign", res, err, 0, false)
	if len(r.notices(person{User: kid})) != 0 {
		t.Error("a profile got a notice")
	}
	owner, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
	if err != nil || len(owner.Readings) != 1 || owner.Readings[0].UserID != kid.ID {
		t.Fatal(owner.Readings, err)
	}
	rid := owner.Readings[0].ID
	res, err = r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: []int64{rid}, ToUserID: alex.ID, Current: testPassword})
	want(t, "move away", res, err, 0, false)
	back := r.readings(alex)[0].ID
	res, err = r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: []int64{back}, ToUserID: kid.ID, Current: testPassword})
	want(t, "move to the profile", res, err, 0, false)
	if len(r.notices(person{User: kid})) != 0 {
		t.Error("a profile got a notice")
	}

	view, err := r.api.Profile(alex.ctx, alex.ID, r.house, kid.ID, "")
	if err != nil || view.Name != "Robin" || view.BirthDate != "2018-03-04" || view.Household != "Home" || len(view.Readings) != 1 || *view.Readings[0].WeightKg != 25 {
		t.Fatalf("%+v %v", view, err)
	}
	if _, err := r.api.Profile(alex.ctx, alex.ID, r.house, kid.ID, "garbage"); apiclient.StatusOf(err) != 400 {
		t.Error("a bad page", err)
	}

	res, err = r.api.UpdateProfile(alex.ctx, alex.ID, r.house, kid.ID, apiclient.HouseholdProfileForm{Name: "Sasha"})
	want(t, "rename", res, err, 0, false)
	if u, err := r.st.GetUser(ctx, kid.ID); err != nil || u.FirstName != "Sasha" || u.HeightCm != nil || u.BirthDate != nil {
		t.Fatalf("%+v %v", u, err)
	}

	// Nobody but the owners: not a member, not a stranger, not an administrator who is no owner.
	admin := person{User: r.admin, ctx: r.ctx()}
	for name, c := range map[string]struct {
		p      person
		status int
	}{"a member": {kim, 403}, "a stranger": {out, 404}, "an administrator": {admin, 404}, "nobody": {person{User: alex.User, ctx: ctx}, 401}} {
		for what, call := range map[string]func() (apiclient.DeviceResult, error){
			"add": func() (apiclient.DeviceResult, error) { return r.api.CreateProfile(c.p.ctx, c.p.ID, r.house, kidForm) },
			"see": func() (apiclient.DeviceResult, error) {
				_, err := r.api.Profile(c.p.ctx, c.p.ID, r.house, kid.ID, "")
				return apiclient.DeviceResult{}, err
			},
			"change": func() (apiclient.DeviceResult, error) {
				return r.api.UpdateProfile(c.p.ctx, c.p.ID, r.house, kid.ID, kidForm)
			},
			"remove": func() (apiclient.DeviceResult, error) {
				return r.api.DeleteProfile(c.p.ctx, c.p.ID, r.house, kid.ID, testPassword)
			},
			"delete a reading": func() (apiclient.DeviceResult, error) {
				return r.api.DeleteProfileReading(c.p.ctx, c.p.ID, r.house, kid.ID, view.Readings[0].ID)
			},
		} {
			res, err := call()
			want(t, what+" by "+name, res, err, c.status, false)
		}
	}
	// An account is not reached as a profile, and nor is a profile of no household of the owner.
	res, err = r.api.DeleteProfile(alex.ctx, alex.ID, r.house, kim.ID, testPassword)
	want(t, "a member as a profile", res, err, 404, false)
	res, err = r.api.DeleteProfile(alex.ctx, alex.ID, r.house, 0, testPassword)
	want(t, "no profile", res, err, 404, false)
	res, err = r.api.DeleteProfileReading(alex.ctx, alex.ID, r.house, kid.ID, 0)
	want(t, "no reading", res, err, 404, false)

	current := r.bodyReadings(kid)[0].ID
	res, err = r.api.DeleteProfileReading(alex.ctx, alex.ID, r.house, kid.ID, current)
	want(t, "delete a reading", res, err, 0, false)
	res, err = r.api.DeleteProfileReading(alex.ctx, alex.ID, r.house, kid.ID, current)
	want(t, "again", res, err, 404, false)
	if len(r.bodyReadings(kid)) != 0 {
		t.Error("the reading stayed")
	}

	// Removal needs the password, and takes the readings and the slot.
	r.weigh(person{User: kid}, devNow, 26, "k1")
	res, err = r.api.DeleteProfile(alex.ctx, alex.ID, r.house, kid.ID, "wrong password 123")
	if apiclient.StatusOf(err) == 0 && !res.Refused {
		t.Fatal("removed with a wrong password", res, err)
	}
	if !r.isThere(kid.ID) || len(r.bodyReadings(kid)) != 1 {
		t.Fatal("a refused removal changed something")
	}
	res, err = r.api.DeleteProfile(alex.ctx, alex.ID, r.house, kid.ID, testPassword)
	want(t, "remove", res, err, 0, false)
	r.nothingOf(kid)
	for action, n := range map[string]int{auditProfileCreate: 1, auditProfileUpdate: 1, auditProfileDelete: 1, auditProfileReadingDelete: 1} {
		if e := r.events(action); len(e) != n {
			t.Error(action, len(e))
		}
	}
}

func TestProfileFormsAreChecked(t *testing.T) {
	r := newDevRig(t)
	alex, _, _ := r.household()
	kid := r.profile(alex, kidForm)
	for name, c := range map[string]struct {
		f   apiclient.HouseholdProfileForm
		msg string
	}{
		"no name":      {apiclient.HouseholdProfileForm{Name: " "}, profileNameMsg},
		"a height":     {apiclient.HouseholdProfileForm{Name: "a", HeightCm: "10"}, profileHeightMsg},
		"no number":    {apiclient.HouseholdProfileForm{Name: "a", HeightCm: "NaN"}, profileHeightMsg},
		"a birth date": {apiclient.HouseholdProfileForm{Name: "a", BirthDate: "1700-01-01"}, birthDateInvalid},
		"a sex":        {apiclient.HouseholdProfileForm{Name: "a", Sex: "x"}, sexInvalid},
	} {
		res, err := r.api.CreateProfile(alex.ctx, alex.ID, r.house, c.f)
		if err != nil || !res.Refused || res.Message != c.msg {
			t.Error(name, res, err)
		}
		res, err = r.api.UpdateProfile(alex.ctx, alex.ID, r.house, kid.ID, c.f)
		if err != nil || !res.Refused {
			t.Error("changing", name, res, err)
		}
	}
	base := "/users/" + strconv.FormatInt(alex.ID, 10) + "/households/" + strconv.FormatInt(r.house, 10) + "/profiles"
	for _, path := range []string{base, base + "/" + strconv.FormatInt(kid.ID, 10)} {
		if err := r.api.Post(alex.ctx, path, "not an object", nil); apiclient.StatusOf(err) != 400 {
			t.Error(path, err)
		}
	}
	// A household holds 8, profiles among them.
	for range 4 {
		r.profile(alex, apiclient.HouseholdProfileForm{Name: "Guest"})
	}
	res, err := r.api.CreateProfile(alex.ctx, alex.ID, r.house, kidForm)
	if err != nil || !res.Refused || res.Message != householdFullMsg {
		t.Error("a ninth", res, err)
	}
}

// A profile may be as young as one year; an account may not be younger than five.
func TestAProfileMayBeOneYearOld(t *testing.T) {
	r := newDevRig(t)
	alex, _, _ := r.household()
	born := func(years, days int) string {
		return time.Now().UTC().AddDate(-years, 0, -days).Format("2006-01-02")
	}
	baby := r.profile(alex, apiclient.HouseholdProfileForm{Name: "Baby", BirthDate: born(1, 1)})
	if baby.BirthDate == nil {
		t.Fatal("no birth date")
	}
	res, err := r.api.CreateProfile(alex.ctx, alex.ID, r.house, apiclient.HouseholdProfileForm{Name: "New", BirthDate: born(0, 300)})
	if err != nil || !res.Refused || res.Message != birthDateInvalid {
		t.Error("under one year", res, err)
	}
	if _, ok := parseBirthDate(born(4, 0), minAgeYears, time.Now().UTC()); ok {
		t.Error("an account of four")
	}
}

// Every way in: a profile is no account, to the administrator's routes, to the invitations and to
// the credentials.
func TestNoDoorOpensForAProfile(t *testing.T) {
	r := newDevRig(t)
	ctx := context.Background()
	alex, _, _ := r.household()
	kid := r.profile(alex, kidForm)
	rctx := r.ctx()

	for name, call := range map[string]func() (apiclient.AdminResult, error){
		"role": func() (apiclient.AdminResult, error) { return r.api.AdminSetRole(rctx, kid.ID, models.RoleAdmin) },
		"password": func() (apiclient.AdminResult, error) {
			return r.api.AdminSetPassword(rctx, kid.ID, "a long password 123")
		},
		"reset link": func() (apiclient.AdminResult, error) { return r.api.AdminResetLink(rctx, kid.ID, false) },
		"delete":     func() (apiclient.AdminResult, error) { return r.api.AdminDeleteUser(rctx, kid.ID) },
		"two-step":   func() (apiclient.AdminResult, error) { return r.api.AdminRemoveTwoFactor(rctx, kid.ID) },
		"sync":       func() (apiclient.AdminResult, error) { return r.api.AdminSetStrengthLevel(rctx, kid.ID, true) },
		"bulk":       func() (apiclient.AdminResult, error) { return r.api.AdminSetStrengthLevelBulk(rctx, kid.ID, true) },
		"push":       func() (apiclient.AdminResult, error) { return r.api.AdminSetStrengthLevelPush(rctx, kid.ID, true) },
		"withings":   func() (apiclient.AdminResult, error) { return r.api.AdminSetWithingsAuto(rctx, kid.ID, true) },
		"verbose":    func() (apiclient.AdminResult, error) { return r.api.AdminSetWithingsVerbose(rctx, kid.ID, true) },
	} {
		if res, err := call(); apiclient.StatusOf(err) != 404 {
			t.Error(name, res, err)
		}
	}

	res0, err := r.api.AdminResumeSchedule(rctx, kid.ID, kindWithingsImport)
	if apiclient.StatusOf(err) != 404 {
		t.Error("resume", res0, err)
	}
	if res, err := r.api.AdminResumeSchedule(rctx, alex.ID, kindWithingsImport); err != nil {
		t.Error("resume of an account", res, err)
	}

	// It is no user anywhere an account is listed or looked up.
	page, err := r.api.AdminPage(rctx, "")
	if err != nil || slices.ContainsFunc(page.Users, func(u apiclient.AdminUser) bool { return u.ID == kid.ID }) || page.Status.Users != 4 {
		t.Fatal("the admin page", len(page.Users), page.Status.Users, err)
	}
	handle := kid.Username
	res, err := r.members(alex, apiclient.HouseholdMembersForm{Invite: handle})
	want(t, "invite", res, err, 0, false) // the neutral reply
	for name, f := range map[string]apiclient.HouseholdMembersForm{
		"remove":    {Remove: kid.ID},
		"owner":     {Owner: &apiclient.HouseholdOwnerForm{UserID: kid.ID, Owner: true}, Current: testPassword},
		"not owner": {Owner: &apiclient.HouseholdOwnerForm{UserID: kid.ID}, Current: testPassword},
	} {
		res, err := r.members(alex, f)
		if apiclient.StatusOf(err) != 404 {
			t.Error(name, res, err)
		}
		res, err = r.api.AdminHouseholdMembers(rctx, r.house, f)
		if apiclient.StatusOf(err) == 0 && !res.Refused {
			t.Error("admin", name, res, err)
		}
	}
	res, err = r.api.AdminHouseholdMembers(rctx, r.house, apiclient.HouseholdMembersForm{Add: handle})
	if err != nil || !res.Refused {
		t.Error("add by name", res, err)
	}
	made, err := r.api.AdminCreateHousehold(rctx, apiclient.HouseholdForm{Name: "Own", FirstOwner: handle})
	if err != nil || !made.Refused {
		t.Error("a household of its own", made, err)
	}

	// The administrator sees that it exists, and nothing to sign in with.
	admin, err := r.api.AdminHouseholds(rctx)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(admin.Households[0].Members, func(m apiclient.AdminHouseholdPerson) bool { return m.UserID == kid.ID })
	if i < 0 || !admin.Households[0].Members[i].Profile || admin.Households[0].Members[i].Username != "" {
		t.Fatalf("%+v", admin.Households[0].Members)
	}

	// Credentials that reached the database some other way resolve to nobody.
	token := "dexa-kid-session-0123456789abcdef"
	if err := r.st.ExecForTests(ctx, "INSERT INTO sessions (token_hash, user_id, method, created_at, expires_at) VALUES (?, ?, 'x', ?, ?)",
		hashToken(token), kid.ID, time.Now().UTC(), time.Now().Add(time.Hour).UTC()); err != nil {
		t.Fatal(err)
	}
	cctx := apiclient.WithRequest(ctx, apiclient.Request{Cookie: sessionCookie + "=" + token, ClientIP: "203.0.113.9", Host: "dexa.example.com", Secure: true})
	if _, err := r.api.Household(cctx, kid.ID, r.house); apiclient.StatusOf(err) != 401 {
		t.Error("a session", err)
	}
	access := tokenPrefix + "kid0123456789abcdef"
	if err := r.st.ExecForTests(ctx, "INSERT INTO access_tokens (user_id, name, prefix, token_hash, created_at) VALUES (?, 'n', 'p', ?, ?)",
		kid.ID, hashToken(access), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/users/" + strconv.FormatInt(kid.ID, 10) + "/scale-readings", "/api/v1/users"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+access)
		w := httptest.NewRecorder()
		r.b.PublicHandler().ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Error(path, w.Code, w.Body.String())
		}
	}
	if _, ok, err := foundUser(r.st.GetUser(ctx, kid.ID)); ok || err != nil {
		t.Error("an authenticator found it", ok, err)
	}
	if err := r.b.startSession(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil), kid.ID, "test"); !errors.Is(err, store.ErrNotFound) {
		t.Error("a session was made", err)
	}
	if _, _, err := r.b.newResetToken(ctx, kid.ID, nil, time.Hour); !errors.Is(err, store.ErrNotFound) {
		t.Error("a reset link was made", err)
	}
	valkey := valkeySessions{users: r.st}
	if err := valkey.CreateSession(ctx, "h", kid.ID, "test", time.Now().Add(time.Hour)); !errors.Is(err, store.ErrNotFound) {
		t.Error("a Valkey session", err)
	}
	if err := valkey.CreateSession(ctx, "h", 424242, "test", time.Now().Add(time.Hour)); !errors.Is(err, store.ErrNotFound) {
		t.Error("a Valkey session for nobody", err)
	}

	// A session that Valkey holds resolves to nobody too.
	held := valkeySessions{SessionState: heldSession{kid.ID}, users: r.st}
	if _, err := held.UserBySession(ctx, "h"); !errors.Is(err, store.ErrNotFound) {
		t.Error("a held session", err)
	}
	owned := valkeySessions{SessionState: heldSession{alex.ID}, users: r.st}
	if u, err := owned.UserBySession(ctx, "h"); err != nil || u.ID != alex.ID {
		t.Error("an account's session", u.ID, err)
	}
	if err := owned.CreateSession(ctx, "h", alex.ID, "test", time.Now().Add(time.Hour)); err != nil {
		t.Error(err)
	}

	// The Withings model never has it.
	if err := r.b.refitWithingsModel(ctx); err != nil {
		t.Fatal(err)
	}
}

// The maintenance sweep keeps what belongs to a profile, and a removal that takes a household takes
// its profiles' readings and slots.
func TestAProfilesDataLivesAndGoesWithItsHousehold(t *testing.T) {
	ctx := context.Background()
	setup := func(t *testing.T) (*devRig, person, person, models.User) {
		r := newDevRig(t)
		alex, sam, _ := r.household()
		kid := r.profile(alex, kidForm)
		r.weigh(person{User: kid}, devNow, 25, "k")
		if err := r.b.sweepBodyOrphans(ctx); err != nil {
			t.Fatal(err)
		}
		if len(r.bodyReadings(kid)) != 1 {
			t.Fatal("the sweep took a profile's readings")
		}
		return r, alex, sam, kid
	}
	t.Run("the household is deleted", func(t *testing.T) {
		r, alex, _, kid := setup(t)
		res, err := r.api.DeleteHousehold(alex.ctx, alex.ID, r.house, testPassword)
		want(t, "delete", res, err, 0, false)
		r.nothingOf(kid)
	})
	t.Run("one of two owners' accounts is deleted", func(t *testing.T) {
		r, alex, sam, kid := setup(t)
		if err := r.st.SetHouseholdMemberOwner(ctx, alex.ID, r.house, sam.ID, true); err != nil {
			t.Fatal(err)
		}
		if _, err := r.api.AdminDeleteUser(r.ctx(), alex.ID); err != nil {
			t.Fatal(err)
		}
		if !r.isThere(kid.ID) || len(r.bodyReadings(kid)) != 1 {
			t.Error("the profile went with one owner")
		}
	})
	t.Run("the last accounts are deleted", func(t *testing.T) {
		r, alex, sam, kid := setup(t)
		for _, m := range r.membersOf() {
			if m != alex.ID && m != sam.ID && m != kid.ID {
				if _, err := r.api.AdminDeleteUser(r.ctx(), m); err != nil {
					t.Fatal(err)
				}
			}
		}
		for _, id := range []int64{sam.ID, alex.ID} {
			if _, err := r.api.AdminDeleteUser(r.ctx(), id); err != nil {
				t.Fatal(err)
			}
		}
		r.nothingOf(kid)
	})
	t.Run("the last account leaves an ownerless household", func(t *testing.T) {
		r, _, sam, kid := setup(t)
		for _, m := range r.membersOf() {
			if m != sam.ID && m != kid.ID {
				if _, err := r.api.AdminDeleteUser(r.ctx(), m); err != nil {
					t.Fatal(err)
				}
			}
		}
		res, err := r.api.HouseholdLeave(sam.ctx, sam.ID, r.house)
		want(t, "leave", res, err, 0, false)
		r.nothingOf(kid)
	})
}

func (r *devRig) membersOf() []int64 {
	r.t.Helper()
	ms, err := r.st.ListHouseholdMembers(context.Background(), r.house)
	if err != nil {
		r.t.Fatal(err)
	}
	var ids []int64
	for _, m := range ms {
		ids = append(ids, m.UserID)
	}
	return ids
}

func TestTheProfileRoutesFailCleanly(t *testing.T) {
	r := newDevRig(t)
	alex, sam, _ := r.household()
	kid := r.profile(alex, kidForm)
	r.weigh(person{User: kid}, devNow, 25, "k")
	rid := r.bodyReadings(kid)[0].ID
	real := r.b.store
	r.b.store = devFaults{real, r.faults}
	see := func() (apiclient.DeviceResult, error) {
		_, err := r.api.Profile(alex.ctx, alex.ID, r.house, kid.ID, "")
		return apiclient.DeviceResult{}, err
	}
	add := func() (apiclient.DeviceResult, error) {
		return r.api.CreateProfile(alex.ctx, alex.ID, r.house, kidForm)
	}
	change := func() (apiclient.DeviceResult, error) {
		return r.api.UpdateProfile(alex.ctx, alex.ID, r.house, kid.ID, kidForm)
	}
	remove := func() (apiclient.DeviceResult, error) {
		return r.api.DeleteProfile(alex.ctx, alex.ID, r.house, kid.ID, testPassword)
	}
	r.failing("GetUser", 1, see)
	r.failing("CreateProfile", 1, add)
	r.failing("UpdateProfile", 1, change)
	r.failing("DeleteProfile", 1, remove)
	r.failing("ListProfiles", 1, func() (apiclient.DeviceResult, error) {
		return r.api.DeleteHousehold(alex.ctx, alex.ID, r.house, testPassword)
	})
	r.failing("ListProfiles", 1, func() (apiclient.DeviceResult, error) { return r.api.HouseholdLeave(sam.ctx, sam.ID, r.house) })
	r.failing("ListProfiles", 1, func() (apiclient.DeviceResult, error) {
		_, err := r.api.AdminDeleteUser(r.ctx(), sam.ID)
		return apiclient.DeviceResult{}, err
	})
	r.failing("ListProfiles", 1, func() (apiclient.DeviceResult, error) {
		_, err := r.api.AdminHouseholds(r.ctx())
		return apiclient.DeviceResult{}, err
	})
	r.faults.set("ListProfiles", 1)
	if err := r.b.sweepBodyOrphans(context.Background()); err == nil {
		t.Error("the sweep went on without the profiles")
	}
	r.faults.set("", 0)

	// An owner who stopped being one between the check and the write.
	r.b.store = demoted{real}
	for name, call := range map[string]func() (apiclient.DeviceResult, error){"add": add, "change": change, "remove": remove} {
		res, err := call()
		want(t, name+" by a demoted owner", res, err, 403, false)
	}
	r.b.store = devFaults{real, r.faults}

	broken := r.breakBody()
	broken.set("GET /body/v1/")
	if _, err := see(); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Error(err)
	}
	broken.set("DELETE /body/v1/")
	if _, err := r.api.DeleteProfileReading(alex.ctx, alex.ID, r.house, kid.ID, rid); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Error(err)
	}
	// Readings that cannot be deleted now are left to the sweep.
	res, err := remove()
	want(t, "remove with the body service down", res, err, 0, false)
	broken.set("")
	if err := r.b.sweepBodyOrphans(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.nothingOf(kid)
}

func TestAnOwnerKeepsProfilesThroughThePages(t *testing.T) {
	r, alex, sam, _ := home(t)
	f, err := frontend.NewFrontend(r.api)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	f.DisableLimits()
	ts := httptest.NewServer(f.Handler())
	t.Cleanup(ts.Close)
	browser := func(name string) *http.Client {
		c := noRedirectClient()
		c.Transport = cookieTransport{&http.Cookie{Name: sessionCookie, Value: "session-of-" + name + "-0123456789abcdef"}}
		return c
	}
	owner := browser("alex")
	house := "/u/" + strconv.FormatInt(alex.ID, 10) + "/households/" + strconv.FormatInt(r.house, 10)
	_, page := body(t, owner, ts.URL+house)
	shows(t, page, `id="profiles"`, `action="`+house+`/profiles"`)
	form := url.Values{"name": {"Robin"}, "height_cm": {"120"}, "birth_date": {"2018-03-04"}, "sex": {"female"}}
	shows(t, visitor(t, owner, ts.URL, house+"/profiles", form), "The profile was added.")
	all, err := r.st.ListProfiles(context.Background(), r.house)
	if err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
	kid := all[0]
	base := house + "/profiles/" + strconv.FormatInt(kid.ID, 10)
	_, page = body(t, owner, ts.URL+house)
	shows(t, page, `href="`+base+`"`, "Robin")
	r.weigh(person{User: kid}, devNow, 25.5, "k")
	rid := r.bodyReadings(kid)[0].ID
	del := base + "/readings/" + strconv.FormatInt(rid, 10) + "/delete"
	_, page = body(t, owner, ts.URL+base)
	shows(t, page, "Robin", "25.5", `value="2018-03-04"`, `action="`+del+`"`, "data-confirm=")
	form.Set("name", "Sasha")
	shows(t, visitor(t, owner, ts.URL, base, form), "The profile was saved.", "Sasha")
	shows(t, visitor(t, owner, ts.URL, del, url.Values{}), "The reading was deleted.", "No readings yet.")
	_, page = body(t, owner, ts.URL+base+"?before="+url.QueryEscape(store.Cursor{MeasuredAt: devNow, ID: 1}.String()))
	shows(t, page, "Newest readings")

	if code, _ := body(t, browser("sam"), ts.URL+strings.Replace(base, strconv.FormatInt(alex.ID, 10), strconv.FormatInt(sam.ID, 10), 1)); code != http.StatusForbidden {
		t.Error("a member sees the profile", code)
	}
	for _, bad := range []string{
		"/households/x/profiles/1", "/households/" + strconv.FormatInt(r.house, 10) + "/profiles/x",
	} {
		if code, _ := body(t, owner, ts.URL+"/u/"+strconv.FormatInt(alex.ID, 10)+bad); code != http.StatusNotFound {
			t.Error(bad, code)
		}
	}
	for _, bad := range []string{
		"/households/x/profiles/1", house + "/profiles/x", house + "/profiles/x/delete", base + "/readings/x/delete", house + "/profiles/x/readings/1/delete",
		"/households/x/profiles/1/readings/1/delete",
	} {
		if !strings.HasPrefix(bad, "/u/") {
			bad = "/u/" + strconv.FormatInt(alex.ID, 10) + bad
		}
		if resp := post(t, owner, ts.URL+bad, url.Values{}); resp.StatusCode != http.StatusNotFound {
			t.Error(bad, resp.StatusCode)
		}
	}
	shows(t, visitor(t, owner, ts.URL, base+"/delete", url.Values{"current": {testPassword}}), "The profile and its readings were removed.")
	r.nothingOf(kid)
}

// demoted refuses every change of a profile as the store does for one who is no owner.
type demoted struct{ store.Store }

func (demoted) CreateProfile(context.Context, int64, store.Profile) (models.User, error) {
	return models.User{}, store.ErrNotOwner
}
func (demoted) UpdateProfile(context.Context, int64, int64, store.Profile) error {
	return store.ErrNotOwner
}
func (demoted) DeleteProfile(context.Context, int64, int64, int64) error { return store.ErrNotOwner }

// heldSession is a Valkey that holds one session, of one user.
type heldSession struct{ userID int64 }

func (heldSession) CreateSession(context.Context, string, int64, string, time.Time) error { return nil }
func (h heldSession) GetSession(context.Context, string) (models.Session, error) {
	return models.Session{UserID: h.userID}, nil
}
func (heldSession) DeleteSession(context.Context, string) error     { return nil }
func (heldSession) DeleteUserSessions(context.Context, int64) error { return nil }
func (heldSession) CountSessions(context.Context) (int64, error)    { return 1, nil }

// Removing a profile does not take away that a member can send back a reading that was its.
func TestAReadingOfARemovedProfileCanStillBeSentBack(t *testing.T) {
	r := newDevRig(t)
	alex, _, kim := r.household()
	kid := r.profile(alex, kidForm)
	res, err := r.api.DeviceAssign(alex.ctx, alex.ID, r.scale, r.park("p", devNow, 25), kid.ID)
	want(t, "assign", res, err, 0, false)
	res, err = r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: []int64{r.bodyReadings(kid)[0].ID}, ToUserID: kim.ID, Current: testPassword})
	want(t, "move away", res, err, 0, false)
	res, err = r.api.DeleteProfile(alex.ctx, alex.ID, r.house, kid.ID, testPassword)
	want(t, "remove", res, err, 0, false)
	res, err = r.api.DeviceSendBack(kim.ctx, kim.ID, r.scale, r.readings(kim)[0].ID)
	want(t, "send back", res, err, 0, false)
	refs, err := r.st.ListUnattributedRefs(context.Background(), r.scale)
	if err != nil || len(refs) != 1 || len(refs[0].Candidates) != 0 || len(r.readings(kim)) != 0 {
		t.Fatalf("%+v %v", refs, err)
	}
}

// An owner who reads pounds and feet reads and types a profile's weight and height in them.
func TestAProfileIsShownAndTypedInTheOwnersUnits(t *testing.T) {
	r, alex, _, _ := home(t)
	ctx := context.Background()
	if err := r.st.UpdateUserUnits(ctx, alex.ID, "lb", "ft"); err != nil {
		t.Fatal(err)
	}
	f, err := frontend.NewFrontend(r.api)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	f.DisableLimits()
	ts := httptest.NewServer(f.Handler())
	t.Cleanup(ts.Close)
	owner := noRedirectClient()
	owner.Transport = cookieTransport{&http.Cookie{Name: sessionCookie, Value: "session-of-alex-0123456789abcdef"}}
	house := "/u/" + strconv.FormatInt(alex.ID, 10) + "/households/" + strconv.FormatInt(r.house, 10)
	_, page := body(t, owner, ts.URL+house)
	shows(t, page, `name="height_ft"`, `name="height_in"`)
	form := url.Values{"name": {"Robin"}, "height_units": {"ft"}, "height_ft": {"4"}, "height_in": {"0"}}
	shows(t, visitor(t, owner, ts.URL, house+"/profiles", form), "The profile was added.")
	all, err := r.st.ListProfiles(ctx, r.house)
	if err != nil || len(all) != 1 || all[0].HeightCm == nil || math.Abs(*all[0].HeightCm-121.92) > 1e-9 {
		t.Fatal(all, err)
	}
	kid := all[0]
	base := house + "/profiles/" + strconv.FormatInt(kid.ID, 10)
	r.weigh(person{User: kid}, devNow, 25, "k")
	_, page = body(t, owner, ts.URL+base)
	shows(t, page, `value="4"`, `value="4|0"`, "55.1", "<small>lb</small>")

	// Untouched keeps the stored number; letters and a height out of range are refused.
	form.Set("height_shown", "4|0")
	shows(t, visitor(t, owner, ts.URL, base, form), "The profile was saved.")
	if u, err := r.st.GetUser(ctx, kid.ID); err != nil || math.Abs(*u.HeightCm-121.92) > 1e-9 {
		t.Fatal(u, err)
	}
	form.Del("height_shown")
	form.Set("height_ft", "x")
	shows(t, visitor(t, owner, ts.URL, base, form), "Height is not a valid number.")
	shows(t, visitor(t, owner, ts.URL, house+"/profiles", form), "Height is not a valid number.")
	form.Set("height_ft", "1")
	shows(t, visitor(t, owner, ts.URL, base, form), "Height must be between 1 ft", "and 9 ft")

	// The stored height cannot be read for a profile that is gone.
	form.Set("height_shown", "4|0")
	gone := house + "/profiles/1234567"
	if resp := post(t, owner, ts.URL+gone, form); resp.StatusCode != http.StatusNotFound {
		t.Error(resp.StatusCode)
	}
}
