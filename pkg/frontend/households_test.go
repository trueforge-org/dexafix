package frontend

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestTheHouseholdPagesAreInTheMenuAndKeptFromStrangers(t *testing.T) {
	fs := newFaultStack(t)
	contains(t, fs.get("/u/1/settings").body, `href="/u/1/households?open=1"`)
	contains(t, fs.get("/admin").body, `href="/admin/households"`, `href="/admin/firmware"`)
	// The set-up page is for a household one owns.
	fs.fail(answering(200, ownedHouseholdJSON), "GET", "/users/1/households/1")
	for _, p := range []string{"/u/1/households", "/u/1/households/1/setup", "/admin/households", "/admin/firmware"} {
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

func TestTheCodeForASleepSetupReturnsToTheSleepWizard(t *testing.T) {
	fs := newFaultStack(t)
	if res := fs.get("/u/1/households/7/verify?back=setup&kind=sleep"); res.header.Get("Location") != "/u/1/households/7/setup?kind=sleep" {
		t.Fatalf("without two-step verification: %q", res.header.Get("Location"))
	}
	if res := fs.get("/u/1/households/7/verify?back=setup&kind=other"); res.header.Get("Location") != "/u/1/households/7/setup" {
		t.Fatalf("an unknown kind was kept: %q", res.header.Get("Location"))
	}
	fs.fail(answering(200, `{"needed":true}`), "GET", "/users/1/step-up")
	res := fs.get("/u/1/households/7/verify?back=setup&kind=sleep")
	contains(t, res.body, `action="/u/1/households/7/verify?back=setup&amp;kind=sleep"`)
	fs.fail(answering(200, `{"redirect":"/u/1/households"}`), "POST", "/users/1/step-up")
	res = fs.post("/u/1/households/7/verify?back=setup&kind=sleep", v("code", "123456"))
	if loc := res.header.Get("Location"); !strings.HasPrefix(loc, "/u/1/households/7/setup?kind=sleep&msg=Code+accepted.") {
		t.Fatalf("%d %q", res.code, loc)
	}
}

// flashed says whether res redirects to the page to with a message (which carries a signature).
func flashed(res result, to, msg string) bool {
	sep := "?"
	if strings.Contains(to, "?") {
		sep = "&"
	}
	return strings.HasPrefix(res.header.Get("Location"), to+sep+"msg="+msg+"&sig=")
}

const householdsJSON = `{"households":[{"id":7,"name":"Home","owner":true},{"id":8,"name":"Gym","owner":false}],
 "invites":[{"household_id":9,"name":"Flat <b>","invited_by":"Sam","at":"2026-12-05T07:00:00Z"},{"household_id":10,"name":"Cabin","at":"2026-12-06T07:00:00Z"}],
 "can_create":true}`

const ownedHouseholdJSON = `{"id":7,"name":"Home","owner":true,
 "members":[{"user_id":1,"name":"root","owner":true},{"user_id":2,"name":"Sam","owner":false},{"user_id":3,"name":"Kim","owner":true}],
 "scales":[{"device_id":4,"label":"Bathroom","time_zone":"Europe/Amsterdam","enabled":true,"battery":80,"last_seen_at":"2026-12-05T07:12:00Z","can_capture":true,"capture_state":"failed","capture_error":"the scale did not answer","places_taken":3},
  {"device_id":5,"label":"Hall","time_zone":"","enabled":false}]}`

const memberHouseholdJSON = `{"id":8,"name":"Gym","owner":false,
 "members":[{"user_id":1,"name":"root","owner":false},{"user_id":2,"name":"Sam","owner":true}],
 "scales":[{"device_id":6,"label":"Locker","time_zone":"UTC","enabled":true,"last_seen_at":"2026-12-05T07:12:00Z"},{"device_id":7,"label":"Desk","time_zone":"UTC","enabled":false}]}`

func TestTheHouseholdsPageShowsInvitationsWithWhatJoiningMeans(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, householdsJSON), "GET", "/users/1/households")
	res := fs.get("/u/1/households")
	contains(t, res.body, `href="/u/1/households/7"`, "Owner</span>", "Gym", "<td>Member</td>",
		"Invitation to Flat &lt;b&gt;", "Sam invited you", "You were invited", "2026-12-06 07:00",
		"owners see and can move readings taken on them", "can add readings to your account by assigning a weigh-in or importing a YourOwnWeigh backup", "latest weight are sent to them", "could technically read that list",
		`action="/u/1/households/9/answer"`, `value="accept"`, `value="decline"`,
		"Create household", `class="active" aria-current="page">Households`)

	fs.fail(answering(200, `{"households":[],"invites":[],"can_create":false}`), "GET", "/users/1/households")
	res = fs.get("/u/1/households")
	contains(t, res.body, "You are not in a household")
	if strings.Contains(res.body, "Create household") || strings.Contains(res.body, "Invitation to") {
		t.Error("an empty page offers what it cannot do")
	}
	fs.fail(serverError, "GET", "/users/1/households")
	if res := fs.get("/u/1/households"); res.code != http.StatusServiceUnavailable {
		t.Errorf("%d", res.code)
	}
}

