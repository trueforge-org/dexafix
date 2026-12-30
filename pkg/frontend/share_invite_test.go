package frontend

import (
	"net/http"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

const inviteCall = "/pages/share"

func invite(extra string) string {
	return `{"owner":"<u>Ann</u>","email":"bob@example.com","metrics":["weight_kg","dexa"]` + extra + `}`
}

func TestThePageOfALinkSaysWhoSharesAndWhatToDo(t *testing.T) {
	fs := newAnonymousStack(t)
	var got string
	for name, c := range map[string]struct {
		extra         string
		want, without []string
	}{
		"matching": {`,"signed_in":true,"match":true,"user_id":3`, []string{`href="/u/3/friends"`}, []string{"Decline", "bob@example.com", `action="/logout"`}},
		"another":  {`,"signed_in":true`, []string{"bob@example.com", "sign in with that account", `action="/logout"`}, []string{"Decline", "Create an account"}},
		"out":      {``, []string{">Sign in</a>", `action="/share/decline"`, `name="t" value="tok-1"`}, []string{"Create an account", "Friends to answer"}},
		"new":      {`,"can_sign_up":true`, []string{">Sign in</a>", "Create an account", ">Decline</button>"}, nil},
	} {
		fs.fail(recorded(&got, 200, invite(c.extra)), "GET", inviteCall)
		res := fs.anonymous("GET", "/share?t=tok-1", nil)
		if res.code != http.StatusOK {
			t.Fatalf("%s: %d %s", name, res.code, res.body)
		}
		if res.header.Get("Referrer-Policy") != "no-referrer" || res.header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %v", name, res.header)
		}
		contains(t, got, " tok-1 ")
		if strings.Contains(strings.Split(got, " ")[1], "tok-1") {
			t.Errorf("the token is in the URL of the call: %q", got)
		}
		contains(t, res.body, "&lt;u&gt;Ann&lt;/u&gt;", "Weight, DEXA scans")
		contains(t, res.body, c.want...)
		for _, w := range c.without {
			if strings.Contains(res.body, w) {
				t.Errorf("%s: the page has %q", name, w)
			}
		}
		rest := strings.ReplaceAll(res.body, `name="t" value="tok-1"`, "")
		if strings.Contains(rest, "tok-1") {
			t.Errorf("%s: the token is elsewhere on the page", name)
		}
	}
}

func TestDecliningByTheLinkAndLinksThatDoNotWork(t *testing.T) {
	fs := newAnonymousStack(t)
	const declined = "/share/decline"
	var got string
	fs.fail(recorded(&got, 200, `{}`), "POST", declined)
	res := fs.anonymous("POST", declined, v("t", "tok-1"))
	if res.code != http.StatusOK || res.header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("%d %v", res.code, res.header)
	}
	contains(t, res.body, "You declined the invitation.")
	contains(t, got, " tok-1 ")

	gone := refusal(404, apiclient.CodeNotFound, "not found")
	fs.fail(gone, "GET", inviteCall)
	fs.fail(gone, "POST", declined)
	invalid := func(what string, res result) {
		t.Helper()
		if res.code != http.StatusNotFound || res.header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d", what, res.code)
		}
		contains(t, res.body, "This invitation is no longer valid.")
	}
	invalid("unknown", fs.anonymous("GET", "/share?t=tok-1", nil))
	invalid("answered", fs.anonymous("POST", declined, v("t", "tok-1")))
	for _, bad := range []string{"", "a+b", "%0A", "%C3%A9", strings.Repeat("a", 300)} {
		invalid("token "+bad, fs.anonymous("GET", "/share?t="+bad, nil))
	}
	invalid("no token", fs.anonymous("POST", declined, nil))

	fs.fail(serverError, "GET", inviteCall)
	fs.fail(serverError, "POST", declined)
	if a, b := fs.anonymous("GET", "/share?t=x", nil).code, fs.anonymous("POST", declined, v("t", "x")).code; a != 503 || b != 503 {
		t.Errorf("%d %d", a, b)
	}
}
