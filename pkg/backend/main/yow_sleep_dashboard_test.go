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
	"github.com/trueforge-org/dexafix/pkg/sleepnight"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

func boolp(v bool) *bool { return &v }

func sameBool(got, want *bool) bool {
	if got == nil || want == nil {
		return got == nil && want == nil
	}
	return *got == *want
}

func TestSleepBedsUsesOnlyConsentedOccupancyForTwoMats(t *testing.T) {
	sources := map[string]sleepSource{
		"device:1": {device: models.SharedDevice{ID: 1, HouseholdID: 7}, active: true},
		"device:2": {device: models.SharedDevice{ID: 2, HouseholdID: 7}, active: true},
	}
	cases := []struct {
		name         string
		own          map[string]apiclient.SleepMatSummary
		anyone, both *bool
	}{
		{"one occupied, partner unseen", map[string]apiclient.SleepMatSummary{"device:1": {Current: true, State: "asleep"}}, boolp(true), nil},
		{"one away, partner unseen", map[string]apiclient.SleepMatSummary{"device:1": {Current: true, State: "away"}}, nil, boolp(false)},
		{"both mapped, both in bed", map[string]apiclient.SleepMatSummary{
			"device:1": {Current: true, State: "asleep"}, "device:2": {Current: true, State: "in_bed_awake"},
		}, boolp(true), boolp(true)},
		{"both mapped, one away", map[string]apiclient.SleepMatSummary{
			"device:1": {Current: true, State: "asleep"}, "device:2": {Current: true, State: "away"},
		}, boolp(true), boolp(false)},
		{"both mapped, both away", map[string]apiclient.SleepMatSummary{
			"device:1": {Current: true, State: "away"}, "device:2": {Current: true, State: "away"},
		}, boolp(false), boolp(false)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			beds := sleepBeds(sources, tc.own)
			if len(beds) != 1 || !sameBool(beds[0].Anyone, tc.anyone) || !sameBool(beds[0].Both, tc.both) {
				t.Fatalf("beds: %+v", beds)
			}
		})
	}
}

func TestSleepBedsListsNoBedForOneOrDisabledMats(t *testing.T) {
	sources := map[string]sleepSource{
		"device:1": {device: models.SharedDevice{ID: 1, HouseholdID: 7}, active: true},
	}
	if beds := sleepBeds(sources, nil); len(beds) != 0 {
		t.Fatalf("one mat made a shared bed: %+v", beds)
	}
	sources["device:2"] = sleepSource{device: models.SharedDevice{ID: 2, HouseholdID: 7}}
	if beds := sleepBeds(sources, nil); len(beds) != 0 {
		t.Fatalf("disabled second mat made a shared bed: %+v", beds)
	}
}

func TestPickSleepNightPrefersTheRequestedMatAtTheSameTime(t *testing.T) {
	start := time.Date(2026, 3, 1, 23, 0, 0, 0, time.UTC)
	stage := 1
	ms := []models.SleepMinute{
		{At: start.Unix(), Stage: &stage, DeviceRef: "device:2"},
		{At: start.Unix(), Stage: &stage, DeviceRef: "device:1"},
	}
	got, ok := pickSleepNight(ms, start.Unix(), "")
	if !ok || got.ref != "device:1" {
		t.Fatalf("default choice: %+v", got)
	}
	got, ok = pickSleepNight(ms, start.Unix(), "device:2")
	if !ok || got.ref != "device:2" {
		t.Fatalf("requested mat: %+v", got)
	}
	if _, ok := pickSleepNight(ms, start.Unix(), "device:3"); ok {
		t.Fatal("chose a mat without minutes")
	}
}

func TestMergeSleepIndKeepsUnrelatedSettingsAndClearsDefaultSwitches(t *testing.T) {
	raw := `{"lg":"en_US","mm":true,"apnea":true,"extra":"kept"}`
	merged, err := mergeSleepInd(raw, apiclient.SleepIndSettings{Locale: "nl_NL", HighFreqSync: new(bool)})
	if err != nil {
		t.Fatal(err)
	}
	got := sleepIndSettings(merged)
	if got.Locale != "nl_NL" || got.MuteMic != nil || got.Apnea != nil || got.HighFreqSync == nil || *got.HighFreqSync {
		t.Fatalf("parsed settings: %+v raw=%s", got, merged)
	}
	if !strings.Contains(merged, `"extra":"kept"`) {
		t.Fatalf("unknown setting was lost: %s", merged)
	}
	if parsed := sleepIndSettings("not json"); parsed.Locale != "" {
		t.Fatalf("invalid JSON parsed: %+v", parsed)
	}
	if parsed := sleepIndSettings(`{"lg":"bad"}`); parsed.Locale != "" {
		t.Fatalf("bad locale accepted: %+v", parsed)
	}
}

