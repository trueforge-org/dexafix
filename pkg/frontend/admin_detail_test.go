package frontend

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

func TestTheUserPageShowsThePermissionsAndTheResetLink(t *testing.T) {
	fs := newFaultStack(t)
	fs.followed(fs.post("/admin/users", v("username", "bob", "email", "bob@example.com", "password", testPassword)))
	page := fs.get("/admin/users/2")
	contains(t, page.body, "All users", "<h3>Sign-in</h3>", "<h3>Withings</h3>", "<h3>Strength Level</h3>",
		`action="/admin/users/2/role"`, `action="/admin/users/2/password"`, `action="/admin/users/2/reset-link"`,
		`action="/admin/users/2/priority"`, "Delete this user", `data-confirm="Delete bob and all their data? This cannot be undone."`)
	if strings.Contains(page.body, "strengthlevel-bulk") || strings.Contains(page.body, "strengthlevel-push") {
		t.Error("what needs Strength Level sync is offered without it")
	}
	page = fs.followed(fs.post("/admin/users/2/strengthlevel", v("enabled", "1")))
	contains(t, page.body, `action="/admin/users/2/strengthlevel-bulk"`, `action="/admin/users/2/strengthlevel-push"`, "Disable Strength Level sync")
	if self := fs.get("/admin/users/1").body; strings.Contains(self, "Delete this user") {
		t.Error("the administrator is offered to delete themself")
	}
	res := fs.post("/admin/users/2/reset-link", nil)
	if res.code != http.StatusOK || res.header.Get("Location") != "" {
		t.Fatalf("reset link: %d %s", res.code, res.body)
	}
	contains(t, res.body, `id="reset-link"`, "Copy this link now.", `id="permissions"`)
	m := regexp.MustCompile(`/password/reset\?t=([0-9a-f]{64})`).FindStringSubmatch(res.body)
	if m == nil {
		t.Fatal("the reset link is missing its token")
	}
	if token := m[1]; strings.Contains(res.header.Get("Location"), token) || strings.Contains(fs.get("/admin/users/2").body, token) || strings.Contains(fs.get("/admin/users/2").body, `id="reset-link"`) {
		t.Error("the reset link is not kept to the response that made it")
	}
	for _, p := range []string{"/admin/users/99", "/admin/users/x"} {
		if res := fs.get(p); res.code != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.code)
		}
	}
	// A link for a user who is not in the list any more has no page to be shown on.
	fs.fail(answering(200, `{"reset_link":{}}`), "POST", "/admin/users/99/reset-link")
	if res := fs.post("/admin/users/99/reset-link", nil); res.code != http.StatusNotFound {
		t.Errorf("%d %s", res.code, res.body)
	}
}

func TestTheOverviewListsWhatNeedsAttention(t *testing.T) {
	fs := newFaultStack(t)
	if body := fs.get("/admin").body; strings.Contains(body, `id="attention"`) {
		t.Error("nothing needs attention")
	}
	fs.fail(answering(200, adminHouseholdsJSON), "GET", "/admin/households")
	fs.fail(answering(200, `[{"id":3,"label":"Loose"},{"id":4,"label":"Bound","household_id":7}]`), "GET", "/admin/yow/scales")
	body := fs.get("/admin").body
	contains(t, body, `id="attention"`, `<a href="/admin/households/7">Home &lt;b&gt;</a> has no owner`, `<a href="/admin/scales/3">Loose</a> is in no household`)
	if strings.Contains(body, "Bound") || strings.Contains(body, "could not be checked") {
		t.Error("too much needs attention")
	}
	// The overview is shown without the lists that fail.
	fs.heal()
	for _, path := range []string{"/admin/households", "/admin/yow/scales"} {
		fs.fail(serverError, "GET", path)
		res := fs.get("/admin")
		if res.code != http.StatusOK {
			t.Fatalf("%s: %d", path, res.code)
		}
		contains(t, res.body, "Server status", "could not be checked")
		fs.heal()
	}
}

func TestChangesOfAMatAndAHouseholdReturnToTheirPage(t *testing.T) {
	fs := newFaultStack(t)
	fs.failAll(answering(http.StatusOK, `{"message":"Done."}`), guards...)
	window := v("from", "2026-02-28T22:00:00Z", "to", "2026-03-01T05:00:00Z", "member", "1")
	for _, c := range []struct {
		path, to string
		form     url.Values
	}{
		{"/admin/sleep/5", "/admin/sleep/5", nil},
		{"/admin/sleep/5/settings", "/admin/sleep/5", nil},
		{"/admin/sleep/5/sleeper", "/admin/sleep/5", v("member", "1")},
		{"/admin/sleep/5/unassigned/claim", "/admin/sleep/5", window},
		{"/admin/sleep/5/unassigned/delete", "/admin/sleep/5", window},
		{"/admin/sleep/5/maintenance", "/admin/sleep/5", v("action", "reboot")},
		{"/admin/sleep/5/delete", "/admin/scales", nil},
		{"/admin/households", "/admin/households", v("name", "x")},
		{"/admin/households/settings", "/admin/households", v("creation", "users")},
		{"/admin/households/1", "/admin/households/1", v("name", "x")},
		{"/admin/households/1/members", "/admin/households/1", v("do", "remove", "member", "1")},
		{"/admin/households/1/delete", "/admin/households", nil},
		{"/admin/scales/1/household", "/admin/scales/1", v("household", "1")},
		{"/admin/scales/bridges/h/revoke", "/admin/scales", nil},
	} {
		res := fs.post(c.path, c.form)
		want := c.to + "?" + apiclient.FlashQuery("Done.")
		if c.path == "/admin/scales/bridges/h/revoke" {
			want = c.to + "?" + apiclient.FlashQuery("The pairing was ended.")
		}
		if got := res.header.Get("Location"); res.code != http.StatusSeeOther || got != want {
			t.Errorf("%s: %d %q, want %q", c.path, res.code, got, want)
		}
	}
	// The scale's own changes, with the answers of its endpoints.
	for _, c := range []struct{ path, to string }{
		{"/admin/scales/1", "/admin/scales/1"}, {"/admin/scales/1/slots", "/admin/scales/1"},
		{"/admin/scales/1/capture", "/admin/scales/1"}, {"/admin/scales/1/delete", "/admin/scales"},
		{"/admin/scales/enroll", "/admin/scales"},
	} {
		res := fs.post(c.path, v("record", "{}"))
		if got := res.header.Get("Location"); res.code != http.StatusSeeOther || got != c.to+"?"+apiclient.FlashQuery("Done.") {
			t.Errorf("%s: %d %q, want %s", c.path, res.code, got, c.to)
		}
	}
}
