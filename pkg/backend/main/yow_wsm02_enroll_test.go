package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	matbackend "github.com/trueforge-org/dexafix/pkg/withings/wsm02/backend"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

type sleepEnrolRig struct {
	t     *testing.T
	st    *sqlstore.Store
	b     *Backend
	m     *matstore.SQL
	owner models.User
	co    models.User
	mem   models.User
	admin models.User
	home  models.Household
}

func sleepEnrolRecord(mac, secret string) bridgeproto.SleepRecord {
	return bridgeproto.SleepRecord{Format: bridgeproto.SleepRecordFormat, Model: bridgeproto.SleepModel, Name: "Sleep",
		MAC: mac, HardwareVersion: 0xffffff, BootloaderVersion: 6, FirmwareVersion: 129, RescueVersion: 0,
		GATTLayout: bridgeproto.LayoutShared, SessionSecret: secret, CapturedAt: time.Now().Unix()}
}

func newSleepEnrolRig(t *testing.T) *sleepEnrolRig {
	t.Helper()
	ctx := t.Context()
	st, err := sqlstore.Open(ctx, sqlstore.DriverSQLite, "file:"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared&_pragma=foreign_keys(1)",
		append(append(yowstore.Options(), matstore.Options()...), sqlstore.WithCipher(sleepCipher(t, 1)))...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	for k, v := range map[string]string{"yow_enabled": valueEnabled, "wsm02_enabled": valueEnabled, "wsm02_host": "mat.example"} {
		if err := st.PutSetting(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	r := &sleepEnrolRig{t: t, st: st, m: matstore.NewSQL(st.DB(), st.Sealer())}
	user := func(name string) models.User {
		u, err := st.CreateUser(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	// The first account becomes an administrator; keep the household owner an ordinary user.
	_ = user("bootstrap")
	r.owner, r.co, r.mem, r.admin = user("owner"), user("co"), user("mem"), user("admin")
	if err := st.SetUserRole(ctx, r.admin.ID, models.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	r.home, err = st.CreateHousehold(ctx, models.Household{Name: "Home", CreatedBy: r.owner.ID}, r.owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []struct {
		u     models.User
		owner bool
	}{{r.co, true}, {r.mem, false}, {r.admin, true}} {
		if err := st.InviteHouseholdMember(ctx, r.owner.ID, models.HouseholdMember{HouseholdID: r.home.ID, UserID: m.u.ID,
			State: models.HouseholdMemberActive, Owner: m.owner, InvitedBy: &r.owner.ID}); err != nil {
			t.Fatal(err)
		}
		if m.owner {
			if err := st.SetHouseholdMemberOwner(ctx, r.owner.ID, r.home.ID, m.u.ID, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	reg := yowstore.NewSQL(st.DB(), st.Sealer())
	r.b, err = NewBackend(st, testBody(st), WithYOW(reg, reg), WithWSM02(r.m, r.m))
	if err != nil {
		t.Fatal(err)
	}
	r.b.DisableInternalBudget()
	t.Cleanup(r.b.Close)
	return r
}

func (r *sleepEnrolRig) actor(u models.User, household int64) bridgebackend.Actor {
	return bridgebackend.Actor{UserID: u.ID, Household: household, IP: "203.0.113.9"}
}

func (r *sleepEnrolRig) count(t *testing.T, table string) int {
	t.Helper()
	var n int
	if err := r.st.DB().NewRaw("SELECT count(*) FROM "+table).Scan(context.Background(), &n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSleepEnrolmentSealsBothSecretsAndStaysPendingUntilLogin(t *testing.T) {
	r := newSleepEnrolRig(t)
	ctx := t.Context()
	rec := sleepEnrolRecord("24E42F5A0001", "0123456789abcdef")
	got, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, " Bedroom ", "Europe/Amsterdam")
	if err != nil || got.Known || got.MAC != rec.MAC || got.DeviceID <= 0 || got.Account.UserID != 1 ||
		len(got.Account.Secret) != 32 || got.Account.Secret == rec.SessionSecret || got.Account.Secret == "" {
		t.Fatalf("enrolment: %+v %v", got, err)
	}
	dev, err := r.st.GetSharedDevice(ctx, got.DeviceID)
	if err != nil || dev.Kind != matbackend.DeviceKind || dev.Label != "Bedroom" || dev.TimeZone != "Europe/Amsterdam" ||
		!dev.Enabled || dev.HouseholdID != r.home.ID {
		t.Fatalf("shared device: %+v %v", dev, err)
	}
	d, err := r.m.DeviceByID(ctx, got.DeviceID)
	if err != nil || d.MAC != rec.MAC || d.Secret != rec.SessionSecret || d.AccountSecret != got.Account.Secret ||
		d.Firmware != 129 || d.Bootloader != 6 || d.GATTLayout != bridgeproto.LayoutShared || d.State != matstore.StatePending {
		t.Fatalf("mat: %+v %v", d, err)
	}
	// Both secrets are sealed at rest and need the row context to open.
	var rawSecret, rawAccount string
	if err := r.st.DB().NewSelect().TableExpr("wsm02_devices").Column("secret").Where("device_id = ?", got.DeviceID).Scan(ctx, &rawSecret); err != nil {
		t.Fatal(err)
	}
	if err := r.st.DB().NewSelect().TableExpr("wsm02_devices").Column("account_secret").Where("device_id = ?", got.DeviceID).Scan(ctx, &rawAccount); err != nil {
		t.Fatal(err)
	}
	if rawSecret == rec.SessionSecret || strings.Contains(rawSecret, rec.SessionSecret) ||
		rawAccount == got.Account.Secret || strings.Contains(rawAccount, got.Account.Secret) {
		t.Fatalf("secrets stored in the clear: %q %q", rawSecret, rawAccount)
	}
	if err := r.b.yowSleepComplete(ctx, r.actor(r.owner, r.home.ID), rec.MAC); err != nil {
		t.Fatal(err)
	}
	acct, err := r.b.yowSleepAccount(ctx, r.actor(r.owner, r.home.ID), rec.MAC)
	if err != nil || acct != got.Account {
		t.Fatalf("account: %+v %v", acct, err)
	}
	if d, _ = r.m.DeviceByID(ctx, got.DeviceID); d.State != matstore.StatePending {
		t.Fatal("enrolment activated the mat before login")
	}
	if err := r.m.UpdateAfterLogin(ctx, got.DeviceID, 129, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	if d, _ = r.m.DeviceByID(ctx, got.DeviceID); d.State != matstore.StateActive {
		t.Fatalf("first login did not activate: %+v", d)
	}
	events, err := r.st.ListAuditEvents(ctx, store.AuditFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range events {
		if strings.Contains(e.Detail, rec.SessionSecret) || strings.Contains(e.Detail, got.Account.Secret) {
			t.Fatalf("secret in audit: %+v", e)
		}
		if e.Action == auditWSM02Enroll {
			found = true
		}
	}
	if !found {
		t.Fatal("enrolment not audited")
	}
	notices, err := r.st.ListDeviceNotices(ctx, r.co.ID, false, 100)
	if err != nil || len(notices) == 0 || !strings.Contains(notices[0].Text, "Sleep mat") ||
		strings.Contains(notices[0].Text, rec.SessionSecret) || strings.Contains(notices[0].Text, got.Account.Secret) {
		t.Fatalf("co-owner notice: %+v %v", notices, err)
	}
	if ns, _ := r.st.ListDeviceNotices(ctx, r.mem.ID, false, 100); len(ns) != 0 {
		t.Fatalf("a non-owner was told: %+v", ns)
	}
}

func TestSleepEnrolmentAuthorisationRefusalsAndValidation(t *testing.T) {
	r := newSleepEnrolRig(t)
	ctx := t.Context()
	rec := sleepEnrolRecord("24E42F5A0002", "0123456789abcdef")
	isRefusal := func(a bridgebackend.Actor, want bridgebackend.Refusal) {
		t.Helper()
		_, err := r.b.yowSleepEnrol(ctx, a, rec, "", "")
		var got bridgebackend.Refusal
		if !errors.As(err, &got) || got != want {
			t.Fatalf("got %v, want %v", err, want)
		}
	}
	isRefusal(r.actor(r.mem, r.home.ID), yowSleepNotOwnerMsg)
	isRefusal(r.actor(r.owner, r.home.ID+99), yowSleepNotOwnerMsg)
	// An administrator must still own the household.
	other, err := r.st.CreateHousehold(ctx, models.Household{Name: "Other", CreatedBy: r.co.ID}, r.co.ID)
	if err != nil {
		t.Fatal(err)
	}
	isRefusal(r.actor(r.admin, other.ID), yowSleepNotOwnerMsg)
	if err := r.st.DeleteHousehold(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	// A record that is not a validated DEXAFIX-WSM02-device-v1 is refused before any write.
	bad := rec
	bad.MAC = "24:e4:2f:5a:00:02"
	if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), bad, "", ""); err == nil {
		t.Fatal("bad MAC accepted")
	}
	bad = rec
	bad.FirmwareVersion = 9999
	if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), bad, "", ""); err == nil {
		t.Fatal("bad firmware accepted")
	}
	// The mat settings must be enabled with a host.
	if err := r.st.PutSetting(ctx, "wsm02_enabled", "false"); err != nil {
		t.Fatal(err)
	}
	if err := r.b.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	isRefusal(r.actor(r.owner, r.home.ID), yowSleepNotOwnerMsg)
	if err := r.st.PutSetting(ctx, "wsm02_enabled", valueEnabled); err != nil {
		t.Fatal(err)
	}
	if err := r.st.PutSetting(ctx, "wsm02_host", ""); err != nil {
		t.Fatal(err)
	}
	if err := r.b.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	isRefusal(r.actor(r.owner, r.home.ID), yowSleepNotOwnerMsg)
	if err := r.st.PutSetting(ctx, "wsm02_host", "mat.example"); err != nil {
		t.Fatal(err)
	}
	if err := r.b.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	// An unknown actor and missing Sleep mat support fail cleanly.
	if _, err := r.b.yowSleepEnrol(ctx, bridgebackend.Actor{UserID: 0, Household: r.home.ID}, rec, "", ""); err == nil {
		t.Fatal("unknown actor accepted")
	}
	if _, err := (&Backend{store: r.st}).yowSleepActor(ctx, r.actor(r.owner, r.home.ID)); err == nil {
		t.Fatal("no YOW support accepted")
	}
	r.b.yow.mats = nil
	if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err == nil {
		t.Fatal("no mat support accepted")
	}
}

func TestSleepEnrolmentNeverOverwritesAnotherHouseholdsMat(t *testing.T) {
	r := newSleepEnrolRig(t)
	ctx := t.Context()
	rec := sleepEnrolRecord("24E42F5A0003", "0123456789abcdef")
	got, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "Bed", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	other, err := r.st.CreateHousehold(ctx, models.Household{Name: "Other", CreatedBy: r.admin.ID}, r.admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	changed := rec
	changed.SessionSecret = "fedcba9876543210"
	var refusal bridgebackend.Refusal
	if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.admin, other.ID), changed, "Mine", "UTC"); !errors.As(err, &refusal) || refusal != yowSleepRegisteredMsg {
		t.Fatalf("got %v", err)
	}
	d, err := r.m.DeviceByID(ctx, got.DeviceID)
	if err != nil || d.Secret != rec.SessionSecret || d.AccountSecret != got.Account.Secret {
		t.Fatalf("another household changed the secret: %+v %v", d, err)
	}
	dev, err := r.st.GetSharedDevice(ctx, got.DeviceID)
	if err != nil || dev.HouseholdID != r.home.ID || dev.Label != "Bed" {
		t.Fatalf("another household changed the binding: %+v %v", dev, err)
	}
	// Editing a mat whose device is unbound also leaves the secret alone.
	if err := r.st.DeleteHousehold(ctx, r.home.ID); err != nil {
		t.Fatal(err)
	}
	again, err := r.st.CreateHousehold(ctx, models.Household{Name: "Again", CreatedBy: r.owner.ID}, r.owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	var second bridgebackend.Refusal
	if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, again.ID), changed, "Again", "UTC"); !errors.As(err, &second) || second != yowSleepRegisteredMsg {
		t.Fatalf("unbound mat taken over: %v", err)
	}
}

func TestSleepEnrolmentResumesSameHouseholdAndRotatesSecrets(t *testing.T) {
	r := newSleepEnrolRig(t)
	ctx := t.Context()
	rec := sleepEnrolRecord("24E42F5A0004", "0123456789abcdef")
	first, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "Bed", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.m.SetSleeper(ctx, first.DeviceID, r.owner.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	// An invalid label and zone are ignored; the known mat keeps its own label and zone.
	next := rec
	next.SessionSecret = "fedcba9876543210"
	next.FirmwareVersion = 105
	next.GATTLayout = bridgeproto.LayoutModel63
	second, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), next, "bad\x00", "Not/AZone")
	if err != nil || !second.Known || second.DeviceID != first.DeviceID || second.Account.Secret == first.Account.Secret ||
		second.Account.UserID != 1 {
		t.Fatalf("resume: %+v %+v %v", first, second, err)
	}
	d, err := r.m.DeviceByID(ctx, first.DeviceID)
	if err != nil || d.Secret != next.SessionSecret || d.AccountSecret != second.Account.Secret || d.Firmware != 105 ||
		d.GATTLayout != bridgeproto.LayoutModel63 || d.State != matstore.StatePending {
		t.Fatalf("resumed mat: %+v %v", d, err)
	}
	dev, err := r.st.GetSharedDevice(ctx, first.DeviceID)
	if err != nil || dev.Label != "Bed" || dev.TimeZone != "UTC" || dev.HouseholdID != r.home.ID {
		t.Fatalf("resumed device: %+v %v", dev, err)
	}
	if sl, err := r.m.Sleepers(ctx, first.DeviceID); err != nil || len(sl) != 1 || sl[0].WireID != 1 {
		t.Fatalf("sleepers lost: %+v %v", sl, err)
	}
	// The account user id follows the open sleeper; closing it moves to the next number.
	if err := r.m.SetSleeper(ctx, first.DeviceID, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := matbackend.AccountNumber([]matstore.Sleeper{{WireID: 2, ValidFrom: time.Now()}}); got != 2 {
		t.Fatalf("open sleeper account id: %d", got)
	}
	if got := matbackend.AccountNumber([]matstore.Sleeper{{WireID: 2, ValidFrom: time.Now(), ValidUntil: time.Now()}}); got != 3 {
		t.Fatalf("closed sleeper account id: %d", got)
	}
	// Activation stays once the mat is active; a re-setup keeps it active.
	if err := r.m.UpdateAfterLogin(ctx, first.DeviceID, 105, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	active := next
	active.SessionSecret = "0011223344556677"
	third, err := r.b.yowSleepEnrol(ctx, r.actor(r.admin, r.home.ID), active, "Hall", "")
	if err != nil || !third.Known || third.DeviceID != first.DeviceID {
		t.Fatalf("admin resume: %+v %v", third, err)
	}
	if d, _ = r.m.DeviceByID(ctx, first.DeviceID); d.State != matstore.StateActive || d.Secret != active.SessionSecret ||
		d.AccountSecret != third.Account.Secret {
		t.Fatalf("active mat after resume: %+v", d)
	}
	dev, _ = r.st.GetSharedDevice(ctx, first.DeviceID)
	if dev.Label != "Hall" || dev.TimeZone != "UTC" {
		t.Fatalf("label/zone update: %+v", dev)
	}
}

func TestSleepEnrolmentLimitsAndHouseholdRoom(t *testing.T) {
	r := newSleepEnrolRig(t)
	ctx := t.Context()
	newOwner := func(name string) (models.User, models.Household) {
		t.Helper()
		u, err := r.st.CreateUser(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		h, err := r.st.CreateHousehold(ctx, models.Household{Name: name, CreatedBy: u.ID}, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return u, h
	}
	// A non-administrator may add at most five new mats a day.
	u, h := newOwner("five")
	for i := 0; i < maxNewScalesPerDay; i++ {
		if _, err := r.b.yowSleepEnrol(ctx, r.actor(u, h.ID), sleepEnrolRecord(fmt.Sprintf("24E42F7A%04X", i), "0123456789abcdef"), "", ""); err != nil {
			t.Fatalf("new %d: %v", i, err)
		}
	}
	var refused bridgebackend.Refusal
	if _, err := r.b.yowSleepEnrol(ctx, r.actor(u, h.ID), sleepEnrolRecord("24E42F7AFFFF", "0123456789abcdef"), "", ""); !errors.As(err, &refused) || refused != yowSleepTooManyNew {
		t.Fatalf("new cap: %v", err)
	}
	// Resuming the same mat counts attempts: twenty are allowed and the next is refused.
	u, h = newOwner("twenty")
	same := sleepEnrolRecord("24E42F6B0000", "0123456789abcdef")
	for i := 0; i < maxEnrolAttemptsPerDay; i++ {
		if _, err := r.b.yowSleepEnrol(ctx, r.actor(u, h.ID), same, "", ""); err != nil {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if _, err := r.b.yowSleepEnrol(ctx, r.actor(u, h.ID), same, "", ""); !errors.As(err, &refused) || refused != yowSleepTooManyTries {
		t.Fatalf("attempt cap: %v", err)
	}
	// An administrator is exempt from both daily caps.
	ah, err := r.st.CreateHousehold(ctx, models.Household{Name: "Admin", CreatedBy: r.admin.ID}, r.admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxNewScalesPerDay+1; i++ {
		if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.admin, ah.ID), sleepEnrolRecord(fmt.Sprintf("24E42F8A%04X", i), "0123456789abcdef"), "", ""); err != nil {
			t.Fatalf("admin new %d: %v", i, err)
		}
	}
	// Six new mats fit the household; run the remaining attempts on one of them past the daily cap.
	first := sleepEnrolRecord("24E42F8A0000", "0123456789abcdef")
	for i := 0; i < maxEnrolAttemptsPerDay; i++ {
		if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.admin, ah.ID), first, "", ""); err != nil {
			t.Fatalf("admin attempt %d: %v", i, err)
		}
	}
	// A household with no room refuses a new mat.
	fullOwner, full := newOwner("full")
	for i := 0; i < store.MaxHouseholdDevices; i++ {
		if _, err := r.st.CreateSharedDevice(ctx, models.SharedDevice{Kind: "scale", Label: "s", Enabled: true, HouseholdID: full.ID}); err != nil {
			t.Fatal(err)
		}
	}
	var noRoom bridgebackend.Refusal
	if _, err := r.b.yowSleepEnrol(ctx, r.actor(fullOwner, full.ID), sleepEnrolRecord("24E42F9A0000", "0123456789abcdef"), "", ""); !errors.As(err, &noRoom) || noRoom != yowSleepNoRoomMsg {
		t.Fatalf("full household: %v", err)
	}
}
func TestSleepEnrolmentAccountCompletesAndResumesSealedSecrets(t *testing.T) {
	r := newSleepEnrolRig(t)
	ctx := t.Context()
	rec := sleepEnrolRecord("24E42F5A0005", "0123456789abcdef")
	// Before enrolment there is no mat to set up.
	var refusal bridgebackend.Refusal
	if _, err := r.b.yowSleepAccount(ctx, r.actor(r.owner, r.home.ID), rec.MAC); !errors.As(err, &refusal) || refusal != yowSleepNoDeviceMsg {
		t.Fatalf("no device: %v", err)
	}
	if err := r.b.yowSleepComplete(ctx, r.actor(r.owner, r.home.ID), rec.MAC); !errors.As(err, &refusal) || refusal != yowSleepNoDeviceMsg {
		t.Fatalf("complete without device: %v", err)
	}
	if _, err := r.b.yowSleepAccount(ctx, r.actor(r.mem, r.home.ID), rec.MAC); !errors.As(err, &refusal) || refusal != yowSleepNotOwnerMsg {
		t.Fatalf("account by member: %v", err)
	}
	// A row made without an account secret gets one sealed before complete; a row without the
	// factory secret is refused until it is enrolled.
	dev, err := r.st.CreateSharedDevice(ctx, models.SharedDevice{Kind: matbackend.DeviceKind, Label: "Bed", Enabled: true, HouseholdID: r.home.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.m.AddDevice(ctx, matstore.Device{DeviceID: dev.ID, MAC: rec.MAC, Secret: rec.SessionSecret, State: matstore.StatePending}, time.Now()); err != nil {
		t.Fatal(err)
	}
	acct, err := r.b.yowSleepAccount(ctx, r.actor(r.owner, r.home.ID), rec.MAC)
	if err != nil || len(acct.Secret) != 32 || acct.UserID != 1 {
		t.Fatalf("made account secret: %+v %v", acct, err)
	}
	again, err := r.b.yowSleepAccount(ctx, r.actor(r.owner, r.home.ID), rec.MAC)
	if err != nil || again != acct {
		t.Fatalf("account secret not stable: %+v %v", again, err)
	}
	if d, err := r.m.DeviceByID(ctx, dev.ID); err != nil || d.AccountSecret != acct.Secret {
		t.Fatalf("account secret not sealed: %+v %v", d, err)
	}
	if err := r.b.yowSleepComplete(ctx, r.actor(r.owner, r.home.ID), rec.MAC); err != nil {
		t.Fatal(err)
	}
	empty, err := r.st.CreateSharedDevice(ctx, models.SharedDevice{Kind: matbackend.DeviceKind, Label: "Empty", Enabled: true, HouseholdID: r.home.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.m.AddDevice(ctx, matstore.Device{DeviceID: empty.ID, MAC: "24E42F5A0099", Secret: "", State: matstore.StatePending}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.b.yowSleepAccount(ctx, r.actor(r.owner, r.home.ID), "24E42F5A0099"); !errors.As(err, &refusal) || refusal != yowSleepIncompleteMsg {
		t.Fatalf("missing factory secret: %v", err)
	}
	if err := r.b.yowSleepComplete(ctx, r.actor(r.owner, r.home.ID), "24E42F5A0099"); !errors.As(err, &refusal) || refusal != yowSleepIncompleteMsg {
		t.Fatalf("complete without factory secret: %v", err)
	}
	// Account credentials for a mat already enrolled are the sealed ones.
	enrolled, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), sleepEnrolRecord("24E42F5A0006", "0123456789abcdef"), "Other", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if acct, err = r.b.yowSleepAccount(ctx, r.actor(r.owner, r.home.ID), enrolled.MAC); err != nil || acct != enrolled.Account {
		t.Fatalf("enrolled account: %+v %v", acct, err)
	}
	// A device whose shared device belongs to another household is refused as registered.
	other, err := r.st.CreateHousehold(ctx, models.Household{Name: "Other", CreatedBy: r.admin.ID}, r.admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.b.yowSleepAccount(ctx, r.actor(r.admin, other.ID), enrolled.MAC); !errors.As(err, &refusal) || refusal != yowSleepRegisteredMsg {
		t.Fatalf("other household binding: %v", err)
	}
}

func TestSleepEnrolmentWithAnOlderRegistryResumesWithoutFactoryRotation(t *testing.T) {
	r := newSleepEnrolRig(t)
	ctx := t.Context()
	r.b.yow.mats.Registry = sleepOldRegistry{Registry: r.m}
	rec := sleepEnrolRecord("24E42F5A0007", "0123456789abcdef")
	first, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "Bed", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	second, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", "")
	if err != nil || !second.Known || second.Account.Secret == first.Account.Secret {
		t.Fatalf("fallback resume: %+v %v", second, err)
	}
	changed := rec
	changed.SessionSecret = "fedcba9876543210"
	if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), changed, "", ""); err == nil || !strings.Contains(err.Error(), "key rotation") {
		t.Fatalf("rotation without support: %v", err)
	}
}

func TestSleepDeviceNameAndEmptyLabel(t *testing.T) {
	if sleepDeviceName(models.SharedDevice{}) != "a Sleep mat" {
		t.Fatal("unnamed mat")
	}
	r := newSleepEnrolRig(t)
	ctx := t.Context()
	// A shared device with an empty label stays empty when the mat is resumed without a label.
	dev, err := r.st.CreateSharedDevice(ctx, models.SharedDevice{Kind: matbackend.DeviceKind, Label: "", Enabled: true, HouseholdID: r.home.ID})
	if err != nil {
		t.Fatal(err)
	}
	rec := sleepEnrolRecord("24E42F5B0001", "0123456789abcdef")
	if err := r.m.AddDevice(ctx, matstore.Device{DeviceID: dev.ID, MAC: rec.MAC, Secret: rec.SessionSecret, AccountSecret: "0123456789abcdef0123456789abcdef", State: matstore.StatePending}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.st.GetSharedDevice(ctx, dev.ID); got.Label != "" {
		t.Fatalf("resume invented a label: %q", got.Label)
	}
}

// sleepScriptRegistry lets a test choose the replies of DeviceByMAC and AddDevice per call.
type sleepScriptRegistry struct {
	*matstore.SQL
	lookups, adds int
	byMAC         func(call int) (matstore.Device, error)
	add           func(call int, d matstore.Device) error
}

func (r *sleepScriptRegistry) DeviceByMAC(ctx context.Context, mac string) (matstore.Device, error) {
	r.lookups++
	if r.byMAC != nil {
		return r.byMAC(r.lookups)
	}
	return r.SQL.DeviceByMAC(ctx, mac)
}
func (r *sleepScriptRegistry) AddDevice(ctx context.Context, d matstore.Device, at time.Time) error {
	r.adds++
	if r.add != nil {
		return r.add(r.adds, d)
	}
	return r.SQL.AddDevice(ctx, d, at)
}

type sleepOldFaultRegistry struct {
	matstore.Registry
	fail error
}

func (r sleepOldFaultRegistry) SetAccountSecret(ctx context.Context, id int64, secret string, at time.Time) error {
	return r.fail
}

func TestSleepEnrolmentDuplicateRaceRetriesAndResumes(t *testing.T) {
	ctx := context.Background()
	t.Run("duplicate then new succeeds", func(t *testing.T) {
		r := newSleepEnrolRig(t)
		reg := &sleepScriptRegistry{SQL: r.m,
			byMAC: func(int) (matstore.Device, error) { return matstore.Device{}, matstore.ErrNotFound },
			add: func(call int, d matstore.Device) error {
				if call == 1 {
					return matstore.ErrDuplicate
				}
				return r.m.AddDevice(ctx, d, time.Now())
			},
		}
		r.b.yow.mats.Registry = reg
		rec := sleepEnrolRecord("24E42F5B0002", "0123456789abcdef")
		if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "Bed", "UTC"); err != nil {
			t.Fatal(err)
		}
		if reg.lookups != 2 || reg.adds != 2 {
			t.Fatalf("calls: %+v", reg)
		}
	})
	t.Run("duplicate twice fails cleanly", func(t *testing.T) {
		r := newSleepEnrolRig(t)
		reg := &sleepScriptRegistry{SQL: r.m,
			byMAC: func(int) (matstore.Device, error) { return matstore.Device{}, matstore.ErrNotFound },
			add:   func(int, matstore.Device) error { return matstore.ErrDuplicate },
		}
		r.b.yow.mats.Registry = reg
		before := r.count(t, "shared_devices")
		if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), sleepEnrolRecord("24E42F5B0003", "0123456789abcdef"), "", ""); !errors.Is(err, matstore.ErrDuplicate) {
			t.Fatalf("double duplicate: %v", err)
		}
		if r.count(t, "shared_devices") != before {
			t.Fatal("orphan device left")
		}
	})
	t.Run("duplicate then lookup error unreserves", func(t *testing.T) {
		r := newSleepEnrolRig(t)
		reg := &sleepScriptRegistry{SQL: r.m,
			byMAC: func(call int) (matstore.Device, error) {
				if call == 1 {
					return matstore.Device{}, matstore.ErrNotFound
				}
				return matstore.Device{}, errors.New("lookup")
			},
			add: func(int, matstore.Device) error { return matstore.ErrDuplicate },
		}
		r.b.yow.mats.Registry = reg
		if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), sleepEnrolRecord("24E42F5B0004", "0123456789abcdef"), "", ""); err == nil {
			t.Fatal("lookup error ignored")
		}
	})
	t.Run("duplicate then existing resumes with reservation", func(t *testing.T) {
		r := newSleepEnrolRig(t)
		rec := sleepEnrolRecord("24E42F5B0005", "0123456789abcdef")
		if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "Bed", "UTC"); err != nil {
			t.Fatal(err)
		}
		reg := &sleepScriptRegistry{SQL: r.m}
		reg.byMAC = func(call int) (matstore.Device, error) {
			if call == 1 {
				return matstore.Device{}, matstore.ErrNotFound
			}
			return r.m.DeviceByMAC(ctx, rec.MAC)
		}
		reg.add = func(call int, _ matstore.Device) error { return matstore.ErrDuplicate }
		r.b.yow.mats.Registry = reg
		if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("old registry seal error", func(t *testing.T) {
		r := newSleepEnrolRig(t)
		rec := sleepEnrolRecord("24E42F5B0006", "0123456789abcdef")
		if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err != nil {
			t.Fatal(err)
		}
		r.b.yow.mats.Registry = sleepOldFaultRegistry{Registry: r.m, fail: errors.New("seal")}
		if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err == nil {
			t.Fatal("seal error ignored")
		}
	})
	t.Run("resume shared device error", func(t *testing.T) {
		r := newSleepEnrolRig(t)
		rec := sleepEnrolRecord("24E42F5B0007", "0123456789abcdef")
		if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err != nil {
			t.Fatal(err)
		}
		r.b.store = &sleepFaultStore{Store: r.st, fail: map[string]error{"GetSharedDevice": errors.New("x")}}
		if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err == nil {
			t.Fatal("resume shared device error ignored")
		}
	})
}

type sleepOldRegistry struct{ matstore.Registry }

type sleepFaultStore struct {
	store.Store
	fail map[string]error
}

func (s *sleepFaultStore) hit(name string) error { return s.fail[name] }
func (s *sleepFaultStore) GetUser(ctx context.Context, id int64) (models.User, error) {
	if err := s.hit("GetUser"); err != nil {
		return models.User{}, err
	}
	return s.Store.GetUser(ctx, id)
}
func (s *sleepFaultStore) GetSharedDevice(ctx context.Context, id int64) (models.SharedDevice, error) {
	if err := s.hit("GetSharedDevice"); err != nil {
		return models.SharedDevice{}, err
	}
	return s.Store.GetSharedDevice(ctx, id)
}
func (s *sleepFaultStore) CreateSharedDevice(ctx context.Context, d models.SharedDevice) (models.SharedDevice, error) {
	if err := s.hit("CreateSharedDevice"); err != nil {
		return models.SharedDevice{}, err
	}
	return s.Store.CreateSharedDevice(ctx, d)
}
func (s *sleepFaultStore) UpdateSharedDevice(ctx context.Context, id int64, label, zone string, on bool) error {
	if err := s.hit("UpdateSharedDevice"); err != nil {
		return err
	}
	return s.Store.UpdateSharedDevice(ctx, id, label, zone, on)
}
func (s *sleepFaultStore) DeleteSharedDevice(ctx context.Context, id int64) error {
	if err := s.hit("DeleteSharedDevice"); err != nil {
		return err
	}
	return s.Store.DeleteSharedDevice(ctx, id)
}
func (s *sleepFaultStore) AddAuditEventCapped(ctx context.Context, e *models.AuditEvent, cp store.AuditCap) (bool, error) {
	if err := s.hit("AddAuditEventCapped"); err != nil {
		return false, err
	}
	return s.Store.AddAuditEventCapped(ctx, e, cp)
}

type sleepFaultRegistry struct {
	*matstore.SQL
	fail map[string]error
}

func (r *sleepFaultRegistry) DeviceByMAC(ctx context.Context, mac string) (matstore.Device, error) {
	if err := r.fail["DeviceByMAC"]; err != nil {
		return matstore.Device{}, err
	}
	return r.SQL.DeviceByMAC(ctx, mac)
}
func (r *sleepFaultRegistry) AddDevice(ctx context.Context, d matstore.Device, at time.Time) error {
	if err := r.fail["AddDevice"]; err != nil {
		return err
	}
	return r.SQL.AddDevice(ctx, d, at)
}
func (r *sleepFaultRegistry) RotateSecrets(ctx context.Context, id int64, secret, accountSecret string, firmware, bootloader int, layout string, at time.Time) error {
	if err := r.fail["RotateSecrets"]; err != nil {
		return err
	}
	return r.SQL.RotateSecrets(ctx, id, secret, accountSecret, firmware, bootloader, layout, at)
}
func (r *sleepFaultRegistry) SetAccountSecret(ctx context.Context, id int64, secret string, at time.Time) error {
	if err := r.fail["SetAccountSecret"]; err != nil {
		return err
	}
	return r.SQL.SetAccountSecret(ctx, id, secret, at)
}
func (r *sleepFaultRegistry) Sleepers(ctx context.Context, id int64) ([]matstore.Sleeper, error) {
	if err := r.fail["Sleepers"]; err != nil {
		return nil, err
	}
	return r.SQL.Sleepers(ctx, id)
}

type sleepFaultState struct {
	matstore.State
	fail map[string]error
}

func (s *sleepFaultState) DeleteDeviceSessions(ctx context.Context, id int64) error {
	if err := s.fail["DeleteDeviceSessions"]; err != nil {
		return err
	}
	return s.State.DeleteDeviceSessions(ctx, id)
}

func TestSleepEnrolmentErrorsLeaveNoPartialDevice(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		run  func(t *testing.T, r *sleepEnrolRig)
	}{
		{"lookup", func(t *testing.T, r *sleepEnrolRig) {
			reg := &sleepFaultRegistry{SQL: r.m, fail: map[string]error{"DeviceByMAC": errors.New("x")}}
			r.b.yow.mats.Registry = reg
			if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), sleepEnrolRecord("24E42F5C0001", "0123456789abcdef"), "", ""); err == nil {
				t.Fatal("lookup error ignored")
			}
		}},
		{"attempt cap error", func(t *testing.T, r *sleepEnrolRig) {
			r.b.store = &sleepFaultStore{Store: r.st, fail: map[string]error{"AddAuditEventCapped": errors.New("x")}}
			if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), sleepEnrolRecord("24E42F5C0002", "0123456789abcdef"), "", ""); err == nil {
				t.Fatal("audit error ignored")
			}
		}},
		{"new cap error", func(t *testing.T, r *sleepEnrolRig) {
			// First let the attempt reservation through, then fail the new-mat reservation.
			step := 0
			r.b.store = &sleepFaultStore{Store: &failAfterAudit{Store: r.st, step: &step, n: 1}}
			if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), sleepEnrolRecord("24E42F5C0003", "0123456789abcdef"), "", ""); err == nil {
				t.Fatal("new-mat reservation error ignored")
			}
		}},
		{"create device", func(t *testing.T, r *sleepEnrolRig) {
			r.b.store = &sleepFaultStore{Store: r.st, fail: map[string]error{"CreateSharedDevice": errors.New("x")}}
			if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), sleepEnrolRecord("24E42F5C0004", "0123456789abcdef"), "", ""); err == nil {
				t.Fatal("create error ignored")
			}
		}},
		{"add device", func(t *testing.T, r *sleepEnrolRig) {
			r.b.yow.mats.Registry = &sleepFaultRegistry{SQL: r.m, fail: map[string]error{"AddDevice": errors.New("x")}}
			before := r.count(t, "shared_devices")
			if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), sleepEnrolRecord("24E42F5C0005", "0123456789abcdef"), "", ""); err == nil {
				t.Fatal("add error ignored")
			}
			if r.count(t, "shared_devices") != before {
				t.Fatal("an orphan shared device was left")
			}
		}},
		{"resume device", func(t *testing.T, r *sleepEnrolRig) {
			rec := sleepEnrolRecord("24E42F5C0006", "0123456789abcdef")
			if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err != nil {
				t.Fatal(err)
			}
			r.b.store = &sleepFaultStore{Store: r.st, fail: map[string]error{"UpdateSharedDevice": errors.New("x")}}
			if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "x", ""); err == nil {
				t.Fatal("update error ignored")
			}
		}},
		{"resume rotate", func(t *testing.T, r *sleepEnrolRig) {
			rec := sleepEnrolRecord("24E42F5C0007", "0123456789abcdef")
			if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err != nil {
				t.Fatal(err)
			}
			r.b.yow.mats.Registry = &sleepFaultRegistry{SQL: r.m, fail: map[string]error{"RotateSecrets": errors.New("x")}}
			if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err == nil {
				t.Fatal("rotate error ignored")
			}
		}},
		{"resume sessions", func(t *testing.T, r *sleepEnrolRig) {
			rec := sleepEnrolRecord("24E42F5C0008", "0123456789abcdef")
			if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err != nil {
				t.Fatal(err)
			}
			r.b.yow.mats.State = &sleepFaultState{State: r.m, fail: map[string]error{"DeleteDeviceSessions": errors.New("x")}}
			if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err == nil {
				t.Fatal("session delete error ignored")
			}
		}},
		{"resume sleepers", func(t *testing.T, r *sleepEnrolRig) {
			rec := sleepEnrolRecord("24E42F5C0009", "0123456789abcdef")
			if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err != nil {
				t.Fatal(err)
			}
			r.b.yow.mats.Registry = &sleepFaultRegistry{SQL: r.m, fail: map[string]error{"Sleepers": errors.New("x")}}
			if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err == nil {
				t.Fatal("sleepers error ignored")
			}
		}},
		{"account binding", func(t *testing.T, r *sleepEnrolRig) {
			rec := sleepEnrolRecord("24E42F5C000A", "0123456789abcdef")
			if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err != nil {
				t.Fatal(err)
			}
			r.b.yow.mats.Registry = &sleepFaultRegistry{SQL: r.m, fail: map[string]error{"DeviceByMAC": errors.New("x")}}
			if _, err := r.b.yowSleepAccount(ctx, r.actor(r.owner, r.home.ID), rec.MAC); err == nil {
				t.Fatal("account lookup error ignored")
			}
		}},
		{"account shared device", func(t *testing.T, r *sleepEnrolRig) {
			rec := sleepEnrolRecord("24E42F5C000B", "0123456789abcdef")
			if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err != nil {
				t.Fatal(err)
			}
			r.b.store = &sleepFaultStore{Store: r.st, fail: map[string]error{"GetSharedDevice": errors.New("x")}}
			if _, err := r.b.yowSleepAccount(ctx, r.actor(r.owner, r.home.ID), rec.MAC); err == nil {
				t.Fatal("shared device error ignored")
			}
		}},
		{"account secret seal", func(t *testing.T, r *sleepEnrolRig) {
			rec := sleepEnrolRecord("24E42F5C000C", "0123456789abcdef")
			if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err != nil {
				t.Fatal(err)
			}
			// Clear the account secret through the store, then make sealing it fail.
			if err := r.st.ExecForTests(ctx, "UPDATE wsm02_devices SET account_secret = '' WHERE mac = ?", rec.MAC); err != nil {
				t.Fatal(err)
			}
			r.b.yow.mats.Registry = &sleepFaultRegistry{SQL: r.m, fail: map[string]error{"SetAccountSecret": errors.New("x")}}
			if _, err := r.b.yowSleepAccount(ctx, r.actor(r.owner, r.home.ID), rec.MAC); err == nil {
				t.Fatal("account seal error ignored")
			}
			r.b.yow.mats.Registry = &sleepFaultRegistry{SQL: r.m, fail: map[string]error{"Sleepers": errors.New("x")}}
			if _, err := r.b.yowSleepAccount(ctx, r.actor(r.owner, r.home.ID), rec.MAC); err == nil {
				t.Fatal("account sleeper error ignored")
			}
		}},
		{"complete binding error", func(t *testing.T, r *sleepEnrolRig) {
			rec := sleepEnrolRecord("24E42F5C000D", "0123456789abcdef")
			if _, err := r.b.yowSleepEnrol(ctx, r.actor(r.owner, r.home.ID), rec, "", ""); err != nil {
				t.Fatal(err)
			}
			r.b.yow.mats.Registry = &sleepFaultRegistry{SQL: r.m, fail: map[string]error{"DeviceByMAC": errors.New("x")}}
			if err := r.b.yowSleepComplete(ctx, r.actor(r.owner, r.home.ID), rec.MAC); err == nil {
				t.Fatal("complete error ignored")
			}
		}},
		{"actor lookup", func(t *testing.T, r *sleepEnrolRig) {
			r.b.store = &sleepFaultStore{Store: r.st, fail: map[string]error{"GetUser": errors.New("x")}}
			if _, err := r.b.yowSleepAccount(ctx, r.actor(r.owner, r.home.ID), "24E42F5C000E"); err == nil {
				t.Fatal("user error ignored")
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newSleepEnrolRig(t)
			tc.run(t, r)
		})
	}
}

