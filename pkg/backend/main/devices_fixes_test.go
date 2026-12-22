package mainbackend

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

func (r *devRig) members(p person, f apiclient.DeviceMembersForm) (apiclient.DeviceResult, error) {
	return r.api.DeviceMembers(p.ctx, p.ID, r.scale, f)
}

func (r *devRig) view(p person, waiting string) apiclient.OwnerDeviceView {
	r.t.Helper()
	v, err := r.api.OwnerDevice(p.ctx, p.ID, r.scale, "", waiting)
	if err != nil {
		r.t.Fatal(err)
	}
	return v
}

func TestAnOwnerWithdrawsAnInvitationWithoutLearningWhoExists(t *testing.T) {
	r := newDevRig(t)
	alex, sam, kim := r.household()
	pat := r.person("pat")
	res, err := r.members(alex, apiclient.DeviceMembersForm{Invite: "pat"})
	want(t, "invite", res, err, 0, false)
	var answers []string
	for _, login := range []string{"pat", "pat", "nobody", "sam", "nobody@example.com"} {
		res, err := r.members(alex, apiclient.DeviceMembersForm{Cancel: login})
		want(t, "cancel "+login, res, err, 0, false)
		answers = append(answers, res.Message)
	}
	if slices.ContainsFunc(answers, func(a string) bool { return a != inviteWithdrawn }) {
		t.Errorf("answers differ: %q", answers)
	}
	if r.state(pat) != "none" || r.state(sam) != models.DeviceMemberActive || r.state(kim) != models.DeviceMemberActive {
		t.Errorf("states: %s %s", r.state(pat), r.state(sam))
	}
	if e := r.events(auditDeviceCancel); len(e) != 1 || e[0].ActorID != nil || *e[0].TargetID != pat.ID {
		t.Errorf("events: %+v", e)
	}
	res, err = r.members(alex, apiclient.DeviceMembersForm{Cancel: strings.Repeat("x", 300)})
	want(t, "too long", res, err, 0, true)
	res, err = r.members(sam, apiclient.DeviceMembersForm{Cancel: "pat"})
	want(t, "not an owner", res, err, 403, false)
	r.b.store = devFaults{r.b.store, r.faults}
	for _, m := range []string{"ListUsers", "CancelDeviceInvite"} {
		r.failing(m, 1, func() (apiclient.DeviceResult, error) {
			return r.members(alex, apiclient.DeviceMembersForm{Cancel: "pat"})
		})
	}
}

