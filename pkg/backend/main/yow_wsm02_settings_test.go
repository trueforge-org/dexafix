package mainbackend

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
)

func TestWSM02SettingsReachTheGatewayIndependentlyOfScales(t *testing.T) {
	e := newYowEnv(t)
	save := func(raw string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		e.b.internalAdminSaveWSM02(w, httptest.NewRequest("POST", "/", strings.NewReader(raw)), models.User{})
		return w
	}
	check := func(enabled bool, host string) {
		t.Helper()
		w := httptest.NewRecorder()
		e.b.yowConfig(w, httptest.NewRequest("GET", "/", nil))
		var cfg scaleapi.GatewayConfig
		if err := json.Unmarshal(w.Body.Bytes(), &cfg); err != nil || cfg.Enabled || cfg.WSM02.Enabled != enabled || cfg.WSM02.Host != host {
			t.Fatalf("gateway: %v, scales %v, mat %+v", err, cfg.Enabled, cfg.WSM02)
		}
	}
	check(false, "")
	host := strings.Repeat("a", 40) + ".example"
	valid := `{"Enabled":true,"Host":"` + host + `"}`
	if w := save(valid); w.Code != 200 {
		t.Fatal(w.Code)
	}
	check(true, host)
	for _, bad := range []string{"", host + "b", "127.0.0.1", "*.example", "mat..example", "-a.example", "mat-.example", "mat.example.", "mát.example", "mat.example:443", "mat.example/path", "https://mat.example"} {
		if w := save(`{"Enabled":true,"Host":"` + bad + `"}`); !strings.Contains(w.Body.String(), "WSM02 DNS name") {
			t.Errorf("accepted %q", bad)
		}
	}
	check(true, host)
	if w := save(`{}`); w.Code != 200 {
		t.Fatal(w.Code)
	}
	check(false, host)
	scale := func() int {
		w := httptest.NewRecorder()
		e.b.saveScaleSettings(w, httptest.NewRequest("POST", "/", strings.NewReader("{")), models.User{})
		return w.Code
	}
	if save("{").Code != 400 || scale() != 400 {
		t.Fatal("bad form not refused")
	}
	for _, fault := range []string{"GetSetting:yow_enabled", "PutSetting:wsm02_host", "PutSetting:wsm02_enabled", "PutSetting:wsm02_live_target", "GetSetting:wsm02_enabled", "GetSetting:wsm02_host"} {
		t.Run(fault, func(t *testing.T) {
			e.f.failOn(fault)
			defer e.f.heal()
			if w := save(valid); w.Code != 500 {
				t.Errorf("save: %d", w.Code)
			}
			if fault == "GetSetting:wsm02_host" && scale() != 500 {
				t.Error("could not check mat host")
			}
		})
	}
}

func TestWSM02SettingsValidateAndSaveTheLiveTarget(t *testing.T) {
	e := newYowEnv(t)
	ctx := t.Context()
	save := func(form apiclient.WSM02Settings) string {
		t.Helper()
		raw, _ := json.Marshal(form)
		w := httptest.NewRecorder()
		e.b.internalAdminSaveWSM02(w, httptest.NewRequest("POST", "/", strings.NewReader(string(raw))), models.User{})
		if w.Code != 200 {
			t.Fatalf("status %d", w.Code)
		}
		var res apiclient.AdminResult
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		return res.Message
	}
	base := apiclient.WSM02Settings{Enabled: true, Host: "mat.example"}
	if msg := save(apiclient.WSM02Settings{Enabled: true, Host: "mat.example", LiveTarget: "203.0.113.9"}); strings.Contains(msg, "live stream target") {
		t.Fatalf("valid target refused: %q", msg)
	}
	if got := e.b.sleepLiveTarget(ctx); got != "203.0.113.9:8446" {
		t.Fatalf("target %q", got)
	}
	for _, bad := range []string{"mat.example", "0.0.0.0:8446", "203.0.113.9:0", "2001:db8::1", "https://203.0.113.9"} {
		form := base
		form.LiveTarget = bad
		if msg := save(form); !strings.Contains(msg, "live stream target") {
			t.Errorf("accepted %q: %q", bad, msg)
		}
	}
	if got := e.b.sleepLiveTarget(ctx); got != "203.0.113.9:8446" {
		t.Fatalf("a refused value changed the target to %q", got)
	}
	if msg := save(apiclient.WSM02Settings{Enabled: true, Host: "mat.example", LiveTarget: " 198.51.100.7:9000 "}); strings.Contains(msg, "live stream target") {
		t.Fatalf("valid target refused: %q", msg)
	}
	if got := e.b.sleepLiveTarget(ctx); got != "198.51.100.7:9000" {
		t.Fatalf("target %q", got)
	}
	if msg := save(apiclient.WSM02Settings{Enabled: true, Host: "mat.example"}); strings.Contains(msg, "live stream target") {
		t.Fatalf("clearing refused: %q", msg)
	}
	if got := e.b.sleepLiveTarget(ctx); got != "" {
		t.Fatalf("cleared target %q", got)
	}
}