// sleepAuditFailAfter fails AddAuditEventCapped only after n successful calls through the wrapper.
func sleepAuditFailAfter(base *sleepFaultStore, step *int, n int) *sleepFaultStore {
	return &sleepFaultStore{Store: &failAfterAudit{Store: base.Store, step: step, n: n}}
}

type failAfterAudit struct {
	store.Store
	step *int
	n    int
}

func (f *failAfterAudit) AddAuditEventCapped(ctx context.Context, e *models.AuditEvent, cp store.AuditCap) (bool, error) {
	if *f.step >= f.n {
		return false, errors.New("x")
	}
	*f.step = *f.step + 1
	return f.Store.AddAuditEventCapped(ctx, e, cp)
}

func TestSleepEnrollmentEventsAndBrowserPolicyKeepSecretsOut(t *testing.T) {
	rec := sleepEnrolRecord("24E42F5A0008", "0123456789abcdef")
	inner, _ := json.Marshal(map[string]any{"device": rec, "timeZone": "UTC"})
	event := func(name string, result any) []byte {
		raw, _ := json.Marshal(map[string]any{"protocol": bridgeproto.Protocol, "version": bridgeproto.Version, "kind": bridgeproto.KindResult,
			"id": "a", "operationId": "o", "name": name, "result": result})
		return raw
	}
	e, err := bridgeproto.ParseEvent(event("sleep.enroll", json.RawMessage(inner)))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := e.Browser()
	if strings.Contains(string(b.Result), rec.SessionSecret) || !strings.Contains(string(b.Result), rec.MAC) {
		t.Fatalf("browser got the secret or no record: %s", b.Result)
	}
	nested, _ := json.Marshal(map[string]any{"kind": bridgeproto.KindResult, "name": "sleep.enroll", "operationId": "o", "result": json.RawMessage(inner)})
	e, err = bridgeproto.ParseEvent(event("operation.get", json.RawMessage(nested)))
	if err != nil {
		t.Fatal(err)
	}
	b, _ = e.Browser()
	if strings.Contains(string(b.Result), rec.SessionSecret) || !strings.Contains(string(b.Result), rec.MAC) {
		t.Fatalf("operation.get leaked the secret: %s", b.Result)
	}
	if _, err := bridgeproto.ParseBrowserCommand([]byte(`{"id":"a","operationId":"o","name":"sleep.set_account","parameters":{"userId":1,"secret":"0123456789abcdef0123456789abcdef"}}`)); !errors.Is(err, bridgeproto.ErrInvalid) {
		t.Fatalf("a browser could send the account secret: %v", err)
	}
}