func TestOwnersAreToldWhenAnInvitationIsAccepted(t *testing.T) {
	r := newDevRig(t)
	alex, sam := r.person("alex"), r.person("sam")
	olga := r.person("olga")
	r.join(alex, true)
	r.join(olga, true)
	res, err := r.members(alex, apiclient.DeviceMembersForm{Invite: "sam"})
	want(t, "invite", res, err, 0, false)
	res, err = r.api.DeviceInviteAnswer(sam.ctx, sam.ID, r.scale, apiclient.DeviceAccept)
	want(t, "accept", res, err, 0, false)
	for _, o := range []person{alex, olga} {
		if n := r.notices(o); len(n) != 1 || !strings.Contains(n[0], "sam accepted the invitation") {
			t.Errorf("%s: %q", o.Username, n)
		}
	}
	// Telling them is not what makes someone a member.
	pat := r.person("pat")
	r.b.store = devFaults{r.b.store, r.faults}
	for _, m := range []string{"GetSharedDevice", "ListDeviceMembers"} {
		res, err = r.members(alex, apiclient.DeviceMembersForm{Invite: "pat"})
		want(t, "invite", res, err, 0, false)
		r.faults.set(m, 1)
		res, err = r.api.DeviceInviteAnswer(pat.ctx, pat.ID, r.scale, apiclient.DeviceAccept)
		r.faults.set("", 0)
		want(t, "accept with "+m+" broken", res, err, 0, false)
		if err := r.st.RemoveDeviceMember(context.Background(), r.scale, pat.ID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestADeclinedInvitationCannotBeRepeatedRightAway(t *testing.T) {
	r := newDevRig(t)
	alex, sam := r.person("alex"), r.person("sam")
	r.join(alex, true)
	res, err := r.members(alex, apiclient.DeviceMembersForm{Invite: "sam"})
	want(t, "invite", res, err, 0, false)
	res, err = r.api.DeviceInviteAnswer(sam.ctx, sam.ID, r.scale, apiclient.DeviceDecline)
	want(t, "decline", res, err, 0, false)
	res, err = r.members(alex, apiclient.DeviceMembersForm{Invite: "sam"})
	want(t, "again", res, err, 0, false)
	if res.Message != inviteSent || r.state(sam) != models.DeviceMemberDeclined || len(r.notices(sam)) != 1 {
		t.Errorf("%+v %s %q", res, r.state(sam), r.notices(sam))
	}
}

func TestInvitationsOfAnOwnerWhoStepsDownAreDropped(t *testing.T) {
	r := newDevRig(t)
	alex, olga := r.person("alex"), r.person("olga")
	pat := r.person("pat")
	r.join(alex, true)
	r.join(olga, true)
	res, err := r.members(olga, apiclient.DeviceMembersForm{Invite: "pat"})
	want(t, "invite", res, err, 0, false)
	res, err = r.members(alex, apiclient.DeviceMembersForm{Owner: &apiclient.DeviceOwnerForm{UserID: olga.ID}})
	want(t, "demote", res, err, 0, false)
	if r.state(pat) != "none" {
		t.Errorf("state %s", r.state(pat))
	}
}

func TestSlotsOfPeopleJoiningAtOnceAreAllKept(t *testing.T) {
	r := newDevRig(t)
	var people []person
	for i := range 6 {
		p := r.person("p" + strconv.Itoa(i))
		r.join(p, i == 0)
		people = append(people, p)
	}
	hooks := yowDevices{r.b}
	var wg sync.WaitGroup
	for _, p := range people {
		wg.Go(func() {
			if err := hooks.AddMember(context.Background(), r.scale, p.User); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	names := map[string]bool{}
	for _, p := range people {
		if s := r.slotOf(p); s == nil {
			t.Errorf("%s has no slot", p.Username)
		} else {
			names[s.ShortName] = true
		}
	}
	if len(names) != len(people) {
		t.Errorf("short names: %v", names)
	}
}

func TestOwnersPageThroughTheUnassignedWeighIns(t *testing.T) {
	r := newDevRig(t)
	alex, sam, _ := r.household()
	const n = 60
	for i := range n {
		r.park("new"+strconv.Itoa(i), devNow.Add(-time.Duration(i)*time.Hour), 70)
	}
	first := r.view(alex, "")
	if len(first.Unassigned) == 0 || len(first.Unassigned) >= n || first.WaitingNext == "" {
		t.Fatalf("first page: %d %q", len(first.Unassigned), first.WaitingNext)
	}
	second := r.view(alex, first.WaitingNext)
	if len(first.Unassigned)+len(second.Unassigned) != n || second.WaitingNext != "" {
		t.Errorf("second page: %d %q", len(second.Unassigned), second.WaitingNext)
	}
	old := r.park("old", devNow.Add(-ownerWindow-24*time.Hour), 70)
	res, err := r.api.DeviceAssign(alex.ctx, alex.ID, r.scale, old, sam.ID)
	want(t, "older than the owner sees", res, err, 404, false)
}

// A page that holds only weigh-ins that are too old is not shown as an empty one.
func TestOldUnassignedWeighInsAreSkipped(t *testing.T) {
	r := newDevRig(t)
	alex, _, _ := r.household()
	for i := range 60 {
		r.park("old"+strconv.Itoa(i), devNow.Add(-ownerWindow-time.Duration(i+1)*24*time.Hour), 70)
	}
	ctx := context.Background()
	odd, err := r.b.body.c.AddUnattributed(ctx, bodyapi.DeviceRef(r.scale), bodyapi.UnattributedInput{
		MeasuredAt: devNow.Add(-ownerWindow - 100*24*time.Hour), UntrustedTime: true, Group: devGroupOf("odd", devNow, 70)})
	if err != nil {
		t.Fatal(err)
	}
	v := r.view(alex, "")
	if len(v.Unassigned) != 1 || v.Unassigned[0].ID != odd || v.WaitingNext != "" {
		t.Errorf("%+v %q", v.Unassigned, v.WaitingNext)
	}
}

func TestAWeighInWithoutItsPointerIsRepaired(t *testing.T) {
	r := newDevRig(t)
	alex, sam, _ := r.household()
	ctx := context.Background()
	lost := func(ext string) int64 {
		t.Helper()
		id, err := r.b.body.c.AddUnattributed(ctx, bodyapi.DeviceRef(r.scale), bodyapi.UnattributedInput{MeasuredAt: devNow, Group: devGroupOf(ext, devNow, 70)})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a := lost("a")
	res, err := r.api.DeviceAssign(alex.ctx, alex.ID, r.scale, a, sam.ID)
	want(t, "assign without a pointer", res, err, 0, false)
	b := lost("b")
	r.b.store = devFaults{r.b.store, r.faults}
	for _, m := range []string{"ListUnattributedRefs", "AddUnattributedRef"} {
		r.failing(m, 1, func() (apiclient.DeviceResult, error) {
			_, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
			return apiclient.DeviceResult{}, err
		})
	}
	if v := r.view(alex, ""); len(v.Unassigned) != 1 {
		t.Fatalf("%+v", v.Unassigned)
	}
	if ref, err := r.st.GetUnattributedRef(ctx, b); err != nil || ref.DeviceID != r.scale {
		t.Errorf("pointer: %+v %v", ref, err)
	}
}

// pointedFirst stores a pointer with nobody on it just before the real call, as the owner's page
// does when it looks between the two steps of a send-back.
type pointedFirst struct{ store.Store }

func (s pointedFirst) AddUnattributedRef(ctx context.Context, ref models.UnattributedRef) error {
	bare := ref
	bare.Candidates = nil
	if err := s.Store.AddUnattributedRef(ctx, bare); err != nil {
		return err
	}
	return s.Store.AddUnattributedRef(ctx, ref)
}

func TestASendBackKeepsItsCandidateWhenThePointerIsThereAlready(t *testing.T) {
	r := newDevRig(t)
	alex, sam, kim := r.household()
	ids := r.weigh(sam, devNow, 66, "a", "b")
	res, err := r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: ids, ToUserID: kim.ID, Current: testPassword})
	want(t, "move", res, err, 0, false)
	moves, err := r.st.ListDeviceMoves(context.Background(), r.scale, 0)
	if err != nil || len(moves) != 2 {
		t.Fatal(moves, err)
	}
	real := r.b.store
	r.b.store = pointedFirst{real}
	res, err = r.api.DeviceSendBack(kim.ctx, kim.ID, r.scale, moves[0].ReadingID)
	want(t, "send back", res, err, 0, false)
	refs, err := r.st.ListUnattributedRefsForUser(context.Background(), sam.ID)
	if err != nil || len(refs) != 1 {
		t.Errorf("candidates: %+v %v", refs, err)
	}
	r.b.store = devFaults{pointedFirst{real}, r.faults}
	r.failing("SetUnattributedCandidates", 1, func() (apiclient.DeviceResult, error) {
		return r.api.DeviceSendBack(kim.ctx, kim.ID, r.scale, moves[1].ReadingID)
	})
}

// onMove lets a test act on the requests that move a reading.
type onMove struct {
	next http.RoundTripper
	act  func(n int, req *http.Request)
	n    int
}

func (o *onMove) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.HasSuffix(req.URL.Path, "/move") {
		o.n++
		o.act(o.n, req)
	}
	return o.next.RoundTrip(req)
}

func (r *devRig) hookMoves(act func(n int, req *http.Request)) {
	r.t.Helper()
	b := r.breakBody()
	b.next = &onMove{next: b.next, act: act}
}

func TestAMoveThatDidNotHappenIsNeitherLoggedNorCounted(t *testing.T) {
	r := newDevRig(t)
	alex, sam, kim := r.household()
	ids := r.weigh(sam, devNow, 66, "a", "b")
	r.hookMoves(func(_ int, req *http.Request) { // the reading is gone by the time it is moved
		req.URL.Path = strings.Replace(req.URL.Path, "/readings/", "/readings/99999", 1)
	})
	r.b.store = devFaults{r.b.store, r.faults}
	move := func() (apiclient.DeviceResult, error) {
		return r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: ids, ToUserID: kim.ID, Current: testPassword})
	}
	res, err := move()
	want(t, "gone", res, err, 0, true)
	if !strings.Contains(res.Message, "2 could not be moved: The reading is no longer there.") || strings.Contains(res.Message, alreadyHasMsg) {
		t.Errorf("message: %s", res.Message)
	}
	if e := r.events(auditDeviceMove); len(e) != 0 {
		t.Errorf("logged: %+v", e)
	}
	r.faults.set("DeleteAuditEvent", 1) // only logged
	res, err = move()
	want(t, "record stays", res, err, 0, true)
}

func TestABatchMoveStopsWhenItsMembersChange(t *testing.T) {
	for _, leaver := range []string{"the target", "the source"} {
		t.Run(leaver, func(t *testing.T) {
			r := newDevRig(t)
			alex, sam, kim := r.household()
			ids := r.weigh(sam, devNow, 66, "a", "b", "c")
			who := map[string]person{"the target": kim, "the source": sam}[leaver]
			r.hookMoves(func(n int, _ *http.Request) {
				if n == 1 {
					if err := r.st.RemoveDeviceMember(context.Background(), r.scale, who.ID); err != nil {
						t.Error(err)
					}
				}
			})
			res, err := r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: ids, ToUserID: kim.ID, Current: testPassword})
			want(t, "move", res, err, 0, true)
			said := map[string]string{"the target": notAMemberMsg, "the source": "2 could not be moved: Its owner is no longer"}[leaver]
			if res.Done != 1 || !strings.Contains(res.Message, said) || len(r.events(auditDeviceMove)) != 1 {
				t.Errorf("%+v", res)
			}
		})
	}
	t.Run("the members cannot be read", func(t *testing.T) {
		r := newDevRig(t)
		alex, sam, kim := r.household()
		ids := r.weigh(sam, devNow, 66, "a")
		r.b.store = devFaults{r.b.store, r.faults}
		r.failing("ListDeviceMembers", 3, func() (apiclient.DeviceResult, error) {
			return r.api.DeviceMove(alex.ctx, alex.ID, r.scale, apiclient.DeviceMoveForm{ReadingIDs: ids, ToUserID: kim.ID, Current: testPassword})
		})
		if len(r.readings(sam)) != 1 {
			t.Error("the reading moved")
		}
	})
}

