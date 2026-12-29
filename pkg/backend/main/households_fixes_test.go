package mainbackend

import (
	"context"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

func TestMovingAReadingNeedsACodeFromSomeoneWithTwoStepVerification(t *testing.T) {
	r, alex, sam, kim := home(t)
	ctx := context.Background()
	const secret = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	if err := r.st.PutPendingTOTP(ctx, alex.ID, secret); err != nil {
		t.Fatal(err)
	}
	if err := r.st.ConfirmTOTP(ctx, alex.ID, 1); err != nil {
		t.Fatal(err)
	}
	ids := r.weigh(sam, devNow, 66, "s1")
	move := func() (apiclient.DeviceResult, error) {
		return r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: ids, ToUserID: kim.ID})
	}
	if _, err := move(); !apiclient.IsCode(err, apiclient.CodeStepUp) {
		t.Fatal("moved without a code", err)
	}
	if len(r.readings(sam)) != 1 || len(r.events(auditDeviceMove)) != 0 {
		t.Fatal("the refused move changed something")
	}
	code, err := totpCode(secret, totpStep(time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := apiclient.Request{Cookie: sessionCookie + "=session-of-alex-0123456789abcdef", ClientIP: "203.0.113.8", Host: "dexa.example.com", Secure: true, Relay: rec}
	if _, err := r.api.StepUpVerify(apiclient.WithRequest(ctx, req), alex.ID, code); err != nil {
		t.Fatal(err)
	}
	req.Cookie += "; " + adminCookie + "=" + relayedCookie(rec, adminCookie).Value
	alex.ctx = apiclient.WithRequest(ctx, req)
	res, err := move()
	want(t, "with the code", res, err, 0, false)
	if len(r.readings(kim)) != 1 {
		t.Error("not moved")
	}
}

// demotedMeanwhile takes the owner role from the actor between the handler's look and the write.
type demotedMeanwhile struct {
	store.Store
	admin int64
}

func (s demotedMeanwhile) demote(ctx context.Context, house, actor int64) error {
	return s.Store.SetHouseholdMemberOwner(ctx, s.admin, house, actor, false)
}

func (s demotedMeanwhile) InviteHouseholdMember(ctx context.Context, actor int64, m models.HouseholdMember) error {
	if err := s.demote(ctx, m.HouseholdID, actor); err != nil {
		return err
	}
	return s.Store.InviteHouseholdMember(ctx, actor, m)
}

func (s demotedMeanwhile) RemoveHouseholdMember(ctx context.Context, actor, house, user int64) error {
	if err := s.demote(ctx, house, actor); err != nil {
		return err
	}
	return s.Store.RemoveHouseholdMember(ctx, actor, house, user)
}

func (s demotedMeanwhile) SetHouseholdMemberOwner(ctx context.Context, actor, house, user int64, owner bool) error {
	if err := s.demote(ctx, house, actor); err != nil {
		return err
	}
	return s.Store.SetHouseholdMemberOwner(ctx, actor, house, user, owner)
}

func TestAnOwnerWhoLosesTheRoleDuringARequestChangesNothing(t *testing.T) {
	for name, form := range map[string]func(sam, pat person) apiclient.HouseholdMembersForm{
		"invite": func(_, pat person) apiclient.HouseholdMembersForm {
			return apiclient.HouseholdMembersForm{Invite: pat.Username}
		},
		"remove": func(sam, _ person) apiclient.HouseholdMembersForm {
			return apiclient.HouseholdMembersForm{Remove: sam.ID}
		},
		"owner": func(sam, _ person) apiclient.HouseholdMembersForm {
			return apiclient.HouseholdMembersForm{Owner: &apiclient.HouseholdOwnerForm{UserID: sam.ID, Owner: true}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, alex, sam, kim := home(t)
			pat := r.person("pat")
			// Another owner, so that the demotion is possible.
			if err := r.st.SetHouseholdMemberOwner(context.Background(), r.admin.ID, r.house, kim.ID, true); err != nil {
				t.Fatal(err)
			}
			r.slot(t, alex, sam, "S")
			r.b.store = demotedMeanwhile{r.st, r.admin.ID}
			res, err := r.members(alex, form(sam, pat))
			want(t, name, res, err, 403, false)
			if r.state(sam) != models.HouseholdMemberActive || r.state(pat) != "none" || r.slotOf(sam) == nil || r.slotOf(sam).ShortName != "S" {
				t.Error("changed:", r.state(sam), r.state(pat), r.slotOf(sam))
			}
		})
	}
}

func TestHandingAHouseholdOverFreesNoPlaceForANewOne(t *testing.T) {
	r := newDevRig(t)
	r.usersMayCreate(t)
	pat, sam := r.person("pat"), r.person("sam")
	for i := range maxOwnedHouseholds {
		res, err := r.api.CreateHousehold(pat.ctx, pat.ID, "Home "+strconv.Itoa(i))
		want(t, "create", created(res), err, 0, false)
		if err := r.st.InviteHouseholdMember(context.Background(), pat.ID, models.HouseholdMember{HouseholdID: res.ID, UserID: sam.ID, Owner: true, State: models.HouseholdMemberActive}); err != nil {
			t.Fatal(err)
		}
		left, err := r.api.HouseholdLeave(pat.ctx, pat.ID, res.ID)
		want(t, "leave", left, err, 0, false)
	}
	res, err := r.api.CreateHousehold(pat.ctx, pat.ID, "one more")
	want(t, "after handing them over", created(res), err, 0, true)
	page, err := r.api.Households(pat.ctx, pat.ID)
	if err != nil || page.CanCreate || len(page.Households) != 0 {
		t.Errorf("%+v %v", page, err)
	}
	// Those they were given count too.
	res, err = r.api.CreateHousehold(sam.ctx, sam.ID, "Sam's")
	want(t, "an owner of three", created(res), err, 0, true)
}

func TestTheConsentOfAnInvitationIsNeverCutOff(t *testing.T) {
	r, alex, _, _ := home(t)
	ctx := context.Background()
	pat := r.person("pat")
	long := strings.Repeat("é", 64)
	if err := r.st.UpdateUserProfile(ctx, alex.ID, alex.Username, long, long, alex.Email, nil); err != nil {
		t.Fatal(err)
	}
	if err := r.st.RenameHousehold(ctx, r.house, strings.Repeat("\u200b", 30)+"\"x"); err != nil {
		t.Fatal(err)
	}
	r.invite(alex, "pat")
	n := r.notices(pat)
	if len(n) != 1 {
		t.Fatalf("the invitation was not told: %q", n)
	}
	if !strings.HasSuffix(n[0], consentText) || !strings.Contains(n[0], "é… invited you to") || len(n[0]) > maxNoticeBytes {
		t.Errorf("%d %q", len(n[0]), n)
	}
}

func TestAnInvitationLimitThatCannotBeReadRefuses(t *testing.T) {
	r := newFaultRig(t)
	for i := range maxInvitesPerDay {
		r.invite(r.alex, "nobody"+strconv.Itoa(i))
	}
	invite := func() error {
		return done(r.members(r.alex, apiclient.HouseholdMembersForm{Invite: "again"}))
	}
	r.breaks("AddAuditEventCapped", 2, invite)
}

// A removal that the store refuses leaves every place as it was, with its name.
func TestARefusedRemovalTouchesNoPlace(t *testing.T) {
	r, alex, _, kim := home(t)
	r.slot(t, alex, kim, "KK")
	r.b.store = lastOwnerNow{r.st}
	res, err := r.members(alex, apiclient.HouseholdMembersForm{Remove: kim.ID})
	want(t, "the last owner meanwhile", res, err, 0, true)
	if sl := r.slotOf(kim); sl == nil || sl.ShortName != "KK" {
		t.Errorf("the place: %+v", sl)
	}
}

type lastOwnerNow struct{ store.Store }

func (lastOwnerNow) RemoveHouseholdMember(context.Context, int64, int64, int64) error {
	return store.ErrLastOwner
}

// removedOnJoining removes the member right after they joined, before they have their places.
type removedOnJoining struct {
	store.Store
	admin int64
}

func (s removedOnJoining) AcceptHouseholdInvite(ctx context.Context, house, user int64) error {
	if err := s.Store.AcceptHouseholdInvite(ctx, house, user); err != nil {
		return err
	}
	return s.RemoveHouseholdMember(ctx, s.admin, house, user)
}

func TestAJoinThatRacesARemovalLeavesNoPlace(t *testing.T) {
	r, alex, _, _ := home(t)
	ctx := context.Background()
	pat := r.person("pat")
	stale := r.user("stale", false)
	if err := r.reg.UpdateSlots(ctx, r.scale, func(slots []yowstore.Slot) ([]yowstore.Slot, error) {
		return append(slots, yowstore.Slot{DeviceID: r.scale, YOWUserID: 7, UserID: stale.ID, ShortName: "OLD"}), nil
	}); err != nil {
		t.Fatal(err)
	}
	r.invite(alex, "pat")
	r.b.store = removedOnJoining{r.st, r.admin.ID}
	res, err := r.answer(pat, apiclient.HouseholdAccept)
	want(t, "accept", res, err, 0, false)
	if r.slotOf(pat) != nil {
		t.Error("somebody who is no member has a place")
	}
	if r.slotOf(person{User: stale}) != nil {
		t.Error("a place left behind stayed")
	}
}

func TestRemovingThingsNeedsACodeFromSomeoneWithTwoStepVerification(t *testing.T) {
	r, alex, _, kim := home(t)
	ctx := context.Background()
	kid := r.profile(alex, kidForm)
	// kim is already a member: make them the second owner, while no code is asked yet.
	res, err := r.members(alex, apiclient.HouseholdMembersForm{Owner: &apiclient.HouseholdOwnerForm{UserID: kim.ID, Owner: true}})
	want(t, "make kim an owner", res, err, 0, false)
	if err := r.st.PutPendingTOTP(ctx, alex.ID, "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"); err != nil {
		t.Fatal(err)
	}
	if err := r.st.ConfirmTOTP(ctx, alex.ID, 1); err != nil {
		t.Fatal(err)
	}
	for name, call := range map[string]func() (apiclient.DeviceResult, error){
		"delete the household": func() (apiclient.DeviceResult, error) {
			return r.api.DeleteHousehold(alex.ctx, alex.ID, r.house)
		},
		"remove a scale": func() (apiclient.DeviceResult, error) {
			return r.api.HouseholdDeleteScale(alex.ctx, alex.ID, r.house, r.scale)
		},
		"remove an owner": func() (apiclient.DeviceResult, error) {
			return r.members(alex, apiclient.HouseholdMembersForm{Remove: kim.ID})
		},
		"remove a profile": func() (apiclient.DeviceResult, error) {
			return r.api.DeleteProfile(alex.ctx, alex.ID, r.house, kid.ID)
		},
	} {
		if _, err := call(); !apiclient.IsCode(err, apiclient.CodeStepUp) {
			t.Error(name, "without a code:", err)
		}
	}
	if _, err := r.st.GetSharedDevice(ctx, r.scale); err != nil {
		t.Error("the scale went away", err)
	}
	if r.state(kim) == "none" || !r.isThere(kid.ID) {
		t.Error("a refused removal changed something")
	}
}
