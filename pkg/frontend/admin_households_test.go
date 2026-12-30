package frontend

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestAnAdministratorRunsHouseholdsFromTheAdminPage(t *testing.T) {
	fs := newFaultStack(t)
	contains(t, fs.get("/admin/households").body, "There is no household yet", `value="admins" selected`)
	fs.followed(fs.post("/admin/users", v("username", "sam", "email", "sam@example.com", "password", testPassword)))

	page := fs.followed(fs.post("/admin/households", v("name", "Home", "first_owner", " sam ")))
	contains(t, page.body, "The household was created.", `href="/admin/households/1"`, `<span class="badge">sam</span>`)
	contains(t, fs.get("/admin/households/1").body, `id="household-1"`, "All households")
	contains(t, fs.followed(fs.post("/admin/households", v("name", "Other", "first_owner", "nobody"))).body, "There is no user with that username")

	const members = "/admin/households/1/members"
	contains(t, fs.followed(fs.post(members, v("do", "add", "login", " root "))).body, "The member was added.")
	page = fs.followed(fs.post(members, v("do", "owner", "member", "1")))
	contains(t, page.body, "The owners were saved.", "root (owner)")
	contains(t, fs.followed(fs.post(members, v("do", "not-owner", "member", "1"))).body, "The owners were saved.")
	contains(t, fs.followed(fs.post(members, v("do", "owner", "member", "99"))).body, "the person is not an active member")
	contains(t, fs.followed(fs.post(members, v("do", "remove", "member", "1"))).body, "The member was removed.")
	contains(t, fs.followed(fs.post(members, v("do", "invite", "login", "root"))).body, "If that user exists, they have been invited.", "root (pending)")
	contains(t, fs.followed(fs.post(members, v("do", "cancel", "login", "root"))).body, "it was withdrawn")

	contains(t, fs.followed(fs.post("/admin/households/1", v("name", "Cabin"))).body, "The household was saved.", "<h2>Cabin</h2>")
	page = fs.followed(fs.post("/admin/households/settings", v("creation", "users")))
	contains(t, page.body, "The household settings were saved.", `value="users" selected`)
	contains(t, fs.followed(fs.post("/admin/households/1/delete", nil)).body, "The household was deleted.", "There is no household yet")
	for _, p := range []string{"/admin/households/1", "/admin/households/x"} {
		if res := fs.get(p); res.code != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.code)
		}
	}
}

const adminHouseholdsJSON = `{"creation":"users","households":[
 {"id":7,"name":"Home <b>","no_owner":true,"members":[{"user_id":2,"username":"sam","name":"Sam","owner":false,"state":"declined"}],
  "scales":[{"device_id":4,"label":"Bathroom","enabled":false},{"device_id":5,"label":"Hall","enabled":true}]},
 {"id":8,"name":"Empty","no_owner":true,"members":[],"scales":[]}]}`

func TestTheAdminHouseholdsPageWarnsAboutAHouseholdWithoutAnOwner(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, adminHouseholdsJSON), "GET", "/admin/households")
	contains(t, fs.get("/admin/households").body, `<a href="/admin/households/7">Home &lt;b&gt;</a> has no owner`, "No owner</span>", "2 scales", "0 scales")
	contains(t, fs.get("/admin/households/7").body, "This household has no owner.", "Sam (declined)", `href="/admin/scales/4">Bathroom</a> (off)`)
	contains(t, fs.get("/admin/households/8").body, "Nobody is in this household", "No scale.")
}

func TestEveryAdminHouseholdCallIsGuardedAndReportsFailures(t *testing.T) {
	fs := newFaultStack(t)
	calls := []struct {
		method, path, backend string
		form                  url.Values
	}{
		{"GET", "/admin/households", "GET /admin/households", nil},
		{"GET", "/admin/households/1", "GET /admin/households", nil},
		{"POST", "/admin/households", "POST /admin/households", v("name", "x")},
		{"POST", "/admin/households/settings", "POST /admin/households/settings", v("creation", "users")},
		{"POST", "/admin/households/1", "POST /admin/households/1", v("name", "x")},
		{"POST", "/admin/households/1/delete", "DELETE /admin/households/1", nil},
		{"POST", "/admin/households/1/members", "POST /admin/households/1/members", v("do", "remove", "member", "1")},
	}
	for _, c := range calls {
		t.Run(c.method+" "+c.path, func(t *testing.T) {
			fs.heal()
			method, path, _ := strings.Cut(c.backend, " ")
			send := func() result {
				if c.method == "GET" {
					return fs.get(c.path)
				}
				return fs.post(c.path, c.form)
			}
			if res := fs.anonymous(c.method, c.path, c.form); res.code == http.StatusOK {
				t.Error("an anonymous visitor was answered")
			}
			fs.fail(serverError, method, path)
			if res := send(); res.code != http.StatusServiceUnavailable {
				t.Errorf("%d %s", res.code, res.body)
			}
			if c.method == "POST" {
				fs.fail(answering(403, `{"code":"step_up_required","error":"enter a verification code first"}`), method, path)
				if res := send(); res.header.Get("Location") != "/admin/verify" {
					t.Errorf("step-up: %d %q", res.code, res.header.Get("Location"))
				}
			}
		})
	}
	fs.heal()
	for _, p := range []string{"/admin/households/x", "/admin/households/x/delete", "/admin/households/x/members"} {
		if res := fs.post(p, nil); res.code != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.code)
		}
	}
}
