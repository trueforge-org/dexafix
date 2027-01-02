package frontend

import (
	"net/http"
	"strings"
	"testing"
)

func TestTheOwnerPagesOfAHouseholdAreForOwnersOnly(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, memberHouseholdJSON), "GET", "/users/1/households/8")
	for _, tail := range []string{"/people", "/devices", "/settings", "/sleep/5"} {
		res := fs.get("/u/1/households/8" + tail)
		if res.code != http.StatusForbidden || !strings.Contains(res.body, "Only an owner of this household") {
			t.Errorf("member %s: %d %s", tail, res.code, res.body)
		}
		if res := fs.anonymous("GET", "/u/1/households/8"+tail, nil); res.code == http.StatusOK {
			t.Errorf("an anonymous visitor saw %s", tail)
		}
		for _, p := range []string{"/u/2/households/8" + tail, "/u/1/households/x" + tail} {
			if res := fs.get(p); res.code != http.StatusNotFound {
				t.Errorf("%s: %d", p, res.code)
			}
		}
	}
	fs.fail(answering(404, `{"code":"not_found","error":"not found"}`), "GET", "/users/1/households/9")
	for _, tail := range []string{"", "/people", "/devices", "/settings", "/sleep/5"} {
		if res := fs.get("/u/1/households/9" + tail); res.code != http.StatusNotFound {
			t.Errorf("unknown household %s: %d", tail, res.code)
		}
	}
}

func TestAChangeGoesBackToAPageOfAFixedList(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, `{"message":"Done it."}`), "POST", "/users/1/households/7/leave")
	fs.fail(answering(200, `{"refused":true,"message":"Not so."}`), "POST", "/users/1/households/7/leave")
	for back, to := range map[string]string{"settings": "/u/1/households/7/settings", "people": "/u/1/households/7/people",
		"devices": "/u/1/households/7/devices", "https://example.com/": "/u/1/households/7", "../admin": "/u/1/households/7", "scale": "/u/1/households/7"} {
		if res := fs.post("/u/1/households/7/leave", v("back", back)); !flashed(res, to, "Not+so.") {
			t.Errorf("%q: %q", back, res.header.Get("Location"))
		}
	}
	// The code page follows the same list.
	for query, to := range map[string]string{
		"back=people": "/u/1/households/7/people", "back=devices": "/u/1/households/7/devices", "back=settings": "/u/1/households/7/settings",
		"back=import": "/u/1/households/7/import", "back=scale&device=4": "/u/1/scales/4", "back=sleep&device=5": "/u/1/households/7/sleep/5",
		"back=scale": "/u/1/households/7", "back=sleep&device=x": "/u/1/households/7", "back=scale&device=-1": "/u/1/households/7",
		"back=scale&device=0": "/u/1/households/7", "back=sleep&device=0": "/u/1/households/7", "back=admin": "/u/1/households/7",
	} {
		fs.heal()
		if res := fs.get("/u/1/households/7/verify?" + query); res.header.Get("Location") != to {
			t.Errorf("%s: %d %q", query, res.code, res.header.Get("Location"))
		}
		fs.fail(answering(200, `{"redirect":"/u/1/households"}`), "POST", "/users/1/step-up")
		res := fs.post("/u/1/households/7/verify?"+query, v("code", "123456"))
		if !strings.HasPrefix(res.header.Get("Location"), to+"?msg=Code+accepted.") {
			t.Errorf("after the code, %s: %d %q", query, res.code, res.header.Get("Location"))
		}
	}
	fs.heal()
	fs.fail(answering(200, `{"needed":true}`), "GET", "/users/1/step-up")
	contains(t, fs.get("/u/1/households/7/verify?back=scale&device=4").body, `action="/u/1/households/7/verify?back=scale&amp;device=4"`)
}

