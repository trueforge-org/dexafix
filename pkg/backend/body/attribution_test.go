package bodybackend

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

const (
	testDev = "device:7"
	testMAC = "AA11BB22CC33"
)

func devFetched(ext string, at time.Time) models.ScaleReading {
	w := 71.5
	return models.ScaleReading{
		MeasuredAt: at, WeightKg: &w, Source: "yow", Method: models.MethodScale, ExternalID: &ext,
		Device: &models.DeviceRef{ID: testMAC},
	}
}

func devMeas(ext string, at time.Time) models.Measurement {
	return models.Measurement{
		MeasuredAt: at, Source: "yow", Method: models.MethodScale, ExternalID: ext,
		Values: map[string]float64{"weight_kg": 71.5}, Device: &models.DeviceRef{ID: testMAC},
	}
}

// importOnDevice stores weigh-ins of the shared device for a user, as the main backend does.
func importOnDevice(t *testing.T, r *rig, u bodyapi.Subject, exts ...string) {
	t.Helper()
	req := bodyapi.ReconcileRequest{Source: "yow", DeviceRef: testDev}
	for i, e := range exts {
		req.Fetched = append(req.Fetched, devFetched(e, day(-i-3)))
		req.Measurements = append(req.Measurements, devMeas(e, day(-i-3)))
		req.Seen = append(req.Seen, e)
	}
	if _, err := r.client.Reconcile(context.Background(), u, req); err != nil {
		t.Fatal(err)
	}
}

func TestReadingsImportedOnADeviceAreListedForItsOwner(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	importOnDevice(t, r, r.sub(0), "a1", "a2")
	importOnDevice(t, r, r.sub(1), "b1")
	// Another source's readings carry no reference and are not listed.
	if _, err := r.client.UpsertReadings(ctx, r.sub(2), []models.ScaleReading{{MeasuredAt: day(-20), WeightKg: fl(80)}}); err != nil {
		t.Fatal(err)
	}
	rs, next, err := r.client.DeviceReadings(ctx, testDev, bodyapi.Page{})
	if err != nil || next != "" || len(rs) != 3 {
		t.Fatalf("list: %+v %q %v", rs, next, err)
	}
	owners := map[int64]int{}
	for _, x := range rs {
		owners[x.UserID]++
		if x.Device == nil || x.Device.ID != testMAC {
			t.Errorf("device: %+v", x.Device)
		}
	}
	if owners[r.users[0].ID] != 2 || owners[r.users[1].ID] != 1 {
		t.Errorf("owners: %v", owners)
	}
	if none, _, err := r.client.DeviceReadings(ctx, "device:99", bodyapi.Page{}); err != nil || len(none) != 0 {
		t.Errorf("another device: %+v %v", none, err)
	}
}

func TestTheListOfADeviceHasPagesOfFifty(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	req := bodyapi.ReconcileRequest{Source: "yow", DeviceRef: testDev}
	for i := 0; i < devicePage+1; i++ {
		req.Fetched = append(req.Fetched, devFetched(fmt.Sprint("e", i), day(-i-1)))
	}
	if _, err := r.client.Reconcile(ctx, r.sub(0), req); err != nil {
		t.Fatal(err)
	}
	first, next, err := r.client.DeviceReadings(ctx, testDev, bodyapi.Page{Limit: 5000})
	if err != nil || len(first) != devicePage || next == "" {
		t.Fatalf("first page: %d %q %v", len(first), next, err)
	}
	rest, next, err := r.client.DeviceReadings(ctx, testDev, bodyapi.Page{Before: next})
	if err != nil || len(rest) != 1 || next != "" {
		t.Fatalf("second page: %d %q %v", len(rest), next, err)
	}
	if _, _, err := r.client.DeviceReadings(ctx, testDev, bodyapi.Page{Before: "junk"}); !errors.Is(err, bodyapi.ErrInvalid) {
		t.Errorf("a bad page: %v", err)
	}
}

func TestAnImportWithAnOverlongDeviceReferenceIsRefused(t *testing.T) {
	r := newRig(t)
	_, err := r.client.Reconcile(context.Background(), r.sub(0), bodyapi.ReconcileRequest{Source: "yow", DeviceRef: strings.Repeat("d", bodyapi.MaxDeviceRef+1)})
	if !errors.Is(err, bodyapi.ErrInvalid) {
		t.Fatalf("got %v", err)
	}
}