func TestWSM02SettingsRequireAnAdminAndGateway(t *testing.T) {
	bs, _, ck := newInternalServer(t)
	api := splitClient(t, bs)
	form := apiclient.WSM02Settings{Enabled: true, Host: "mat.example"}
	if _, err := api.AdminSaveWSM02(t.Context(), form); !apiclient.IsCode(err, apiclient.CodeUnauthorized) {
		t.Fatalf("anonymous save: %v", err)
	}
	ctx := apiclient.WithRequest(t.Context(), apiclient.Request{Cookie: ck.Name + "=" + ck.Value})
	if _, err := api.AdminSaveWSM02(ctx, form); !apiclient.IsCode(err, apiclient.CodeNotFound) {
		t.Fatalf("without gateway: %v", err)
	}
}

func TestWSM02SettingsSaveTheUpdateToggleAndPublicOrigin(t *testing.T) {
	e := newYowEnv(t)
	save := func(raw string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		e.b.internalAdminSaveWSM02(w, httptest.NewRequest("POST", "/", strings.NewReader(raw)), models.User{})
		return w
	}
	w := save(`{"Enabled":true,"Host":"mat.example","OfferUpdates":true,"PublicOrigin":"https://Mat.Example/"}`)
	if w.Code != 200 || strings.Contains(w.Body.String(), "invalid") {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	cfg := e.b.cfg().wsm02
	if !cfg.Enabled || !cfg.OfferUpdates || cfg.Host != "mat.example" || cfg.PublicOrigin != "https://mat.example" ||
		cfg.offerOrigin() != "https://mat.example" {
		t.Fatalf("cfg %+v", cfg)
	}
	if got := cfg; got.PublicOrigin == "" {
		t.Fatal("origin not stored")
	}
	w = httptest.NewRecorder()
	e.b.internalAdminPage(w, httptest.NewRequest("GET", "/", nil), models.User{})
	if !strings.Contains(w.Body.String(), `"OfferUpdates":true`) || !strings.Contains(w.Body.String(), `"PublicOrigin":"https://mat.example"`) {
		t.Fatalf("admin view: %s", w.Body.String())
	}
	for _, bad := range []string{"ftp://mat.example", "https://mat.example/x", "https://mat.example/q=1"} {
		w := save(`{"Enabled":true,"Host":"mat.example","OfferUpdates":true,"PublicOrigin":"` + bad + `"}`)
		if !strings.Contains(w.Body.String(), "public origin is an address") {
			t.Errorf("accepted %q: %s", bad, w.Body.String())
		}
	}
	if w := save(`{"Enabled":true,"Host":"mat.example","OfferUpdates":true,"PublicOrigin":"https://other.example"}`); !strings.Contains(w.Body.String(), "same host name") {
		t.Fatalf("origin on another host: %s", w.Body.String())
	}
	if cfg := e.b.cfg().wsm02; cfg.PublicOrigin != "https://mat.example" || !cfg.OfferUpdates {
		t.Fatalf("a refused save changed the settings: %+v", cfg)
	}
	// An empty origin uses the host with https; saving updates off keeps the stored origin.
	w = save(`{"Enabled":true,"Host":"mat.example","OfferUpdates":false,"PublicOrigin":""}`)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	cfg = e.b.cfg().wsm02
	if cfg.OfferUpdates || cfg.PublicOrigin != "" || cfg.offerOrigin() != "https://mat.example" {
		t.Fatalf("cfg after clearing origin: %+v", cfg)
	}
	if got := (wsm02Settings{}).offerOrigin(); got != "" {
		t.Fatalf("empty host origin %q", got)
	}
}

func TestWSM02SettingsFaultsOnUpdateSettings(t *testing.T) {
	e := newYowEnv(t)
	save := func(raw string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		e.b.internalAdminSaveWSM02(w, httptest.NewRequest("POST", "/", strings.NewReader(raw)), models.User{})
		return w
	}
	valid := `{"Enabled":true,"Host":"mat.example","OfferUpdates":true,"PublicOrigin":"https://mat.example"}`
	for fault, raw := range map[string]string{
		"GetSetting:wsm02_offer_updates":      valid,
		"GetSetting:wsm02_public_origin":      valid,
		"GetSetting:wsm02_update_versions":    valid,
		"PutSetting:wsm02_offer_updates":      valid,
		"PutSetting:wsm02_update_versions":    `{"Enabled":true,"Host":"mat.example","OfferUpdates":true,"Versions":[{"Version":129,"Enabled":true}]}`,
		"DeleteSetting:wsm02_public_origin":   `{"Enabled":true,"Host":"mat.example","OfferUpdates":true}`,
		"DeleteSetting:wsm02_update_versions": `{"Enabled":true,"Host":"mat.example","OfferUpdates":true}`,
	} {
		t.Run(fault, func(t *testing.T) {
			e.f.failOn(fault)
			defer e.f.heal()
			if w := save(raw); w.Code != 500 {
				t.Errorf("save: %d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestWSM02SettingsSavePinnedVersionChoices(t *testing.T) {
	e := newYowEnv(t)
	save := func(raw string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		e.b.internalAdminSaveWSM02(w, httptest.NewRequest("POST", "/", strings.NewReader(raw)), models.User{})
		return w
	}
	view := func() []apiclient.WSM02UpdateVersion {
		return wsm02VersionViews(e.b.cfg().wsm02)
	}
	if v := view(); len(v) != 2 || v[0].Version != 129 || !v[0].Target || v[0].Enabled || v[1].Version != 105 || v[1].Target || v[1].Enabled {
		t.Fatalf("default view %+v", v)
	}
	base := `"Enabled":true,"Host":"mat.example","OfferUpdates":true`
	w := save(`{` + base + `,"Versions":[{"Version":129,"Enabled":true},{"Version":105,"Enabled":false}]}`)
	if w.Code != 200 || strings.Contains(w.Body.String(), "pinned") {
		t.Fatalf("save 129: %d %s", w.Code, w.Body.String())
	}
	if cfg := e.b.cfg().wsm02; len(cfg.Versions) != 1 || cfg.Versions[0] != 129 {
		t.Fatalf("cfg versions %+v", cfg.Versions)
	}
	if v := view(); !v[0].Enabled || v[1].Enabled {
		t.Fatalf("view after 129: %+v", v)
	}
	// A version that is not a pinned build is refused without changing the choice.
	w = save(`{` + base + `,"Versions":[{"Version":999,"Enabled":true}]}`)
	if !strings.Contains(w.Body.String(), "pinned patched WSM02") {
		t.Fatalf("unknown version accepted: %s", w.Body.String())
	}
	if cfg := e.b.cfg().wsm02; len(cfg.Versions) != 1 || cfg.Versions[0] != 129 {
		t.Fatalf("refused save changed versions: %+v", cfg.Versions)
	}
	// Only the fallback selected.
	w = save(`{` + base + `,"Versions":[{"Version":105,"Enabled":true},{"Version":105,"Enabled":true}]}`)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	if cfg := e.b.cfg().wsm02; len(cfg.Versions) != 1 || cfg.Versions[0] != 105 {
		t.Fatalf("cfg versions %+v", cfg.Versions)
	}
	if v := view(); v[0].Enabled || !v[1].Enabled {
		t.Fatalf("view after 105: %+v", v)
	}
	// Stored invalid values are ignored on load and never offered.
	if err := e.st.PutSetting(t.Context(), settingWSM02Versions, "x,,999,129,0,-1,129"); err != nil {
		t.Fatal(err)
	}
	if err := e.b.ReloadSettings(t.Context()); err != nil {
		t.Fatal(err)
	}
	if cfg := e.b.cfg().wsm02; len(cfg.Versions) != 2 || cfg.Versions[0] != 129 || cfg.Versions[1] != 999 {
		t.Fatalf("parsed versions %+v", cfg.Versions)
	}
}

func TestWSM02SettingsRefuseTheScalHost(t *testing.T) {
	e := newYowEnv(t)
	if err := e.st.PutSetting(t.Context(), settingYowHost, "mat.example"); err != nil {
		t.Fatal(err)
	}
	if err := e.b.ReloadSettings(t.Context()); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	e.b.internalAdminSaveWSM02(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"Enabled":true,"Host":"mat.example"}`)), models.User{})
	if !strings.Contains(w.Body.String(), "different host names") {
		t.Fatalf("clash accepted: %s", w.Body.String())
	}
}
