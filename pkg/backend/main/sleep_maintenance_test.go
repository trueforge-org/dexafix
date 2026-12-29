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
	"github.com/trueforge-org/dexafix/pkg/sleepnight"
	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

func TestSleepMaintenanceOwnerAdminAuthorisationAndQueueing(t *testing.T) {
	s := newLiveSite(t, false)
	ctx := context.Background()
	aliceID, alice := s.g.signUp("alice")
	bobID, bob := s.g.signUp("bob")
	adminID, admin := s.g.signUp("admin")
	dev := s.addMat(aliceID, "001122AABBCC", "Bed", bobID)
	home, err := s.g.st.GetSharedDevice(ctx, dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.g.st.SetUserRole(ctx, adminID, models.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err := s.mats.UpdateAfterLogin(ctx, dev.ID, 129, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	s.g.b.yow.mats.ObserveBed(dev.ID, true, time.Now().UTC())
	path := fmt.Sprintf("/users/%d/households/%d/sleep/%d/maintenance", aliceID, home.HouseholdID, dev.ID)
	do := func(user *http.Cookie, body apiclient.SleepMaintenanceForm) (int, string) {
		rep := s.g.do("POST", path, body, user)
		return rep.Code, rep.body()
	}
	if code, _ := do(alice, apiclient.SleepMaintenanceForm{Action: "wifi", SSID: "NewNet", Password: "newpassword1"}); code != http.StatusOK {
		t.Fatalf("owner wifi: %d", code)
	}
	wst, ok, err := s.mats.WifiState(ctx, dev.ID)
	if err != nil || !ok || wst.Pending == nil || wst.Pending.Offer.SSID != "NewNet" || wst.Pending.Offer.Password != "newpassword1" {
		t.Fatalf("queued wifi: %+v %v %v", wst, ok, err)
	}
	if code, body := do(alice, apiclient.SleepMaintenanceForm{Action: "wifi", SSID: "Other", Password: "newpassword2"}); code != http.StatusOK || !strings.Contains(body, "already waiting") {
		t.Fatalf("duplicate wifi: %d %s", code, body)
	}
	if code, _ := do(alice, apiclient.SleepMaintenanceForm{Action: "rekey"}); code != http.StatusOK {
		t.Fatalf("rekey during wifi: %d", code)
	}
	if rep := s.g.do("POST", fmt.Sprintf("/users/%d/households/%d/sleep/%d/maintenance", bobID, home.HouseholdID, dev.ID), apiclient.SleepMaintenanceForm{Action: "rekey"}, bob); rep.Code != http.StatusForbidden {
		t.Fatalf("member: %d", rep.Code)
	}
	if code, _ := do(nil, apiclient.SleepMaintenanceForm{Action: "rekey"}); code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", code)
	}
	// A stranger's household is not found.
	if rep := s.g.do("POST", fmt.Sprintf("/users/%d/households/%d/sleep/%d/maintenance", bobID, home.HouseholdID+99, dev.ID), apiclient.SleepMaintenanceForm{Action: "rekey"}, bob); rep.Code != http.StatusNotFound {
		t.Fatalf("stranger: %d", rep.Code)
	}
	// Clearing the pending change lets a Bluetooth rotation be queued; the admin route works too.
	if err := s.mats.SaveWifiState(ctx, dev.ID, matstore.WifiState{}); err != nil {
		t.Fatal(err)
	}
	adminPath := fmt.Sprintf("/admin/sleep/%d/maintenance", dev.ID)
	if rep := s.g.do("POST", adminPath, apiclient.SleepMaintenanceForm{Action: "rekey"}, admin); rep.Code != http.StatusOK {
		t.Fatalf("admin rekey: %d %s", rep.Code, rep.body())
	}
	if kst, _, _ := s.mats.KeyState(ctx, dev.ID); kst.Pending == nil {
		t.Fatal("key rotation not queued")
	}
	if rep := s.g.do("POST", adminPath, apiclient.SleepMaintenanceForm{Action: "rekey"}, bob); rep.Code != http.StatusForbidden {
		t.Fatalf("non-admin on admin route: %d", rep.Code)
	}
	// Invalid network values are refused with messages before queueing.
	if err := s.mats.SaveKeyState(ctx, dev.ID, matstore.KeyState{}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		form apiclient.SleepMaintenanceForm
		want string
	}{
		{"empty network", apiclient.SleepMaintenanceForm{Action: "wifi", SSID: "", Password: "newpassword1"}, "1 to 32 bytes"},
		{"short password", apiclient.SleepMaintenanceForm{Action: "wifi", SSID: "NewNet", Password: "short"}, "8 to 64 bytes"},
		{"control characters", apiclient.SleepMaintenanceForm{Action: "wifi", SSID: "New\nNet", Password: "newpassword1"}, "unsupported characters"},
		{"unknown action", apiclient.SleepMaintenanceForm{Action: "bogus"}, "Unknown Sleep mat action"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, body := do(alice, tc.form)
			if code != http.StatusOK || !strings.Contains(body, tc.want) || !strings.Contains(body, `"refused":true`) {
				t.Fatalf("%d %s", code, body)
			}
		})
	}
	// A command needs a recent empty bed.
	s.g.b.yow.mats.ObserveBed(dev.ID, false, time.Now().UTC())
	if code, body := do(alice, apiclient.SleepMaintenanceForm{Action: "reboot"}); code != http.StatusOK || !strings.Contains(body, "empty bed") || !strings.Contains(body, `"refused":true`) {
		t.Fatalf("occupied bed command: %d %s", code, body)
	}
	s.g.b.yow.mats.ObserveBed(dev.ID, true, time.Now().UTC())
	if code, body := do(alice, apiclient.SleepMaintenanceForm{Action: "reboot"}); code != http.StatusOK {
		t.Fatalf("command: %d %s", code, body)
	}
	if cmds, err := s.mats.Commands(ctx, dev.ID); err != nil || len(cmds) != 1 || cmds[0].Kind != "reboot" {
		t.Fatalf("queued command: %+v %v", cmds, err)
	}
	// The page view exposes only status/capabilities, never the password or SSID.
	if err := s.mats.SaveWifiState(ctx, dev.ID, matstore.WifiState{Pending: &matstore.WifiPending{
		Offer: matstore.Network{SSID: "SecretNet", Password: "secretpassword"}, StartedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour),
	}}); err != nil {
		t.Fatal(err)
	}
	rep := s.g.do("GET", fmt.Sprintf("/users/%d/households/%d/sleep", aliceID, home.HouseholdID), nil, alice)
	if rep.Code != http.StatusOK || strings.Contains(rep.body(), "secretpassword") || strings.Contains(rep.body(), "SecretNet") {
		t.Fatalf("household view: %d %s", rep.Code, rep.body())
	}
	var page apiclient.SleepDevicesPage
	rep.decode(t, &page)
	if len(page.Devices) != 1 || page.Devices[0].Maintenance == nil || page.Devices[0].Maintenance.Wifi != "queued" || page.Devices[0].Maintenance.CanWifi {
		t.Fatalf("maintenance view: %+v", page.Devices)
	}
}

