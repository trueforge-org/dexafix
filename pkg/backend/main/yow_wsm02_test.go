package mainbackend

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scale "github.com/trueforge-org/dexafix/pkg/withings/backend"
	scalegateway "github.com/trueforge-org/dexafix/pkg/withings/gateway"
	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matbackend "github.com/trueforge-org/dexafix/pkg/withings/wsm02/backend"
	matgateway "github.com/trueforge-org/dexafix/pkg/withings/wsm02/gateway"
	p "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	matsim "github.com/trueforge-org/dexafix/pkg/withings/wsm02/sim"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

const matSecret = "0123456789abcdef0123456789abcdef"
const matDoor = "mat-door-0123456789abcdef01234567"
const matMAC = "001122AABBCC"

func testMat(t *testing.T) (*Backend, *matapi.Client, models.User, int64) {
	t.Helper()
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	st, err := sqlstore.Open(ctx, sqlstore.DriverSQLite, "file:"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)", append(yowstore.Options(), matstore.Options()...)...)
	must(err)
	t.Cleanup(func() { st.Close() })
	reg := yowstore.NewSQL(st.DB(), st.Sealer())
	m := matstore.NewSQL(st.DB(), st.Sealer())
	must(st.PutSetting(ctx, "wsm02_enabled", valueEnabled))
	must(st.PutSetting(ctx, "wsm02_host", matsim.DefaultHost))
	b, err := NewBackend(st, testBody(st), WithYOW(reg, reg), WithWSM02(m, m))
	must(err)
	t.Cleanup(b.Close)
	b.SetYowSecrets(matDoor)
	b.SetServiceSecrets("service-secret-0123456789abcdef")
	must(b.SetWorkerSecrets(WorkerSecrets{Providers: []string{scaleapi.ProviderCapture}, Secrets: []string{"worker-secret-0123456789abcdef"}}))
	b.DisableInternalBudget()
	dev, err := st.CreateSharedDevice(ctx, models.SharedDevice{Kind: matbackend.DeviceKind, Label: "Bed", Enabled: true})
	must(err)
	u, err := st.CreateUser(ctx, "sleeper")
	must(err)
	houseMember(t, st, dev.ID, u.ID, models.HouseholdMemberActive)
	at := time.Now().Add(-24 * time.Hour)
	must(m.AddDevice(ctx, matstore.Device{DeviceID: dev.ID, MAC: matMAC, Secret: matSecret}, at))
	must(m.SetSleeper(ctx, dev.ID, u.ID, at))
	srv := httptest.NewServer(b.InternalHandler())
	t.Cleanup(srv.Close)
	for _, key := range []string{"service-secret-0123456789abcdef", "worker-secret-0123456789abcdef"} {
		req, err := http.NewRequestWithContext(ctx, "POST", srv.URL+matapi.PathRequest, nil)
		must(err)
		req.Header.Set(yowapi.HeaderYow, key)
		resp, err := srv.Client().Do(req)
		must(err)
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Fatalf("wrong door: %d", resp.StatusCode)
		}
	}
	c, err := matapi.New(srv.URL, nil, matDoor)
	must(err)
	return b, c, u, dev.ID
}

func TestWSM02HostsCannotCross(t *testing.T) {
	b, c, _, _ := testMat(t)
	ctx := t.Context()
	if _, err := c.Call(ctx, "test", matapi.Request{Route: p.PathOnce, Kind: p.KindOnce, Host: "scale.test", ClientAddr: "192.0.2.1"}); err == nil {
		t.Fatal("wrong host reached mat")
	}
	if got := b.yowHandle(ctx, scaleapi.ScaleCallRequest{Path: p.PathOnce, Form: []byte("action=get"), Host: "WSM02.TEST:443", ClientAddr: "192.0.2.1"}); got.Status != 404 {
		t.Fatalf("mat host reached scale: %d", got.Status)
	}
}

