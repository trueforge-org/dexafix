package mainbackend

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scale "github.com/trueforge-org/dexafix/pkg/withings/backend"
	scalegateway "github.com/trueforge-org/dexafix/pkg/withings/gateway"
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
