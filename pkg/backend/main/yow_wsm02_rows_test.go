package mainbackend

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// A Sleep mat is one shared device in its household. It is listed among the Sleep mats, not among
// the scales, so it does not appear twice, and the routes of a scale do not open it.

const matRowsSecret = "rows-secret-0123456789abcdef012345"

type matRowsRig struct {
	*sleepEnrolRig
	api   *apiclient.Client
	scale int64
	mat   int64
}

func newMatRowsRig(t *testing.T) *matRowsRig {
	t.Helper()
	r := newSleepEnrolRig(t)
	ctx := context.Background()
	sc, err := r.st.CreateSharedDevice(ctx, models.SharedDevice{Kind: yowDeviceKind, Label: "Bathroom", TimeZone: "UTC", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.st.BindSharedDevice(ctx, sc.ID, r.home.ID); err != nil {
		t.Fatal(err)
	}
	rec := sleepEnrolRecord("24E42F5A0101", "0123456789abcdef")
	got, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "Bedroom", "Europe/Amsterdam")
	if err != nil || got.DeviceID == 0 {
		t.Fatalf("enrol: %+v %v", got, err)
	}
	r.b.SetServiceSecrets(matRowsSecret)
	srv := httptest.NewServer(r.b.InternalHandler())
	t.Cleanup(srv.Close)
	api, err := apiclient.New(srv.URL, nil, matRowsSecret)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []models.User{r.owner, r.mem, r.admin} {
		token := "rows-" + u.Username + "-0123456789abcdef"
		if err := r.st.CreateSession(ctx, hashToken(token), u.ID, "test", time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	return &matRowsRig{sleepEnrolRig: r, api: api, scale: sc.ID, mat: got.DeviceID}
}

func (r *matRowsRig) as(u models.User) context.Context {
	return apiclient.WithRequest(context.Background(), apiclient.Request{
		Cookie: sessionCookie + "=rows-" + u.Username + "-0123456789abcdef", ClientIP: "203.0.113.9", Host: "dexa.example.com", Secure: true,
	})
}

func (r *matRowsRig) checkScalesAndMats(t *testing.T, what string, scales []apiclient.HouseholdScale, mats []apiclient.HouseholdMat, owner bool) {
	t.Helper()
	if len(scales) != 1 || scales[0].DeviceID != r.scale {
		t.Errorf("%s: scales %+v, want only device %d", what, scales, r.scale)
	}
	if len(mats) != 1 {
		t.Fatalf("%s: mats %+v, want one", what, mats)
	}
	m := mats[0]
	if m.DeviceID != r.mat || m.HouseholdID != r.home.ID || m.Label != "Bedroom" || m.TimeZone != "Europe/Amsterdam" || !m.Enabled || m.Owner != owner {
		t.Errorf("%s: mat %+v, want device %d of household %d owned=%v", what, m, r.mat, r.home.ID, owner)
	}
}

func TestAHouseholdWithAScaleAndAMatShowsEachOnce(t *testing.T) {
	r := newMatRowsRig(t)
	ctx := context.Background()
	view, err := r.api.Household(r.as(r.owner), r.owner.ID, r.home.ID)
	if err != nil {
		t.Fatal(err)
	}
	r.checkScalesAndMats(t, "owner household", view.Scales, view.Mats, true)
	view, err = r.api.Household(r.as(r.mem), r.mem.ID, r.home.ID)
	if err != nil {
		t.Fatal(err)
	}
	r.checkScalesAndMats(t, "member household", view.Scales, view.Mats, false)

	all, err := r.api.AdminHouseholds(r.as(r.admin))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, h := range all.Households {
		if h.ID == r.home.ID {
			found = true
			r.checkScalesAndMats(t, "admin households", h.Scales, h.Mats, true)
		}
	}
	if !found {
		t.Fatal("the household is not on the admin page")
	}

	for _, tc := range []struct {
		who   models.User
		owner bool
	}{{r.owner, true}, {r.mem, false}, {r.admin, true}} {
		p, err := r.api.Devices(r.as(tc.who), tc.who.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Devices) != 1 || p.Devices[0].DeviceID != r.scale {
			t.Errorf("%s: My devices lists %+v, want only the scale %d", tc.who.Username, p.Devices, r.scale)
		}
		if len(p.Mats) != 1 {
			t.Fatalf("%s: My devices mats %+v, want one", tc.who.Username, p.Mats)
		}
		if m := p.Mats[0]; m.DeviceID != r.mat || m.HouseholdID != r.home.ID || m.Label != "Bedroom" || m.Owner != tc.owner {
			t.Errorf("%s: My devices mat %+v", tc.who.Username, m)
		}
	}
	// The attention counts only the scales: a weigh-in nobody claims on the mat is not counted.
	if err := r.st.AddUnattributedRef(ctx, models.UnattributedRef{ID: 901, DeviceID: r.scale, MeasuredAt: devNow, Candidates: []int64{r.mem.ID}}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.AddUnattributedRef(ctx, models.UnattributedRef{ID: 902, DeviceID: r.mat, MeasuredAt: devNow, Candidates: []int64{r.mem.ID}}); err != nil {
		t.Fatal(err)
	}
	a, err := r.api.Attention(r.as(r.mem), r.mem.ID)
	if err != nil {
		t.Fatal(err)
	}
	if a.WeighIns != 1 {
		t.Errorf("attention counts %d weigh-ins, want only the one of the scale", a.WeighIns)
	}
	p, err := r.api.Devices(r.as(r.mem), r.mem.ID)
	if err != nil || len(p.Unassigned) != 1 || p.Unassigned[0].DeviceID != r.scale {
		t.Errorf("My devices unassigned: %+v %v", p.Unassigned, err)
	}
}

func TestTheRoutesOfAScaleAnswerNotFoundForAMat(t *testing.T) {
	r := newMatRowsRig(t)
	owner := r.as(r.owner)
	notFound := func(name string, err error) {
		t.Helper()
		if apiclient.StatusOf(err) != 404 {
			t.Errorf("%s: %v, want 404", name, err)
		}
	}
	_, err := r.api.OwnerDevice(owner, r.owner.ID, r.mat, "", "")
	notFound("owner's scale page", err)
	if _, err := r.api.OwnerDevice(owner, r.owner.ID, r.scale, "", ""); err != nil {
		t.Errorf("owner's scale page of the scale: %v", err)
	}
	_, err = r.api.DeviceMove(owner, r.owner.ID, r.mat, apiclient.DeviceMoveForm{ReadingIDs: []int64{1}, ToUserID: r.mem.ID})
	notFound("move", err)
	_, err = r.api.DeviceSlot(owner, r.owner.ID, r.mat, apiclient.DeviceSlotForm{UserID: r.mem.ID, ShortName: "M"})
	notFound("slot", err)
	_, err = r.api.DeviceAssign(owner, r.owner.ID, r.mat, 901, r.mem.ID)
	notFound("assign", err)
	_, err = r.api.HouseholdSaveScale(owner, r.owner.ID, r.home.ID, r.mat, apiclient.YOWScaleForm{Label: "x", Enabled: true})
	notFound("household save", err)
	_, err = r.api.HouseholdDeleteScale(owner, r.owner.ID, r.home.ID, r.mat)
	notFound("household delete", err)
	_, err = r.api.HouseholdCapture(owner, r.owner.ID, r.home.ID, r.mat)
	notFound("household capture", err)
	_, err = r.api.HouseholdAssign(owner, r.owner.ID, r.home.ID, r.mat, 902, r.mem.ID)
	notFound("household assign", err)
	_, err = r.api.HouseholdDiscard(owner, r.owner.ID, r.home.ID, r.mat, 902)
	notFound("household discard", err)
}

func TestDeletingAHouseholdRemovesItsScaleAndItsMat(t *testing.T) {
	r := newMatRowsRig(t)
	ctx := context.Background()
	res, err := r.api.DeleteHousehold(r.as(r.owner), r.owner.ID, r.home.ID)
	if err != nil || res.Message != "The household was deleted." {
		t.Fatalf("delete: %+v %v", res, err)
	}
	for _, id := range []int64{r.scale, r.mat} {
		if _, err := r.st.GetSharedDevice(ctx, id); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("device %d after the deletion: %v", id, err)
		}
	}
	if _, err := r.st.GetHousehold(ctx, r.home.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("household after the deletion: %v", err)
	}
}
