package frontend

import (
	"net/http"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
)

func TestSignedInPagesDrawTheAreasTheirSubTabsAndASkipLink(t *testing.T) {
	fs := newFaultStack(t)
	body := fs.get("/u/1/scale").body
	contains(t, body, `class="signed-in"`, `<nav class="tabs" aria-label="Main">`,
		`<a href="/u/1/estimates" class="active" aria-current="true">Body</a>`, `<a href="/u/1/heart">Health</a>`,
		`<nav class="subtabs" aria-label="Body">`, `<a href="/u/1/scale" class="active" aria-current="page">Scale readings</a>`,
		`>Daily estimates</a>`, `>DEXA scans</a>`, `href="/u/1/households?open=1"`, `>My scales</a>`,
		`hx-get="/u/1/attention" hx-trigger="load"`, `id="content" tabindex="-1"`)
	if first := body[strings.Index(body, "<body"):]; !strings.HasPrefix(first[strings.Index(first, "\n")+1:], `<a class="skip" href="#content">Skip to content</a>`) {
		t.Error("the skip link is not the first thing on the page")
	}
	contains(t, fs.get("/u/1/heart").body, `<a href="/u/1/heart" class="active" aria-current="page">Health</a>`,
		`<nav class="subtabs" aria-label="Health">`, `>Wellbeing</a>`)
	if strings.Contains(fs.get("/u/1/heart").body, ">Other</a>") {
		t.Error("Other is offered without the Withings details")
	}
	if strings.Contains(fs.get("/u/1/settings").body, `class="subtabs"`) {
		t.Error("a page outside the areas has sub-tabs")
	}
	anon := newAnonymousStack(t).get("/").body
	for _, absent := range []string{`class="signed-in"`, `aria-label="Main"`, `class="subtabs"`, "/attention"} {
		if strings.Contains(anon, absent) {
			t.Errorf("a visitor sees %q", absent)
		}
	}
}

func TestOtherIsASubTabOfHealthForWhoHasTheWithingsDetails(t *testing.T) {
	v := pageData{Tab: "other", User: &models.User{ID: 7, WithingsVerbose: true}}.SubNav()
	if v == nil || v.Label != "Health" || len(v.Tabs) != 3 || v.Tabs[2] != (navLink{Label: "Other", Href: "/u/7/other", Current: "page"}) {
		t.Errorf("%+v", v)
	}
}

func TestTheAttentionBadgeCountsAndIsAbsentWhenThereIsNothingOrNoAnswer(t *testing.T) {
	fs := newFaultStack(t)
	const call = "/users/1/attention"
	fs.fail(answering(200, `{"invites":1,"weigh_ins":1,"notices":0}`), "GET", call)
	res := fs.get("/u/1/attention")
	contains(t, res.body, `aria-hidden="true">2</span>`, `<span class="sr-only">2 items need attention</span>`)
	fs.fail(answering(200, `{"notices":1}`), "GET", call)
	contains(t, fs.get("/u/1/attention").body, "1 item needs attention")

	none := func(what string, res result) {
		t.Helper()
		if res.code != http.StatusNoContent || res.body != "" {
			t.Errorf("%s: %d %q", what, res.code, res.body)
		}
	}
	none("another user", fs.get("/u/2/attention"))
	none("a visitor", fs.anonymous("GET", "/u/1/attention", nil))
	fs.fail(answering(200, `{}`), "GET", call)
	none("nothing waiting", fs.get("/u/1/attention"))
	fs.fail(serverError, "GET", call)
	none("a failing backend", fs.get("/u/1/attention"))
}

func TestTheHouseholdsMenuLinkOpensTheOnlyHouseholdWhenNothingWaits(t *testing.T) {
	fs := newFaultStack(t)
	const one = `"households":[{"id":7,"name":"Home"}]`
	fs.fail(answering(200, `{`+one+`,"invites":[]}`), "GET", "/users/1/households")
	if res := fs.get("/u/1/households?open=1"); res.code != http.StatusSeeOther || res.header.Get("Location") != "/u/1/households/7" {
		t.Errorf("%d %q", res.code, res.header.Get("Location"))
	}
	if res := fs.get("/u/1/households"); res.code != http.StatusOK {
		t.Errorf("the plain list: %d", res.code)
	}
	for what, page := range map[string]string{
		"an invitation":  `{` + one + `,"invites":[{"household_id":9,"name":"Gym"}]}`,
		"two households": `{"households":[{"id":7,"name":"Home"},{"id":8,"name":"Gym"}],"invites":[]}`,
		"none":           `{"households":[],"invites":[]}`,
	} {
		fs.fail(answering(200, page), "GET", "/users/1/households")
		if res := fs.get("/u/1/households?open=1"); res.code != http.StatusOK {
			t.Errorf("%s: %d", what, res.code)
		}
	}
}
