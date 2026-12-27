package mainbackend

import (
	"context"
	"net/http"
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

func (r *devRig) view(p person, waiting string) apiclient.OwnerDeviceView {
	r.t.Helper()
	v, err := r.api.OwnerDevice(p.ctx, p.ID, r.scale, "", waiting)
	if err != nil {
		r.t.Fatal(err)
	}
	return v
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
					if err := r.st.RemoveHouseholdMember(context.Background(), r.admin.ID, r.house, who.ID); err != nil {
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
		r.failing("ListHouseholdMembers", 3, func() (apiclient.DeviceResult, error) {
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
