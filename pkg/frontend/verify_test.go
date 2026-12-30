package frontend

import (
	"net/http"
	"strings"
	"testing"
)

func TestTheLinkOfAConfirmationShowsAButtonAndAsksNobody(t *testing.T) {
	fs := newAnonymousStack(t)
	fs.failAll(serverError) // opening the link must not reach the backend with the token
	res := fs.get("/email/confirm?t=the-token")
	if res.code != http.StatusOK || !strings.Contains(res.body, `name="t" value="the-token"`) || !strings.Contains(res.body, "Confirm my e-mail address") {
		t.Fatalf("%d %s", res.code, res.body)
	}
	if res.header.Get("Referrer-Policy") != "no-referrer" || res.header.Get("Cache-Control") != "no-store" {
		t.Errorf("headers %v", res.header)
	}
}

func TestTheConfirmationPagesShowWhatTheBackendSays(t *testing.T) {
	fs := newAnonymousStack(t)
	for _, c := range []struct {
		name, method, path, backend, answer string
		status                              int
		want                                []string
	}{
		{"waiting", "GET", "/email/confirm", "/pages/email/confirm", `{"mode":"waiting"}`, 200, []string{"Send the e-mail again"}},
		{"sent again", "POST", "/email/confirm/resend", "/auth/email/resend", `{"mode":"waiting","notice":"Sent once more."}`, 200, []string{"Sent once more."}},
		{"too often", "POST", "/email/confirm/resend", "/auth/email/resend", `{"mode":"waiting","error":"Slow down.","status":429}`, 429, []string{"Slow down."}},
		{"a dead link", "POST", "/email/confirm", "/auth/email/confirm", `{"mode":"invalid","status":404}`, 404, []string{"This link does not work", "already used"}},
		{"locked out", "POST", "/email/confirm", "/auth/email/confirm", `{"mode":"invalid","error":"Wait.","status":429}`, 429, []string{"Wait."}},
	} {
		t.Run(c.name, func(t *testing.T) {
			method := c.method
			fs.fail(answering(http.StatusOK, c.answer), method, c.backend)
			res := fs.get(c.path)
			if method == "POST" {
				res = fs.post(c.path, v("t", "x"))
			}
			if res.code != c.status || res.header.Get("Cache-Control") != "no-store" {
				t.Fatalf("%d %v", res.code, res.header)
			}
			for _, w := range c.want {
				if !strings.Contains(res.body, w) {
					t.Errorf("no %q in %s", w, res.body)
				}
			}
		})
	}
	t.Run("on to the next page", func(t *testing.T) {
		fs.fail(answering(http.StatusOK, `{"redirect":"/somewhere"}`), "POST", "/auth/email/confirm")
		if res := fs.post("/email/confirm", v("t", "x")); res.code != http.StatusSeeOther || res.header.Get("Location") != "/somewhere" {
			t.Fatalf("%d %v", res.code, res.header)
		}
	})
	for name, f := range map[string]faultFn{"refused": answering(http.StatusForbidden, `{"message":"no"}`), "garbage": answering(http.StatusOK, `<`), "cut off": func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }} {
		t.Run("the confirmation answered "+name, func(t *testing.T) {
			fs.fail(f, "POST", "/auth/email/confirm")
			if res := fs.post("/email/confirm", v("t", "x")); res.code == http.StatusOK {
				t.Fatalf("%d %s", res.code, res.body)
			}
		})
	}
}

func TestAdminConfirmingAnAddressNeedsAUserNumber(t *testing.T) {
	fs := newFaultStack(t)
	if res := fs.post("/admin/users/abc/email-confirm", nil); res.code != http.StatusNotFound {
		t.Fatalf("%d", res.code)
	}
}