func TestAddADeviceStartsWithWhatThenWhere(t *testing.T) {
	fs := newFaultStack(t)
	const page = "/u/1/devices/add"
	households := func(path, json string) result {
		fs.fail(answering(200, json), "GET", "/users/1/households")
		return fs.get(path)
	}
	// What first, even for one owned household, and carrying a known source household.
	body := households(page+"?hid=7", `{"households":[{"id":7,"name":"Home","owner":true}],"can_create":true}`).body
	contains(t, body, "wizard-head", "wizard-steps", `aria-current="step">What`, "What are you adding?",
		`class="device-options"`, `class="device-option" href="/u/1/devices/add?kind=scale&amp;hid=7"`, `<strong>Scale</strong>`,
		`class="device-option" href="/u/1/devices/add?kind=sleep&amp;hid=7"`, `<strong>Sleep mat</strong>`)
	if strings.Contains(body, "button secondary start") || strings.Contains(body, `class="button" href="/u/1/devices/add`) {
		t.Error("the device choices have unequal button styling")
	}
	if strings.Contains(body, "Create and continue") || strings.Contains(body, `id="invitation-9"`) {
		t.Error("the What step shows a later step")
	}
	body = households(page+"?kind=phone", `{"households":[{"id":7,"name":"Home","owner":true}],"can_create":true}`).body
	contains(t, body, `aria-current="step">What`, `class="device-option" href="/u/1/devices/add?kind=scale"`, `<strong>Scale</strong>`)
	body = households(page+"?hid=8", `{"households":[{"id":7,"name":"Home","owner":true}],"can_create":true}`).body
	contains(t, body, `class="device-option" href="/u/1/devices/add?kind=scale"`, `<strong>Scale</strong>`)
	if strings.Contains(body, "hid=8") {
		t.Error("a household that is not the person's was carried along")
	}

	// Where: one owned household is preselected, never skipped.
	body = households(page+"?kind=scale", `{"households":[{"id":7,"name":"Home","owner":true}],"can_create":true}`).body
	contains(t, body, "wizard-steps", `aria-current="step">Where`, "Which household is the scale for?",
		`name="kind" value="scale"`, `name="step" value="where"`, `<option value="7" selected>Home</option>`)
	// Several: the source household selects one; without it, the person chooses.
	several := `{"households":[{"id":7,"name":"Home","owner":true},{"id":8,"name":"Gym","owner":true}],"can_create":false}`
	body = households(page+"?kind=sleep&hid=8", several).body
	contains(t, body, "Which household is the Sleep mat for?", `<option value="8" selected>Gym</option>`)
	if strings.Contains(body, `<option value="7" selected>`) {
		t.Error("two households are selected")
	}
	body = households(page+"?kind=scale", several).body
	contains(t, body, `<option value="" selected>Choose a household</option>`)
	if strings.Contains(body, `<option value="7" selected>`) || strings.Contains(body, `<option value="8" selected>`) {
		t.Error("a household was selected without a link")
	}
	body = households(page+"?kind=scale&hid=99", several).body
	contains(t, body, `<option value="" selected>Choose a household</option>`)
	// Continue is a GET that only accepts a household the person owns, then leads to setup.
	fs.fail(answering(200, several), "GET", "/users/1/households")
	res := fs.get(page + "?kind=scale&hid=7&step=where")
	if res.code != http.StatusSeeOther || res.header.Get("Location") != "/u/1/households/7/setup?kind=scale" {
		t.Errorf("continue: %d %q", res.code, res.header.Get("Location"))
	}
	res = fs.get(page + "?kind=sleep&hid=8&step=where")
	if res.code != http.StatusSeeOther || res.header.Get("Location") != "/u/1/households/8/setup?kind=sleep" {
		t.Errorf("continue sleep: %d %q", res.code, res.header.Get("Location"))
	}
	for _, chosen := range []string{"", "99", "x"} {
		res = fs.get(page + "?kind=scale&hid=" + chosen + "&step=where")
		if res.code != http.StatusBadRequest {
			t.Errorf("chosen %q: %d %q", chosen, res.code, res.header.Get("Location"))
		}
		contains(t, res.body, "Choose a household you own.", `aria-current="step">Where`)
	}
	if res := fs.get(page + "?kind=phone&hid=7&step=where"); res.code != http.StatusOK {
		t.Errorf("unknown kind went on: %d %q", res.code, res.header.Get("Location"))
	}

	// No owned household, may create: invitation first, then create for that kind.
	invites := `{"households":[],"invites":[{"household_id":9,"name":"Flat","invited_by":"Sam","at":"2026-12-05T07:00:00Z"}],"can_create":true}`
	body = households(page+"?kind=scale", invites).body
	contains(t, body, `aria-current="step">Where`, "Invitation to Flat", "Sam invited you", `href="/u/1/households">Answer the invitation`,
		`action="/u/1/households"`, `name="next" value="setup"`, `name="kind" value="scale"`, "Create and continue")
	if strings.Index(body, "Invitation to Flat") > strings.Index(body, "Create and continue") || strings.Contains(body, "/setup") {
		t.Error("the invitation is not first")
	}
	body = households(page+"?kind=sleep", `{"households":[],"can_create":true}`).body
	contains(t, body, `name="kind" value="sleep"`, "Create and continue")
	// No owned household, may not create: ask an administrator, no form that would be refused.
	body = households(page+"?kind=scale", `{"households":[],"can_create":false}`).body
	contains(t, body, "Ask an administrator")
	if strings.Contains(body, `<form method="post" action="/u/1/households"`) {
		t.Error("a form that would be refused")
	}
	// Only a member: who to ask; creating is offered when the backend allows it.
	fs.fail(answering(200, memberHouseholdJSON), "GET", "/users/1/households/8")
	fs.fail(answering(200, `{"id":10,"name":"Cabin","members":[]}`), "GET", "/users/1/households/10")
	body = households(page+"?kind=scale", `{"households":[{"id":8,"name":"Gym"},{"id":10,"name":"Cabin"}],"can_create":true}`).body
	contains(t, body, "Ask an owner", "Ask Sam to add the device.", "Ask an owner to add the device.", `href="/u/1/households/8"`, "Create and continue")
	if strings.Contains(body, "Which household is the scale for?") {
		t.Error("a member is offered a household picker they cannot use")
	}
	fs.heal()
	fs.fail(answering(200, memberHouseholdJSON), "GET", "/users/1/households/8")
	fs.fail(answering(200, `{"id":10,"name":"Cabin","members":[]}`), "GET", "/users/1/households/10")
	body = households(page+"?kind=scale", `{"households":[{"id":8,"name":"Gym"}],"can_create":false}`).body
	contains(t, body, "Ask an owner", "Ask Sam to add the device.")
	if strings.Contains(body, "Create and continue") || strings.Contains(body, "/setup") {
		t.Error("a member is offered what they cannot do")
	}
	fs.fail(answering(200, `{"households":[{"id":10,"name":"Cabin"}],"can_create":false}`), "GET", "/users/1/households")
	fs.fail(serverError, "GET", "/users/1/households/10")
	if res := fs.get(page + "?kind=scale"); res.code != http.StatusServiceUnavailable {
		t.Errorf("%d", res.code)
	}
	fs.fail(serverError, "GET", "/users/1/households")
	if res := fs.get(page); res.code != http.StatusServiceUnavailable {
		t.Errorf("%d", res.code)
	}
	if res := fs.get("/u/2/devices/add"); res.code != http.StatusNotFound {
		t.Errorf("another person: %d", res.code)
	}
	if res := fs.anonymous("GET", page, nil); res.code == http.StatusOK {
		t.Error("an anonymous visitor saw it")
	}
}

