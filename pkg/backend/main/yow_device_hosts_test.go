package mainbackend

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
)

func deviceHostsSave(t *testing.T, b *Backend, hosts ...apiclient.DeviceHost) (int, string) {
	t.Helper()
	raw, err := json.Marshal(apiclient.DeviceHostsForm{Hosts: hosts})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	b.internalAdminSaveDeviceHosts(rec, httptest.NewRequest("POST", "/internal/v1/admin/yow/device-hosts", bytes.NewReader(raw)), models.User{})
	var res apiclient.AdminResult
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	return rec.Code, res.Message
}

func deviceHostsConfig(t *testing.T, b *Backend) scaleapi.GatewayConfig {
	t.Helper()
	rec := httptest.NewRecorder()
	b.yowConfig(rec, httptest.NewRequest("GET", scaleapi.PathConfig, nil))
	var cfg scaleapi.GatewayConfig
	if err := json.Unmarshal(rec.Body.Bytes(), &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestDeviceHostsAreSavedShownAndCleared(t *testing.T) {
	e := newYowEnv(t)
	ctx := context.Background()
	v := e.b.yowView()
	if len(v.DeviceHostModels) == 0 || len(v.DeviceHosts) != 0 {
		t.Fatalf("empty view: %+v", v)
	}
	// The models list is the one the certificate code allows hosts for.
	if strings.Join(v.DeviceHostModels, ",") != strings.Join(devicemodel.HostModels(), ",") {
		t.Fatalf("models %v", v.DeviceHostModels)
	}
	code, msg := deviceHostsSave(t, e.b,
		apiclient.DeviceHost{Model: "WBS13", Host: " WBS13.Example.com "},
		apiclient.DeviceHost{Model: "WBS04", Host: "wbs04.example.com"},
		apiclient.DeviceHost{Model: "WBS05", Host: "   "}, // an empty host is dropped
	)
	if code != 200 || !strings.Contains(msg, "saved") {
		t.Fatalf("valid save: %d %q", code, msg)
	}
	stored, err := e.st.GetSetting(ctx, settingDeviceHosts)
	if err != nil || stored != `{"WBS04":"wbs04.example.com","WBS13":"wbs13.example.com"}` {
		t.Fatalf("stored %q %v", stored, err)
	}
	if y := e.b.cfg().yow; len(y.deviceHosts) != 2 || y.deviceHosts["WBS13"] != "wbs13.example.com" || y.deviceHosts["WBS04"] != "wbs04.example.com" {
		t.Fatalf("settings in force: %+v", y.deviceHosts)
	}
	v = e.b.yowView()
	if len(v.DeviceHosts) != 2 || v.DeviceHosts[0] != (apiclient.DeviceHost{Model: "WBS04", Host: "wbs04.example.com"}) ||
		v.DeviceHosts[1] != (apiclient.DeviceHost{Model: "WBS13", Host: "wbs13.example.com"}) {
		t.Fatalf("view: %+v", v.DeviceHosts)
	}
	if cfg := deviceHostsConfig(t, e.b); strings.Join(cfg.DeviceHosts, ",") != "wbs04.example.com,wbs13.example.com" {
		t.Fatalf("gateway config: %v", cfg.DeviceHosts)
	}

	t.Run("the certificate hint names the hosts the YOW certificate covers", func(t *testing.T) {
		cert, key := yowCert(t, "p256", "wbs13.example.com", "*.wsm02.example.com")
		if code, msg := yowSave(t, e.b, apiclient.YOWForm{Enabled: true, CertPEM: cert, KeyPEM: key}); code != 200 || !strings.Contains(msg, "saved") {
			t.Fatalf("certificate save: %d %q", code, msg)
		}
		if code, msg := deviceHostsSave(t, e.b,
			apiclient.DeviceHost{Model: "WBS13", Host: "wbs13.example.com"},
			apiclient.DeviceHost{Model: "WSM02", Host: "dev.wsm02.example.com"},
			apiclient.DeviceHost{Model: "WBS04", Host: "wbs04.example.com"},
		); code != 200 {
			t.Fatalf("save: %d %q", code, msg)
		}
		want := map[string]bool{"WBS13": true, "WSM02": true, "WBS04": false}
		for _, h := range e.b.yowView().DeviceHosts {
			if h.InDefaultCert != want[h.Model] {
				t.Errorf("%s -> %s: InDefaultCert %v, want %v", h.Model, h.Host, h.InDefaultCert, want[h.Model])
			}
		}
	})

	t.Run("an empty entry clears one model and clearing all removes the setting", func(t *testing.T) {
		if code, msg := deviceHostsSave(t, e.b, apiclient.DeviceHost{Model: "WBS04", Host: "wbs04.example.com"}); code != 200 {
			t.Fatalf("save: %d %q", code, msg)
		}
		if y := e.b.cfg().yow; len(y.deviceHosts) != 1 || y.deviceHosts["WBS04"] != "wbs04.example.com" {
			t.Fatalf("settings %+v", y.deviceHosts)
		}
		if code, msg := deviceHostsSave(t, e.b, apiclient.DeviceHost{Model: "WBS04", Host: ""}); code != 200 {
			t.Fatalf("clear: %d %q", code, msg)
		}
		if _, err := e.st.GetSetting(ctx, settingDeviceHosts); err != store.ErrNotFound {
			t.Fatalf("the setting is still stored: %v", err)
		}
		if y := e.b.cfg().yow; len(y.deviceHosts) != 0 || len(e.b.yowView().DeviceHosts) != 0 || len(deviceHostsConfig(t, e.b).DeviceHosts) != 0 {
			t.Fatalf("still in force: %+v", y.deviceHosts)
		}
	})
}

func TestDeviceHostsRefuseBadModelsNamesAndDuplicates(t *testing.T) {
	e := newYowEnv(t)
	if code, msg := deviceHostsSave(t, e.b, apiclient.DeviceHost{Model: "WBS13", Host: "wbs13.example.com"}); code != 200 {
		t.Fatalf("save: %d %q", code, msg)
	}
	for name, entry := range map[string]apiclient.DeviceHost{
		"unknown model":    {Model: "WBS99", Host: "x.example.com"},
		"empty model":      {Model: "", Host: "x.example.com"},
		"lowercase model":  {Model: "wbs13", Host: "x.example.com"},
		"WS30 has no host": {Model: "WS30", Host: "x.example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			if code, msg := deviceHostsSave(t, e.b, entry); code != 200 || msg != deviceHostModelMsg {
				t.Fatalf("%d %q", code, msg)
			}
		})
	}
	for _, bad := range []string{
		strings.Repeat("a", 49), "127.0.0.1", "https://wbs13.example.com", "wbs13.example.com:443",
		"*.example.com", "wbs13..example.com", "-wbs.example.com", "wbs-.example.com", "wbs.example.com.",
		"mát.example.com", "wbs 13.example.com",
	} {
		if code, msg := deviceHostsSave(t, e.b, apiclient.DeviceHost{Model: "WBS04", Host: bad}); code != 200 || msg != deviceHostFormat {
			t.Errorf("accepted %q: %d %q", bad, code, msg)
		}
	}
	if code, msg := deviceHostsSave(t, e.b,
		apiclient.DeviceHost{Model: "WBS04", Host: "same.example.com"},
		apiclient.DeviceHost{Model: "WBS05", Host: "SAME.Example.com"},
	); code != 200 || msg != deviceHostConflict {
		t.Fatalf("duplicate host: %d %q", code, msg)
	}
	if y := e.b.cfg().yow; len(y.deviceHosts) != 1 || y.deviceHosts["WBS13"] != "wbs13.example.com" {
		t.Fatalf("a refused save changed the settings: %+v", y.deviceHosts)
	}
}

