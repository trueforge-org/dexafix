package frontend

import (
	"net/http"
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

func TestTheAdministratorsSleepWizardExplainsItsPrerequisites(t *testing.T) {
	fs := newScalesStack(t)
	fs.followed(fs.post("/u/1/households", v("name", "Home")))
	contains(t, fs.get("/admin/scales/setup").body, `<li id="step-item-1">Bridge</li>`)
	page := fs.get("/admin/scales/setup?kind=sleep")
	contains(t, page.body, "Sleep mat setup", `data-kind="sleep"`, `data-owner="false"`,
		`<li class="done">What</li>`, `<option value="WSM02" id="scan-model-sleep" selected>Sleep mat (WSM02)</option>`,
		"Before you set up a Sleep mat", `/admin/integrations#yow-settings`, `/admin/integrations#wsm02-settings`,
		`href="/admin/server#server-settings"`, "No DexaFix Base URL is set", "Turn YOW scales on and set the YOW public origin",
		"Sleep mat setup is not configured", "Accept Sleep mat traffic", "Choose a household you own below", "also for administrators",
		`href="/admin/scales/setup?kind=scale"`, "set up a scale instead", "Download the latest DexaFix bridge",
		"Manage it on the", `href="/admin/sleep"`)
	if strings.Contains(page.body, "You do not own") {
		t.Error("no household was chosen yet")
	}
	contains(t, fs.get("/admin/scales/setup?kind=scale").body, `<li class="done">What</li>`)

	fs.followed(fs.post("/admin/yow", v("yow_enabled", "1", "yow_public_origin", "https://yow.example.com")))
	contains(t, fs.get("/admin/scales/setup?kind=sleep").body, "Sleep mat setup is not configured")
	fs.followed(fs.post("/admin/wsm02", v("wsm02_enabled", "1", "wsm02_host", "mat.example")))
	contains(t, fs.get("/admin/scales/setup?kind=sleep&household=1").body, `data-owner="true"`, `<option value="1" selected>Home</option>`)
	// An administrator is not an owner of another household just by being an administrator.
	fs.fail(answering(200, `{"households":[{"id":1,"name":"Theirs","members":[{"user_id":1,"username":"root","name":"root","owner":false,"state":"active"},{"user_id":2,"username":"sam","name":"Sam","owner":true,"state":"active"}]}],"creation":"admins"}`), "GET", "/admin/households")
	contains(t, fs.get("/admin/scales/setup?kind=sleep&household=1").body, `data-owner="false"`, "You do not own Theirs", "also for administrators")
}

func TestTheOwnersSleepWizardNamesTheHouseholdAndShowsItsProgress(t *testing.T) {
	fs := setupStack(t, "https://yow.example.com")
	fs.fail(answering(200, `{"enabled":true,"origin":"https://yow.example.com","wsm02Enabled":true,"wsm02Host":"mat.example"}`), "GET", "/bridge/status")
	page := fs.get(setupPage + "?kind=sleep")
	contains(t, page.body, "Sleep mat setup", `data-kind="sleep"`, `data-owner="true"`,
		`<li class="done"><a href="/u/1/devices/add">What</a></li>`,
		`<li class="done"><a href="/u/1/devices/add?kind=sleep">Where</a></li>`,
		`id="adding-to"`, "Adding to Home.", `href="/u/1/devices/add?kind=sleep">Change</a>`,
		`data-verify="/u/1/households/7/verify?back=setup&amp;kind=sleep"`,
		"Before you set up a Sleep mat", "Ask your administrator to turn YOW scales on and set their public origin",
		"Ask your administrator to turn on Sleep mat traffic and set the Sleep mat hostname",
		"Ask your administrator to configure it",
		`<option value="WSM02" id="scan-model-sleep" selected>Sleep mat (WSM02)</option>`,
		"set up a scale instead", `href="/u/1/households/7/setup?kind=scale"`,
		"Download the latest DexaFix bridge", "How to start and use it",
		`id="finished"`, `href="/u/1/households/7#devices">Sleep mats on your household page</a>`)
	for _, absent := range []string{`/admin/integrations`, `/admin/server`, `/admin/sleep`} {
		if strings.Contains(page.body, absent) {
			t.Errorf("an owner page links to %q", absent)
		}
	}
	fs.fail(answering(200, `{"enabled":true,"origin":"https://yow.example.com"}`), "GET", "/bridge/status")
	contains(t, fs.get(setupPage+"?kind=sleep").body, "Sleep mat setup is not configured: Sleep mat traffic is off or no Sleep mat hostname is set")
	fs.withOrigin("")
	contains(t, fs.get(setupPage+"?kind=sleep").body, "A Sleep mat cannot be set up now")
	fs.fail(answering(200, memberHouseholdJSON), "GET", "/users/1/households/7")
	if res := fs.get(setupPage + "?kind=sleep"); res.code != http.StatusForbidden || !strings.Contains(res.body, "Only an owner of this household can add a Sleep mat.") {
		t.Fatalf("a member: %d %s", res.code, res.body)
	}
}