func TestWSM02SimulatedNight(t *testing.T) {
	b, c, u, id := testMat(t)
	ctx := t.Context()
	// Supply only the site config here; all mat requests go over TCP through the real YOW guard.
	config := scaleapi.InProcess(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		internalJSON(w, 200, scaleapi.GatewayConfig{WSM02: matapi.Config{Enabled: true, Host: matsim.DefaultHost}})
	}), matDoor)
	gw, err := scalegateway.Start(ctx, config, scalegateway.StartOptions{Listen: "127.0.0.1:0", Version: "test", Sites: []scalegateway.Site{matgateway.Mount(c)}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gw.Close)
	deadline := time.Now().Add(5 * time.Second)
	for gw.G.Ready(ctx) != nil {
		if time.Now().After(deadline) {
			t.Fatal("gateway not ready")
		}
		time.Sleep(5 * time.Millisecond)
	}
	mat, err := matsim.New("00:11:22:aa:bb:cc", matSecret)
	if err != nil {
		t.Fatal(err)
	}
	client, err := mat.NewClient(gw.Addrs()[0].String(), matsim.ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	start := time.Now().Truncate(time.Minute).Add(-2 * time.Hour)
	at := start.Unix()
	csv := matsim.Step{Kind: matsim.StepCSV, Chunked: true, CSV: []matsim.DetailRow{{UserID: 1, StartTime: at, Stage: 2, HRTenths: 612}, {UserID: 999, StartTime: at + 60, Stage: 1}}}
	a := matsim.ActivityStep{Model: 63, StartDate: at, EndDate: at + 60, Data: &matsim.ActivityData{WakeupCount: 2}}
	update := a
	update.Update = true
	update.EndDate += 60
	result, err := mat.Run(ctx, client, matsim.Scenario{Name: "night", Steps: []matsim.Step{
		{Kind: matsim.StepProbe}, {Kind: matsim.StepLogin, WrongSecret: true}, {Kind: matsim.StepLogin},
		{Kind: matsim.StepLive, Live: []matsim.LiveSample{{Time: at, Stage: 1, HR: 60}}}, csv, csv,
		{Kind: matsim.StepSummary, Summary: &matsim.SummaryData{StartDate: at, EndDate: at + 60}},
		{Kind: matsim.StepActivity, Activity: &a}, {Kind: matsim.StepActivity, Activity: &update},
		{Kind: matsim.StepEvent, Event: &matsim.EventStep{Type: 76, Epoch: at}}, {Kind: matsim.StepDelete},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := result.Err(); err != nil {
		t.Fatal(err)
	}
	end := start.Add(time.Hour)
	minutes, err := b.body.c.ListSleepMinutes(ctx, b.body.subject(u), start, end)
	if err != nil || len(minutes) != 1 || !minutes[0].Detail || *minutes[0].HRTenths != 612 {
		t.Fatalf("detail did not replace live: %d, %v", len(minutes), err)
	}
	records, err := b.body.c.ListSleepRecords(ctx, b.body.subject(u), start, end)
	if err != nil || len(records) != 2 {
		t.Fatalf("records: %d, %v", len(records), err)
	}
	spans, err := b.body.c.UnassignedSleep(ctx, scale.DeviceRef(id), start, end)
	if err != nil || len(spans) != 1 || spans[0].Count != 1 {
		t.Fatalf("unassigned: %d, %v", len(spans), err)
	}
	d, err := b.yow.mats.DeviceByID(ctx, id)
	if err != nil || d.State != matstore.StateActive || d.LastUploadAt.IsZero() {
		t.Fatal("mat did not activate and upload")
	}
}

func TestWSM02ReplayLockoutAndRevocation(t *testing.T) {
	b, c, u, id := testMat(t)
	ctx := t.Context()
	call := func(in matapi.Request) string {
		t.Helper()
		in.ClientAddr = "192.0.2.1"
		in.Host = matsim.DefaultHost
		out, err := c.Call(ctx, "test", in)
		if err != nil || out.Status != 200 {
			t.Fatalf("call: %d, %v", out.Status, err)
		}
		var r struct {
			Status int
			Body   struct{ Once, SessionID string }
		}
		if json.Unmarshal(out.Body, &r) != nil {
			t.Fatal("invalid reply")
		}
		if r.Status == 2555 {
			return "refused"
		}
		if r.Status != 0 {
			t.Fatal(r.Status)
		}
		return r.Body.Once + r.Body.SessionID
	}
	once := func() string { return call(matapi.Request{Route: p.PathOnce, Kind: p.KindOnce}) }
	login := matapi.Request{Route: p.PathSession, Kind: p.KindSessionNew, Login: &matapi.Login{Auth: matMAC, MAC: matMAC, Hash: p.LoginHash(matMAC, matSecret, once())}}
	sid := call(login)
	if sid == "refused" || sid == "" || call(login) != "refused" {
		t.Fatal("login or replay")
	}
	device := matapi.Request{Route: p.PathDevice, Kind: p.KindDevice, SessionID: sid}
	if call(device) != "" {
		t.Fatal("session refused")
	}
	if err := b.devices.RemoveMember(ctx, id, u.ID); err != nil {
		t.Fatal(err)
	}
	if call(device) != "refused" {
		t.Fatal("removed member did not invalidate session")
	}
	for i := 0; i < scale.PairMax; i++ {
		if call(login) != "refused" {
			t.Fatal("replay accepted")
		}
	}
	login.Login.Hash = p.LoginHash(matMAC, matSecret, once())
	if call(login) != "refused" {
		t.Fatal("lockout bypassed")
	}
	b.purgeWSM02(ctx, time.Now().Add(time.Hour))
	b.yowRemoveUser(ctx, u.ID)
	if rows, err := b.yow.mats.Sleepers(ctx, id); err != nil || len(rows) != 0 {
		t.Fatal("deleted user still mapped")
	}
}

func TestWSM02SessionRequiresActiveMatAndIssuingAddress(t *testing.T) {
	b, c, _, id := testMat(t)
	ctx := t.Context()
	m := b.yow.mats
	now := time.Now().UTC()
	const addr = "192.0.2.1"
	const sid = "test-session"
	req := matapi.Request{Kind: p.KindAssociation, Route: p.PathAssociation, ClientAddr: addr, Host: matsim.DefaultHost, SessionID: sid}
	check := func(want []byte) {
		t.Helper()
		out, err := c.Call(ctx, "test", req)
		if err != nil || out.Status != 200 || string(out.Body) != string(want) {
			t.Fatalf("unexpected session result: HTTP %d, %v", out.Status, err)
		}
	}
	issue := func(at time.Time) {
		t.Helper()
		if err := m.CreateSession(ctx, matstore.Session{TokenHash: hashToken(sid), DeviceID: id, AddrKey: addr, ExpiresAt: at.Add(time.Hour)}, at); err != nil {
			t.Fatal(err)
		}
	}
	issue(now.Add(-2 * time.Hour))
	check(p.LoginAgainReply())
	issue(now)
	check(p.LoginAgainReply()) // pending
	if err := m.UpdateAfterLogin(ctx, id, 129, true, now); err != nil {
		t.Fatal(err)
	}
	req.ClientAddr = "192.0.2.2"
	check(p.LoginAgainReply())
	req.ClientAddr = addr
	check(p.AssociationReply())
	req.MAC = "112233445566"
	check(p.LoginAgainReply())
	req.MAC = ""
	if err := b.store.UpdateSharedDevice(ctx, id, "Bed", "UTC", false); err != nil {
		t.Fatal(err)
	}
	check(p.LoginAgainReply())
	if err := b.store.UpdateSharedDevice(ctx, id, "Bed", "UTC", true); err != nil {
		t.Fatal(err)
	}
	check(p.LoginAgainReply())
	issue(now)
	req.Kind, req.Route = p.KindSessionDelete, p.PathSession
	check(p.OKReply())
	check(p.LoginAgainReply())
}

func issueMatSession(t *testing.T, b *Backend, id int64, sid string) time.Time {
	t.Helper()
	now := time.Now().UTC()
	if err := b.yow.mats.CreateSession(t.Context(), matstore.Session{
		TokenHash: hashToken(sid), DeviceID: id, AddrKey: "192.0.2.1", ExpiresAt: now.Add(time.Hour),
	}, now); err != nil {
		t.Fatal(err)
	}
	return now
}

func TestWSM02RemovingAHouseholdMemberClosesTheSleeperAndEndsItsSessions(t *testing.T) {
	b, _, u, id := testMat(t)
	ctx := t.Context()
	now := issueMatSession(t, b, id, "member-session")
	if err := b.devices.RemoveMember(ctx, id, u.ID); err != nil {
		t.Fatal(err)
	}
	rows, err := b.yow.mats.Sleepers(ctx, id)
	if err != nil || len(rows) != 1 || rows[0].ValidUntil.IsZero() {
		t.Fatalf("sleeper after leaving: %+v %v", rows, err)
	}
	if _, err := b.yow.mats.Session(ctx, hashToken("member-session"), now); !errors.Is(err, matstore.ErrNotFound) {
		t.Fatalf("session after leaving: %v", err)
	}
}

func TestWSM02DeletingAnAccountRemovesTheirSleepersAndMatSessions(t *testing.T) {
	r := newAdminRig(t)
	ctx := t.Context()
	now := time.Now().UTC()
	dev, err := r.st.CreateSharedDevice(ctx, models.SharedDevice{Kind: matbackend.DeviceKind, Label: "Bed", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	h, err := r.st.CreateHousehold(ctx, models.Household{Name: "Home", CreatedBy: r.admin.ID}, r.admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.st.BindSharedDevice(ctx, dev.ID, h.ID); err != nil {
		t.Fatal(err)
	}
	u := r.user("sleeper", false)
	if err := r.st.InviteHouseholdMember(ctx, r.admin.ID, models.HouseholdMember{HouseholdID: h.ID, UserID: u.ID, State: models.HouseholdMemberActive}); err != nil {
		t.Fatal(err)
	}
	at := now.Add(-time.Hour)
	if err := r.mats.AddDevice(ctx, matstore.Device{DeviceID: dev.ID, MAC: matMAC, Secret: matSecret}, at); err != nil {
		t.Fatal(err)
	}
	if err := r.mats.SetSleeper(ctx, dev.ID, u.ID, at); err != nil {
		t.Fatal(err)
	}
	if err := r.mats.CreateSession(ctx, matstore.Session{
		TokenHash: hashToken("account-session"), DeviceID: dev.ID, AddrKey: "192.0.2.1", ExpiresAt: now.Add(time.Hour),
	}, now); err != nil {
		t.Fatal(err)
	}
	if res, err := r.api.AdminDeleteUser(r.ctx(), u.ID); err != nil {
		t.Fatalf("deleting the account: %+v %v", res, err)
	}
	if rows, err := r.mats.Sleepers(ctx, dev.ID); err != nil || len(rows) != 0 {
		t.Fatalf("sleeper rows after deletion: %+v %v", rows, err)
	}
	if _, err := r.mats.Session(ctx, hashToken("account-session"), now); !errors.Is(err, matstore.ErrNotFound) {
		t.Fatalf("session after deletion: %v", err)
	}
}

func TestWSM02MaintenancePurgesExpiredCodesAndSessions(t *testing.T) {
	b, _, _, id := testMat(t)
	ctx := t.Context()
	now := time.Now().UTC()
	m := b.yow.mats
	cIssued := now.Add(-2 * matstore.CodeTTL)
	if err := m.IssueCode(ctx, "192.0.2.9", "old-code", cIssued); err != nil {
		t.Fatal(err)
	}
	sIssued := now.Add(-3 * time.Hour)
	if err := m.CreateSession(ctx, matstore.Session{
		TokenHash: hashToken("old-session"), DeviceID: id, AddrKey: "192.0.2.9", ExpiresAt: now.Add(-time.Hour),
	}, sIssued); err != nil {
		t.Fatal(err)
	}
	if codes, err := m.LiveCodes(ctx, cIssued.Add(time.Second)); err != nil || len(codes) != 1 {
		t.Fatalf("before purge, codes: %+v %v", codes, err)
	}
	if _, err := m.Session(ctx, hashToken("old-session"), sIssued.Add(time.Minute)); err != nil {
		t.Fatalf("before purge, session: %v", err)
	}
	b.purgeYow(ctx, now)
	if codes, err := m.LiveCodes(ctx, cIssued.Add(time.Second)); err != nil || len(codes) != 0 {
		t.Fatalf("after purge, codes: %+v %v", codes, err)
	}
	if err := m.ConsumeCode(ctx, "old-code", cIssued.Add(time.Second)); !errors.Is(err, matstore.ErrNotFound) {
		t.Fatalf("after purge, code consume: %v", err)
	}
	if _, err := m.Session(ctx, hashToken("old-session"), sIssued.Add(time.Minute)); !errors.Is(err, matstore.ErrNotFound) {
		t.Fatalf("after purge, session: %v", err)
	}
}

func TestWSM02DisablingAMatEndsItsSessions(t *testing.T) {
	b, _, _, id := testMat(t)
	ctx := t.Context()
	now := issueMatSession(t, b, id, "disabled-session")
	req := httptest.NewRequest("POST", "/", nil)
	refused, err := b.yowSaveScale(req, id, apiclient.YOWScaleForm{Label: "Bed", TimeZone: "UTC", Enabled: false})
	if err != nil || refused != "" {
		t.Fatalf("disable: %q %v", refused, err)
	}
	if _, err := b.yow.mats.Session(ctx, hashToken("disabled-session"), now); !errors.Is(err, matstore.ErrNotFound) {
		t.Fatalf("session after disabling: %v", err)
	}
}

func TestWSM02DeletingAMatEndsItsSessionsAndCascadesItsRows(t *testing.T) {
	b, _, _, id := testMat(t)
	ctx := t.Context()
	now := issueMatSession(t, b, id, "deleted-session")
	dev, err := b.removeScale(ctx, id)
	if err != nil || dev.ID != id {
		t.Fatalf("remove: %+v %v", dev, err)
	}
	if _, err := b.yow.mats.Session(ctx, hashToken("deleted-session"), now); !errors.Is(err, matstore.ErrNotFound) {
		t.Fatalf("session after deleting: %v", err)
	}
	if _, err := b.yow.mats.DeviceByID(ctx, id); !errors.Is(err, matstore.ErrNotFound) {
		t.Fatalf("mat row after deleting: %v", err)
	}
	if _, err := b.store.GetSharedDevice(ctx, id); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("shared device after deleting: %v", err)
	}
}

func TestWSM02StoreIsWiredInTheSharedTestRigs(t *testing.T) {
	for name, makeRig := range map[string]func(*testing.T) *Backend{
		"yow_rig":   func(t *testing.T) *Backend { return newYowRig(t, scalesim.WBS13).b },
		"yow_env":   func(t *testing.T) *Backend { return newYowEnv(t).b },
		"admin_rig": func(t *testing.T) *Backend { return newAdminRig(t).b },
		"bridge":    func(t *testing.T) *Backend { return newBridgeRig(t).b },
	} {
		t.Run(name, func(t *testing.T) {
			b := makeRig(t)
			if b.yow == nil || b.yow.mats == nil {
				t.Fatal("Sleep mat feature is not wired")
			}
			if _, err := b.yow.mats.ListDevices(t.Context()); err != nil {
				t.Fatalf("Sleep mat tables are not registered: %v", err)
			}
		})
	}
}

func matDeviceOn(r *adminRig, t *testing.T) models.SharedDevice {
	t.Helper()
	ctx := t.Context()
	dev, err := r.st.CreateSharedDevice(ctx, models.SharedDevice{Kind: matbackend.DeviceKind, Label: "Bed", Enabled: true})
	if err == nil {
		err = r.mats.AddDevice(ctx, matstore.Device{DeviceID: dev.ID, MAC: matMAC, Secret: matSecret}, time.Now().UTC())
	}
	if err != nil {
		t.Fatal(err)
	}
	return dev
}

func TestWSM02BootErrorsAreReportedWhenMatFeatureOrTablesAreMissing(t *testing.T) {
	t.Run("checking the mat fails", func(t *testing.T) {
		r := newAdminRig(t)
		dev := matDeviceOn(r, t)
		r.faults.set("GetSharedDevice", 1)
		refused, err := r.b.yowSaveScale(httptest.NewRequest("POST", "/", nil), dev.ID, apiclient.YOWScaleForm{Label: "Bed", TimeZone: "UTC"})
		if err == nil || refused != "" {
			t.Fatalf("disable with a failing device lookup: %q %v", refused, err)
		}
	})
	t.Run("ending sessions fails while disabling", func(t *testing.T) {
		r := newAdminRig(t)
		dev := matDeviceOn(r, t)
		breakTable(t, r.st, "wsm02_sessions")
		if _, err := r.b.yowSaveScale(httptest.NewRequest("POST", "/", nil), dev.ID, apiclient.YOWScaleForm{Label: "Bed", TimeZone: "UTC"}); err == nil {
			t.Fatal("disable with no sessions table succeeded")
		}
	})
	t.Run("ending sessions fails while removing", func(t *testing.T) {
		r := newAdminRig(t)
		dev := matDeviceOn(r, t)
		breakTable(t, r.st, "wsm02_sessions")
		if _, err := r.b.removeScale(t.Context(), dev.ID); err == nil {
			t.Fatal("remove with no sessions table succeeded")
		}
	})
	t.Run("without the mat feature", func(t *testing.T) {
		b, _, _, id := testMat(t)
		b.yow.mats = nil
		if mat, err := b.isWSM02(t.Context(), id); err != nil || mat {
			t.Fatalf("without mats: %v %v", mat, err)
		}
		if _, err := b.removeScale(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	})
}