func TestAnOwnerSeesTheMembersAndScalesWithTheirControls(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, ownedHouseholdJSON), "GET", "/users/1/households/7")
	fs.fail(answering(200, `{"weigh_ins":[]}`), "GET", "/users/1/households/7/unassigned")
	fs.fail(answering(200, `{"devices":[{"device_id":4,"household_id":7,"label":"Bathroom","owner":true},{"device_id":5,"household_id":7,"label":"Hall","owner":true}]}`), "GET", "/users/1/devices")
	fs.fail(answering(200, `{"device_id":4,"label":"Bathroom","members":[],"readings":[],"unassigned":[]}`), "GET", "/users/1/devices/scales/4")
	page := func(path string, want ...string) string {
		t.Helper()
		res := fs.get(path)
		if res.code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, res.code, res.body)
		}
		contains(t, res.body, want...)
		return res.body
	}
	lacks := func(body string, absent ...string) {
		t.Helper()
		for _, a := range absent {
			if strings.Contains(body, a) {
				t.Errorf("the page shows %q", a)
			}
		}
	}
	// The overview: what needs doing, and short lists.
	body := page("/u/1/households/7", "The last capture of", "the scale did not answer", `href="/u/1/devices/add?hid=7">Add a device`,
		`href="/u/1/scales/4"`, "Sam", "Kim", `href="/u/1/households/7/people"`,
		`href="/u/1/households/7" class="active" aria-current="page">Overview`, `href="/u/1/households/7/devices">Devices`, `href="/u/1/households/7/settings">Settings`)
	lacks(body, `value="invite"`, "Rename", "/devices/4/delete", "/leave")
	body = page("/u/1/households/7/people", `name="do" value="remove"><input type="hidden" name="member" value="2">`,
		`value="invite"`, `value="cancel"`, `name="do" value="not-owner"><input type="hidden" name="member" value="3">`,
		`name="do" value="owner"><input type="hidden" name="member" value="2">`, `aria-current="page">People`)
	lacks(body, `name="do" value="remove"><input type="hidden" name="member" value="1">`)
	page("/u/1/households/7/devices", "2026-12-05 07:12", "Battery 80 %", "3 of 8 places", "Last seen: never",
		`href="/u/1/scales/4"`, `href="/u/1/scales/5"`, `href="/u/1/households/7/import"`, `href="/u/1/devices/add?hid=7">Add a device`,
		`aria-current="page">Devices`)
	page("/u/1/households/7/settings", `action="/u/1/households/7/delete"`, `action="/u/1/households/7/leave"`, "Rename",
		`aria-current="page">Settings`)
	// The scale's own page has its name, sync, recapture and removal.
	page("/u/1/scales/4", `action="/u/1/households/7/devices/4"`, `action="/u/1/households/7/devices/4/capture"`,
		`action="/u/1/households/7/devices/4/delete"`, "2026-12-05 07:12", "Battery 80 %", "3 of 8 places", "the scale did not answer",
		`value="Europe/Amsterdam"`, `href="/u/1/households/7/devices"`)
	fs.fail(answering(200, `{"device_id":5,"label":"Hall","members":[],"readings":[],"unassigned":[]}`), "GET", "/users/1/devices/scales/5")
	lacks(page("/u/1/scales/5", `action="/u/1/households/7/devices/5"`), "devices/5/capture")
}

