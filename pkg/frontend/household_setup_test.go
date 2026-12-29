package frontend

import (
	"net/http"
	"strings"
	"testing"
)

const setupPage = "/u/1/households/7/setup"

func (fs *faultStack) postJSON(path, body string) result {
	fs.t.Helper()
	req, _ := http.NewRequest("POST", fs.web.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return fs.do(req)
}

func setupStack(t *testing.T, origin string) *faultStack {
	t.Helper()
	fs := newFaultStack(t)
	fs.fail(answering(200, ownedHouseholdJSON), "GET", "/users/1/households/7")
	fs.withOrigin(origin)
	return fs
}

func (fs *faultStack) withOrigin(origin string) {
	fs.fail(answering(200, `{"enabled":true,"origin":"`+origin+`"}`), "GET", "/bridge/status")
}

func TestAnOwnersWizardTakesTheServerFromTheOriginAndOffersNothingTheyMayNotDo(t *testing.T) {
	fs := setupStack(t, "https://yow.example.com")
	res := fs.get(setupPage)
	contains(t, res.body, `data-admin="false"`, `data-household="7"`, `data-enabled="true"`, `data-verify="/u/1/households/7/verify?back=setup"`,
		`id="server-host" value="yow.example.com" autocomplete="off" spellcheck="false" required readonly`,
		`<select id="server-transport" disabled>`, `value="https" selected`, "speak only plain HTTP",
		`href="/u/1/households/7">&larr; Home`, "device-setup.js", "Only an administrator can install it.", "Download the DexaFix bridge", "github.com/trueforge-org/dexafix/releases", "How to start and use it", "/docs/user/yow-scales#yow-owner-setup")
	// There is one bridge program, so no choice of it and its help is always shown.
	contains(t, res.body, `id="help-dexafix" class="help"`)
	for _, absent := range []string{`id="image"`, `id="upload-form"`, `id="invite-household"`, "Scales page", `id="bridge-kind"`, `id="help-yow"`} {
		if strings.Contains(res.body, absent) {
			t.Errorf("an owner sees %q", absent)
		}
	}

	fs.withOrigin("http://yow.example.com:8090")
	res = fs.get(setupPage)
	contains(t, res.body, `id="server-host" value="yow.example.com"`, `value="http" selected`)
	if strings.Contains(res.body, "speak only plain HTTP") || strings.Contains(res.body, "Scales cannot be set up now") {
		t.Error("a warning for an http origin")
	}

	fs.withOrigin("")
	contains(t, fs.get(setupPage).body, "Scales cannot be set up now")
}

// The wizard lists the firmware recipes, filtered by the model in the browser; a server without
// any or that cannot say leaves the page usable or shows the failure.
func TestTheOwnersWizardOffersTheFirmwareRecipes(t *testing.T) {
	fs := setupStack(t, "https://yow.example.com")
	fs.fail(answering(200, `{"recipes":[
	 {"model":"WBS13","code":"WBS13","modelLabel":"Body Smart (WBS13)","reference":"1311/yow103","label":"YOW release 103","description":"The current release","stockVersion":1311,"version":103,"releaseStatus":"released","default":true},
	 {"model":"WBS13","code":"WBS13","modelLabel":"Body Smart (WBS13)","reference":"1311/test","label":"A test","description":"It&#39;s <b>not</b> done","stockVersion":1311,"version":100,"releaseStatus":"candidate"}]}`), "GET", "/bridge/recipes")
	res := fs.get(setupPage)
	contains(t, res.body, `id="recipe-choice"`, `id="firmware-recipe"`, `value="1311/yow103"`, `value="1311/test"`,
		`data-model="WBS13"`, `data-description="The current release"`, `data-default="true"`, `data-status="candidate"`,
		"not been released or tested on hardware", "YOW release 103 (1311/yow103)")
	if strings.Contains(res.body, "<b>not</b>") {
		t.Error("the description is not escaped")
	}
	fs.fail(answering(404, `{"code":"not_found","error":"not found"}`), "GET", "/bridge/recipes")
	res = fs.get(setupPage)
	contains(t, res.body, "device-setup.js")
	if strings.Contains(res.body, `id="recipe-choice"`) {
		t.Error("a recipe list without recipes")
	}
	fs.fail(serverError, "GET", "/bridge/recipes")
	if res := fs.get(setupPage); res.code != http.StatusServiceUnavailable {
		t.Fatalf("%d %s", res.code, res.body)
	}
}

func TestAnOwnersWizardIsForTheOwnersOfThatHousehold(t *testing.T) {
	fs := setupStack(t, "https://yow.example.com")
	if res := fs.anonymous("GET", setupPage, nil); res.code == http.StatusOK {
		t.Fatal("an anonymous visitor saw the wizard")
	}
	fs.fail(answering(200, memberHouseholdJSON), "GET", "/users/1/households/7")
	if res := fs.get(setupPage); res.code != http.StatusForbidden || !strings.Contains(res.body, "Only an owner of this household") {
		t.Fatalf("a member: %d %s", res.code, res.body)
	}
	fs.fail(answering(404, `{"code":"not_found","error":"not found"}`), "GET", "/users/1/households/7")
	if res := fs.get(setupPage); res.code != http.StatusNotFound {
		t.Fatalf("a stranger: %d", res.code)
	}
	fs.fail(answering(200, ownedHouseholdJSON), "GET", "/users/1/households/7")
	fs.fail(serverError, "GET", "/bridge/status")
	if res := fs.get(setupPage); res.code != http.StatusServiceUnavailable {
		t.Fatalf("%d", res.code)
	}
	fs.fail(answering(404, `{"code":"not_found","error":"not found"}`), "GET", "/bridge/status")
	res := fs.get(setupPage)
	contains(t, res.body, "without support for scales")
	if strings.Contains(res.body, "device-setup.js") {
		t.Error("a wizard without YOW support")
	}
}

func TestTheOwnersServerIsTheOrigin(t *testing.T) {
	for origin, want := range map[string][2]string{
		"https://yow.example.com":     {"yow.example.com", "https"},
		"https://yow.example.com:443": {"yow.example.com", "https"},
		// The bridge refuses a server with a port, and a scale has its own (443 or 80).
		"https://yow.example.com:8443": {"yow.example.com", "https"},
		"http://203.0.113.5:80":        {"203.0.113.5", "http"},
		"":                             {"", ""},
		"nonsense":                     {"", ""},
	} {
		if host, transport := ownerServer(origin); host != want[0] || transport != want[1] {
			t.Error(origin, host, transport)
		}
	}
}

func TestTheAdministratorsWizardChoosesAHousehold(t *testing.T) {
	fs := newScalesStack(t)
	fs.followed(fs.post("/u/1/households", v("name", "Home")))
	res := fs.get("/admin/scales/setup")
	contains(t, res.body, `data-admin="true"`, `data-household="0"`, `data-verify="/admin/verify"`, `<option value="0">No household</option>`,
		">Home</option>", `id="upload-form"`, `id="image"`, `<select id="server-transport">`)
	// The address names the household whose bridge the wizard is about; an unknown one is none.
	contains(t, fs.get("/admin/scales/setup?household=1").body, `data-household="1"`, `<option value="1" selected>Home</option>`)
	contains(t, fs.get("/admin/scales/setup?household=99").body, `data-household="0"`)
	fs.fail(serverError, "GET", "/admin/households")
	if res := fs.get("/admin/scales/setup"); res.code != http.StatusServiceUnavailable {
		t.Fatalf("%d %s", res.code, res.body)
	}
}

// The routes of the wizard, through the web process to a real api.
func TestTheWizardsCallsReachTheOwnBridge(t *testing.T) {
	fs := newScalesStack(t)
	fs.followed(fs.post("/admin/yow", v("yow_enabled", "1", "yow_public_origin", "http://yow.example.com")))
	res := fs.get("/bridge/status")
	if res.code != http.StatusOK || !strings.Contains(res.body, `"enabled":true`) || !strings.Contains(res.body, `"origin":"http://yow.example.com"`) {
		t.Fatalf("status: %d %s", res.code, res.body)
	}
	// The invitation names the Base URL, which has to be there.
	res = fs.postJSON("/bridge/invitations", `{"household_id":0}`)
	if res.code != http.StatusBadRequest || !strings.Contains(res.body, "set the public address") {
		t.Fatalf("invitation without a base URL: %d %s", res.code, res.body)
	}
	fs.followed(fs.post("/admin/server", v("base_url", fs.web.URL)))
	res = fs.postJSON("/bridge/invitations", `{"household_id":0}`)
	if res.code != http.StatusOK || !strings.Contains(res.body, `"token"`) || !strings.Contains(res.body, `"type":"dexafix"`) || !strings.Contains(res.body, `"server":"`+fs.web.URL+`"`) || strings.Contains(res.body, `"kind"`) {
		t.Fatalf("invitation: %d %s", res.code, res.body)
	}
	res = fs.postJSON("/bridge/commands", `{"id":"a","operationId":"b","name":"device.probe","parameters":{},"replyTo":"u1-x"}`)
	if res.code != http.StatusConflict || !strings.Contains(res.body, `"error"`) {
		t.Fatalf("command: %d %s", res.code, res.body)
	}
	if res := fs.postJSON("/bridge/revoke", `{}`); res.code != http.StatusNotFound {
		t.Fatalf("revoke without a pairing: %d %s", res.code, res.body)
	}

	fs.fail(answering(202, `{"accepted":true,"id":"a","operationId":"b"}`), "POST", "/bridge/commands")
	if res := fs.postJSON("/bridge/commands", `{}`); res.code != http.StatusAccepted {
		t.Fatalf("%d %s", res.code, res.body)
	}
	fs.fail(answering(200, `{}`), "POST", "/bridge/revoke")
	if res := fs.postJSON("/bridge/revoke", `{}`); res.code != http.StatusOK || !strings.Contains(res.body, `"revoked":true`) {
		t.Fatalf("%d %s", res.code, res.body)
	}
	fs.fail(answering(403, `{"code":"step_up_required","error":"enter a verification code first"}`), "POST", "/bridge/commands")
	if res := fs.postJSON("/bridge/commands", `{}`); res.code != http.StatusForbidden || !strings.Contains(res.body, `"code":"step_up_required"`) {
		t.Fatalf("step-up: %d %s", res.code, res.body)
	}

	// Every route of one bridge takes the household from the query, and nothing else for one.
	for _, q := range []string{"?household=x", "?household=-1", "?household=1&household=2"} {
		if res := fs.get("/bridge/status" + q); res.code != http.StatusBadRequest {
			t.Errorf("status %s: %d", q, res.code)
		}
		for _, p := range []string{"/bridge/commands", "/bridge/revoke"} {
			if res := fs.postJSON(p+q, `{}`); res.code != http.StatusBadRequest {
				t.Errorf("%s%s: %d", p, q, res.code)
			}
		}
	}

	for _, p := range []string{"/bridge/invitations", "/bridge/commands", "/bridge/revoke"} {
		if res := fs.anonymous("POST", p, nil); res.code != http.StatusSeeOther {
			t.Errorf("anonymous %s: %d", p, res.code)
		}
		req, _ := http.NewRequest("POST", fs.web.URL+p, strings.NewReader(`{}`))
		req.Header.Set("Origin", "https://evil.example")
		if res := fs.do(req); res.code != http.StatusForbidden {
			t.Errorf("cross-origin %s: %d", p, res.code)
		}
	}
	if res := fs.anonymous("GET", "/bridge/status", nil); res.code != http.StatusSeeOther {
		t.Errorf("anonymous status: %d", res.code)
	}
}
