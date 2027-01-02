package frontend

import (
	"net/http"
	"slices"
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
		`>Daily estimates</a>`, `>DEXA scans</a>`, `href="/u/1#attention">Notifications</a>`, `href="/u/1/households?open=1"`, `>My devices</a>`,
		`hx-get="/u/1/attention" hx-trigger="load"`, `id="content" tabindex="-1"`)
	if first := body[strings.Index(body, "<body"):]; !strings.HasPrefix(first[strings.Index(first, "\n")+1:], `<a class="skip" href="#content">Skip to content</a>`) {
		t.Error("the skip link is not the first thing on the page")
	}
	contains(t, fs.get("/u/1/heart").body, `<a href="/u/1/heart" class="active" aria-current="page">Health</a>`,
		`<nav class="subtabs" aria-label="Health">`,
		`<a href="/u/1/sleep">Sleep</a>`, `<a href="/u/1/wellbeing">Wellbeing</a>`)
	contains(t, fs.get("/u/1/sleep").body, `<a href="/u/1/heart" class="active" aria-current="true">Health</a>`,
		`<a href="/u/1/sleep" class="active" aria-current="page">Sleep</a>`)
	if i, j, k := strings.Index(body, ">Health</a>"), strings.Index(body, ">Friends</a>"), strings.Index(body, `class="add"`); i < 0 || j < i || k < j {
		t.Error("Friends is not between Health and Add data")
	}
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
	if v == nil || v.Label != "Health" || len(v.Tabs) != 4 || v.Tabs[3] != (navLink{Label: "Other", Href: "/u/7/other", Current: "page"}) {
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

func TestSettingsAreSplitIntoPagesWithASideList(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, `{"shares":[],"can_share":true}`), "GET", "/users/1/shares")
	// Each page has its own cards and no other page's, one heading and the side list.
	pages := []struct {
		path, label string
		cards       []string
	}{
		{"/u/1/settings", "Profile", []string{"profile", "units", "withings", "password", "passkeys", "tokens"}},
		{"/u/1/settings/body", "Body and method", []string{"estimates"}},
		{"/u/1/settings/security", "Security", []string{"password", "two-factor", "passkeys", "tokens", "activity"}},
		{"/u/1/settings/data", "Your data", []string{"export"}},
		{"/u/1/settings/shares", "Shares", []string{"share-new"}},
	}
	all := []string{"profile", "units", "withings", "estimates", "password", "two-factor", "passkeys", "tokens", "activity", "export", "share-new"}
	for _, p := range pages {
		body := fs.get(p.path).body
		contains(t, body, `<nav class="side" aria-label="Settings">`,
			`<a href="`+p.path+`" class="active" aria-current="page">`+p.label+`</a>`,
			`<a href="/u/1/households?open=1" class="apart">Households`)
		if n := strings.Count(body, "<h1"); n != 1 {
			t.Errorf("%s has %d h1", p.path, n)
		}
		at := 0
		for _, id := range p.cards {
			i := strings.Index(body[at:], `id="`+id+`"`)
			if i < 0 {
				t.Errorf("%s lacks the card %s, or has it out of order", p.path, id)
				continue
			}
			at += i
		}
		for _, id := range all {
			if !slices.Contains(p.cards, id) && strings.Contains(body, `id="`+id+`"`) {
				t.Errorf("%s has the card %s", p.path, id)
			}
		}
		sub := p.path != "/u/1/settings"
		if got := strings.Contains(body, "Back to Settings"); got != sub {
			t.Errorf("%s: back link %v", p.path, got)
		}
	}
	// The old anchors lead on to the new place.
	body := fs.get("/u/1/settings").body
	for _, id := range []string{"password", "passkeys", "tokens"} {
		contains(t, body, `href="/u/1/settings/security#`+id+`"`)
	}
	contains(t, body, `href="/u/1/add#withings"`)
	contains(t, fs.get("/u/1/settings/body").body, `<a href="/u/1/settings" class="active" aria-current="true">Settings</a>`)
}

func TestSettingsChangesAnswerOnTheSectionTheyBelongTo(t *testing.T) {
	fs := newFaultStack(t)
	at := func(what, label string, res result, code int, want string) {
		t.Helper()
		if res.code != code {
			t.Errorf("%s: %d", what, res.code)
		}
		contains(t, res.body, `class="active" aria-current="page">`+label+`</a>`, want)
	}
	at("a bad rank", "Body and method", fs.post("/u/1/settings", v("rank_scale", "zero")), http.StatusUnprocessableEntity, "Ranks must be whole numbers from 1 to 100.")
	at("saved estimate settings", "Body and method", fs.post("/u/1/settings", v("athlete_default", "1")), http.StatusOK, "Settings saved.")
	at("a new token", "Security", fs.post("/u/1/tokens", v("name", "script", "expires", "30", "current", testPassword)), http.StatusOK, "Copy this token now.")
	at("a wrong password", "Security", fs.post("/u/1/password", v("current", "nope", "password", "another one", "confirm", "another one")), http.StatusUnprocessableEntity, `id="password"`)

	if res := fs.post("/u/1/tokens/1/delete", nil); !strings.HasPrefix(res.header.Get("Location"), "/u/1/settings/security?msg=Token+revoked.") {
		t.Errorf("revoking: %d %q", res.code, res.header.Get("Location"))
	}
}
