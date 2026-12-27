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
		`href="/u/1/households/7">&larr; Home`, "device-setup.js", "Only an administrator can install it.", "Download the DexaFix bridge", "github.com/trueforge-org/dexafix/releases", "How to install the bridge", "/docs/user/yow-scales#yow-owner-setup")
	for _, absent := range []string{`id="image"`, `id="upload-form"`, `id="invite-household"`, "Scales page"} {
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
	if res := fs.postJSON("/bridge/invitations", `{"household_id":0,"current":"wrong password"}`); res.code != http.StatusUnprocessableEntity {
		t.Fatalf("wrong password: %d %s", res.code, res.body)
	}
	res = fs.postJSON("/bridge/invitations", `{"household_id":0,"current":"`+testPassword+`"}`)
	if res.code != http.StatusOK || !strings.Contains(res.body, `"token"`) {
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

func TestTheWizardOpenedByThePhoneApp(t *testing.T) {
	const challenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	fs := setupStack(t, "https://yow.example.com")
	res := fs.get(setupPage + "?app=" + challenge)
	contains(t, res.body, `data-app="`+challenge+`"`, `id="open-app"`, "Open in the DexaFix app", "replaces your other bridge for this household",
		`data-verify="/u/1/households/7/verify?back=setup&amp;app=`+challenge+`"`)
	for _, absent := range []string{`id="bridge-kind"`, `id="help-yow"`, "Download the DexaFix bridge"} {
		if strings.Contains(res.body, absent) {
			t.Errorf("the app's page has %q", absent)
		}
	}
	// Anything else is ignored.
	for _, query := range []string{"", "?app=", "?app=short", "?app=%3Cscript%3E" + challenge[8:]} {
		body := fs.get(setupPage + query).body
		contains(t, body, `id="bridge-kind"`)
		if strings.Contains(body, "data-app") || strings.Contains(body, "open-app") || strings.Contains(body, "&amp;app=") {
			t.Error(query, "is taken for the app")
		}
	}

	// The two-step code leads back to the app's page.
	fs.fail(answering(200, `{"need":false}`), "GET", "/users/1/step-up")
	for query, want := range map[string]string{"&app=" + challenge: setupPage + "?app=" + challenge, "&app=nonsense": setupPage} {
		if res := fs.get("/u/1/households/7/verify?back=setup" + query); res.code != http.StatusSeeOther || res.header.Get("Location") != want {
			t.Error(query, res.code, res.header.Get("Location"))
		}
	}
}