func TestDeviceHostsClashWithTheDefaultHostMatAndOriginBothWays(t *testing.T) {
	e := newYowEnv(t)
	if code, msg := deviceHostsSave(t, e.b, apiclient.DeviceHost{Model: "WBS13", Host: "wbs13.example.com"}); code != 200 {
		t.Fatalf("save: %d %q", code, msg)
	}
	// The YOW settings cannot take a device host as the default host or as the public origin.
	for name, form := range map[string]apiclient.YOWForm{
		"the default host":       {Host: "wbs13.example.com"},
		"the default host, case": {Host: "WBS13.example.com:8443"},
		"the public origin":      {Host: "wbs13.example.com", PublicOrigin: "https://wbs13.example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			if code, msg := yowSave(t, e.b, form); code != 200 || msg != deviceHostConflict {
				t.Fatalf("%d %q", code, msg)
			}
		})
	}
	if y := e.b.cfg().yow; y.host != "" || y.origin != "" {
		t.Fatalf("a refused save changed the YOW settings: %+v", y)
	}
	// The Sleep mat cannot take a device host either.
	rec := httptest.NewRecorder()
	e.b.internalAdminSaveWSM02(rec, httptest.NewRequest("POST", "/", strings.NewReader(`{"Enabled":true,"Host":"wbs13.example.com"}`)), models.User{})
	if !strings.Contains(rec.Body.String(), matHostConflict) {
		t.Fatalf("mat clash accepted: %s", rec.Body.String())
	}
	// The reverse: with the mat, default host and origin set, device hosts cannot take them.
	rec = httptest.NewRecorder()
	e.b.internalAdminSaveWSM02(rec, httptest.NewRequest("POST", "/", strings.NewReader(`{"Enabled":true,"Host":"mat.example"}`)), models.User{})
	if rec.Code != 200 {
		t.Fatal("mat save:", rec.Body.String())
	}
	if code, msg := yowSave(t, e.b, apiclient.YOWForm{Enabled: true, Host: "yow.example", PublicOrigin: "https://yow.example"}); code != 200 || strings.Contains(msg, "saved") == false {
		t.Fatalf("YOW save: %d %q", code, msg)
	}
	if stored, err := e.st.GetSetting(context.Background(), settingDeviceHosts); err != nil || stored != `{"WBS13":"wbs13.example.com"}` {
		t.Fatalf("the device host changed: %q %v", stored, err)
	}
	for name, host := range map[string]string{
		"the Sleep mat host":      "mat.example",
		"the Sleep mat host case": "MAT.EXAMPLE",
		"the default YOW host":    "yow.example",
	} {
		t.Run(name, func(t *testing.T) {
			if code, msg := deviceHostsSave(t, e.b, apiclient.DeviceHost{Model: "WBS13", Host: host}); code != 200 || msg != deviceHostConflict {
				t.Fatalf("%d %q", code, msg)
			}
		})
	}
	// The public origin alone (no default host) is refused too.
	if code, msg := yowSave(t, e.b, apiclient.YOWForm{Enabled: true, Host: "", PublicOrigin: "https://only.example"}); code != 200 || !strings.Contains(msg, "saved") {
		t.Fatalf("origin save: %d %q", code, msg)
	}
	if code, msg := deviceHostsSave(t, e.b, apiclient.DeviceHost{Model: "WBS13", Host: "only.example"}); code != 200 || msg != deviceHostConflict {
		t.Fatalf("origin clash: %d %q", code, msg)
	}
	// Saving the default YOW form through its route checks the mat host against the device hosts too.
	if code, msg := deviceHostsSave(t, e.b, apiclient.DeviceHost{Model: "WBS13", Host: "wbs13.example.com"}); code != 200 {
		t.Fatalf("save: %d %q", code, msg)
	}
	saveRoute := func(form apiclient.YOWForm) string {
		t.Helper()
		raw, _ := json.Marshal(form)
		w := httptest.NewRecorder()
		e.b.saveScaleSettings(w, httptest.NewRequest("POST", "/", bytes.NewReader(raw)), models.User{})
		var res apiclient.AdminResult
		_ = json.Unmarshal(w.Body.Bytes(), &res)
		return res.Message
	}
	if msg := saveRoute(apiclient.YOWForm{Host: "mat.example"}); msg != matHostConflict {
		t.Fatalf("mat host taken as the YOW host: %q", msg)
	}
	if msg := saveRoute(apiclient.YOWForm{Host: "wbs13.example.com"}); msg != deviceHostConflict {
		t.Fatalf("device host taken as the YOW host: %q", msg)
	}
}