// ---- key rotation and durable resume ----

func sleepCipher(t *testing.T, cur byte, prev ...byte) *sqlstore.Cipher {
	t.Helper()
	key := func(b byte) []byte {
		out := make([]byte, sqlstore.KeySize)
		for i := range out {
			out[i] = b
		}
		return out
	}
	var p [][]byte
	for _, b := range prev {
		p = append(p, key(b))
	}
	c, err := sqlstore.NewCipher(key(cur), p...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSleepEnrolmentSecretsSurviveRekeyAndResume(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "wsm02.db")
	open := func(t *testing.T, cur byte, prev ...byte) (*sqlstore.Store, *Backend, *matstore.SQL, models.User, models.Household) {
		t.Helper()
		st, err := sqlstore.Open(ctx, sqlstore.DriverSQLite, "file:"+path, append(append(yowstore.Options(), matstore.Options()...), sqlstore.WithCipher(sleepCipher(t, cur, prev...)))...)
		if err != nil {
			t.Fatal(err)
		}
		m := matstore.NewSQL(st.DB(), st.Sealer())
		reg := yowstore.NewSQL(st.DB(), st.Sealer())
		var owner models.User
		var home models.Household
		users, err := st.ListUsers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		houses, err := st.ListHouseholds(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(users) == 0 {
			for _, kv := range [][2]string{{"yow_enabled", valueEnabled}, {"wsm02_enabled", valueEnabled}, {"wsm02_host", "mat.example"}} {
				if err := st.PutSetting(ctx, kv[0], kv[1]); err != nil {
					t.Fatal(err)
				}
			}
			if owner, err = st.CreateUser(ctx, "owner"); err != nil {
				t.Fatal(err)
			}
			if home, err = st.CreateHousehold(ctx, models.Household{Name: "Home", CreatedBy: owner.ID}, owner.ID); err != nil {
				t.Fatal(err)
			}
		} else {
			owner, home = users[0], houses[0]
		}
		b, err := NewBackend(st, testBody(st), WithYOW(reg, reg), WithWSM02(m, m))
		if err != nil {
			t.Fatal(err)
		}
		b.DisableInternalBudget()
		return st, b, m, owner, home
	}
	st, b, _, owner, home := open(t, 1)
	rec := sleepEnrolRecord("24E42F5A0009", "0123456789abcdef")
	got, err := b.yowSleepEnrol(ctx, bridgebackend.Actor{UserID: owner.ID, Household: home.ID, IP: "203.0.113.9"}, rec, "Bed", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	b.Close()
	st.Close()
	// Reopen with the new key as current and move every sealed column to it.
	st2, b2, m2, _, _ := open(t, 2, 1)
	if stats, err := st2.Rekey(ctx, false); err != nil || stats.Domains < 2 {
		t.Fatalf("rekey: %+v %v", stats, err)
	}
	b2.Close()
	st2.Close()
	// Only the new key: both secrets open, the mat is still pending, and the setup can resume
	// through complete and account provisioning.
	st3, b3, m3, owner3, home3 := open(t, 2)
	t.Cleanup(func() { b3.Close(); st3.Close() })
	if _, err := m3.DeviceByID(ctx, got.DeviceID); err != nil {
		t.Fatal(err)
	}
	if err := b3.yowSleepComplete(ctx, bridgebackend.Actor{UserID: owner3.ID, Household: home3.ID}, rec.MAC); err != nil {
		t.Fatal(err)
	}
	if acct, err := b3.yowSleepAccount(ctx, bridgebackend.Actor{UserID: owner3.ID, Household: home3.ID}, rec.MAC); err != nil || acct != got.Account {
		t.Fatalf("resume after rekey: %+v %v", acct, err)
	}
	_ = m2
}