func TestMovingAReadingBetweenUsersOfADevice(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	a, b := r.sub(0), r.sub(1)
	importOnDevice(t, r, a, "m1")
	list, _, _ := r.client.DeviceReadings(ctx, testDev, bodyapi.Page{})
	// Warm both estimate caches so that the move has something to drop.
	if _, err := r.client.Estimates(ctx, a, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := r.client.Estimates(ctx, b, ""); err != nil {
		t.Fatal(err)
	}
	id, err := r.client.MoveReading(ctx, testDev, testMAC, a.ID, b.ID, list[0].ID)
	if err != nil || id == 0 {
		t.Fatalf("move: %d %v", id, err)
	}
	if rs, _, _ := r.client.Readings(ctx, a, bodyapi.Page{}); len(rs) != 0 {
		t.Errorf("the source kept %+v", rs)
	}
	if rs, _, _ := r.client.Readings(ctx, b, bodyapi.Page{}); len(rs) != 1 || rs[0].ID != id {
		t.Errorf("the target has %+v", rs)
	}
	moved, _, _ := r.client.DeviceReadings(ctx, testDev, bodyapi.Page{})
	if len(moved) != 1 || moved[0].UserID != b.ID || moved[0].MovedFrom != a.ID {
		t.Fatalf("the owner sees %+v", moved)
	}
	r.svc.est.mu.Lock()
	cached := len(r.svc.est.entries)
	r.svc.est.mu.Unlock()
	if cached != 0 {
		t.Errorf("%d estimate results stayed cached", cached)
	}
	// Moving it back works, and moving what is not there does not.
	if _, err := r.client.MoveReading(ctx, testDev, testMAC, b.ID, a.ID, id); err != nil {
		t.Errorf("undo: %v", err)
	}
	if _, err := r.client.MoveReading(ctx, testDev, testMAC, b.ID, a.ID, id); !errors.Is(err, bodyapi.ErrNotFound) {
		t.Errorf("moving it again: %v", err)
	}
	// The target already has the reading: conflict.
	importOnDevice(t, r, b, "m1")
	again, _, _ := r.client.DeviceReadings(ctx, testDev, bodyapi.Page{})
	var mine int64
	for _, x := range again {
		if x.UserID == a.ID {
			mine = x.ID
		}
	}
	if _, err := r.client.MoveReading(ctx, testDev, testMAC, a.ID, b.ID, mine); !errors.Is(err, bodyapi.ErrConflict) {
		t.Errorf("a reading the target has: %v", err)
	}
}

// deviceCall sends a raw request about a device with the given tokens.
func (r *rig) deviceCall(t *testing.T, method, path string, secret bool, primary, target string, body string) int {
	t.Helper()
	h := map[string]string{bodyapi.HeaderToken: primary}
	if secret {
		h[bodyapi.HeaderSecret] = testSecret
	}
	if target != "" {
		h[bodyapi.HeaderTargetToken] = target
	}
	return r.do(t, method, path, h, body).StatusCode
}

func (r *rig) devToken(subject int64, scope bodyapi.Scope, device string) string {
	return must.Value(r.signer.Sign(subject, scope, device, &bodyapi.EstimateParams{Timezone: "UTC"}, time.Now()))
}

func TestADeviceTokenOpensOnlyItsOwnDeviceAndOperations(t *testing.T) {
	r := newRig(t)
	a, b, c := r.users[0].ID, r.users[1].ID, r.users[2].ID
	move := "/devices/" + testDev + "/readings/1/move"
	claim := "/devices/" + testDev + "/unattributed/1/claim"
	list := "/devices/" + testDev + "/readings"
	unat := "/devices/" + testDev + "/unattributed"
	body := `{"device_id":"` + testMAC + `"}`
	own := func(subject int64, scope bodyapi.Scope) string { return r.devToken(subject, scope, testDev) }

	for name, tc := range map[string]struct {
		method, path    string
		secret          bool
		primary, target string
		want            int
	}{
		"no secret":                         {"GET", list, false, own(0, bodyapi.ScopeDeviceMove), "", 401},
		"garbage token":                     {"GET", list, true, "x.y", "", 401},
		"a token of another device":         {"GET", list, true, r.devToken(0, bodyapi.ScopeDeviceMove, "device:8"), "", 403},
		"a ranked admin token":              {"GET", list, true, r.token(0, bodyapi.ScopeAdmin), "", 403},
		"the other device scope":            {"GET", list, true, own(0, bodyapi.ScopeDeviceUnattributed), "", 403},
		"a user token for the listing":      {"GET", list, true, own(a, bodyapi.ScopeDeviceMove), "", 403},
		"a user token for the unattributed": {"GET", unat, true, own(a, bodyapi.ScopeDeviceUnattributed), "", 403},
		"the move scope for unattributed":   {"GET", unat, true, own(0, bodyapi.ScopeDeviceMove), "", 403},
		"a device scope on a user route":    {"GET", "/users/" + itoa(a) + "/readings", true, own(a, bodyapi.ScopeDeviceMove), "", 403},
		"a move without a user":             {"POST", move, true, own(0, bodyapi.ScopeDeviceMove), own(b, bodyapi.ScopeDeviceMove), 403},
		"a move without a target token":     {"POST", move, true, own(a, bodyapi.ScopeDeviceMove), "", 401},
		"a move with a bad target token":    {"POST", move, true, own(a, bodyapi.ScopeDeviceMove), "x.y", 401},
		"a move to oneself":                 {"POST", move, true, own(a, bodyapi.ScopeDeviceMove), own(a, bodyapi.ScopeDeviceMove), 403},
		"a move to nobody":                  {"POST", move, true, own(a, bodyapi.ScopeDeviceMove), own(0, bodyapi.ScopeDeviceMove), 403},
		"a target token of another device":  {"POST", move, true, own(a, bodyapi.ScopeDeviceMove), r.devToken(b, bodyapi.ScopeDeviceMove, "device:8"), 403},
		"a target token of another scope":   {"POST", move, true, own(a, bodyapi.ScopeDeviceMove), own(b, bodyapi.ScopeDeviceUnattributed), 403},
		"a target token of a ranked scope":  {"POST", move, true, own(a, bodyapi.ScopeDeviceMove), r.token(b, bodyapi.ScopeWrite), 403},
		"a claim with a user primary":       {"POST", claim, true, own(c, bodyapi.ScopeDeviceUnattributed), own(b, bodyapi.ScopeDeviceMove), 403},
		"a claim without a target":          {"POST", claim, true, own(0, bodyapi.ScopeDeviceUnattributed), "", 401},
		"a claim to a plain write token":    {"POST", claim, true, own(0, bodyapi.ScopeDeviceUnattributed), r.token(b, bodyapi.ScopeWrite), 403},
		"an over long device in the path":   {"GET", "/devices/" + strings.Repeat("d", bodyapi.MaxDeviceRef+1) + "/readings", true, r.devToken(0, bodyapi.ScopeDeviceMove, strings.Repeat("d", bodyapi.MaxDeviceRef+1)), "", 403},
		"a user token for the purge":        {"POST", "/unattributed/purge", true, own(0, bodyapi.ScopeDeviceUnattributed), "", 403},
		"a read token for the purge":        {"POST", "/unattributed/purge", true, r.token(0, bodyapi.ScopeRead), "", 403},
	} {
		if got := r.deviceCall(t, tc.method, tc.path, tc.secret, tc.primary, tc.target, body); got != tc.want {
			t.Errorf("%s: status %d, want %d", name, got, tc.want)
		}
	}
	// The same calls with the right tokens get past the guard (the reading does not exist: 404).
	if got := r.deviceCall(t, "POST", move, true, own(a, bodyapi.ScopeDeviceMove), own(b, bodyapi.ScopeDeviceMove), body); got != 404 {
		t.Errorf("control move: %d", got)
	}
	if got := r.deviceCall(t, "POST", claim, true, own(0, bodyapi.ScopeDeviceUnattributed), own(b, bodyapi.ScopeDeviceMove), body); got != 404 {
		t.Errorf("control claim: %d", got)
	}
}

func TestAMoveRefusesWhatIsNotAValidRequest(t *testing.T) {
	r := newRig(t)
	a, b := r.users[0].ID, r.users[1].ID
	pa, pb := r.devToken(a, bodyapi.ScopeDeviceMove, testDev), r.devToken(b, bodyapi.ScopeDeviceMove, testDev)
	base := "/devices/" + testDev + "/readings/"
	for name, tc := range map[string]struct {
		path, body string
		want       int
	}{
		"an item that is not a number": {base + "abc/move", `{"device_id":"A"}`, 404},
		"a body that is not JSON":      {base + "1/move", `{`, 400},
		"no device id":                 {base + "1/move", `{}`, 400},
		"an overlong device id":        {base + "1/move", `{"device_id":"` + strings.Repeat("x", maxDeviceText+1) + `"}`, 400},
	} {
		if got := r.deviceCall(t, "POST", tc.path, true, pa, pb, tc.body); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
	pu := r.devToken(0, bodyapi.ScopeDeviceUnattributed, testDev)
	for name, tc := range map[string]struct {
		path, body string
		want       int
	}{
		"a claim of an item that is not a number": {"/devices/" + testDev + "/unattributed/abc/claim", `{"device_id":"A"}`, 404},
		"a claim with a body that is not JSON":    {"/devices/" + testDev + "/unattributed/1/claim", `{`, 400},
		"a claim without a device id":             {"/devices/" + testDev + "/unattributed/1/claim", `{}`, 400},
	} {
		if got := r.deviceCall(t, "POST", tc.path, true, pu, pb, tc.body); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
	for _, m := range []string{"GET", "DELETE"} {
		if got := r.deviceCall(t, m, "/devices/"+testDev+"/unattributed/abc", true, pu, "", ""); got != 404 {
			t.Errorf("%s of an item that is not a number: %d", m, got)
		}
	}
	for path, q := range map[string]string{"readings": "limit=x", "unattributed": "before=junk"} {
		scope := bodyapi.ScopeDeviceMove
		if path == "unattributed" {
			scope = bodyapi.ScopeDeviceUnattributed
		}
		if got := r.deviceCall(t, "GET", "/devices/"+testDev+"/"+path+"?"+q, true, r.devToken(0, scope, testDev), "", ""); got != 400 {
			t.Errorf("a bad %s page: %d", path, got)
		}
	}
}

func unGroup(ext string) models.UnattributedGroup {
	rd := devFetched(ext, day(-2))
	m := devMeas(ext, day(-2))
	return models.UnattributedGroup{Reading: &rd, Measurements: []models.Measurement{m}, Reason: "unknown_user"}
}

func TestUnattributedGroupsAreStoredListedClaimedAndDeleted(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	id, err := r.client.AddUnattributed(ctx, testDev, bodyapi.UnattributedInput{MeasuredAt: day(-2), Group: unGroup("u1")})
	if err != nil || id == 0 {
		t.Fatalf("add: %d %v", id, err)
	}
	// A weigh-in with a time that cannot be trusted is stored too.
	old := unGroup("u2")
	old.Reading.MeasuredAt = time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)
	old.Measurements = nil
	idOld, err := r.client.AddUnattributed(ctx, testDev, bodyapi.UnattributedInput{MeasuredAt: old.Reading.MeasuredAt, UntrustedTime: true, Group: old})
	if err != nil {
		t.Fatal(err)
	}
	items, next, err := r.client.Unattributed(ctx, testDev, bodyapi.Page{})
	if err != nil || next != "" || len(items) != 2 || items[0].ID != id || !items[1].UntrustedTime {
		t.Fatalf("list: %+v %q %v", items, next, err)
	}
	if g, err := r.client.GetUnattributed(ctx, testDev, id); err != nil || g.Group.Measurements[0].Kind != models.KindScale || g.Group.Reason != "unknown_user" {
		t.Fatalf("get: %+v %v", g, err)
	}
	if _, err := r.client.GetUnattributed(ctx, "device:8", id); !errors.Is(err, bodyapi.ErrNotFound) {
		t.Errorf("another device: %v", err)
	}
	if err := r.client.DeleteUnattributed(ctx, testDev, idOld); err != nil {
		t.Fatal(err)
	}
	if err := r.client.DeleteUnattributed(ctx, testDev, idOld); !errors.Is(err, bodyapi.ErrNotFound) {
		t.Errorf("deleting twice: %v", err)
	}

	u := r.sub(1)
	u.Params.AthleteDefault = true
	if _, err := r.client.Estimates(ctx, u, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := r.client.ClaimUnattributed(ctx, testDev, testMAC, id, u); err != nil {
		t.Fatalf("claim: %v", err)
	}
	rs, _, _ := r.client.Readings(ctx, u, bodyapi.Page{})
	if len(rs) != 1 || !rs[0].AthleteMode || *rs[0].ExternalID != "u1" {
		t.Fatalf("claimed: %+v", rs)
	}
	if ms, _, _ := r.client.Measurements(ctx, u, bodyapi.Page{}); len(ms) != 1 {
		t.Errorf("claimed measurements: %+v", ms)
	}
	if mine, _, _ := r.client.DeviceReadings(ctx, testDev, bodyapi.Page{}); len(mine) != 1 || mine[0].UserID != u.ID {
		t.Errorf("the owner's list: %+v", mine)
	}
	if _, err := r.client.ClaimUnattributed(ctx, testDev, testMAC, id, u); !errors.Is(err, bodyapi.ErrNotFound) {
		t.Errorf("claiming twice: %v", err)
	}
	r.svc.est.mu.Lock()
	_, cached := r.svc.est.entries[u.ID]
	r.svc.est.mu.Unlock()
	if cached {
		t.Error("the estimate of the claimant stayed cached")
	}
}

func TestAClaimIsRefusedWhenTheReadingIsTheirsAlreadyOrNotValid(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	id, _ := r.client.AddUnattributed(ctx, testDev, bodyapi.UnattributedInput{MeasuredAt: day(-2), Group: unGroup("k1")})
	importOnDevice(t, r, r.sub(0), "k1")
	if _, err := r.client.ClaimUnattributed(ctx, testDev, testMAC, id, r.sub(0)); !errors.Is(err, bodyapi.ErrConflict) {
		t.Errorf("a reading the user has: %v", err)
	}
	if _, err := r.client.ClaimUnattributed(ctx, testDev, "FFFFFFFFFFFF", id, r.sub(1)); !errors.Is(err, bodyapi.ErrNotFound) {
		t.Errorf("another device id: %v", err)
	}
	// A time that was untrusted and out of range cannot become a reading.
	future := unGroup("k2")
	future.Reading.MeasuredAt = time.Now().AddDate(5, 0, 0)
	fid, err := r.client.AddUnattributed(ctx, testDev, bodyapi.UnattributedInput{MeasuredAt: future.Reading.MeasuredAt, UntrustedTime: true, Group: future})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.client.ClaimUnattributed(ctx, testDev, testMAC, fid, r.sub(1)); !errors.Is(err, bodyapi.ErrInvalid) {
		t.Errorf("a future reading: %v", err)
	}
	if _, err := r.client.GetUnattributed(ctx, testDev, fid); err != nil {
		t.Errorf("the group is gone: %v", err)
	}
}

func TestAGroupThatIsNotValidIsNotStored(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	tooMany := unGroup("t")
	for i := 0; i < maxGroupMeasurements; i++ {
		tooMany.Measurements = append(tooMany.Measurements, devMeas(fmt.Sprint("t", i), day(-2)))
	}
	bad := func(mut func(g *models.UnattributedGroup)) models.UnattributedGroup {
		g := unGroup("v")
		mut(&g)
		return g
	}
	for name, tc := range map[string]struct {
		at time.Time
		g  models.UnattributedGroup
	}{
		"no time":                        {time.Time{}, unGroup("v")},
		"an empty group":                 {day(-2), models.UnattributedGroup{}},
		"too many measurements":          {day(-2), tooMany},
		"a heavier reading than a whale": {day(-2), bad(func(g *models.UnattributedGroup) { g.Reading.WeightKg = fl(5000) })},
		"a reading without an id":        {day(-2), bad(func(g *models.UnattributedGroup) { g.Reading.ExternalID = nil })},
		"a reading without a source":     {day(-2), bad(func(g *models.UnattributedGroup) { g.Reading.Source = "" })},
		"a measurement without an id":    {day(-2), bad(func(g *models.UnattributedGroup) { g.Measurements[0].ExternalID = "" })},
		"a measurement without a source": {day(-2), bad(func(g *models.UnattributedGroup) { g.Measurements[0].Source = "" })},
		"an impossible measurement": {day(-2), bad(func(g *models.UnattributedGroup) {
			g.Measurements[0].Values = map[string]float64{"systolic_bp_mmhg": 900}
		})},
		"a reading in the future": {day(-2), bad(func(g *models.UnattributedGroup) { g.Reading.MeasuredAt = time.Now().AddDate(5, 0, 0) })},
	} {
		if _, err := r.client.AddUnattributed(ctx, testDev, bodyapi.UnattributedInput{MeasuredAt: tc.at, Group: tc.g}); !errors.Is(err, bodyapi.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if items, _, _ := r.client.Unattributed(ctx, testDev, bodyapi.Page{}); len(items) != 0 {
		t.Errorf("stored %+v", items)
	}
	if got := r.deviceCall(t, "POST", "/devices/"+testDev+"/unattributed", true, r.devToken(0, bodyapi.ScopeDeviceUnattributed, testDev), "", "{"); got != 400 {
		t.Errorf("a body that is not JSON: %d", got)
	}
}

func TestUnattributedSeriesAreValidatedAndClaimed(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	good := ecg("v1:device:100:e1", -2, 1, 2)
	good.Source, good.Channel, good.Device = "yow", 1, &models.DeviceRef{ID: testMAC, Model: "WBS08"}
	mut := func(f func(*models.Series)) models.UnattributedGroup {
		x := good
		f(&x)
		return models.UnattributedGroup{Series: []models.Series{x}}
	}
	for name, group := range map[string]models.UnattributedGroup{
		"missing source":  mut(func(x *models.Series) { x.Source = "" }),
		"missing id":      mut(func(x *models.Series) { x.ExternalID = "" }),
		"unknown kind":    mut(func(x *models.Series) { x.Kind = "unknown" }),
		"intraday kind":   {Series: []models.Series{intraday("d", -2)}},
		"no samples":      mut(func(x *models.Series) { x.Samples = nil }),
		"invalid channel": mut(func(x *models.Series) { x.Channel = 5 }),
		"too many":        {Series: []models.Series{good, good, good, good, good}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := r.client.AddUnattributed(ctx, testDev, bodyapi.UnattributedInput{MeasuredAt: day(-2), Group: group}); !errors.Is(err, bodyapi.ErrInvalid) {
				t.Fatalf("got %v", err)
			}
		})
	}
	group := models.UnattributedGroup{Series: []models.Series{good}}
	id, err := r.client.AddUnattributed(ctx, testDev, bodyapi.UnattributedInput{MeasuredAt: day(-2), Group: group})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.client.ClaimUnattributed(ctx, testDev, "wrong", id, r.sub(0)); !errors.Is(err, bodyapi.ErrNotFound) {
		t.Fatalf("wrong device: %v", err)
	}
	if claimedID, err := r.client.ClaimUnattributed(ctx, testDev, testMAC, id, r.sub(0)); err != nil || claimedID != 0 {
		t.Fatalf("series-only claim id: %d, %v", claimedID, err)
	}
	list, _, err := r.client.Series(ctx, r.sub(0), bodyapi.Page{})
	if err != nil || len(list) != 1 || list[0].Channel != 1 || list[0].Device == nil || list[0].Device.ID != testMAC {
		t.Fatalf("claimed: %+v %v", list, err)
	}
}

func TestOldUnattributedGroupsArePurgedByTheAdminOnly(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.client.AddUnattributed(ctx, testDev, bodyapi.UnattributedInput{MeasuredAt: day(-2), Group: unGroup("p1")}); err != nil {
		t.Fatal(err)
	}
	if n, err := r.client.PurgeUnattributed(ctx, 30); err != nil || n != 0 {
		t.Fatalf("a fresh group was purged: %d %v", n, err)
	}
	if err := r.st.(*sqlstore.Store).ExecForTests(ctx, `UPDATE unattributed_readings SET created_at = ?`, time.Now().AddDate(0, 0, -40).UTC()); err != nil {
		t.Fatal(err)
	}
	if n, err := r.client.PurgeUnattributed(ctx, 30); err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	for _, days := range []int{0, -1, maxPurgeDays + 1} {
		if _, err := r.client.PurgeUnattributed(ctx, days); !errors.Is(err, bodyapi.ErrInvalid) {
			t.Errorf("%d days: %v", days, err)
		}
	}
	if got := r.deviceCall(t, "POST", "/unattributed/purge", true, r.token(0, bodyapi.ScopeAdmin), "", "{"); got != 400 {
		t.Errorf("a body that is not JSON: %d", got)
	}
}

func TestAFailingStoreIsAnsweredAsAnInternalErrorOnTheDeviceRoutes(t *testing.T) {
	boom := errors.New("disk on fire")
	for name, tc := range map[string]struct {
		fail, method, path string
		scope              bodyapi.Scope
		subject            int64
		target             bool
		body               string
	}{
		"listing the readings": {"ListDeviceReadings", "GET", "/readings", bodyapi.ScopeDeviceMove, 0, false, ""},
		"moving a reading":     {"MoveScaleReading", "POST", "/readings/1/move", bodyapi.ScopeDeviceMove, 1, true, `{"device_id":"A"}`},
		"listing the groups":   {"ListUnattributed", "GET", "/unattributed", bodyapi.ScopeDeviceUnattributed, 0, false, ""},
		"reading a group":      {"GetUnattributed", "GET", "/unattributed/1", bodyapi.ScopeDeviceUnattributed, 0, false, ""},
		"deleting a group":     {"DeleteUnattributed", "DELETE", "/unattributed/1", bodyapi.ScopeDeviceUnattributed, 0, false, ""},
		"storing a group":      {"InsertUnattributed", "POST", "/unattributed", bodyapi.ScopeDeviceUnattributed, 0, false, `{"measured_at":"2026-01-01T08:00:00Z","group":{"measurements":[{"source":"yow","external_id":"x","method":"scale","measured_at":"2026-01-01T08:00:00Z","values":{"weight_kg":70}}]}}`},
	} {
		t.Run(name, func(t *testing.T) {
			r, fs := newFaultRig(t)
			fs.failWith(tc.fail, boom)
			p := r.devToken(tc.subject, tc.scope, testDev)
			target := ""
			if tc.target {
				target = r.devToken(r.users[0].ID+1, bodyapi.ScopeDeviceMove, testDev)
			}
			if tc.subject != 0 {
				p = r.devToken(r.users[0].ID, tc.scope, testDev)
			}
			if got := r.deviceCall(t, tc.method, "/devices/"+testDev+tc.path, true, p, target, tc.body); got != http.StatusInternalServerError {
				t.Fatalf("status %d", got)
			}
		})
	}

	t.Run("claiming a group", func(t *testing.T) {
		r, fs := newFaultRig(t)
		pu := r.devToken(0, bodyapi.ScopeDeviceUnattributed, testDev)
		pt := r.devToken(r.users[0].ID, bodyapi.ScopeDeviceMove, testDev)
		id, err := r.client.AddUnattributed(context.Background(), testDev, bodyapi.UnattributedInput{MeasuredAt: day(-2), Group: unGroup("c")})
		if err != nil {
			t.Fatal(err)
		}
		path := "/devices/" + testDev + "/unattributed/" + itoa(id) + "/claim"
		fs.failWith("GetUnattributed", boom)
		if got := r.deviceCall(t, "POST", path, true, pu, pt, `{"device_id":"`+testMAC+`"}`); got != 500 {
			t.Errorf("reading the group: %d", got)
		}
		delete(fs.errs, "GetUnattributed")
		fs.failWith("ClaimUnattributed", boom)
		if got := r.deviceCall(t, "POST", path, true, pu, pt, `{"device_id":"`+testMAC+`"}`); got != 500 {
			t.Errorf("claiming: %d", got)
		}
	})
	t.Run("purging", func(t *testing.T) {
		r, fs := newFaultRig(t)
		fs.failWith("PurgeUnattributed", boom)
		if got := r.deviceCall(t, "POST", "/unattributed/purge", true, r.token(0, bodyapi.ScopeAdmin), "", `{"days":3}`); got != 500 {
			t.Errorf("status %d", got)
		}
	})
}

// The new store methods go through the faulty wrapper.
func (f *faultyStore) ListDeviceReadings(ctx context.Context, ref string, fl store.ListFilter) ([]models.DeviceReading, *store.Cursor, error) {
	if err := f.err("ListDeviceReadings"); err != nil {
		return nil, nil, err
	}
	return f.BodyStore.ListDeviceReadings(ctx, ref, fl)
}

func (f *faultyStore) MoveScaleReading(ctx context.Context, ref, id string, from, to, rid int64) (int64, error) {
	if err := f.err("MoveScaleReading"); err != nil {
		return 0, err
	}
	return f.BodyStore.MoveScaleReading(ctx, ref, id, from, to, rid)
}

func (f *faultyStore) InsertUnattributed(ctx context.Context, ref string, g models.UnattributedGroup, at time.Time, untrusted bool) (int64, error) {
	if err := f.err("InsertUnattributed"); err != nil {
		return 0, err
	}
	return f.BodyStore.InsertUnattributed(ctx, ref, g, at, untrusted)
}

func (f *faultyStore) ListUnattributed(ctx context.Context, ref string, fl store.ListFilter) ([]models.UnattributedReading, *store.Cursor, error) {
	if err := f.err("ListUnattributed"); err != nil {
		return nil, nil, err
	}
	return f.BodyStore.ListUnattributed(ctx, ref, fl)
}

func (f *faultyStore) GetUnattributed(ctx context.Context, ref string, id int64) (models.UnattributedReading, error) {
	if err := f.err("GetUnattributed"); err != nil {
		return models.UnattributedReading{}, err
	}
	return f.BodyStore.GetUnattributed(ctx, ref, id)
}

func (f *faultyStore) DeleteUnattributed(ctx context.Context, ref string, id int64) error {
	if err := f.err("DeleteUnattributed"); err != nil {
		return err
	}
	return f.BodyStore.DeleteUnattributed(ctx, ref, id)
}

func (f *faultyStore) UnassignScaleReading(ctx context.Context, ref, dev string, user, rid int64) (int64, time.Time, error) {
	if err := f.err("UnassignScaleReading"); err != nil {
		return 0, time.Time{}, err
	}
	return f.BodyStore.UnassignScaleReading(ctx, ref, dev, user, rid)
}

func (f *faultyStore) ClaimUnattributed(ctx context.Context, ref string, id int64, dev string, to int64, athlete bool) (int64, error) {
	if err := f.err("ClaimUnattributed"); err != nil {
		return 0, err
	}
	return f.BodyStore.ClaimUnattributed(ctx, ref, id, dev, to, athlete)
}

func (f *faultyStore) PurgeUnattributed(ctx context.Context, cutoff time.Time) (int, error) {
	if err := f.err("PurgeUnattributed"); err != nil {
		return 0, err
	}
	return f.BodyStore.PurgeUnattributed(ctx, cutoff)
}

func TestAReadingIsSentBackToTheUnassignedListOfItsDevice(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	a := r.sub(0)
	importOnDevice(t, r, a, "s1")
	list, _, _ := r.client.DeviceReadings(ctx, testDev, bodyapi.Page{})
	if _, err := r.client.Estimates(ctx, a, ""); err != nil {
		t.Fatal(err)
	}
	res, err := r.client.UnassignReading(ctx, testDev, testMAC, a.ID, list[0].ID)
	if err != nil || res.ID == 0 || res.MeasuredAt.IsZero() {
		t.Fatalf("unassign: %+v %v", res, err)
	}
	if rs, _, _ := r.client.Readings(ctx, a, bodyapi.Page{}); len(rs) != 0 {
		t.Errorf("the user kept %+v", rs)
	}
	items, _, err := r.client.Unattributed(ctx, testDev, bodyapi.Page{})
	if err != nil || len(items) != 1 || items[0].ID != res.ID {
		t.Fatalf("unassigned: %+v %v", items, err)
	}
	if _, err := r.client.UnassignReading(ctx, testDev, testMAC, a.ID, list[0].ID); !errors.Is(err, bodyapi.ErrNotFound) {
		t.Errorf("twice: %v", err)
	}
}

func TestSendingBackRefusesWhatIsNotAValidRequest(t *testing.T) {
	r, fs := newFaultRig(t)
	own := r.devToken(1, bodyapi.ScopeDeviceMove, testDev)
	path := "/devices/" + testDev + "/readings/1/unassign"
	for name, tc := range map[string]struct {
		path, token, body string
		want              int
	}{
		"no device id":    {path, own, `{}`, 400},
		"not a number":    {"/devices/" + testDev + "/readings/x/unassign", own, `{}`, 404},
		"a bad document":  {path, own, `{`, 400},
		"for nobody":      {path, r.devToken(0, bodyapi.ScopeDeviceMove, testDev), `{}`, 403},
		"the other scope": {path, r.devToken(1, bodyapi.ScopeDeviceUnattributed, testDev), `{}`, 403},
		"an unknown id":   {path, own, `{"device_id":"` + testMAC + `"}`, 404},
	} {
		if got := r.deviceCall(t, "POST", tc.path, true, tc.token, "", tc.body); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
	fs.failWith("UnassignScaleReading", errors.New("boom"))
	if got := r.deviceCall(t, "POST", path, true, own, "", `{"device_id":"`+testMAC+`"}`); got != 500 {
		t.Errorf("store failure: %d", got)
	}
}