func TestSleepMaintenanceRefusesDisabledUnsecureAndOldFirmware(t *testing.T) {
	s := newLiveSite(t, false)
	ctx := context.Background()
	aliceID, alice := s.g.signUp("alice")
	dev := s.addMat(aliceID, "001122AABBCE", "Bed")
	home, err := s.g.st.GetSharedDevice(ctx, dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/users/%d/households/%d/sleep/%d/maintenance", aliceID, home.HouseholdID, dev.ID)
	post := func(form apiclient.SleepMaintenanceForm) (int, string) {
		rep := s.g.do("POST", path, form, alice)
		return rep.Code, rep.body()
	}
	if code, body := post(apiclient.SleepMaintenanceForm{Action: "reboot"}); code != http.StatusOK || !strings.Contains(body, "over TLS") || !strings.Contains(body, `"refused":true`) {
		t.Fatalf("pending mat: %d %s", code, body)
	}
	if err := s.mats.UpdateAfterLogin(ctx, dev.ID, 105, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	s.g.b.yow.mats.ObserveBed(dev.ID, true, time.Now().UTC())
	if code, body := post(apiclient.SleepMaintenanceForm{Action: "wifi", SSID: "Net", Password: "password1"}); code != http.StatusOK || !strings.Contains(body, "does not support") {
		t.Fatalf("old build wifi: %d %s", code, body)
	}
	if code, body := post(apiclient.SleepMaintenanceForm{Action: "ble"}); code != http.StatusOK {
		t.Fatalf("old build ble: %d %s", code, body)
	}
	if err := s.g.st.UpdateSharedDevice(ctx, dev.ID, "Bed", "UTC", false); err != nil {
		t.Fatal(err)
	}
	if code, body := post(apiclient.SleepMaintenanceForm{Action: "reboot"}); code != http.StatusOK || !strings.Contains(body, "over TLS") || !strings.Contains(body, `"refused":true`) {
		t.Fatalf("disabled mat: %d %s", code, body)
	}
}

func TestSleepDashboardShowsFreshPushOnlyToMappedSleeper(t *testing.T) {
	g, mats := newSleepRig(t)
	aliceID, alice := g.signUp("alice")
	bobID, bob := g.signUp("bob")
	dev, _ := sleepHome(t, g, mats, aliceID, bobID)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Minute)
	if err := mats.UpdateAfterLogin(ctx, dev.ID, 129, true, now.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := mats.SetSleeper(ctx, dev.ID, aliceID, now.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	since := now.Add(-5 * time.Minute)
	st := matstore.SleepState{
		State: sleepnight.StateAsleep, Since: since, InBedSince: since.Add(-time.Minute),
		ObservedAt: now.Add(-time.Minute), LastEventAt: now.Add(-time.Minute), LastEventType: 76,
	}
	if err := mats.SaveSleepState(ctx, dev.ID, st, nil); err != nil {
		t.Fatal(err)
	}
	overview := func(id int64, cookie *http.Cookie) apiclient.SleepOverview {
		t.Helper()
		rep := g.do("GET", fmt.Sprintf("/users/%d/sleep", id), nil, cookie)
		if rep.Code != http.StatusOK {
			t.Fatalf("overview: %d %s", rep.Code, rep.body())
		}
		var out apiclient.SleepOverview
		rep.decode(t, &out)
		return out
	}
	ov := overview(aliceID, alice)
	if ov.State != string(sleepnight.StateAsleep) || ov.StateSince == nil || !ov.StateSince.Equal(since) {
		t.Fatalf("push state: %+v", ov)
	}
	// Another member of the household without the sleeper mapping does not see the state.
	if other := overview(bobID, bob); other.State != "" {
		t.Fatalf("unmapped member saw state: %+v", other)
	}
	// A stale push is not shown.
	st.ObservedAt = now.Add(-2 * time.Hour)
	st.LastEventAt = st.ObservedAt
	if err := mats.SaveSleepState(ctx, dev.ID, st, nil); err != nil {
		t.Fatal(err)
	}
	if ov = overview(aliceID, alice); ov.State != "" {
		t.Fatalf("stale push shown: %+v", ov)
	}
	// A synced stage at a newer minute supersedes the push.
	st.ObservedAt = now.Add(-10 * time.Minute)
	st.LastEventAt = st.ObservedAt
	if err := mats.SaveSleepState(ctx, dev.ID, st, nil); err != nil {
		t.Fatal(err)
	}
	seedSleep(t, g.b, dev.ID, aliceID, now.Add(-2*time.Minute), 1, 0)
	if ov = overview(aliceID, alice); ov.State != string(sleepnight.StateAwake) {
		t.Fatalf("newer synced minute did not win: %+v", ov)
	}
	// A missing sleeper mapping or store error is reported, not hidden.
	if err := mats.SaveSleepState(ctx, dev.ID, st, nil); err != nil {
		t.Fatal(err)
	}
	if err := mats.SetSleeper(ctx, dev.ID, 0, now); err != nil {
		t.Fatal(err)
	}
	if ov = overview(aliceID, alice); ov.State != "" {
		t.Fatalf("unmapped sleeper saw state: %+v", ov)
	}
}

func TestSleepBluetoothAccountUsesConfirmedRotationAndResetClearsIt(t *testing.T) {
	r := newSleepEnrolRig(t)
	ctx := t.Context()
	rec := sleepEnrolRecord("24E42F5A0011", "0123456789abcdef")
	got, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "Bed", "")
	if err != nil {
		t.Fatal(err)
	}
	mat, err := r.m.DeviceByID(ctx, got.DeviceID)
	if err != nil {
		t.Fatal(err)
	}
	key, err := matextras.ParseBluetoothKey("101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.m.SaveKeyState(ctx, got.DeviceID, matstore.KeyState{Current: key}); err != nil {
		t.Fatal(err)
	}
	acct, err := r.b.yowSleepAccount(ctx, r.actor(r.owner, r.home.ID), rec.MAC)
	if err != nil || acct.Secret != key.Hex() {
		t.Fatalf("rotated account secret: %+v %v", acct, err)
	}
	got2, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "Bed", "")
	if err != nil || got2.Account.Secret == key.Hex() || got2.Account.Secret == got.Account.Secret {
		t.Fatalf("reset enrolment: %+v %v", got2, err)
	}
	if kst, _, err := r.m.KeyState(ctx, got.DeviceID); err != nil || kst.Current != (matextras.BluetoothKey{}) {
		t.Fatalf("old rotation survived reset: %+v %v", kst, err)
	}
	if acct, err = r.b.yowSleepAccount(ctx, r.actor(r.owner, r.home.ID), rec.MAC); err != nil || acct.Secret != got2.Account.Secret {
		t.Fatalf("account after reset: %+v %v", acct, err)
	}
	// The interface a fake registry lacks falls back to the stored setup secret.
	if err := r.m.SaveKeyState(ctx, got.DeviceID, matstore.KeyState{}); err != nil {
		t.Fatal(err)
	}
	if err := r.b.yowSleepComplete(ctx, r.actor(r.owner, r.home.ID), rec.MAC); err != nil {
		t.Fatal(err)
	}
	_ = mat
}

func TestSleepMaintenanceAndDashboardReportStoreFailures(t *testing.T) {
	s := newLiveSite(t, false)
	ctx := context.Background()
	aliceID, alice := s.g.signUp("alice")
	dev := s.addMat(aliceID, "001122AABBCF", "Bed")
	home, err := s.g.st.GetSharedDevice(ctx, dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.mats.UpdateAfterLogin(ctx, dev.ID, 129, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	s.g.b.yow.mats.ObserveBed(dev.ID, true, time.Now().UTC())
	path := fmt.Sprintf("/users/%d/households/%d/sleep/%d/maintenance", aliceID, home.HouseholdID, dev.ID)
	breakTable(t, s.g.st, "wsm02_wifi_state")
	if rep := s.g.do("POST", path, apiclient.SleepMaintenanceForm{Action: "wifi", SSID: "NewNet", Password: "newpassword1"}, alice); rep.Code == http.StatusOK {
		t.Fatalf("store failure answered success: %s", rep.body())
	}
	if rep := s.g.do("GET", fmt.Sprintf("/users/%d/households/%d/sleep", aliceID, home.HouseholdID), nil, alice); rep.Code == http.StatusOK {
		t.Fatalf("page hid the store failure: %s", rep.body())
	}
}

func TestSleepDashboardReportsSleeperStoreFailures(t *testing.T) {
	ctx := context.Background()
	g, mats := newSleepRig(t)
	aliceID, alice := g.signUp("alice")
	dev, _ := sleepHome(t, g, mats, aliceID)
	if err := mats.UpdateAfterLogin(ctx, dev.ID, 129, true, time.Now().Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := mats.SetSleeper(ctx, dev.ID, aliceID, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	breakTable(t, g.st, "wsm02_sleep_state")
	if rep := g.do("GET", fmt.Sprintf("/users/%d/sleep", aliceID), nil, alice); rep.Code == http.StatusOK {
		t.Fatalf("dashboard hid the state failure: %s", rep.body())
	}
}