func TestDeviceHostsFailCleanlyWhenTheRequestOrTheStoreIsBad(t *testing.T) {
	e := newYowEnv(t)
	rec := httptest.NewRecorder()
	e.b.internalAdminSaveDeviceHosts(rec, httptest.NewRequest("POST", "/x", strings.NewReader("{")), models.User{})
	if rec.Code != 400 {
		t.Fatalf("a bad body: %d", rec.Code)
	}
	valid := []apiclient.DeviceHost{{Model: "WBS13", Host: "wbs13.example.com"}}
	for _, fault := range []string{
		"GetSetting:wsm02_host", "GetSetting:yow_host", "GetSetting:yow_public_origin",
		"PutSetting:device_hosts", "GetSetting:device_hosts", "GetSetting:yow_enabled",
	} {
		t.Run(fault, func(t *testing.T) {
			e.f.failOn(fault)
			defer e.f.heal()
			if code, _ := deviceHostsSave(t, e.b, valid...); code != 500 {
				t.Errorf("save: %d", code)
			}
		})
	}
	if code, msg := deviceHostsSave(t, e.b, valid...); code != 200 {
		t.Fatalf("healed save: %d %q", code, msg)
	}
	t.Run("clearing a setting that cannot be deleted", func(t *testing.T) {
		e.f.failOn("DeleteSetting:device_hosts")
		defer e.f.heal()
		if code, _ := deviceHostsSave(t, e.b); code != 500 {
			t.Errorf("clear: %d", code)
		}
	})
	t.Run("a stored value that no longer parses is ignored", func(t *testing.T) {
		e.f.heal()
		if err := e.st.PutSetting(context.Background(), settingDeviceHosts, "{not json"); err != nil {
			t.Fatal(err)
		}
		if err := e.b.ReloadSettings(context.Background()); err != nil {
			t.Fatal(err)
		}
		if y := e.b.cfg().yow; y.deviceHosts == nil || len(y.deviceHosts) != 0 {
			t.Fatalf("settings %+v", y.deviceHosts)
		}
		// An empty host in a stored value counts as no host for that model.
		if err := e.st.PutSetting(context.Background(), settingDeviceHosts, `{"WBS13":"  ","WBS04":"wbs04.example.com"}`); err != nil {
			t.Fatal(err)
		}
		if err := e.b.ReloadSettings(context.Background()); err != nil {
			t.Fatal(err)
		}
		if y := e.b.cfg().yow; len(y.deviceHosts) != 1 || y.deviceHosts["WBS04"] != "wbs04.example.com" {
			t.Fatalf("settings %+v", y.deviceHosts)
		}
	})
	t.Run("the YOW settings cannot be saved or checked when the device hosts cannot be read", func(t *testing.T) {
		e.f.failOn("GetSetting:device_hosts")
		defer e.f.heal()
		if code, _ := yowSave(t, e.b, apiclient.YOWForm{Host: "yow.example"}); code != 500 {
			t.Errorf("YOW save: %d", code)
		}
		if err := e.st.PutSetting(context.Background(), settingWSM02Host, "mat.example"); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		e.b.saveScaleSettings(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"Host":"yow.example"}`)), models.User{})
		if w.Code != 500 {
			t.Errorf("YOW save with a mat host: %d", w.Code)
		}
	})
}

func TestADeviceHostsBackendNeedsTheYowTables(t *testing.T) {
	st, err := sqlstore.Open(context.Background(), sqlstore.DriverSQLite, "file:"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	b, err := NewBackend(st, testBody(st))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	if code, _ := deviceHostsSave(t, b, apiclient.DeviceHost{Model: "WBS13", Host: "wbs13.example.com"}); code != 404 {
		t.Fatalf("saving without the tables: %d", code)
	}
	if v := b.yowView(); v.Available || len(v.DeviceHosts) != 0 || len(v.DeviceHostModels) != 0 {
		t.Fatalf("view without the tables: %+v", v)
	}
}

func TestTheDeviceHostsRouteOverTheInternalApi(t *testing.T) {
	r := newAdminRig(t)
	form := apiclient.DeviceHostsForm{Hosts: []apiclient.DeviceHost{{Model: "WBS13", Host: "wbs13.example.com"}}}
	anon := apiclient.WithRequest(context.Background(), apiclient.Request{ClientIP: "203.0.113.7"})
	if _, err := r.api.AdminSaveDeviceHosts(anon, form); !apiclient.IsCode(err, apiclient.CodeUnauthorized) {
		t.Fatalf("anonymous: %v", err)
	}
	bob := r.user("bob", false)
	token := "bob-session-token-0123456789abcdef0"
	if err := r.st.CreateSession(context.Background(), hashToken(token), bob.ID, "test", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	asBob := apiclient.WithRequest(context.Background(), apiclient.Request{Cookie: sessionCookie + "=" + token, ClientIP: "203.0.113.7"})
	if _, err := r.api.AdminSaveDeviceHosts(asBob, form); !apiclient.IsCode(err, apiclient.CodeForbidden) {
		t.Fatalf("user: %v", err)
	}
	res, err := r.api.AdminSaveDeviceHosts(r.ctx(), form)
	if err != nil || !strings.Contains(res.Message, "saved") {
		t.Fatalf("admin: %+v %v", res, err)
	}
	page, err := r.api.AdminPage(r.ctx(), "")
	if err != nil || len(page.YOW.DeviceHosts) != 1 || page.YOW.DeviceHosts[0].Host != "wbs13.example.com" || len(page.YOW.DeviceHostModels) == 0 {
		t.Fatalf("view: %+v %v", page.YOW, err)
	}
	// A backend without the YOW tables answers 404 to an administrator.
	t.Run("without the tables", func(t *testing.T) {
		bs, _, ck := newInternalServer(t)
		c := splitClient(t, bs)
		ctx := apiclient.WithRequest(context.Background(), apiclient.Request{Cookie: sessionCookie + "=" + ck.Value, ClientIP: "203.0.113.7", Host: "dexa.example.com", Secure: true})
		if _, err := c.AdminSaveDeviceHosts(ctx, form); !apiclient.IsCode(err, apiclient.CodeNotFound) {
			t.Fatalf("without YOW: %v", err)
		}
	})
}

func TestTheBridgeStatusListsTheDeviceHostsForTheWizard(t *testing.T) {
	r := newAdminRig(t)
	if _, err := r.api.AdminSaveDeviceHosts(r.ctx(), apiclient.DeviceHostsForm{Hosts: []apiclient.DeviceHost{{Model: "WBS13", Host: "wbs13.example.com"}}}); err != nil {
		t.Fatal(err)
	}
	st, err := r.api.BridgeStatus(r.ctx(), 0)
	if err != nil || st.DeviceHosts["WBS13"] != "wbs13.example.com" {
		t.Fatalf("setup status: %+v %v", st, err)
	}
}

func TestCertificateNamesCoverDeviceHosts(t *testing.T) {
	names := []string{"wbs13.example.com", "*.wsm02.example.com", "1.2.3.4"}
	cases := map[string]bool{
		"WBS13.Example.com":     true,
		"wbs13.example.com":     true,
		"dev.wsm02.example.com": true,
		"DEV.WSM02.EXAMPLE.COM": true,
		"a.b.wsm02.example.com": false,
		"wsm02.example.com":     false,
		"wbs04.example.com":     false,
		"":                      false,
	}
	for host, want := range cases {
		if got := certNamesHost(names, host); got != want {
			t.Errorf("%q: %v, want %v", host, got, want)
		}
	}
}
