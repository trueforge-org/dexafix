package mainbackend

import (
	"context"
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
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
)

// The unassigned weigh-ins of a household, over a real TCP split.

const hallMAC = "020000000002"

// parkOn stores an unassigned weigh-in of any scale, without a pointer.
func (r *devRig) parkOn(device int64, mac, ext string, at time.Time, kg float64, reason string) int64 {
	r.t.Helper()
	g := devGroupOf(ext, at, kg)
	g.Reading.Device.ID, g.Measurements[0].Device.ID, g.Reason = mac, mac, reason
	id, err := r.b.body.c.AddUnattributed(context.Background(), bodyapi.DeviceRef(device), bodyapi.UnattributedInput{MeasuredAt: at, Group: g})
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

// secondScale enrols another scale and puts it in the household.
func (r *devRig) secondScale(household int64) int64 {
	r.t.Helper()
	id := r.enroll("WBS13", hallMAC, "Hall").ID
	if err := r.st.BindSharedDevice(context.Background(), id, household); err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *devRig) waiting(p person, household int64, before string) apiclient.HouseholdWaiting {
	r.t.Helper()
	w, err := r.api.HouseholdWaiting(p.ctx, p.ID, household, before)
	if err != nil {
		r.t.Fatal(err)
	}
	return w
}

func weights(w apiclient.HouseholdWaiting) []float64 {
	var out []float64
	for _, x := range w.Weighins {
		out = append(out, *x.WeightKg)
	}
	return out
}

func (r *devRig) waitingCount(p person, household int64) int {
	r.t.Helper()
	page, err := r.api.Households(p.ctx, p.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, h := range page.Households {
		if h.ID == household {
			return h.Waiting
		}
	}
	r.t.Fatalf("%s is not in household %d", p.Username, household)
	return 0
}

// A household has several scales and several owners (members with the owner flag), each of whom can
// assign; a person can be in two households, and each household's owners see only their own weigh-ins.
func TestEveryOwnerAssignsTheWeighInsOfAllTheScalesOfTheirOwnHouseholdOnly(t *testing.T) {
	r := newDevRig(t)
	ctx := context.Background()
	alex, sam, kim, olga := r.person("alex"), r.person("sam"), r.person("kim"), r.person("olga")
	r.join(alex, true)
	r.join(sam, true)
	r.join(kim, false)
	home, hall := r.house, r.secondScale(r.house)

	cabin, err := r.st.CreateHousehold(ctx, models.Household{Name: "Cabin", CreatedBy: olga.ID}, olga.ID)
	if err != nil {
		t.Fatal(err)
	}
	shed := r.enroll("WBS13", "020000000003", "Shed").ID
	if err := r.st.BindSharedDevice(ctx, shed, cabin.ID); err != nil {
		t.Fatal(err)
	}
	// Kim is in both households, and an owner of neither but Cabin.
	if err := r.st.InviteHouseholdMember(ctx, r.admin.ID, models.HouseholdMember{HouseholdID: cabin.ID, UserID: kim.ID, Owner: true, State: models.HouseholdMemberActive}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []person{alex, sam} {
		if m, err := r.st.GetHouseholdMember(ctx, home, p.ID); err != nil || !m.Owner || m.State != models.HouseholdMemberActive {
			t.Fatalf("%s is not an owner member: %+v %v", p.Username, m, err)
		}
	}

	first := r.parkOn(r.scale, devScaleMAC, "a", devNow.Add(-72*time.Hour), 61, "unsure_user")
	second := r.parkOn(hall, hallMAC, "b", devNow, 62, "day_taken")
	third := r.parkOn(r.scale, devScaleMAC, "c", devNow.Add(-24*time.Hour), 63, "rejected")
	other := r.parkOn(shed, "020000000003", "d", devNow, 90, "unsure_user")

	for _, p := range []person{alex, sam} {
		w := r.waiting(p, home, "")
		if !slices.Equal(weights(w), []float64{62, 63, 61}) || w.Next != "" || len(w.Unread) != 0 ||
			w.Weighins[0].Label != "Hall" || w.Weighins[0].DeviceID != hall || w.Weighins[0].Reason != "day_taken" || w.Weighins[1].Label != "Bathroom" {
			t.Fatalf("%s: %+v", p.Username, w)
		}
	}
	// Looking recreated the pointers, so the list of households counts them.
	if n, m := r.waitingCount(alex, home), r.waitingCount(kim, cabin.ID); n != 3 || m != 0 {
		t.Errorf("counts: %d %d", n, m)
	}
	if n := r.waitingCount(kim, home); n != 0 {
		t.Error("a member sees a count", n)
	}
	if w := r.waiting(kim, cabin.ID, ""); !slices.Equal(weights(w), []float64{90}) {
		t.Errorf("cabin: %+v", w)
	}
	if n := r.waitingCount(olga, cabin.ID); n != 1 {
		t.Error("cabin count", n)
	}
	for name, c := range map[string]struct {
		p      person
		house  int64
		status int
	}{
		"a member who is no owner": {kim, home, 403}, "an owner of another household": {olga, home, 404},
		"an owner of this one on the other": {alex, cabin.ID, 404},
	} {
		if _, err := r.api.HouseholdWaiting(c.p.ctx, c.p.ID, c.house, ""); apiclient.StatusOf(err) != c.status {
			t.Errorf("%s: %v", name, err)
		}
		res, err := r.api.HouseholdAssign(c.p.ctx, c.p.ID, c.house, r.scale, first, sam.ID)
		want(t, name+" assigns", res, err, c.status, false)
	}
	res, err := r.api.HouseholdAssign(alex.ctx, alex.ID, home, shed, other, alex.ID)
	want(t, "a scale of another household", res, err, 404, false)
	res, err = r.api.HouseholdAssign(alex.ctx, alex.ID, home, r.scale, other, alex.ID)
	want(t, "a weigh-in of another scale", res, err, 404, false)
	res, err = r.api.HouseholdAssign(alex.ctx, alex.ID, home, r.scale, first, olga.ID)
	want(t, "to somebody of another household", res, err, 0, true)

	res, err = r.api.HouseholdAssign(alex.ctx, alex.ID, home, r.scale, first, kim.ID)
	want(t, "alex assigns", res, err, 0, false)
	res, err = r.api.HouseholdAssign(sam.ctx, sam.ID, home, hall, second, alex.ID)
	want(t, "sam assigns", res, err, 0, false)
	if len(r.readings(kim)) != 1 || len(r.readings(alex)) != 1 {
		t.Error("the readings did not arrive")
	}
	if n := r.notices(kim); !slices.ContainsFunc(n, func(s string) bool { return strings.Contains(s, "alex assigned you a weigh-in") }) {
		t.Errorf("notices: %q", n)
	}
	if e := r.events(auditDeviceAssign); len(e) != 2 {
		t.Errorf("audit: %+v", e)
	}
	if w := r.waiting(sam, home, ""); len(w.Weighins) != 1 || w.Weighins[0].ID != third {
		t.Errorf("after: %+v", w)
	}
	if n := r.waitingCount(sam, home); n != 1 {
		t.Error("count after", n)
	}
}

func TestTheHouseholdsWeighInsHavePagesAndNameAScaleThatCannotBeRead(t *testing.T) {
	r := newDevRig(t)
	alex := r.person("alex")
	r.join(alex, true)
	hall := r.secondScale(r.house)
	for i := range 30 {
		at := devNow.Add(-time.Duration(2*i) * time.Hour)
		r.parkOn(r.scale, devScaleMAC, "a"+strconv.Itoa(i), at, float64(100+2*i), "unsure_user")
		r.parkOn(hall, hallMAC, "b"+strconv.Itoa(i), at.Add(-time.Hour), float64(101+2*i), "unsure_user")
	}
	first := r.waiting(alex, r.house, "")
	if len(first.Weighins) != waitingPageSize || first.Next == "" {
		t.Fatalf("first: %d %q", len(first.Weighins), first.Next)
	}
	rest := r.waiting(alex, r.house, first.Next)
	all := append(weights(first), weights(rest)...)
	if len(all) != 60 || !slices.IsSorted(all) || rest.Next != "" {
		t.Fatalf("all: %v %q", all, rest.Next)
	}
	if _, err := r.api.HouseholdWaiting(alex.ctx, alex.ID, r.house, "garbage"); apiclient.StatusOf(err) != 400 {
		t.Error("a bad page", err)
	}

	broken := r.breakBody()
	broken.set("GET /body/v1/devices/" + bodyapi.DeviceRef(hall) + "/")
	w := r.waiting(alex, r.house, "")
	if !slices.Equal(w.Unread, []string{"Hall"}) || len(w.Weighins) != 30 || w.Weighins[0].DeviceID != r.scale {
		t.Errorf("one scale down: %+v %d", w.Unread, len(w.Weighins))
	}
}

func TestTheCountOfWaitingWeighInsLeavesOutWhatIsTooOld(t *testing.T) {
	r := newDevRig(t)
	alex := r.person("alex")
	r.join(alex, true)
	r.park("new", devNow, 70)
	r.park("old", devNow.Add(-100*24*time.Hour), 70)
	r.park("clock", time.Date(1970, 1, 2, 0, 0, 0, 0, time.UTC), 70)
	if n := r.waitingCount(alex, r.house); n != 2 {
		t.Error(n)
	}
}

func TestTheHouseholdsWeighInRoutesFailCleanly(t *testing.T) {
	r := newDevRig(t)
	alex, sam, _ := r.household()
	r.b.store = devFaults{r.b.store, r.faults}
	id := r.park("p", devNow, 70)
	assign := func(device int64) (apiclient.DeviceResult, error) {
		return r.api.HouseholdAssign(alex.ctx, alex.ID, r.house, device, id, sam.ID)
	}
	list := func() (apiclient.DeviceResult, error) {
		_, err := r.api.Households(alex.ctx, alex.ID)
		return apiclient.DeviceResult{}, err
	}
	waiting := func() (apiclient.DeviceResult, error) {
		_, err := r.api.HouseholdWaiting(alex.ctx, alex.ID, r.house, "")
		return apiclient.DeviceResult{}, err
	}
	r.failing("ListHouseholdDevices", 1, list)
	r.failing("ListUnattributedRefs", 1, list)
	r.failing("ListHouseholdDevices", 1, waiting)
	r.failing("GetSharedDevice", 1, func() (apiclient.DeviceResult, error) { return assign(r.scale) })
	res, err := assign(r.scale + 9)
	want(t, "no such scale", res, err, 404, false)
	res, err = assign(0)
	want(t, "no scale", res, err, 404, false)
	res, err = r.api.HouseholdAssign(person{ctx: context.Background()}.ctx, alex.ID, r.house, r.scale, id, sam.ID)
	want(t, "without a session", res, err, 401, false)
	path := "/users/" + strconv.FormatInt(alex.ID, 10) + "/households/" + strconv.FormatInt(r.house, 10) +
		"/devices/" + strconv.FormatInt(r.scale, 10) + "/unassigned/" + strconv.FormatInt(id, 10) + "/assign"
	if err := r.api.Post(alex.ctx, path, "not an object", nil); apiclient.StatusOf(err) != 400 {
		t.Error("a body that is no form", err)
	}
	if len(r.readings(sam)) != 0 {
		t.Error("a refused call assigned it")
	}
}

func TestAnOwnerAssignsFromTheHouseholdPage(t *testing.T) {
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
	list := "/u/" + strconv.FormatInt(alex.ID, 10) + "/households"
	base := list + "/" + strconv.FormatInt(r.house, 10)
	hall := r.secondScale(r.house)
	_, page := body(t, owner, ts.URL+base)
	if strings.Contains(page, `id="unassigned"`) {
		t.Error("an empty list shows")
	}
	id := r.parkOn(hall, hallMAC, "h", devNow, 62.5, "untrusted_time")
	action := base + "/devices/" + strconv.FormatInt(hall, 10) + "/assign/" + strconv.FormatInt(id, 10)
	_, page = body(t, owner, ts.URL+base)
	shows(t, page, `id="unassigned"`, "Hall", "62.5", "The scale&#39;s clock was wrong", `action="`+action+`"`)
	_, page = body(t, owner, ts.URL+list)
	shows(t, page, "1 to assign")
	_, page = body(t, browser("sam"), ts.URL+"/u/"+strconv.FormatInt(sam.ID, 10)+"/households/"+strconv.FormatInt(r.house, 10))
	if strings.Contains(page, `id="unassigned"`) || strings.Contains(page, "62.5") {
		t.Error("a member sees the weigh-ins")
	}
	shows(t, visitor(t, owner, ts.URL, action, nil), "Choose who the weigh-in belongs to.")
	for _, bad := range []string{base + "/devices/x/assign/1", base + "/devices/" + strconv.FormatInt(hall, 10) + "/assign/x"} {
		if resp := post(t, owner, ts.URL+bad, url.Values{"to": {"1"}}); resp.StatusCode != http.StatusNotFound {
			t.Error(bad, resp.StatusCode)
		}
	}
	shows(t, visitor(t, owner, ts.URL, action, url.Values{"to": {strconv.FormatInt(sam.ID, 10)}}), "The weigh-in was assigned.")
	if len(r.readings(sam)) != 1 {
		t.Error("sam has no reading")
	}
	if code, _ := body(t, owner, ts.URL+base+"?waiting=garbage"); code != http.StatusBadRequest {
		t.Error("a bad page", code)
	}
	for i := range waitingPageSize + 1 {
		r.parkOn(hall, hallMAC, "p"+strconv.Itoa(i), devNow.Add(-time.Duration(i)*time.Minute), 60, "unsure_user")
	}
	_, page = body(t, owner, ts.URL+base)
	shows(t, page, "Older weigh-ins")
	next := r.waiting(alex, r.house, "").Next
	_, page = body(t, owner, ts.URL+base+"?waiting="+url.QueryEscape(next))
	shows(t, page, "Newest weigh-ins")
}
