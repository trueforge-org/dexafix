package mainbackend

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/frontend"
)

// The household pages as a browser uses them, against the real api.

// visitor follows a change to the page it leads back to and returns that page.
func visitor(t *testing.T, c *http.Client, base, path string, form url.Values) string {
	t.Helper()
	resp := post(t, c, base+path, form)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("%s: %d", path, resp.StatusCode)
	}
	code, page := body(t, c, base+resp.Header.Get("Location"))
	if code != http.StatusOK {
		t.Fatalf("%s led to %s: %d %s", path, resp.Header.Get("Location"), code, page)
	}
	return page
}

func shows(t *testing.T, page string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(page, w) {
			t.Errorf("the page lacks %q", w)
		}
	}
}

func TestAHouseholdIsMadeJoinedAndLeftThroughThePages(t *testing.T) {
	ts, root, _ := newAuthServer(t)
	signup(t, ts, root, "root")
	sam := noRedirectClient()
	signup(t, ts, sam, "sam")

	if _, page := body(t, sam, ts.URL+"/u/2/households"); strings.Contains(page, "Create household") {
		t.Error("only an administrator may create a household by default")
	}
	shows(t, visitor(t, root, ts.URL, "/u/1/households", url.Values{"name": {"Home"}}), "<h1>Home</h1>", "The household was created.")
	shows(t, visitor(t, root, ts.URL, "/u/1/households/1/members", url.Values{"do": {"invite"}, "login": {"sam@example.com"}}), inviteSent)

	_, page := body(t, sam, ts.URL+"/u/2/households")
	// What the page asks consent for is what the invitation's notice says.
	shows(t, html.UnescapeString(page), "Invitation to Home", "root invited you", strings.TrimPrefix(consentText, ". "))
	shows(t, visitor(t, sam, ts.URL, "/u/2/households/1/answer", url.Values{"action": {"accept"}}), "You joined the household.", `href="/u/2/households/1"`)
	if code, _ := body(t, sam, ts.URL+"/u/2/households/1"); code != http.StatusOK {
		t.Fatal("a member does not see the household", code)
	}
	if resp := post(t, sam, ts.URL+"/u/2/households/1", url.Values{"name": {"Mine"}}); resp.StatusCode != http.StatusForbidden {
		t.Error("a member renamed the household", resp.StatusCode)
	}

	change := url.Values{"do": {"owner"}, "member": {"2"}}
	shows(t, visitor(t, root, ts.URL, "/u/1/households/1/members", change), "The owners were saved.", `name="do" value="not-owner"><input type="hidden" name="member" value="2">`)
	shows(t, visitor(t, root, ts.URL, "/u/1/households/1", url.Values{"name": {"Cabin"}}), "<h1>Cabin</h1>")
	shows(t, visitor(t, root, ts.URL, "/u/1/households/1/leave", nil), "You left the household.", "You are not in a household")
	shows(t, visitor(t, sam, ts.URL, "/u/2/households/1/delete", nil), "The household was deleted.", "You are not in a household")
}

func TestAnOwnerKeepsAScaleThroughTheHouseholdPage(t *testing.T) {
	r, alex, sam, _ := home(t)
	f, err := frontend.NewFrontend(r.api)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	f.DisableLimits()
	ts := httptest.NewServer(f.Handler())
	t.Cleanup(ts.Close)
	browser := func(name string) *http.Client {
		c := noRedirectClient()
		c.Transport = cookieTransport{&http.Cookie{Name: sessionCookie, Value: "session-of-" + name + "-0123456789abcdef"}}
		return c
	}
	owner := browser("alex")
	base := "/u/" + strconv.FormatInt(alex.ID, 10) + "/households/" + strconv.FormatInt(r.house, 10)
	scale := base + "/devices/" + strconv.FormatInt(r.scale, 10)

	own := "/u/" + strconv.FormatInt(alex.ID, 10) + "/scales/" + strconv.FormatInt(r.scale, 10)
	_, page := body(t, owner, ts.URL+base)
	shows(t, page, "Bathroom", "Add a device", `href="`+own+`"`)
	_, page = body(t, owner, ts.URL+own)
	shows(t, page, "Bathroom", `action="`+scale+`"`, `action="`+scale+`/delete"`)
	_, page = body(t, browser("sam"), ts.URL+"/u/"+strconv.FormatInt(sam.ID, 10)+"/households/"+strconv.FormatInt(r.house, 10))
	shows(t, page, "Bathroom", "You see the owners and yourself")

	shows(t, visitor(t, owner, ts.URL, scale, url.Values{"label": {"Hall"}, "time_zone": {"Europe/Amsterdam"}}),
		"The scale was saved.", `value="Hall"`, `value="Europe/Amsterdam"`)
	if d, err := r.st.GetSharedDevice(context.Background(), r.scale); err != nil || d.Enabled {
		t.Error("the scale was not switched off", d, err)
	}
	shows(t, visitor(t, owner, ts.URL, scale+"/delete", nil), "The scale was removed.", "This household has no scale yet")
}

func TestAnAdministratorMakesAndDeletesAHouseholdThroughTheAdminPage(t *testing.T) {
	ts, root, _ := newAuthServer(t)
	signup(t, ts, root, "root")
	sam := noRedirectClient()
	signup(t, ts, sam, "sam")

	shows(t, visitor(t, root, ts.URL, "/admin/households", url.Values{"name": {"Home"}, "first_owner": {"sam"}}), "The household was created.", `<a href="/admin/households/1">Home</a>`)
	_, one := body(t, root, ts.URL+"/admin/households/1")
	shows(t, one, "<h2>Home</h2>")
	shows(t, visitor(t, root, ts.URL, "/admin/households/1/delete", nil), "The household was deleted.", "There is no household yet")
	if code, _ := body(t, sam, ts.URL+"/admin/households"); code != http.StatusNotFound {
		t.Error("a user saw the admin page", code)
	}
}
