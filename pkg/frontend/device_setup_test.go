package frontend

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

func TestTheScaleSetupPageSaysSoWhenTheServerHasNoYowSupport(t *testing.T) {
	fs := newFaultStack(t)
	res := fs.get("/admin/scales/setup")
	if res.code != http.StatusOK || !strings.Contains(res.body, "without support for scales") || strings.Contains(res.body, "device-setup.js") {
		t.Fatalf("%d %s", res.code, res.body)
	}
	if res := fs.anonymous("GET", "/admin/scales/setup", nil); res.code == http.StatusOK {
		t.Fatal("an anonymous visitor saw the wizard")
	}
}

func TestTheScaleSetupPageIsFilledFromTheYowSettings(t *testing.T) {
	fs := newScalesStack(t)
	page := fs.get("/admin/scales/setup")
	if page.code != http.StatusOK || !strings.Contains(page.body, `data-enabled="false"`) || !strings.Contains(page.body, "Turn YOW scales on") {
		t.Fatalf("%d %s", page.code, page.body)
	}
	fs.followed(fs.post("/admin/yow", v("yow_enabled", "1", "yow_public_origin", "http://yow.example.com:8090")))
	page = fs.get("/admin/scales/setup")
	for _, want := range []string{`data-enabled="true"`, `id="server-host" value="yow.example.com"`, `value="http" selected`, `href="/admin/scales/setup" class="active"`,
		`<option value="WBS03">Body on firmware 551 (Bluetooth Classic)</option>`} {
		if !strings.Contains(page.body, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	// The policy lets the script and its socket talk to this site only, so nothing may be inline.
	if csp := page.header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'; script-src 'self'") || strings.Contains(csp, "connect-src") {
		t.Error("policy", csp)
	}
	if inline := regexp.MustCompile(`<script>| on[a-z]+="| style="`).FindString(page.body); inline != "" {
		t.Error("inline script or style", inline)
	}
	src := regexp.MustCompile(`src="(/static/device-setup\.js\?v=[0-9a-f]+)"`).FindStringSubmatch(page.body)
	if src == nil {
		t.Fatal("no script")
	}
	js := fs.get(src[1])
	if js.code != http.StatusOK || strings.Contains(js.body, "innerHTML") || strings.Contains(js.body, "localStorage") {
		t.Error("script", js.code)
	}
	// The server makes the firmware, and there is one bridge program to choose from.
	contains(t, js.body, "Preparing the firmware.")
	for _, gone := range []string{"bridge-kind", "help-yow", "Saving a copy"} {
		if strings.Contains(js.body, gone) {
			t.Errorf("the script still has %q", gone)
		}
	}
	if res := fs.get("/admin/scales"); !strings.Contains(res.body, `href="/admin/scales/setup"`) {
		t.Error("the Scales page does not link to the wizard")
	}
}

func TestTheScaleSetupPageSaysTheBackendIsUnavailableWhenItFails(t *testing.T) {
	fs := newScalesStack(t)
	fs.failAll(serverError, guards...)
	if res := fs.get("/admin/scales/setup"); res.code != http.StatusServiceUnavailable {
		t.Fatalf("%d %s", res.code, res.body)
	}
}

func TestTheServerSuggestedForAScale(t *testing.T) {
	for name, c := range map[string]struct {
		origin, host, want, transport string
	}{
		"from the origin, without its port": {"https://yow.example.com:8443", "other.example", "yow.example.com", "https"},
		"a plain origin":                    {"http://203.0.113.5", "", "203.0.113.5", "http"},
		"else the YOW host":                 {"", "yow.example.com:443", "yow.example.com", "https"},
		"a YOW host without a port":         {"", "yow.example.com", "yow.example.com", "https"},
		"an IPv6 host":                      {"", "[2001:db8::1]", "2001:db8::1", "https"},
		"nothing set":                       {"", "", "", "https"},
	} {
		v := scaleSetup(apiclient.YOWView{PublicOrigin: c.origin, Host: c.host}, "UTC")
		if v.Host != c.want || v.Transport != c.transport || v.TimeZone != "UTC" {
			t.Error(name, v.Host, v.Transport)
		}
	}
}

// The administrator's wizard lists the recipes the backend ships, over the network.
func TestTheAdminWizardOffersTheShippedRecipes(t *testing.T) {
	fs := newScalesStack(t)
	page := fs.get("/admin/scales/setup")
	if page.code != http.StatusOK {
		t.Fatalf("%d %s", page.code, page.body)
	}
	for _, want := range []string{`id="recipe-choice"`, `id="firmware-recipe"`, `value="1311/yow103"`, `data-model="WBS13"`,
		`data-default="true"`, "YOW release 103 (1311/yow103)", "not been released or tested on hardware"} {
		if !strings.Contains(page.body, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	fs.fail(serverError, "GET", "/bridge/recipes")
	if res := fs.get("/admin/scales/setup"); res.code != http.StatusServiceUnavailable {
		t.Fatalf("%d %s", res.code, res.body)
	}
}

// The wizard's script runs against the rendered pages with a fake bridge
// (testdata/device_setup_harness.js) where Node is installed.
func TestTheWizardScriptRunsTheStepsInOrder(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	admin := newScalesStack(t)
	admin.followed(admin.post("/admin/yow", v("yow_enabled", "1", "yow_public_origin", "https://yow.example.com")))
	admin.followed(admin.post("/admin/wsm02", v("wsm02_enabled", "1", "wsm02_host", "mat.example")))
	adminPage := admin.get("/admin/scales/setup")
	admin.followed(admin.post("/u/1/households", v("name", "Home")))
	sleepAdminPage := admin.get("/admin/scales/setup?kind=sleep&household=1")
	// The same server answers as an owner's household would.
	admin.fail(answering(200, ownedHouseholdJSON), "GET", "/users/1/households/7")
	admin.withOrigin("https://yow.example.com")
	ownerPage := admin.get(setupPage)
	admin.fail(answering(200, `{"enabled":true,"origin":"https://yow.example.com","wsm02Enabled":true,"wsm02Host":"mat.example"}`), "GET", "/bridge/status")
	sleepOwnerPage := admin.get(setupPage + "?kind=sleep")
	dir := t.TempDir()
	args := []string{"testdata/device_setup_harness.js", "static/device-setup.js"}
	for name, res := range map[string]result{"admin.html": adminPage, "owner.html": ownerPage, "sleep-admin.html": sleepAdminPage, "sleep-owner.html": sleepOwnerPage} {
		if res.code != http.StatusOK {
			t.Fatalf("%s: %d %s", name, res.code, res.body)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(res.body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	args = append(args, filepath.Join(dir, "admin.html"), filepath.Join(dir, "owner.html"),
		filepath.Join(dir, "sleep-admin.html"), filepath.Join(dir, "sleep-owner.html"))
	out, err := exec.Command(node, args...).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "all checks passed") {
		t.Fatalf("%v\n%s", err, out)
	}
}
