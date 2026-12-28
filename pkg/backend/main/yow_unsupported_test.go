package mainbackend

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scalegateway "github.com/trueforge-org/dexafix/pkg/withings/gateway"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

func setUnsupportedSettings(t *testing.T, b *Backend, on, unverified bool) {
	t.Helper()
	onOff := func(v bool) string {
		if v {
			return valueEnabled
		}
		return valueDisabled
	}
	for name, v := range map[string]bool{settingYowUnsupportedCalls: on, settingYowUnsupportedUnverified: unverified} {
		if err := b.store.PutSetting(context.Background(), name, onOff(v)); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.ReloadSettings(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func detailFor(t *testing.T, body string) []byte {
	t.Helper()
	obs, _, ok := scaleproto.Observe("POST", "/v2/ghost", "", []byte(body), "application/x-www-form-urlencoded", 404, false)
	if !ok {
		t.Fatal("request was not observed")
	}
	detail, err := scaleproto.EncodeUnsupportedRequest(obs)
	if err != nil {
		t.Fatal(err)
	}
	return detail
}

func ingestReport(t *testing.T, b *Backend, rep scaleapi.UnsupportedCallsReport) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, scaleapi.PathUnsupported, bytes.NewReader(raw))
	b.yowUnsupportedIngest(rec, req)
	return rec
}

func TestUnsupportedCallsAreVerifiedAndStoredOnlyWhenEnabled(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	const sessionID = "0123456789abcdef01234567"
	now := time.Now()
	if err := r.reg.CreateSession(context.Background(), yowstore.Session{TokenHash: hashToken(sessionID), DeviceID: r.dev.ID, ExpiresAt: now.Add(time.Hour)}, now); err != nil {
		t.Fatal(err)
	}
	detail := detailFor(t, "action=zap&appname=WBS99&currentfw=77&sessionid="+sessionID)
	verified := scaleapi.UnsupportedCallsReport{Calls: []scaleapi.UnsupportedCall{{Detail: detail, SessionID: sessionID, ClientAddr: "127.0.0.1"}}}

	// Feature off: accepted but not stored.
	if rec := ingestReport(t, r.b, verified); rec.Code != 200 {
		t.Fatalf("off: %d %s", rec.Code, rec.Body)
	}
	if rows, err := r.reg.ListUnsupportedCalls(context.Background()); err != nil || len(rows) != 0 {
		t.Fatalf("rows while off: %v %v", rows, err)
	}
	setUnsupportedSettings(t, r.b, true, false)
	if rec := ingestReport(t, r.b, verified); rec.Code != 200 {
		t.Fatalf("on: %d %s", rec.Code, rec.Body)
	}
	rows, err := r.reg.ListUnsupportedCalls(context.Background())
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows: %v %v", rows, err)
	}
	row := rows[0]
	if !row.Verified || row.Model != "WBS13" || row.Firmware != 103 || row.Path != "/v2/ghost" || row.Action != "zap" || row.Status != 404 || row.Count != 1 {
		t.Fatalf("row %+v", row)
	}
	if row.ClaimedModel != "WBS99" || row.ClaimedFirmware != 77 || strings.Contains(row.Detail, sessionID) {
		t.Fatalf("claims/detail %+v %s", row, row.Detail)
	}

	// A bogus session is ignored while unverified calls are off, then accepted when switched on.
	bogus := scaleapi.UnsupportedCallsReport{Calls: []scaleapi.UnsupportedCall{{Detail: detail, SessionID: "not-a-session", ClientAddr: "127.0.0.1"}}}
	_ = ingestReport(t, r.b, bogus)
	if rows, _ := r.reg.ListUnsupportedCalls(context.Background()); len(rows) != 1 {
		t.Fatalf("bogus stored while unverified off: %d", len(rows))
	}
	setUnsupportedSettings(t, r.b, true, true)
	_ = ingestReport(t, r.b, bogus)
	if rows, _ := r.reg.ListUnsupportedCalls(context.Background()); len(rows) != 2 {
		t.Fatalf("bogus not stored with unverified on: %d", len(rows))
	}

	// Bad input and bad detail are bounded/ignored; disabled YOW is a no-op.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, scaleapi.PathUnsupported, strings.NewReader("{"))
	r.b.yowUnsupportedIngest(rec, req)
	if rec.Code != 400 {
		t.Fatalf("bad json: %d", rec.Code)
	}
	tooMany := make([]scaleapi.UnsupportedCall, maxUnsupportedReport+1)
	raw, _ := json.Marshal(scaleapi.UnsupportedCallsReport{Calls: tooMany})
	rec = httptest.NewRecorder()
	r.b.yowUnsupportedIngest(rec, httptest.NewRequest(http.MethodPost, scaleapi.PathUnsupported, bytes.NewReader(raw)))
	if rec.Code != 400 {
		t.Fatalf("too many: %d", rec.Code)
	}
	_ = ingestReport(t, r.b, scaleapi.UnsupportedCallsReport{Calls: []scaleapi.UnsupportedCall{{Detail: []byte("not json")}}})
	r.enable(false)
	_ = ingestReport(t, r.b, verified)
	if rows, _ := r.reg.ListUnsupportedCalls(context.Background()); len(rows) != 2 {
		t.Fatalf("disabled yow changed rows: %d", len(rows))
	}
}