// staleSlots lists no slots outside a change, as if they were all given out a moment later.
type staleSlots struct{ yowstore.Registry }

func (staleSlots) ListSlots(context.Context, int64) ([]yowstore.Slot, error) { return nil, nil }

func TestAPersonWhoGotASlotMeanwhileKeepsThatOne(t *testing.T) {
	r := newDevRig(t)
	sam := r.person("sam")
	r.join(sam, true)
	hooks := yowDevices{r.b}
	if err := hooks.AddMember(context.Background(), r.scale, sam.User); err != nil {
		t.Fatal(err)
	}
	before := *r.slotOf(sam)
	r.b.yow.stores.Registry = staleSlots{r.b.yow.stores.Registry}
	if err := hooks.AddMember(context.Background(), r.scale, sam.User); err != nil {
		t.Fatal(err)
	}
	if got := r.slotOf(sam); got == nil || got.YOWUserID != before.YOWUserID || got.ShortName != before.ShortName {
		t.Errorf("%+v, was %+v", got, before)
	}
}

func TestAnInvitedPersonIsNotListedAsAMemberOnTheAdminPage(t *testing.T) {
	r := newDevRig(t)
	alex := r.person("alex")
	r.person("pat")
	r.join(alex, true)
	res, err := r.members(alex, apiclient.DeviceMembersForm{Invite: "pat"})
	want(t, "invite", res, err, 0, false)
	v, err := r.api.AdminYOWScales(r.ctx())
	if err != nil || len(v) != 1 || len(v[0].Members) != 1 || v[0].Members[0].Username != "alex" {
		t.Errorf("%+v %v", v, err)
	}
}
