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
	for _, fault := range []string{"GetSetting:yow_enabled", "PutSetting:wsm02_host", "PutSetting:wsm02_enabled", "GetSetting:wsm02_enabled", "GetSetting:wsm02_host"} {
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