func TestAHouseholdCreatedToAddADeviceLeadsToTheWizard(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, `{"id":7,"message":"Done it."}`), "POST", "/users/1/households")
	for kind, want := range map[string]string{"scale": "/u/1/households/7/setup?kind=scale", "sleep": "/u/1/households/7/setup?kind=sleep",
		"": "/u/1/households/7/setup", "https://example.com/": "/u/1/households/7/setup"} {
		if res := fs.post("/u/1/households", v("name", "Home", "next", "setup", "kind", kind)); !flashed(res, want, "Done+it.") {
			t.Errorf("kind %q: %q", kind, res.header.Get("Location"))
		}
	}
	if res := fs.post("/u/1/households", v("name", "Home", "next", "https://example.com/", "kind", "scale")); !flashed(res, "/u/1/households/7", "Done+it.") {
		t.Errorf("a made-up next: %q", res.header.Get("Location"))
	}
	fs.fail(answering(200, `{"refused":true,"message":"Not so."}`), "POST", "/users/1/households")
	for kind, want := range map[string]string{"": "/u/1/devices/add", "scale": "/u/1/devices/add?kind=scale",
		"sleep": "/u/1/devices/add?kind=sleep", "https://example.com/": "/u/1/devices/add"} {
		if res := fs.post("/u/1/households", v("name", "Home", "next", "setup", "kind", kind)); !flashed(res, want, "Not+so.") {
			t.Errorf("refused kind %q: %q", kind, res.header.Get("Location"))
		}
	}
}

func TestTheScalePageSaysWhenItCannotAskForItsHousehold(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, `{"device_id":4,"label":"Bathroom","members":[],"readings":[],"unassigned":[]}`), "GET", "/users/1/devices/scales/4")
	fs.fail(serverError, "GET", "/users/1/devices")
	if res := fs.get("/u/1/scales/4"); res.code != http.StatusServiceUnavailable {
		t.Errorf("%d", res.code)
	}
	fs.fail(answering(200, `{"devices":[{"device_id":4,"household_id":7}]}`), "GET", "/users/1/devices")
	fs.fail(serverError, "GET", "/users/1/households/7")
	if res := fs.get("/u/1/scales/4"); res.code != http.StatusServiceUnavailable {
		t.Errorf("%d", res.code)
	}
}

func TestAddADeviceIsLinkedFromWhereDevicesAreLookedFor(t *testing.T) {
	fs := newFaultStack(t)
	contains(t, fs.get("/u/1/add").body, `href="/u/1/devices/add">Add a device`)
	contains(t, fs.get("/u/1/scales").body, "<h1>My devices</h1>", `href="/u/1/devices/add">Add a device`)
	contains(t, fs.get("/u/1").body, `href="/u/1/devices/add">Add a device`)
	fs.fail(answering(200, ownedHouseholdJSON), "GET", "/users/1/households/7")
	fs.fail(answering(200, `{"weigh_ins":[]}`), "GET", "/users/1/households/7/unassigned")
	fs.fail(answering(200, `{"from":"2026-02-01T00:00:00Z","to":"2026-03-01T00:00:00Z","devices":[]}`), "GET", "/users/1/households/7/sleep")
	for _, p := range []string{"/u/1/households/7", "/u/1/households/7/devices", "/u/1/households/7/import"} {
		if res := fs.get(p); res.code != http.StatusOK || !strings.Contains(res.body, `href="/u/1/devices/add?hid=7">Add a device`) {
			t.Errorf("%s: %d %s", p, res.code, res.body)
		}
	}
}
