package mainbackend

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/frontend"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// Deleting an unassigned weigh-in, over a real TCP split.

// held reports whether the body service still has the weigh-in of the scale.
func (r *devRig) held(device, id int64) bool {
	r.t.Helper()
	_, err := r.b.body.c.GetUnattributed(context.Background(), bodyapi.DeviceRef(device), id)
	return err == nil
}

func TestOnlyAnOwnerOfTheScalesHouseholdDeletesAWeighIn(t *testing.T) {
	r := newDevRig(t)
	ctx := context.Background()
	alex, _, kim := r.household()
	out := r.person("out")
	hall := r.secondScale(r.house)
	first := r.park("a", devNow, 61, kim)
	second := r.parkOn(hall, hallMAC, "b", devNow, 62, "unsure_user")
	old := r.park("old", devNow.Add(-100*24*time.Hour), 63)

	calls := map[string]func(p person, device, id int64) (apiclient.DeviceResult, error){
		"scale page": func(p person, d, id int64) (apiclient.DeviceResult, error) {
			return r.api.DeviceDiscard(p.ctx, p.ID, d, id)
		},
		"household page": func(p person, d, id int64) (apiclient.DeviceResult, error) {
			return r.api.HouseholdDiscard(p.ctx, p.ID, r.house, d, id)
		},
	}
	for name, call := range calls {
		res, err := call(kim, r.scale, first)
		want(t, name+" by a member", res, err, 403, false)
		res, err = call(alex, r.scale+9, first)
		want(t, name+" on no scale", res, err, 404, false)
		res, err = call(out, r.scale, first)
		want(t, name+" by a stranger", res, err, 404, false)
		res, err = call(person{ctx: context.Background()}, r.scale, first)
		want(t, name+" without a session", res, err, 401, false)
		res, err = call(alex, hall, first)
		want(t, name+" through another scale", res, err, 404, false)
		res, err = call(alex, r.scale, old)
		want(t, name+" of an old one", res, err, 404, false)
		res, err = call(alex, r.scale, 0)
		want(t, name+" of nothing", res, err, 404, false)
	}
	res, err := r.api.HouseholdDiscard(alex.ctx, alex.ID, r.house, r.scale+9, first)
	want(t, "no such scale", res, err, 404, false)
	if !r.held(r.scale, first) || !r.held(hall, second) || !r.held(r.scale, old) {
		t.Fatal("a refused call deleted a weigh-in")
	}

	res, err = r.api.DeviceDiscard(alex.ctx, alex.ID, r.scale, first)
	want(t, "from the scale page", res, err, 0, false)
	res, err = r.api.HouseholdDiscard(alex.ctx, alex.ID, r.house, hall, second)
	want(t, "from the household page", res, err, 0, false)
	for _, id := range []int64{first, second} {
		if _, err := r.st.GetUnattributedRef(ctx, id); err != store.ErrNotFound {
			t.Error("the pointer stayed", id, err)
		}
	}
	if r.held(r.scale, first) || r.held(hall, second) {
		t.Error("a weigh-in stayed")
	}
	if e := r.events(auditDeviceDiscard); len(e) != 2 {
		t.Errorf("audit: %+v", e)
	}
	res, err = r.api.DeviceDiscard(alex.ctx, alex.ID, r.scale, first)
	want(t, "again", res, err, 404, false)
}

func TestDeletingAWeighInFailsCleanly(t *testing.T) {
	r := newDevRig(t)
	alex, _, _ := r.household()
	id := r.park("a", devNow, 61)
	del := func() (apiclient.DeviceResult, error) { return r.api.DeviceDiscard(alex.ctx, alex.ID, r.scale, id) }
	broken := r.breakBody()
	broken.set("DELETE /body/v1/devices/")
	if _, err := del(); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Fatal(err)
	}
	if len(r.events(auditDeviceDiscard)) != 0 {
		t.Error("audited a failure")
	}
	broken.set("")
	r.b.store = devFaults{r.b.store, r.faults}
	// A pointer that cannot be removed is only logged: the weigh-in is gone.
	r.faults.set("DeleteUnattributedRef", 1)
	res, err := del()
	want(t, "with a pointer that stays", res, err, 0, false)
	if r.held(r.scale, id) {
		t.Error("the weigh-in stayed")
	}
}

func TestAnOwnerDeletesAWeighInThroughThePages(t *testing.T) {
	r, alex, _, _ := home(t)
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
	uid := "/u/" + strconv.FormatInt(alex.ID, 10)
	dev := strconv.FormatInt(r.scale, 10)
	houseBase := uid + "/households/" + strconv.FormatInt(r.house, 10)
	scaleBase := uid + "/scales/" + dev
	a, b := r.park("a", devNow, 61), r.park("b", devNow.Add(-time.Hour), 62)

	fromHouse := houseBase + "/devices/" + dev + "/unassigned/" + strconv.FormatInt(a, 10) + "/delete"
	fromScale := scaleBase + "/unassigned/" + strconv.FormatInt(b, 10) + "/delete"
	_, page := body(t, owner, ts.URL+houseBase)
	shows(t, page, `action="`+fromHouse+`"`, "data-confirm=")
	_, page = body(t, owner, ts.URL+scaleBase)
	shows(t, page, `action="`+fromScale+`"`, "data-confirm=")
	if strings.Contains(page, "onsubmit=") {
		t.Error("an inline handler")
	}
	for _, bad := range []string{
		houseBase + "/devices/x/unassigned/1/delete", houseBase + "/devices/" + dev + "/unassigned/x/delete",
		uid + "/scales/x/unassigned/1/delete", scaleBase + "/unassigned/x/delete",
	} {
		if resp := post(t, owner, ts.URL+bad, url.Values{}); resp.StatusCode != http.StatusNotFound {
			t.Error(bad, resp.StatusCode)
		}
	}
	shows(t, visitor(t, owner, ts.URL, fromHouse, url.Values{}), "The weigh-in was deleted.")
	shows(t, visitor(t, owner, ts.URL, fromScale, url.Values{}), "The weigh-in was deleted.")
	if r.held(r.scale, a) || r.held(r.scale, b) {
		t.Error("a weigh-in stayed")
	}
}
