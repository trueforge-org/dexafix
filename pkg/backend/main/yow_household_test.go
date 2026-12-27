package mainbackend

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// The tests of who may enrol which scale, and of binding one (design section 24.5).

func parsedRecord(t *testing.T, model, mac string) yowprofile.Record {
	t.Helper()
	rec, err := yowprofile.ParseRecord(yowRecord(t, model, mac, nil), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// ownerOfAHome is a user with a household of their own.
func (r *adminRig) ownerOfAHome(name string) (models.User, int64) {
	r.t.Helper()
	u := r.user(name, false)
	h, err := r.st.CreateHousehold(context.Background(), models.Household{Name: name + "'s", CreatedBy: u.ID}, u.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	return u, h.ID
}

func (r *adminRig) asked(u models.User, household int64) yowEnroller {
	return yowEnroller{UserID: u.ID, HouseholdID: household, Admin: u.IsAdmin(), IP: "203.0.113.9"}
}

func (r *adminRig) houseOf(deviceID int64) int64 {
	r.t.Helper()
	d, err := r.st.GetSharedDevice(context.Background(), deviceID)
	if err != nil {
		r.t.Fatal(err)
	}
	return d.HouseholdID
}

func (r *adminRig) noticeCount(u models.User, has string) (n int) {
	r.t.Helper()
	all, err := r.st.ListDeviceNotices(context.Background(), u.ID, false, 100)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, x := range all {
		if strings.Contains(x.Text, has) {
			n++
		}
	}
	return n
}

func TestEnrolmentNeverTakesAScaleAway(t *testing.T) {
	r := newAdminRig(t)
	ctx := context.Background()
	alex, home := r.ownerOfAHome("alex")
	sam := r.user("sam", false)
	if err := r.st.InviteHouseholdMember(ctx, r.admin.ID, models.HouseholdMember{HouseholdID: home, UserID: sam.ID, State: models.HouseholdMemberActive}); err != nil {
		t.Fatal(err)
	}
	bo, other := r.ownerOfAHome("bo")
	rec := parsedRecord(t, "WBS13", "02:00:00:00:00:31")
	enrol := func(u models.User, house int64, label string) (int64, bool, error) {
		return r.b.yowEnrol(ctx, r.asked(u, house), rec, label, "")
	}

	for name, c := range map[string]struct {
		u     models.User
		house int64
	}{"a member": {sam, home}, "a stranger": {bo, home}, "no household": {alex, 0}} {
		if _, _, err := enrol(c.u, c.house, ""); !errors.Is(err, yowNotOwnerMsg) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, err := enrol(r.admin, 999, ""); !errors.Is(err, yowNotOwnerMsg) {
		t.Errorf("a household that is gone: %v", err)
	}

	// Unknown: a new device of the household, with a place for each member.
	id, known, err := enrol(alex, home, "")
	if err != nil || known || r.houseOf(id) != home {
		t.Fatal(id, known, err)
	}
	if slots, err := r.reg.ListSlots(ctx, id); err != nil || len(slots) != 2 {
		t.Fatalf("%+v %v", slots, err)
	}
	// The same household: an update.
	again, known, err := enrol(alex, home, "Hall")
	if err != nil || !known || again != id {
		t.Fatal(again, known, err)
	}
	if d, _ := r.st.GetSharedDevice(ctx, id); d.Label != "Hall" || d.HouseholdID != home {
		t.Errorf("%+v", d)
	}
	// Another household: refused, also for an administrator, and the owners hear of it once.
	before, _ := r.reg.ScaleByDevice(ctx, id)
	for _, u := range []models.User{bo, bo, r.admin} {
		if _, _, err := enrol(u, other, "Mine"); !errors.Is(err, yowRegisteredMsg) {
			t.Errorf("%s: %v", u.Username, err)
		}
	}
	after, _ := r.reg.ScaleByDevice(ctx, id)
	if d, _ := r.st.GetSharedDevice(ctx, id); d.Label != "Hall" || d.HouseholdID != home || after != before {
		t.Errorf("changed: %+v", d)
	}
	if n := r.noticeCount(alex, "another household"); n != 1 {
		t.Errorf("%d notices", n)
	}
	if n := r.noticeCount(sam, "another household"); n != 0 {
		t.Errorf("a member was told %d times", n)
	}
	// An administrator who names no household may correct it, and it stays where it is.
	if _, known, err := enrol(r.admin, 0, ""); err != nil || !known || r.houseOf(id) != home {
		t.Error(known, err)
	}

	// Unbound: refused for an owner; an administrator may go on, and it stays unbound.
	rec = parsedRecord(t, "WBS13", "02:00:00:00:00:32")
	free := r.enroll("WBS13", "02:00:00:00:00:32", "Free").ID
	if _, _, err := enrol(alex, home, ""); !errors.Is(err, yowRegisteredMsg) {
		t.Error("an owner took an unbound scale", err)
	}
	if got, known, err := enrol(r.admin, home, ""); err != nil || !known || got != free || r.houseOf(free) != 0 {
		t.Error(got, known, err)
	}
}

func TestEnrolmentIsLimitedForSomeoneWhoIsNotAnAdministrator(t *testing.T) {
	ctx := context.Background()
	mac := func(i int) string { return "02:00:00:00:01:" + strconv.Itoa(10+i) }
	t.Run("new scales a day and captures of a household", func(t *testing.T) {
		r := newAdminRig(t)
		alex, home := r.ownerOfAHome("alex")
		var states []string
		for i := range maxNewScalesPerDay {
			id, _, err := r.b.yowEnrol(ctx, r.asked(alex, home), parsedRecord(t, "WBS06", mac(i)), "", "")
			if err != nil {
				t.Fatal(err)
			}
			sc, err := r.reg.ScaleByDevice(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			states = append(states, sc.CaptureState)
			if i == maxNewScalesPerDay-1 && sc.CaptureError != yowCaptureLimitText {
				t.Errorf("%+v", sc)
			}
		}
		if got := strings.Join(states, ","); got != "pending,pending,pending,failed,failed" {
			t.Errorf("captures: %s", got)
		}
		if _, _, err := r.b.yowEnrol(ctx, r.asked(alex, home), parsedRecord(t, "WBS13", mac(8)), "", ""); !errors.Is(err, yowTooManyNew) {
			t.Error(err)
		}
		// A scale that waits for its capture asks for no other.
		if _, known, err := r.b.yowEnrol(ctx, r.asked(alex, home), parsedRecord(t, "WBS06", mac(0)), "", ""); err != nil || !known {
			t.Error(err)
		}
	})
	t.Run("attempts a day", func(t *testing.T) {
		r := newAdminRig(t)
		alex, home := r.ownerOfAHome("alex")
		rec := parsedRecord(t, "WBS13", mac(0))
		for range maxEnrolAttemptsPerDay {
			if _, _, err := r.b.yowEnrol(ctx, r.asked(alex, home), rec, "", ""); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := r.b.yowEnrol(ctx, r.asked(alex, home), rec, "", ""); !errors.Is(err, yowTooManyTries) {
			t.Error(err)
		}
	})
	t.Run("a household without room", func(t *testing.T) {
		r := newAdminRig(t)
		alex, home := r.ownerOfAHome("alex")
		for range store.MaxHouseholdDevices {
			if _, err := r.st.CreateSharedDevice(ctx, models.SharedDevice{Kind: yowDeviceKind, Label: "x", HouseholdID: home}); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := r.b.yowEnrol(ctx, r.asked(alex, home), parsedRecord(t, "WBS13", mac(0)), "", ""); !errors.Is(err, yowNoRoomForScale) {
			t.Error(err)
		}
		res, err := r.api.AdminYOWBind(r.ctx(), r.enroll("WBS13", mac(1), "Free").ID, home)
		if err != nil || res.Message != string(yowNoRoomForScale) {
			t.Fatal(res, err)
		}
	})
}

// late answers that no scale has the MAC, as for one who looked a moment before another enrolled it.
type late struct{ yowstore.Registry }

func (late) ScaleByMAC(context.Context, string) (yowstore.Scale, error) {
	return yowstore.Scale{}, yowstore.ErrNotFound
}

func TestTwoHouseholdsEnrollingOneScaleAtOnceHaveOneWinner(t *testing.T) {
	ctx := context.Background()
	t.Run("the slower is refused and leaves nothing", func(t *testing.T) {
		r := newAdminRig(t)
		alex, home := r.ownerOfAHome("alex")
		bo, other := r.ownerOfAHome("bo")
		rec := parsedRecord(t, "WBS13", "02:00:00:00:00:41")
		if _, _, err := r.b.yowEnrol(ctx, r.asked(alex, home), rec, "", ""); err != nil {
			t.Fatal(err)
		}
		r.b.yow.stores.Registry = late{r.b.yow.stores.Registry}
		if _, _, err := r.b.yowEnrol(ctx, r.asked(bo, other), rec, "", ""); !errors.Is(err, yowRegisteredMsg) {
			t.Fatal(err)
		}
		if all, err := r.st.ListSharedDevices(ctx); err != nil || len(all) != 1 {
			t.Errorf("%+v %v", all, err)
		}
	})
	t.Run("at once", func(t *testing.T) {
		r := newAdminRig(t)
		var by []yowEnroller
		for i := range 4 {
			u, h := r.ownerOfAHome("u" + strconv.Itoa(i))
			by = append(by, r.asked(u, h))
		}
		rec := parsedRecord(t, "WBS13", "02:00:00:00:00:42")
		var wg sync.WaitGroup
		var mu sync.Mutex
		won := 0
		for _, b := range by {
			wg.Go(func() {
				if _, _, err := r.b.yowEnrol(ctx, b, rec, "", ""); err == nil {
					mu.Lock()
					won++
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		if all, err := r.st.ListSharedDevices(ctx); err != nil || won != 1 || len(all) != 1 {
			t.Errorf("%d winners, %+v %v", won, all, err)
		}
	})
}

func TestABridgeEnrolmentOfAnOwnerIsForTheirHousehold(t *testing.T) {
	r := newAdminRig(t)
	ctx := context.Background()
	alex, home := r.ownerOfAHome("alex")
	e := bridgebackend.Enrolment{Record: parsedRecord(t, "WBS13", "02:00:00:00:00:51"), HouseholdID: home, Label: "Ha\nll", TimeZone: "nowhere/x"}
	if err := r.b.yowBridgeEnrol(ctx, bridgebackend.Actor{UserID: alex.ID}, e); err != nil {
		t.Fatal(err)
	}
	all, err := r.st.ListHouseholdDevices(ctx, home)
	if err != nil || len(all) != 1 || all[0].Label != "Body Smart (WBS13)" {
		t.Fatalf("%+v %v", all, err)
	}
	bo := r.user("bo", false)
	if err := r.b.yowBridgeEnrol(ctx, bridgebackend.Actor{UserID: bo.ID}, e); !errors.Is(err, yowNotOwnerMsg) {
		t.Fatal(err)
	}
}

func TestAnAdministratorBindsAnUnboundScale(t *testing.T) {
	r := newAdminRig(t)
	ctx := context.Background()
	alex, home := r.ownerOfAHome("alex")
	stranger, other := r.ownerOfAHome("bo")
	sc := r.enroll("WBS13", "02:00:00:00:00:61", "Bathroom")
	if err := r.reg.ReplaceSlots(ctx, sc.ID, []yowstore.Slot{{DeviceID: sc.ID, YOWUserID: 1, UserID: stranger.ID, ShortName: "BO"}}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.AddUnattributedRef(ctx, models.UnattributedRef{ID: 7, DeviceID: sc.ID, MeasuredAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	res, err := r.api.AdminYOWBind(r.ctx(), sc.ID, home)
	if err != nil || res.Message != "The scale is in the household now." {
		t.Fatal(res, err)
	}
	slots, _ := r.reg.ListSlots(ctx, sc.ID)
	refs, _ := r.st.ListUnattributedRefs(ctx, sc.ID)
	if r.houseOf(sc.ID) != home || len(slots) != 1 || slots[0].UserID != alex.ID || len(refs) != 0 || r.noticeCount(alex, "put") != 1 {
		t.Errorf("%+v %+v", slots, refs)
	}
	if res, err = r.api.AdminYOWBind(r.ctx(), sc.ID, home); err != nil || res.Message != "The scale is in the household now." {
		t.Fatal("repair", res, err)
	}
	if res, err = r.api.AdminYOWBind(r.ctx(), sc.ID, other); err != nil || !strings.Contains(res.Message, "in a household already") {
		t.Fatal(res, err)
	}
	list, err := r.api.AdminYOWScales(r.ctx())
	if err != nil || list[0].HouseholdID != home || list[0].Household != "alex's" || len(list[0].Members) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	free := r.enroll("WBS13", "02:00:00:00:00:62", "Free").ID
	for _, c := range [][2]int64{{free, 999}, {999, home}} {
		if _, err := r.api.AdminYOWBind(r.ctx(), c[0], c[1]); apiclient.StatusOf(err) != 404 {
			t.Error(c, err)
		}
	}
	if code, _, err := r.rawDo("POST", "/admin/yow/scales/"+strconv.FormatInt(free, 10)+"/household", "{"); err != nil || code != 400 {
		t.Error(code, err)
	}
	// Somebody else bound it between the look and the change.
	r.b.store = alreadyBound{r.b.store}
	if res, err = r.api.AdminYOWBind(r.ctx(), free, home); err != nil || !strings.Contains(res.Message, "in a household already") {
		t.Fatal(res, err)
	}
}

type alreadyBound struct{ store.Store }

func (alreadyBound) BindSharedDevice(context.Context, int64, int64) error { return store.ErrExists }

func TestTheFirmwareSettings(t *testing.T) {
	r := newAdminRig(t)
	view := func() (bool, int) {
		v, err := r.api.AdminPage(r.ctx(), "")
		if err != nil || !v.YOW.Available {
			t.Fatal(err)
		}
		return v.YOW.FirmwareStore, v.YOW.FirmwareDays
	}
	// The store is on until it is turned off; a saved "off" stays off (below).
	if on, days := view(); !on || days != defaultFirmwareDays {
		t.Fatal(on, days)
	}
	for _, days := range []int{-1, maxSettingDays + 1} {
		res, err := r.api.AdminFirmwareSettings(r.ctx(), apiclient.FirmwareSettingsForm{Days: days})
		if err != nil || !strings.Contains(res.Message, "between 0 and") {
			t.Fatal(res, err)
		}
	}
	for _, want := range []apiclient.FirmwareSettingsForm{{Store: true, Days: 0}, {Days: 7}} {
		res, err := r.api.AdminFirmwareSettings(r.ctx(), want)
		if err != nil || res.Message != "The firmware settings were saved." {
			t.Fatal(res, err)
		}
		if on, days := view(); on != want.Store || days != want.Days {
			t.Error(on, days)
		}
	}
	if code, _, err := r.rawDo("POST", "/admin/yow/firmware/settings", "{"); err != nil || code != 400 {
		t.Error(code, err)
	}
	r.b.store = devFaults{r.b.store, r.faults}
	for _, m := range []string{"PutSetting", "GetSetting"} {
		r.faults.set(m, 1)
		if _, err := r.api.AdminFirmwareSettings(r.ctx(), apiclient.FirmwareSettingsForm{}); !errors.Is(err, apiclient.ErrUnavailable) {
			t.Error(m, err)
		}
	}
	r.faults.set("", 0)
	r.b.yow = nil
	w := httptest.NewRecorder()
	r.b.internalAdminSaveFirmware(w, httptest.NewRequest("POST", "/", strings.NewReader("{}")), r.admin)
	if w.Code != http.StatusNotFound {
		t.Error(w.Code)
	}
}
