package frontend

import (
	"regexp"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

func TestTheSetupWizardOffersTheSleepMatOnlyWhenItIsConfigured(t *testing.T) {
	off := scaleSetup(apiclient.YOWView{Available: true, Enabled: true}, "UTC")
	if off.WSM02 || off.WSM02Host != "" {
		t.Fatalf("sleep mat offered while off: %+v", off)
	}
	on := scaleSetup(apiclient.YOWView{Available: true, Enabled: true, WSM02: apiclient.WSM02Settings{Enabled: true, Host: "mat.example"}}, "UTC")
	if !on.WSM02 || on.WSM02Host != "mat.example" {
		t.Fatalf("sleep mat missing: %+v", on)
	}
	disabled := scaleSetup(apiclient.YOWView{Available: true, Enabled: true, WSM02: apiclient.WSM02Settings{Enabled: false, Host: "mat.example"}}, "UTC")
	if disabled.WSM02 {
		t.Fatalf("sleep mat offered while disabled: %+v", disabled)
	}
}

func TestTheSetupWizardShowsTheSleepMatAndItsCommands(t *testing.T) {
	fs := newScalesStack(t)
	page := fs.get("/admin/scales/setup")
	for _, want := range []string{`data-wsm02="false"`, `data-wsm02-host=""`} {
		if !strings.Contains(page.body, want) {
			t.Errorf("without sleep mat settings the page lacks %q", want)
		}
	}
	if strings.Contains(page.body, `id="scan-model-sleep"`) {
		t.Error("sleep mat offered before it is configured")
	}
	fs.followed(fs.post("/admin/yow", v("yow_host", "scale.example")))
	fs.followed(fs.post("/admin/wsm02", v("wsm02_enabled", "1", "wsm02_host", "mat.example")))
	page = fs.get("/admin/scales/setup")
	for _, want := range []string{`data-wsm02="true"`, `data-wsm02-host="mat.example"`, `data-server-host="scale.example"`,
		`id="scan-model-sleep">Sleep mat (WSM02)</option>`} {
		if !strings.Contains(page.body, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if inline := regexp.MustCompile(`<script>| on[a-z]+="| style="`).FindString(page.body); inline != "" {
		t.Error("inline script or style", inline)
	}
	src := regexp.MustCompile(`src="(/static/device-setup\.js\?v=[0-9a-f]+)"`).FindStringSubmatch(page.body)
	if src == nil {
		t.Fatal("no script")
	}
	js := fs.get(src[1])
	if js.code != 200 {
		t.Fatalf("script: %d", js.code)
	}
	for _, want := range []string{"sleep.scan.start", "sleep.scan.stop", "sleep.connect", "sleep.disconnect", "sleep.probe",
		"sleep.install", "sleep.set_server", "sleep.wifi.join", "sleep.enroll", "sleep.complete", "scan-model-sleep", "snapshot.sleep"} {
		if !strings.Contains(js.body, want) {
			t.Errorf("the script lacks %q", want)
		}
	}
	if strings.Contains(js.body, "sleep.set_account") {
		t.Error("the browser script may not send the server-only account secret")
	}
}

func TestAnOwnersWizardShowsTheSleepMatFromTheBridgeStatus(t *testing.T) {
	fs := setupStack(t, "https://yow.example.com")
	fs.fail(answering(200, `{"enabled":true,"origin":"https://yow.example.com","wsm02Enabled":true,"wsm02Host":"mat.example"}`), "GET", "/bridge/status")
	page := fs.get(setupPage)
	contains(t, page.body, `data-wsm02="true"`, `data-wsm02-host="mat.example"`, `id="scan-model-sleep">Sleep mat (WSM02)</option>`)
}