func TestSleepDashboardPrefersANewerSleepPushAndFallsBackToMinutes(t *testing.T) {
	g, mats := newSleepRig(t)
	aliceID, alice := g.signUp("alice")
	dev, _ := sleepHome(t, g, mats, aliceID)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Minute)
	start := now.Add(-10 * time.Hour)
	if err := mats.SetSleeper(ctx, dev.ID, aliceID, start.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := mats.UpdateAfterLogin(ctx, dev.ID, 129, true, start.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	stage := sleepnight.StageLight
	ms := make([]models.SleepMinute, 300)
	for i := range ms {
		ms[i] = models.SleepMinute{At: start.Add(time.Duration(i) * time.Minute).Unix(), Stage: &stage}
	}
	if _, err := g.b.body.c.PutSleep(ctx, bodyapi.DeviceRef(dev.ID), aliceID, ms, nil); err != nil {
		t.Fatal(err)
	}
	// Recent minutes keep the derived bed state fresh after the completed night.
	recent := make([]models.SleepMinute, 30)
	for i := range recent {
		recent[i] = models.SleepMinute{At: now.Add(-30 * time.Minute).Add(time.Duration(i) * time.Minute).Unix(), Stage: &stage}
	}
	if _, err := g.b.body.c.PutSleep(ctx, bodyapi.DeviceRef(dev.ID), aliceID, recent, nil); err != nil {
		t.Fatal(err)
	}
	// A push newer than the newest synced minute wins for the current bed state.
	if err := mats.SaveSleepState(ctx, dev.ID, matstore.SleepState{
		State: sleepnight.StateAway, Since: now.Add(-2 * time.Minute),
		ObservedAt: now.Add(-time.Minute), LastEventAt: now.Add(-time.Minute), LastEventType: 75,
	}, nil); err != nil {
		t.Fatal(err)
	}
	rep := g.do("GET", fmt.Sprintf("/users/%d/sleep?days=7", aliceID), nil, alice)
	if rep.Code != http.StatusOK {
		t.Fatalf("overview: %d %s", rep.Code, rep.body())
	}
	var ov apiclient.SleepOverview
	rep.decode(t, &ov)
	if len(ov.Mats) != 1 || ov.Mats[0].State != "away" || ov.Mats[0].Since == nil ||
		ov.Mats[0].LastNight == nil || len(ov.Mats[0].LastNight.Minutes) == 0 {
		t.Fatalf("dashboard: %+v", ov.Mats)
	}
	if ov.Mats[0].LastNight.Source != "Sleep mat (Bed)" {
		t.Fatalf("source: %q", ov.Mats[0].LastNight.Source)
	}
	// A stale push leaves the state to the newest synced minutes.
	if err := mats.SaveSleepState(ctx, dev.ID, matstore.SleepState{
		State: sleepnight.StateAway, Since: now.Add(-2 * time.Hour),
		ObservedAt: now.Add(-90 * time.Minute), LastEventAt: now.Add(-90 * time.Minute), LastEventType: 75,
	}, nil); err != nil {
		t.Fatal(err)
	}
	rep = g.do("GET", fmt.Sprintf("/users/%d/sleep?days=7", aliceID), nil, alice)
	if rep.Code != http.StatusOK {
		t.Fatalf("overview fallback: %d %s", rep.Code, rep.body())
	}
	ov = apiclient.SleepOverview{}
	rep.decode(t, &ov)
	if len(ov.Mats) != 1 || ov.Mats[0].State != "asleep" {
		t.Fatalf("fallback state: %+v", ov.Mats)
	}
}

func TestAdminSleepSettingsAreMergedWithoutSecrets(t *testing.T) {
	g, mats := newSleepRig(t)
	aliceID, alice := g.signUp("alice")
	dev, _ := sleepHome(t, g, mats, aliceID)
	ctx := context.Background()
	if err := g.st.SetUserRole(ctx, aliceID, models.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err := mats.SetSettings(ctx, dev.ID, `{"mm":false,"future":1}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	rep := g.do("POST", fmt.Sprintf("/admin/sleep/%d/settings", dev.ID),
		apiclient.SleepIndSettings{Locale: "en_US"}, alice)
	if rep.Code != http.StatusOK {
		t.Fatalf("save settings: %d %s", rep.Code, rep.body())
	}
	mat, err := mats.DeviceByID(ctx, dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(mat.Settings, `"mm":`) || !strings.Contains(mat.Settings, `"lg":"en_US"`) || !strings.Contains(mat.Settings, `"future":1`) {
		t.Fatalf("saved settings: %s", mat.Settings)
	}
	rep = g.do("GET", "/admin/sleep", nil, alice)
	if rep.Code != http.StatusOK {
		t.Fatalf("admin page: %d %s", rep.Code, rep.body())
	}
	var page apiclient.SleepDevicesPage
	rep.decode(t, &page)
	if len(page.Devices) != 1 || page.Devices[0].Ind.Locale != "en_US" {
		t.Fatalf("page settings: %+v", page.Devices)
	}
}