func TestAMemberSeesTheHouseholdWithoutTheOwnersControls(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, memberHouseholdJSON), "GET", "/users/1/households/8")
	res := fs.get("/u/1/households/8")
	contains(t, res.body, "You see the owners and yourself", "Locker", "2026-12-05 07:12", "never", "<td>Off</td>", "Leave household")
	for _, absent := range []string{"Add a device", "Manage", "Rename", "Delete this household", "/members", "/devices", "/people", "/households/8/settings", "/setup", "/scales/"} {
		if strings.Contains(res.body, absent) {
			t.Errorf("a member sees %q", absent)
		}
	}
	fs.fail(answering(200, `{"id":8,"name":"Gym","owner":false,"members":[],"scales":[]}`), "GET", "/users/1/households/8")
	contains(t, fs.get("/u/1/households/8").body, "This household has no scale yet")
	fs.fail(answering(200, `{"id":7,"name":"Home","owner":true,"members":[],"scales":[]}`), "GET", "/users/1/households/7")
	fs.fail(answering(200, `{"weigh_ins":[],"unread":["Hall"]}`), "GET", "/users/1/households/7/unassigned")
	contains(t, fs.get("/u/1/households/7").body, "This household has no scale yet", "Add a device", "The weigh-ins of Hall could not be read.")
	fs.fail(serverError, "GET", "/users/1/households/7/unassigned")
	if res := fs.get("/u/1/households/7"); res.code != http.StatusServiceUnavailable {
		t.Errorf("%d", res.code)
	}
	fs.fail(answering(404, `{"code":"not_found","error":"not found"}`), "GET", "/users/1/households/8")
	if res := fs.get("/u/1/households/8"); res.code != http.StatusNotFound {
		t.Errorf("%d", res.code)
	}
	if res := fs.get("/u/1/households/x"); res.code != http.StatusNotFound {
		t.Errorf("%d", res.code)
	}
}

func TestEveryHouseholdChangeReachesTheBackendAndShowsItsAnswer(t *testing.T) {
	const home, own = "/u/1/households/7", "/users/1/households/7"
	const list = "/u/1/households"
	const people, devices, settings, scale = home + "/people", home + "/devices", home + "/settings", "/u/1/scales/4"
	cases := []struct {
		name, path      string
		form            url.Values
		method, backend string
		body            string // what the backend gets
		back            string // where it goes when done; a refusal goes to refused
		refused         string
	}{
		{"rename", home, v("name", "New"), "POST", own, `{"name":"New"}`, settings, settings},
		{"delete", home + "/delete", nil, "DELETE", own, ``, list, settings},
		{"invite", home + "/members", v("do", "invite", "login", " sam "), "POST", own + "/members", `{"invite":"sam"}`, people, people},
		{"withdraw", home + "/members", v("do", "cancel", "login", "sam"), "POST", own + "/members", `{"cancel":"sam"}`, people, people},
		{"remove", home + "/members", v("do", "remove", "member", "2"), "POST", own + "/members", `{"remove":2}`, people, people},
		{"remove yourself", home + "/members", v("do", "remove", "member", "1"), "POST", own + "/members", `{"remove":1}`, list, people},
		{"make owner", home + "/members", v("do", "owner", "member", "2"), "POST", own + "/members", `{"owner":{"user_id":2,"owner":true}}`, people, people},
		{"take owner", home + "/members", v("do", "not-owner", "member", "2"), "POST", own + "/members", `{"owner":{"user_id":2,"owner":false}}`, people, people},
		{"give up your own owner role", home + "/members", v("do", "not-owner", "member", "1"), "POST", own + "/members", `{"owner":{"user_id":1,"owner":false}}`, home, people},
		{"no change chosen", home + "/members", nil, "POST", own + "/members", `{}`, people, people},
		{"accept", home + "/answer", v("action", "accept"), "POST", own + "/answer", `{"action":"accept"}`, list, list},
		{"leave", home + "/leave", nil, "POST", own + "/leave", ``, list, home},
		{"save scale", home + "/devices/4", v("label", "Bath", "time_zone", "UTC", "enabled", "1"), "POST", own + "/devices/4", `{"label":"Bath","time_zone":"UTC","enabled":true}`, scale, scale},
		{"remove scale", home + "/devices/4/delete", nil, "DELETE", own + "/devices/4", ``, devices, scale},
		{"recapture", home + "/devices/4/capture", nil, "POST", own + "/devices/4/capture", ``, scale, scale},
	}
	fs := newFaultStack(t)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fs.heal()
			var sent []string
			fs.fail(recording(&sent, 200, `{"message":"Done it."}`), c.method, c.backend)
			res := fs.post(c.path, c.form)
			if res.code != http.StatusSeeOther || !flashed(res, c.back, "Done+it.") {
				t.Fatalf("%d %q %s", res.code, res.header.Get("Location"), res.body)
			}
			if want := strings.TrimSpace("/internal/v1" + c.backend + " " + c.body); len(sent) != 1 || sent[0] != want {
				t.Fatalf("sent %q, want %q", sent, want)
			}

			fs.fail(answering(200, `{"refused":true,"message":"Not so."}`), c.method, c.backend)
			if res := fs.post(c.path, c.form); !flashed(res, c.refused, "Not+so.") {
				t.Fatalf("refused: %q", res.header.Get("Location"))
			}
			fs.fail(answering(422, `{"code":"invalid","message":"Wrong password."}`), c.method, c.backend)
			if res := fs.post(c.path, c.form); !flashed(res, c.refused, "Wrong+password.") {
				t.Fatalf("invalid: %q", res.header.Get("Location"))
			}
			fs.fail(answering(403, `{"code":"step_up_required","error":"enter a verification code first"}`), c.method, c.backend)
			res = fs.post(c.path, c.form)
			// The code page leads back to the page the form was on.
			verify := map[string]string{people: "?back=people", settings: "?back=settings", scale: "?back=scale&device=4", list: "", home: ""}[c.refused]
			if c.name == "delete" {
				verify = "?back=settings"
			}
			if c.name != "accept" && res.header.Get("Location") != home+"/verify"+verify {
				t.Fatalf("step-up: %d %q", res.code, res.header.Get("Location"))
			}
			fs.fail(answering(403, `{"code":"forbidden","error":"Only an owner of this household can do that."}`), c.method, c.backend)
			if res := fs.post(c.path, c.form); res.code != http.StatusForbidden || !strings.Contains(res.body, "Only an owner") {
				t.Fatalf("%d %s", res.code, res.body)
			}
			fs.fail(cutOff, c.method, c.backend)
			if res := fs.post(c.path, c.form); res.code != http.StatusServiceUnavailable {
				t.Fatalf("%d %s", res.code, res.body)
			}
		})
	}
	fs.heal()
	for _, p := range []string{"/u/1/households/x/leave", "/u/1/households/x", "/u/1/households/7/devices/x", "/u/1/households/7/devices/x/delete",
		"/u/1/households/7/devices/x/capture", "/u/2/households/7/leave"} {
		if res := fs.post(p, nil); res.code != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.code)
		}
	}
}

