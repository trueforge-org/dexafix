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
