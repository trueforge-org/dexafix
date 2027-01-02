package frontend

import (
	"net/http"
	"net/http/cookiejar"
	"slices"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// adminPages are the pages of Admin that show a part of the one Admin call, with the cards of each.
var adminPages = []struct {
	path, label string
	cards       []string
}{
	{"/admin", "Overview", []string{"status"}},
	{"/admin/users", "Users", []string{"users"}},
	{"/admin/sign-in", "Sign-in", []string{"sign-in-rules", "providers"}},
	{"/admin/server", "Network", []string{"server-settings"}},
	{"/admin/email", "E-mail", []string{"email-settings"}},
	{"/admin/https", "HTTPS", []string{"tls-settings"}},
	{"/admin/integrations", "Integrations", []string{"withings"}},
	{"/admin/site", "Analytics", []string{"analytics-settings"}},
	{"/admin/audit", "Audit log", []string{"audit"}},
	{"/admin/logs", "Logs", []string{"log-filters", "log-entries"}},
}

func TestAdminIsSplitIntoPagesWithASideList(t *testing.T) {
	fs := newFaultStack(t)
	var all []string
	for _, p := range adminPages {
		all = append(all, p.cards...)
	}
	for _, p := range adminPages {
		res := fs.get(p.path)
		if res.code != http.StatusOK {
			t.Fatalf("%s: %d %s", p.path, res.code, res.body)
		}
		contains(t, res.body, `<nav class="side" aria-label="Admin">`,
			`<a href="`+p.path+`" class="active" aria-current="page">`+p.label+`</a>`,
			`<a href="/admin/households">Households</a>`, `<a href="/admin/firmware">Firmware</a>`,
			`<a href="/admin/scales/setup">Set-up</a>`, `<a href="/admin/workers">Workers</a>`)
		if n := strings.Count(res.body, "<h1"); n != 1 {
			t.Errorf("%s has %d h1", p.path, n)
		}
		for _, id := range all {
			if got := strings.Contains(res.body, `id="`+id+`"`); got != slices.Contains(p.cards, id) {
				t.Errorf("%s: card %s shown: %v", p.path, id, got)
			}
		}
		if got := strings.Contains(res.body, "Back to Admin"); got != (p.path != "/admin") {
			t.Errorf("%s: back link %v", p.path, got)
		}
	}
	for path, label := range map[string]string{
		"/admin/workers": "Workers", "/admin/scales": "Scales and mats", "/admin/scales/setup": "Set-up", "/admin/households": "Households",
		"/admin/firmware": "Firmware", "/admin/scale-observations": "Diagnostics",
		"/admin/withings-model": "Withings model", "/admin/status": "Status", "/admin/logs": "Logs",
	} {
		body := fs.get(path).body
		contains(t, body, `<nav class="side" aria-label="Admin">`, `<a href="`+path+`" class="active" aria-current="page"`, ">"+label+"</a>")
	}
	// The unsupported calls have no entry of their own: theirs is Diagnostics, with tabs.
	contains(t, fs.get("/admin/scale-unsupported-calls").body, `<a href="/admin/scale-observations" class="active" aria-current="true">Diagnostics</a>`,
		`<a href="/admin/scale-unsupported-calls" class="active" aria-current="page">Unsupported calls</a>`)
	contains(t, fs.get("/admin/users").body, `<a href="/admin" class="active" aria-current="true">Admin</a>`,
		`<a class="button secondary" href="/admin/users/1">Open<span class="sr-only"> root</span></a>`, `<summary>Add a user</summary>`)
}

func TestAdminPagesAreHiddenFromOthersAndAskForTheSecondStep(t *testing.T) {
	fs := newFaultStack(t)
	fs.followed(fs.post("/admin/users", v("username", "bob", "email", "bob@example.com", "password", testPassword)))
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	bob := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := bob.PostForm(fs.web.URL+"/login", v("email", "bob@example.com", "password", testPassword))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("sign-in of bob: %d", resp.StatusCode)
	}
	paths := []string{"/admin?edit=x", "/admin/users/1", "/admin/users/99", "/admin/households", "/admin/households/1", "/admin/scales", "/admin/scales/1", "/admin/sleep", "/admin/sleep/1", "/admin/scale-unsupported-calls", "/admin/scale-observations"}
	for _, p := range adminPages {
		paths = append(paths, p.path)
	}
	for _, p := range paths {
		req, _ := http.NewRequest("GET", fs.web.URL+p, nil)
		resp, err := bob.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s for a user: %d, want 404", p, resp.StatusCode)
		}
		if res := fs.anonymous("GET", p, nil); res.code != http.StatusSeeOther || res.header.Get("Location") != "/" {
			t.Errorf("%s for a visitor: %d", p, res.code)
		}
	}
	fs.fail(answering(http.StatusOK, `{"needed":true}`), "GET", "/admin/step-up")
	for _, p := range paths {
		if res := fs.get(p); res.code != http.StatusSeeOther || res.header.Get("Location") != "/admin/verify" {
			t.Errorf("%s without the second step: %d %q", p, res.code, res.header.Get("Location"))
		}
	}
}

func TestTheOldProviderEditAddressMovesToTheSignInPage(t *testing.T) {
	fs := newFaultStack(t)
	res := fs.get("/admin?edit=gh&msg=Saved.")
	if res.code != http.StatusMovedPermanently || res.header.Get("Location") != "/admin/sign-in?edit=gh&msg=Saved." {
		t.Errorf("%d %q", res.code, res.header.Get("Location"))
	}
}

func TestEveryAdminChangeAnswersOnThePageItsFormIsOn(t *testing.T) {
	fs := newFaultStack(t)
	fs.failAll(answering(http.StatusOK, `{"message":"Done."}`), guards...)
	for page, paths := range map[string][]string{
		"/admin/users": {"/admin/users", "/admin/users/2/delete"},
		"/admin/users/2": {"/admin/users/2/role", "/admin/users/2/strengthlevel", "/admin/users/2/strengthlevel-bulk",
			"/admin/users/2/withings-auto", "/admin/users/2/withings-verbose", "/admin/users/2/strengthlevel-push", "/admin/users/2/password",
			"/admin/users/2/2fa/delete", "/admin/users/2/reset-link", "/admin/users/2/priority", "/admin/users/2/email-confirm"},
		"/admin/sign-in":      {"/admin/signup", "/admin/share-signup", "/admin/verify-email", "/admin/password-login", "/admin/two-factor", "/admin/providers", "/admin/providers/x/delete"},
		"/admin/server":       {"/admin/server"},
		"/admin/email":        {"/admin/smtp", "/admin/smtp/test"},
		"/admin/https":        {"/admin/tls"},
		"/admin/integrations": {"/admin/withings", "/admin/yow", "/admin/yow/device-hosts"},
		"/admin/site":         {"/admin/analytics", "/admin/ads-txt"},
	} {
		for _, path := range paths {
			res := fs.post(path, v("priority", "5"))
			if got := res.header.Get("Location"); res.code != http.StatusSeeOther || got != page+"?"+apiclient.FlashQuery("Done.") {
				t.Errorf("%s: %d %q, want %s", path, res.code, got, page)
			}
		}
	}
}