func TestANewHouseholdOpensItsPageAndARefusalStaysOnTheList(t *testing.T) {
	fs := newFaultStack(t)
	var sent []string
	fs.fail(recording(&sent, 200, `{"id":7,"message":"The household was created."}`), "POST", "/users/1/households")
	res := fs.post("/u/1/households", v("name", "Home"))
	if !flashed(res, "/u/1/households/7", "The+household+was+created.") || len(sent) != 1 || sent[0] != `/internal/v1/users/1/households {"name":"Home"}` {
		t.Fatalf("%d %q %q", res.code, res.header.Get("Location"), sent)
	}
	fs.fail(answering(200, `{"refused":true,"message":"You can own at most 3 households."}`), "POST", "/users/1/households")
	if res = fs.post("/u/1/households", v("name", "Home")); !strings.HasPrefix(res.header.Get("Location"), "/u/1/households?msg=You+can+own") {
		t.Fatalf("%q", res.header.Get("Location"))
	}
	fs.fail(answering(403, `{"code":"forbidden","error":"Only an administrator can create a household."}`), "POST", "/users/1/households")
	if res = fs.post("/u/1/households", v("name", "Home")); res.code != http.StatusForbidden {
		t.Fatalf("%d", res.code)
	}
}

func TestNoticesLinkToWhereAHouseholdIsAnswered(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, `{"devices":[{"device_id":1,"household_id":7,"label":"Bathroom"}],"unassigned":[],"received":[],"notices":[
	 {"id":1,"device_id":0,"household_id":7,"kind":"household.invite","text":"Sam invited you","at":"2026-12-05T07:00:00Z"},
	 {"id":2,"device_id":0,"household_id":7,"kind":"household.owner","text":"You are now an owner","at":"2026-12-05T07:00:00Z","read":true}]}`), "GET", "/users/1/devices")
	res := fs.get("/u/1/scales")
	contains(t, res.body, `href="/u/1/households">Answer the invitation</a>`, `href="/u/1/households">Households</a>`,
		`href="/u/1/households/7">Household</a>`, "Households, members and invitations")
}
