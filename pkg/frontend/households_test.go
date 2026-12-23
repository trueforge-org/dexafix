package frontend

import (
	"net/http"
	"strings"
	"testing"
)

func TestTheHouseholdPagesAreInTheMenuAndKeptFromStrangers(t *testing.T) {
	fs := newFaultStack(t)
	contains(t, fs.get("/u/1/settings").body, `href="/u/1/households"`)
	contains(t, fs.get("/admin").body, `href="/admin/households"`, `href="/admin/firmware"`)
	for _, p := range []string{"/u/1/households", "/u/1/households/1", "/u/1/households/1/setup", "/admin/households", "/admin/firmware"} {
		if res := fs.get(p); res.code != http.StatusOK {
			t.Errorf("%s: %d %s", p, res.code, res.body)
		}
		if res := fs.anonymous("GET", p, nil); res.code == http.StatusOK {
			t.Errorf("an anonymous visitor saw %s", p)
		}
	}
	for _, p := range []string{"/u/2/households", "/u/1/households/x/setup", "/u/1/households/x/verify"} {
		if res := fs.get(p); res.code != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.code)
		}
	}
	if res := fs.post("/u/1/households/x/verify", nil); res.code != http.StatusNotFound {
		t.Errorf("verify of no household: %d", res.code)
	}
}

func TestTheCodeForAHouseholdChangeLeadsBackToWhereItWasAsked(t *testing.T) {
	fs := newFaultStack(t)
	if res := fs.get("/u/1/households/7/verify"); res.header.Get("Location") != "/u/1/households/7" {
		t.Fatalf("without two-step verification: %d %q", res.code, res.header.Get("Location"))
	}
	if res := fs.get("/u/1/households/7/verify?back=setup"); res.header.Get("Location") != "/u/1/households/7/setup" {
		t.Fatalf("%q", res.header.Get("Location"))
	}
	if res := fs.get("/u/1/households/7/verify?back=https://example.com/"); res.header.Get("Location") != "/u/1/households/7" {
		t.Fatalf("an address from the request was followed: %q", res.header.Get("Location"))
	}
	fs.fail(answering(200, `{"needed":true}`), "GET", "/users/1/step-up")
	res := fs.get("/u/1/households/7/verify?back=setup")
	contains(t, res.body, `action="/u/1/households/7/verify?back=setup"`, "asks for your two-step code")
	fs.fail(answering(200, `{"mode":"admin","error":"That code is not right.","status":401}`), "POST", "/users/1/step-up")
	res = fs.post("/u/1/households/7/verify", v("code", "000000"))
	if res.code != http.StatusUnauthorized || !strings.Contains(res.body, "That code is not right.") || !strings.Contains(res.body, `action="/u/1/households/7/verify"`) {
		t.Fatalf("%d %s", res.code, res.body)
	}
	fs.fail(answering(200, `{"redirect":"/u/1/households"}`), "POST", "/users/1/step-up")
	res = fs.post("/u/1/households/7/verify?back=setup", v("code", "123456"))
	if loc := res.header.Get("Location"); !strings.HasPrefix(loc, "/u/1/households/7/setup?msg=Code+accepted.") {
		t.Fatalf("%d %q", res.code, loc)
	}
	fs.fail(serverError, "GET", "/users/1/step-up")
	fs.fail(serverError, "POST", "/users/1/step-up")
	for _, res := range []result{fs.get("/u/1/households/7/verify"), fs.post("/u/1/households/7/verify", nil)} {
		if res.code != http.StatusServiceUnavailable {
			t.Errorf("%d %s", res.code, res.body)
		}
	}
}