func TestUnsupportedIngestRouteUsesTheYowSecret(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	setUnsupportedSettings(t, r.b, true, true)
	raw, _ := json.Marshal(scaleapi.UnsupportedCallsReport{Calls: []scaleapi.UnsupportedCall{{Detail: detailFor(t, "action=zap")}}})
	for _, tc := range []struct {
		secret string
		code   int
	}{{"", 401}, {"wrong", 401}, {r.secret, 200}} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, scaleapi.PathUnsupported, bytes.NewReader(raw))
		if tc.secret != "" {
			req.Header.Set(yowapi.HeaderYow, tc.secret)
		}
		r.b.InternalHandler().ServeHTTP(rec, req)
		if rec.Code != tc.code {
			t.Errorf("secret %q: %d %s", tc.secret, rec.Code, rec.Body)
		}
	}
}

func TestUnsupportedCallAdminHandlersAndPurge(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	setUnsupportedSettings(t, r.b, true, true)
	_ = ingestReport(t, r.b, scaleapi.UnsupportedCallsReport{Calls: []scaleapi.UnsupportedCall{{Detail: detailFor(t, "action=zap")}}})
	rec := httptest.NewRecorder()
	r.b.yowAdminUnsupportedCalls(rec, httptest.NewRequest(http.MethodGet, "/internal/v1/admin/yow/unsupported-calls", nil), models.User{})
	if rec.Code != 200 {
		t.Fatalf("list: %d", rec.Code)
	}
	var page apiclient.YOWScaleUnsupportedCallsPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || len(page.Rows) != 1 || !page.ObserveCalls || !page.ObserveUnverified {
		t.Fatalf("page %+v err %v", page, err)
	}

	save := func(form apiclient.YOWScaleUnsupportedCallsForm) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(form)
		rec := httptest.NewRecorder()
		r.b.internalAdminSaveYowUnsupportedCalls(rec, httptest.NewRequest(http.MethodPost, "/internal/v1/admin/yow/unsupported-calls/settings", bytes.NewReader(raw)), models.User{})
		return rec
	}
	if rec := save(apiclient.YOWScaleUnsupportedCallsForm{ObserveCalls: true, ObserveUnverified: true}); rec.Code != 200 || !r.b.cfg().yow.observeUnsupported || !r.b.cfg().yow.observeUnverified {
		t.Fatalf("save %d %+v", rec.Code, r.b.cfg().yow)
	}
	if rec := save(apiclient.YOWScaleUnsupportedCallsForm{ObserveCalls: false, ObserveUnverified: true}); rec.Code != 200 || r.b.cfg().yow.observeUnsupported || r.b.cfg().yow.observeUnverified {
		t.Fatalf("save off %d %+v", rec.Code, r.b.cfg().yow)
	}
	rec = httptest.NewRecorder()
	r.b.internalAdminSaveYowUnsupportedCalls(rec, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader("{")), models.User{})
	if rec.Code != 400 {
		t.Fatalf("bad settings: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	r.b.internalAdminClearYowUnsupportedCalls(rec, httptest.NewRequest(http.MethodPost, "/x", nil), models.User{})
	if rec.Code != 200 {
		t.Fatalf("clear: %d", rec.Code)
	}
	if rows, _ := r.reg.ListUnsupportedCalls(context.Background()); len(rows) != 0 {
		t.Fatalf("not cleared: %d", len(rows))
	}
	r.b.purgeUnsupportedCalls(context.Background(), time.Now().Add(200*24*time.Hour))
}

func TestUnsupportedCallHandlersFailCleanlyAndSkipWithoutYOW(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	setUnsupportedSettings(t, r.b, true, true)
	if rec := ingestReport(t, r.b, scaleapi.UnsupportedCallsReport{Calls: []scaleapi.UnsupportedCall{{Detail: detailFor(t, "action=zap")}}}); rec.Code != 200 {
		t.Fatalf("normal ingest: %d", rec.Code)
	}
	if err := r.st.ExecForTests(context.Background(), "DROP TABLE yow_unsupported_calls"); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	r.b.yowAdminUnsupportedCalls(rec, httptest.NewRequest(http.MethodGet, "/x", nil), models.User{})
	if rec.Code != 500 {
		t.Fatalf("list failure: %d", rec.Code)
	}
	if rec := ingestReport(t, r.b, scaleapi.UnsupportedCallsReport{Calls: []scaleapi.UnsupportedCall{{Detail: detailFor(t, "action=zap")}}}); rec.Code != 500 {
		t.Fatalf("store failure: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	r.b.internalAdminClearYowUnsupportedCalls(rec, httptest.NewRequest(http.MethodPost, "/x", nil), models.User{})
	if rec.Code != 500 {
		t.Fatalf("clear failure: %d", rec.Code)
	}
	r.b.purgeUnsupportedCalls(context.Background(), time.Now())
	none := &Backend{}
	rec = httptest.NewRecorder()
	none.yowUnsupportedIngest(rec, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader("{}")))
	if rec.Code != 404 {
		t.Fatalf("no yow ingest: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	none.internalAdminSaveYowUnsupportedCalls(rec, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader("{}")), models.User{})
	if rec.Code != 404 {
		t.Fatalf("no yow save: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	none.internalAdminClearYowUnsupportedCalls(rec, httptest.NewRequest(http.MethodPost, "/x", nil), models.User{})
	if rec.Code != 404 {
		t.Fatalf("no yow clear: %d", rec.Code)
	}
	none.purgeUnsupportedCalls(context.Background(), time.Now())
	if atod("") != 0 || atod("12x") != 0 || atod("1234567890") != 0 || atod("77") != 77 {
		t.Fatal("atod")
	}
}

func TestUnsupportedIngestSkipsSessionLookupFailuresAndSettingsReportStoreFailures(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	setUnsupportedSettings(t, r.b, true, true)
	if err := r.st.ExecForTests(context.Background(), "DROP TABLE yow_sessions"); err != nil {
		t.Fatal(err)
	}
	if rec := ingestReport(t, r.b, scaleapi.UnsupportedCallsReport{Calls: []scaleapi.UnsupportedCall{{Detail: detailFor(t, "action=zap"), SessionID: "x"}}}); rec.Code != 200 {
		t.Fatalf("session failure should not fail ingest: %d", rec.Code)
	}

	e := newYowEnv(t)
	form := apiclient.YOWScaleUnsupportedCallsForm{ObserveCalls: true}
	save := func() *httptest.ResponseRecorder {
		raw, _ := json.Marshal(form)
		rec := httptest.NewRecorder()
		e.b.internalAdminSaveYowUnsupportedCalls(rec, httptest.NewRequest(http.MethodPost, "/x", bytes.NewReader(raw)), models.User{})
		return rec
	}
	e.f.failOn("PutSetting:yow_unsupported_calls")
	if rec := save(); rec.Code != 500 {
		t.Fatalf("put failure: %d", rec.Code)
	}
	e.f.heal()
	e.f.failOn("GetSetting:yow_enabled")
	if rec := save(); rec.Code != 500 {
		t.Fatalf("reload failure: %d", rec.Code)
	}
}

func TestUnsupportedCallsFlowThroughTheRealGatewayToTheStore(t *testing.T) {
	oc := scalegateway.ConfigEvery
	scalegateway.ConfigEvery = 10 * time.Millisecond
	t.Cleanup(func() { scalegateway.ConfigEvery = oc })

	r := newYowRig(t, scalesim.WBS13)
	setUnsupportedSettings(t, r.b, true, false)
	const sid = "1123456789abcdef01234567"
	now := time.Now()
	if err := r.reg.CreateSession(context.Background(), yowstore.Session{TokenHash: hashToken(sid), DeviceID: r.dev.ID, ExpiresAt: now.Add(time.Hour)}, now); err != nil {
		t.Fatal(err)
	}
	send := func(path, body string) int {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, "http://"+r.addr+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	waitRow := func(path string, verified bool) yowstore.UnsupportedCall {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			rows, err := r.reg.ListUnsupportedCalls(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				if row.Path == path && row.Verified == verified {
					return row
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %s row for %s: %+v", map[bool]string{true: "verified", false: "unverified"}[verified], path, rows)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	// Until the next settings poll, calls are not recorded; repeating until one lands also proves
	// the gateway picks up the toggle without a restart.
	path := "/v2/ghost"
	deadline := time.Now().Add(5 * time.Second)
	for {
		if status := send(path, "action=teleport&sessionid="+sid+"&appname=WBS99&currentfw=999"); status != http.StatusNotFound {
			t.Fatalf("status %d", status)
		}
		rows, err := r.reg.ListUnsupportedCalls(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the gateway never picked up the observation setting")
		}
		time.Sleep(20 * time.Millisecond)
	}
	row := waitRow(path, true)
	if row.Model != "WBS13" || row.Firmware != 103 || row.Status != 404 {
		t.Fatalf("verified row: %+v", row)
	}
	if row.ClaimedModel != "WBS99" || row.ClaimedFirmware != 999 || strings.Contains(row.Detail, sid) {
		t.Fatalf("verified claims/detail: %+v", row)
	}
	detail, err := scaleproto.DecodeUnsupportedRequest([]byte(row.Detail))
	if err != nil || detail.Reason != "unknown-path" {
		t.Fatalf("detail: %+v err %v", detail, err)
	}

	// Turning on the second switch (again without a restart) lets a call with no valid session in.
	setUnsupportedSettings(t, r.b, true, true)
	deadline = time.Now().Add(5 * time.Second)
	for {
		if status := send("/v2/ghost2", "action=teleport&sessionid=not-a-session&appname=WBS06&currentfw=42"); status != http.StatusNotFound {
			t.Fatalf("unverified status %d", status)
		}
		rows, _ := r.reg.ListUnsupportedCalls(context.Background())
		found := false
		for _, x := range rows {
			if x.Path == "/v2/ghost2" && !x.Verified {
				found = true
			}
		}
		if found {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the unverified call was not stored after the second switch was turned on")
		}
		time.Sleep(20 * time.Millisecond)
	}
	unverified := waitRow("/v2/ghost2", false)
	if unverified.Model != "" || unverified.Firmware != 0 || unverified.ClaimedModel != "WBS06" || unverified.ClaimedFirmware != 42 {
		t.Fatalf("unverified row: %+v", unverified)
	}
}

func TestUnsupportedCallAdminRoutesRequireAnAdministrator(t *testing.T) {
	r := newOwnerRig(t, nil)
	finder := r.person("finder", true)
	api := splitClient(t, r.api)
	if _, err := api.AdminYOWScaleUnsupportedCalls(context.Background()); !apiclient.IsCode(err, apiclient.CodeUnauthorized) {
		t.Fatalf("anonymous list: %v", err)
	}
	member := finder.ctx()
	if _, err := api.AdminYOWScaleUnsupportedCalls(member); !apiclient.IsCode(err, apiclient.CodeForbidden) {
		t.Fatalf("member list: %v", err)
	}
	if _, err := api.AdminSaveYOWScaleUnsupportedCalls(member, apiclient.YOWScaleUnsupportedCallsForm{ObserveCalls: true}); !apiclient.IsCode(err, apiclient.CodeForbidden) {
		t.Fatalf("member save: %v", err)
	}
	if _, err := api.AdminClearYOWScaleUnsupportedCalls(member); !apiclient.IsCode(err, apiclient.CodeForbidden) {
		t.Fatalf("member clear: %v", err)
	}
	if page, err := api.AdminYOWScaleUnsupportedCalls(r.root().ctx()); err != nil || page.Rows == nil {
		t.Fatalf("admin list: %+v %v", page, err)
	}

	c := noRedirectClient()
	for _, tc := range []struct {
		name, cookie string
		status       int
	}{
		{"anonymous", "", http.StatusSeeOther},
		{"member", sessionCookie + "=" + finder.token, http.StatusNotFound},
		{"admin", sessionCookie + "=" + bridgeSession, http.StatusOK},
	} {
		req, _ := http.NewRequest(http.MethodGet, r.web.URL+"/admin/scale-unsupported-calls", nil)
		if tc.cookie != "" {
			req.Header.Set("Cookie", tc.cookie)
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body := readBody(res)
		if res.StatusCode != tc.status || res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s page: %d cache=%q", tc.name, res.StatusCode, res.Header.Get("Cache-Control"))
		}
		if tc.status == http.StatusOK && !strings.Contains(body, "Unsupported scale calls") {
			t.Errorf("%s page lacked its title", tc.name)
		}
	}
}
