package mainbackend

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	matbackend "github.com/trueforge-org/dexafix/pkg/withings/wsm02/backend"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

func newSleepRig(t *testing.T) (*rig, *matstore.SQL) {
	t.Helper()
	ctx := context.Background()
	st, err := sqlstore.Open(ctx, sqlstore.DriverSQLite, "file:"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)",
		append(yowstore.Options(), matstore.Options()...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.PutSetting(ctx, settingSignup, valueEnabled); err != nil {
		t.Fatal(err)
	}
	reg := yowstore.NewSQL(st.DB(), st.Sealer())
	mats := matstore.NewSQL(st.DB(), st.Sealer())
	b, err := NewBackend(st, testBody(st), WithYOW(reg, reg), WithWSM02(mats, mats))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	b.DisableInternalBudget()
	b.SetServiceSecrets(rigSecret)
	return &rig{t: t, b: b, st: st, h: b.InternalHandler()}, mats
}

func sleepHome(t *testing.T, g *rig, mats *matstore.SQL, owner int64, members ...int64) (models.SharedDevice, int64) {
	t.Helper()
	ctx := context.Background()
	dev, err := g.st.CreateSharedDevice(ctx, models.SharedDevice{Kind: matbackend.DeviceKind, Label: "Bed", Enabled: true, TimeZone: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	h, err := g.st.CreateHousehold(ctx, models.Household{Name: "Home", CreatedBy: owner}, owner)
	if err != nil {
		t.Fatal(err)
	}
	for _, uid := range members {
		if err := g.st.InviteHouseholdMember(ctx, owner, models.HouseholdMember{HouseholdID: h.ID, UserID: uid, State: models.HouseholdMemberActive}); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.st.BindSharedDevice(ctx, dev.ID, h.ID); err != nil {
		t.Fatal(err)
	}
	if err := mats.AddDevice(ctx, matstore.Device{DeviceID: dev.ID, MAC: "001122AABBCC", Secret: "0123456789abcdef0123456789abcdef"}, time.Now().Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	return dev, h.ID
}

func seedSleep(t *testing.T, b *Backend, device int64, target int64, start time.Time, n, stage int) {
	t.Helper()
	ms := make([]models.SleepMinute, n)
	for i := range ms {
		st, hr := stage, 600
		ms[i] = models.SleepMinute{At: start.Add(time.Duration(i) * time.Minute).Unix(), Stage: &st, HRTenths: &hr}
	}
	if _, err := b.body.c.PutSleep(context.Background(), bodyapi.DeviceRef(device), target, ms, nil); err != nil {
		t.Fatal(err)
	}
}

func TestSleepOverviewAndNightDetailUseEncryptedBodyStorage(t *testing.T) {
	g, mats := newSleepRig(t)
	aliceID, alice := g.signUp("alice")
	dev, _ := sleepHome(t, g, mats, aliceID)
	ctx := context.Background()
	start := time.Now().UTC().Truncate(time.Minute).Add(-12 * time.Hour)
	if err := mats.SetSleeper(ctx, dev.ID, aliceID, start.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	seedSleep(t, g.b, dev.ID, aliceID, start, 300, 1)
	rec := models.SleepRecord{Kind: models.SleepRecordSummary, ExternalID: "s1", Start: start, End: start.Add(300 * time.Minute), Raw: []byte(`{"awake":1}`)}
	if _, err := g.b.body.c.PutSleep(ctx, bodyapi.DeviceRef(dev.ID), aliceID, nil, []models.SleepRecord{rec}); err != nil {
		t.Fatal(err)
	}

	rep := g.do("GET", fmt.Sprintf("/users/%d/sleep?days=7", aliceID), nil, alice)
	if rep.Code != http.StatusOK {
		t.Fatalf("overview: %d %s", rep.Code, rep.body())
	}
	var ov apiclient.SleepOverview
	rep.decode(t, &ov)
	if len(ov.Nights) != 1 {
		t.Fatalf("nights: %d", len(ov.Nights))
	}
	n := ov.Nights[0]
	if n.Kind != "night" || n.Source != "Sleep mat (Bed)" || n.SleepScore.Value == nil || n.HR == nil || n.HR.Avg != 60 {
		t.Fatalf("unexpected night: %+v", n)
	}
	rep = g.do("GET", fmt.Sprintf("/users/%d/sleep/nights/%d", aliceID, n.Start.Unix()), nil, alice)
	if rep.Code != http.StatusOK {
		t.Fatalf("night: %d %s", rep.Code, rep.body())
	}
	var detail apiclient.SleepNightDetail
	rep.decode(t, &detail)
	if len(detail.Minutes) != 300 || len(detail.Records) != 1 || detail.Records[0].Raw == "" || detail.Source != "Sleep mat (Bed)" {
		t.Fatalf("detail: minutes=%d records=%d source=%q", len(detail.Minutes), len(detail.Records), detail.Source)
	}

	for _, tc := range []struct {
		name string
		path string
		want int
		code string
	}{
		{"days above the limit", fmt.Sprintf("/users/%d/sleep?days=31", aliceID), http.StatusBadRequest, apiclient.CodeInvalid},
		{"days not a number", fmt.Sprintf("/users/%d/sleep?days=x", aliceID), http.StatusBadRequest, apiclient.CodeInvalid},
		{"night time zero", fmt.Sprintf("/users/%d/sleep/nights/0", aliceID), http.StatusBadRequest, apiclient.CodeInvalid},
		{"night before 2000", fmt.Sprintf("/users/%d/sleep/nights/12345", aliceID), http.StatusBadRequest, apiclient.CodeInvalid},
		{"night not found", fmt.Sprintf("/users/%d/sleep/nights/%d", aliceID, start.Add(-time.Hour).Unix()), http.StatusNotFound, apiclient.CodeNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rep := g.do("GET", tc.path, nil, alice)
			if rep.Code != tc.want || rep.code(t) != tc.code {
				t.Fatalf("%d %s", rep.Code, rep.body())
			}
		})
	}

	bobID, bob := g.signUp("bob")
	if rep := g.do("GET", fmt.Sprintf("/users/%d/sleep", aliceID), nil, bob); rep.Code != http.StatusNotFound || rep.code(t) != apiclient.CodeNotFound {
		t.Fatalf("another user read the overview: %d %s", rep.Code, rep.body())
	}
	rep = g.do("GET", fmt.Sprintf("/users/%d/sleep", bobID), nil, bob)
	var empty apiclient.SleepOverview
	rep.decode(t, &empty)
	if rep.Code != http.StatusOK || len(empty.Nights) != 0 {
		t.Fatalf("other user's empty overview: %d %+v", rep.Code, empty)
	}
}

func TestSleepUnassignedClaimNeedsConsentAndHouseholdMembership(t *testing.T) {
	g, mats := newSleepRig(t)
	aliceID, alice := g.signUp("alice")
	bobID, bob := g.signUp("bob")
	carolID, _ := g.signUp("carol")
	dev, hid := sleepHome(t, g, mats, aliceID, bobID)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Minute)
	nightStart := now.Add(-12 * time.Hour)
	seedSleep(t, g.b, dev.ID, 0, nightStart, 90, 1)

	path := fmt.Sprintf("/users/%d/households/%d/sleep", aliceID, hid)
	rep := g.do("GET", path, nil, alice)
	if rep.Code != http.StatusOK {
		t.Fatalf("household sleep: %d %s", rep.Code, rep.body())
	}
	var page apiclient.SleepDevicesPage
	rep.decode(t, &page)
	if len(page.Devices) != 1 || len(page.Devices[0].Unassigned) != 1 || page.Devices[0].Unassigned[0].Minutes != 90 {
		t.Fatalf("unassigned nights: %+v", page)
	}
	// Explicit range checks.
	for _, q := range []string{
		"?from=2026-01-01T00:00:00Z",
		"?from=x&to=2026-01-02T00:00:00Z",
		"?from=2026-01-01T00:00:00Z&to=2026-03-01T00:00:00Z",
		"?from=2026-03-02T00:00:00Z&to=2026-03-01T00:00:00Z",
	} {
		rep := g.do("GET", path+q, nil, alice)
		if rep.Code != http.StatusBadRequest || rep.code(t) != apiclient.CodeInvalid {
			t.Errorf("%s: %d %s", q, rep.Code, rep.body())
		}
	}
	bobPath := fmt.Sprintf("/users/%d/households/%d/sleep", bobID, hid)
	if rep := g.do("GET", bobPath, nil, bob); rep.Code != http.StatusForbidden || rep.code(t) != apiclient.CodeForbidden {
		t.Fatalf("non-owner read: %d %s", rep.Code, rep.body())
	}

	claimPath := path + fmt.Sprintf("/%d/unassigned/claim", dev.ID)
	claim := func(from time.Time, to time.Time, target int64) apiclient.DeviceResult {
		t.Helper()
		rep := g.do("POST", claimPath, apiclient.SleepUnassignedForm{From: from, To: to, ToUserID: target}, alice)
		if rep.Code != http.StatusOK {
			t.Fatalf("claim: %d %s", rep.Code, rep.body())
		}
		var res apiclient.DeviceResult
		rep.decode(t, &res)
		return res
	}
	if res := claim(nightStart, nightStart.Add(90*time.Minute), bobID); !res.Refused || !strings.Contains(res.Message, "Map this mat") {
		t.Fatalf("claim without consent: %+v", res)
	}
	// A person outside the household cannot be mapped.
	rep = g.do("POST", path+fmt.Sprintf("/%d/sleeper", dev.ID), apiclient.SleepSleeperForm{UserID: carolID}, alice)
	var sleeperRes apiclient.DeviceResult
	sleeperRes = apiclient.DeviceResult{}
	rep.decode(t, &sleeperRes)
	if !sleeperRes.Refused || !strings.Contains(sleeperRes.Message, "active member") {
		t.Fatalf("map non-member: %+v", sleeperRes)
	}
	// Consent covering the night lets it be assigned.
	rep = g.do("POST", path+fmt.Sprintf("/%d/sleeper", dev.ID), apiclient.SleepSleeperForm{UserID: bobID, From: now.Add(-24 * time.Hour)}, alice)
	sleeperRes = apiclient.DeviceResult{}
	rep.decode(t, &sleeperRes)
	if sleeperRes.Refused {
		t.Fatalf("map bob: %+v", sleeperRes)
	}
	if res := claim(nightStart, nightStart.Add(90*time.Minute), bobID); res.Refused {
		t.Fatalf("claim with consent: %+v", res)
	}
	bobUser, err := g.st.GetUser(ctx, bobID)
	if err != nil {
		t.Fatal(err)
	}
	ms, err := g.b.body.c.ListSleepMinutes(ctx, g.b.body.subject(bobUser), nightStart, nightStart.Add(90*time.Minute))
	if err != nil || len(ms) != 90 {
		t.Fatalf("assigned minutes: %d %v", len(ms), err)
	}
	// A night before the consent range stays refused: the current mapping is not stretched over it.
	early := nightStart.Add(-48 * time.Hour)
	seedSleep(t, g.b, dev.ID, 0, early, 60, 1)
	if res := claim(early, early.Add(60*time.Minute), bobID); !res.Refused || !strings.Contains(res.Message, "Map this mat") {
		t.Fatalf("claim before consent: %+v", res)
	}
	// Changing the sleeper closes the old mapping at the chosen time and never crosses it.
	rep = g.do("POST", path+fmt.Sprintf("/%d/sleeper", dev.ID), apiclient.SleepSleeperForm{UserID: aliceID, From: now}, alice)
	sleeperRes = apiclient.DeviceResult{}
	rep.decode(t, &sleeperRes)
	if sleeperRes.Refused {
		t.Fatalf("map alice: %+v", sleeperRes)
	}
	laterUnassigned := now.Add(-6 * time.Hour)
	seedSleep(t, g.b, dev.ID, 0, laterUnassigned, 30, 1)
	if res := claim(laterUnassigned, laterUnassigned.Add(30*time.Minute), aliceID); !res.Refused || !strings.Contains(res.Message, "Map this mat") {
		t.Fatalf("claim across consent: %+v", res)
	}
	// An older start is refused while a mapping is open.
	rep = g.do("POST", path+fmt.Sprintf("/%d/sleeper", dev.ID), apiclient.SleepSleeperForm{UserID: bobID, From: now.Add(-30 * time.Hour)}, alice)
	sleeperRes = apiclient.DeviceResult{}
	rep.decode(t, &sleeperRes)
	if !sleeperRes.Refused || !strings.Contains(sleeperRes.Message, "current sleeper mapping") {
		t.Fatalf("overlapping mapping: %+v", sleeperRes)
	}

	// Deleting unassigned nights is the owner's, and removes them.
	delPath := path + fmt.Sprintf("/%d/unassigned/delete", dev.ID)
	rep = g.do("POST", delPath, apiclient.SleepUnassignedForm{From: laterUnassigned, To: laterUnassigned.Add(30 * time.Minute)}, alice)
	var delRes apiclient.DeviceResult
	rep.decode(t, &delRes)
	if rep.Code != http.StatusOK || delRes.Refused {
		t.Fatalf("delete unassigned: %d %+v", rep.Code, delRes)
	}
	spans, err := g.b.body.c.UnassignedSleep(ctx, bodyapi.DeviceRef(dev.ID), laterUnassigned, laterUnassigned.Add(30*time.Minute))
	if err != nil || len(spans) != 0 {
		t.Fatalf("unassigned left: %+v %v", spans, err)
	}

	// Admin routes: only an administrator; changes go through the same rules.
	if rep := g.do("GET", "/admin/sleep", nil, bob); rep.Code != http.StatusForbidden {
		t.Fatalf("non-admin admin page: %d %s", rep.Code, rep.body())
	}
	if err := g.st.SetUserRole(ctx, aliceID, models.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	rep = g.do("GET", "/admin/sleep", nil, alice)
	if rep.Code != http.StatusOK {
		t.Fatalf("admin sleep: %d %s", rep.Code, rep.body())
	}
	var adminPage apiclient.SleepDevicesPage
	rep.decode(t, &adminPage)
	if len(adminPage.Devices) != 1 {
		t.Fatalf("admin devices: %d", len(adminPage.Devices))
	}
	rep = g.do("POST", fmt.Sprintf("/admin/sleep/%d", dev.ID), apiclient.SleepDeviceForm{Label: "Bedroom", TimeZone: "UTC", Enabled: true}, alice)
	var saved apiclient.AdminResult
	rep.decode(t, &saved)
	if rep.Code != http.StatusOK || saved.Message == "" {
		t.Fatalf("admin save: %d %+v", rep.Code, saved)
	}
	rep = g.do("DELETE", fmt.Sprintf("/admin/sleep/%d", dev.ID), nil, alice)
	if rep.Code != http.StatusOK {
		t.Fatalf("admin delete: %d %s", rep.Code, rep.body())
	}
}
