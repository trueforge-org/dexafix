package frontend

import (
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// recording answers like answering and keeps what the frontend sent.
func recording(sent *[]string, status int, body string) faultFn {
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*sent = append(*sent, strings.TrimSpace(r.URL.RequestURI()+" "+string(b)))
		answering(status, body)(w, r)
	}
}

const myScalesJSON = `{
 "devices":[{"device_id":1,"label":"Bathroom","short_name":"RT","screens":"2,1","owner":true},{"device_id":2,"label":"Gym","owner":false}],
 "invites":[{"device_id":3,"label":"Attic","invited_by":"Alex","at":"2026-12-01T07:00:00Z"},{"device_id":4,"label":"Cellar","at":"2026-12-02T07:00:00Z"}],
 "unassigned":[{"id":11,"device_id":1,"label":"Bathroom","measured_at":"2026-12-03T07:12:00Z","weight_kg":72.34,"fat_ratio_pct":20.5},{"id":12,"device_id":2,"label":"Gym","measured_at":"2026-12-04T07:12:00Z"}],
 "received":[{"reading_id":21,"device_id":1,"label":"Bathroom","by":"Sam","at":"2026-12-05T07:00:00Z","measured_at":"2026-12-04T06:00:00Z","weight_kg":80}],
 "notices":[{"id":31,"device_id":1,"kind":"device.move","text":"Sam moved a reading to you","at":"2026-12-05T07:00:00Z","read":false},{"id":32,"device_id":1,"kind":"x","text":"An old notice","at":"2026-12-01T07:00:00Z","read":true}]}`

const ownerScaleJSON = `{"device_id":1,"label":"Bathroom",
 "members":[{"user_id":1,"name":"root","short_name":"RT","owner":true},{"user_id":2,"name":"Sam <b>","screens":"1","owner":false}],
 "readings":[{"id":41,"user_id":2,"measured_at":"2026-12-06T07:00:00Z","weight_kg":70,"fat_ratio_pct":19.04,"moved_from":1},{"id":42,"user_id":1,"measured_at":"2026-12-05T07:00:00Z"}],
 "next":"cur sor",
 "unassigned":[{"id":51,"device_id":1,"measured_at":"2026-12-07T07:00:00Z","weight_kg":65.5}]}`

func contains(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("the page lacks %q", w)
		}
	}
}

func TestThePersonsScalesPageShowsEverySection(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, myScalesJSON), "GET", "/users/1/devices")
	res := fs.get("/u/1/scales")
	if res.code != 200 {
		t.Fatalf("%d %s", res.code, res.body)
	}
	contains(t, res.body,
		`href="/u/1/scales/1"`, "Owner</span>", "Gym", "2,1",
		"the owners of the scale can see and move the readings taken on it", "Alex invited you", "You were invited", `action="/u/1/scales/3/answer"`, "Accept", "Decline",
		`action="/u/1/scale-weighins/11"`, "This was me", "Not me", "72.3", "20.5",
		`action="/u/1/scales/1/readings/21/reject"`, "Sam", "80.0",
		"Sam moved a reading to you", "An old notice", `value="31"`, "Mark all as read",
		`action="/u/1/scales/1/leave"`)
	if strings.Contains(res.body, `value="32"`) || strings.Contains(res.body, `href="/u/1/scales/2"`) {
		t.Error("a read notice can be marked again, or a member got the owner's link")
	}
}

func TestAPersonWithoutScalesSeesSoAndIsLinkedThere(t *testing.T) {
	fs := newFaultStack(t)
	res := fs.get("/u/1/scales")
	contains(t, res.body, "You are not on a shared scale", `href="/u/1/scales"`)
	for _, absent := range []string{"Invitations", "Weigh-ins to claim", "Readings moved to you", "Mark all as read"} {
		if strings.Contains(res.body, absent) {
			t.Errorf("an empty page shows %q", absent)
		}
	}
	contains(t, fs.get("/u/1/settings").body, `href="/u/1/scales"`)
	if res := fs.get("/u/2/scales"); res.code != http.StatusNotFound {
		t.Fatalf("another user's page: %d", res.code)
	}
	if res := fs.anonymous("GET", "/u/1/scales", nil); res.code == 200 {
		t.Fatal("an anonymous visitor saw the page")
	}
}

func TestTheOwnersPageShowsMembersReadingsAndUnassignedWeighIns(t *testing.T) {
	fs := newFaultStack(t)
	var sent []string
	fs.fail(recording(&sent, 200, ownerScaleJSON), "GET", "/users/1/devices/scales/1")
	res := fs.get("/u/1/scales/1")
	if res.code != 200 {
		t.Fatalf("%d %s", res.code, res.body)
	}
	contains(t, res.body, "Bathroom", "Sam &lt;b&gt;", "Make owner", "Remove as owner", "Save slot", `name="login"`,
		`name="reading" value="41"`, "19.0", `value="41:1"`, "Move back", "root",
		`action="/u/1/scales/1/assign/51"`, "65.5", `href="/u/1/scales/1?before=cur%20sor"`)
	if strings.Contains(res.body, "Newest readings") || strings.Count(res.body, `value="remove"`) != 1 {
		t.Error("the first page links to itself, or an owner can remove themselves here")
	}
	res = fs.get("/u/1/scales/1?before=abc")
	contains(t, res.body, "Newest readings")
	if len(sent) != 2 || !strings.HasSuffix(sent[1], "?before=abc") {
		t.Fatalf("%q", sent)
	}
	fs.fail(answering(200, `{"device_id":1,"label":"Empty","members":[],"readings":[],"unassigned":[]}`), "GET", "/users/1/devices/scales/1")
	res = fs.get("/u/1/scales/1")
	contains(t, res.body, "No readings of members in this period")
	if strings.Contains(res.body, "Unassigned weigh-ins") || strings.Contains(res.body, `class="pager"`) {
		t.Error("an empty scale shows lists")
	}
	fs.fail(answering(403, `{"code":"forbidden","error":"Only an owner of this scale can do that."}`), "GET", "/users/1/devices/scales/1")
	if res = fs.get("/u/1/scales/1"); res.code != http.StatusForbidden || !strings.Contains(res.body, "Only an owner") {
		t.Fatalf("%d %s", res.code, res.body)
	}
}

func TestEveryScaleActionReachesTheBackendAndShowsItsAnswer(t *testing.T) {
	fs := newFaultStack(t)
	const own = "/users/1/devices/scales/1"
	const to = "/u/1/scales/1"
	cases := []struct {
		name, path string
		form       url.Values
		backend    string // the internal path
		body       string // what the backend gets
		back       string // the page it goes back to
	}{
		{"accept", "/u/1/scales/3/answer", v("action", "accept"), "/users/1/devices/invites/3", `{"action":"accept"}`, "/u/1/scales"},
		{"claim", "/u/1/scale-weighins/11", v("action", "claim"), "/users/1/devices/unassigned/11", `{"action":"claim"}`, "/u/1/scales"},
		{"send back", "/u/1/scales/1/readings/21/reject", nil, own + "/readings/21/reject", ``, "/u/1/scales"},
		{"leave", "/u/1/scales/1/leave", nil, own + "/leave", ``, "/u/1/scales"},
		{"mark one", "/u/1/scale-notices/read", v("notice", "31"), "/users/1/devices/notices/read", `{"ids":[31]}`, "/u/1/scales"},
		{"mark all", "/u/1/scale-notices/read", nil, "/users/1/devices/notices/read", `{}`, "/u/1/scales"},
		{"move checked", to + "/move", url.Values{"to": {"2"}, "reading": {"41", "42"}, "current": {"pw"}}, own + "/move", `{"reading_ids":[41,42],"to_user_id":2,"current":"pw"}`, to},
		{"move back", to + "/move", url.Values{"to": {""}, "reading": {"42"}, "back": {"41:1"}}, own + "/move", `{"reading_ids":[41],"to_user_id":1}`, to},
		{"assign", to + "/assign/51", v("to", "2"), own + "/unassigned/51/assign", `{"to_user_id":2}`, to},
		{"invite", to + "/members", v("change", "invite", "login", " sam "), own + "/members", `{"invite":"sam"}`, to},
		{"remove", to + "/members", v("change", "remove", "member", "2"), own + "/members", `{"remove":2}`, to},
		{"slot", to + "/members", v("change", "slot", "member", "2", "short_name", "SM", "screens", "1,2"), own + "/members", `{"slot":{"user_id":2,"short_name":"SM","screens":"1,2"}}`, to},
		{"make owner", to + "/members", v("change", "owner", "member", "2", "owner", "1"), own + "/members", `{"owner":{"user_id":2,"owner":true}}`, to},
		{"unmake owner", to + "/members", v("change", "owner", "member", "2", "owner", "0"), own + "/members", `{"owner":{"user_id":2,"owner":false}}`, to},
		{"no change", to + "/members", nil, own + "/members", `{}`, to},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fs.heal()
			var sent []string
			fs.fail(recording(&sent, 200, `{"message":"Done it."}`), "POST", c.backend)
			res := fs.post(c.path, c.form)
			if res.code != http.StatusSeeOther || !strings.HasPrefix(res.header.Get("Location"), c.back+"?msg=Done+it.") {
				t.Fatalf("%d %q %s", res.code, res.header.Get("Location"), res.body)
			}
			want := strings.TrimSpace("/internal/v1" + c.backend + " " + c.body)
			if len(sent) != 1 || sent[0] != want {
				t.Fatalf("sent %q, want %q", sent, want)
			}
			// The message shows on the page it goes back to.
			fs.fail(answering(200, ownerScaleJSON), "GET", own)
			contains(t, fs.get(res.header.Get("Location")).body, "Done it.")

			// A backend that is down is said so.
			for _, fault := range []faultFn{serverError, cutOff} {
				fs.fail(fault, "POST", c.backend)
				if res := fs.post(c.path, c.form); res.code != http.StatusServiceUnavailable {
					t.Fatalf("%d %s", res.code, res.body)
				}
			}
		})
	}
}

func TestARefusalThePersonCanDoSomethingAboutIsShownOnThePage(t *testing.T) {
	fs := newFaultStack(t)
	move := url.Values{"to": {"2"}, "reading": {"41"}}
	const call = "/users/1/devices/scales/1/move"
	for name, c := range map[string]struct {
		status     int
		body, want string
	}{
		"a wrong password":  {422, `{"code":"invalid","error":"Enter your current password to make this change."}`, "Enter your current password"},
		"too many guesses":  {429, `{"code":"throttled","error":"Too many wrong passwords. Try again later."}`, "Too many wrong passwords"},
		"a stale session":   {401, `{"code":"invalid","error":"Sign in again to make this change."}`, "Sign in again"},
		"a refusal":         {200, `{"refused":true,"message":"Choose 1 to 50 readings."}`, "Choose 1 to 50"},
		"a very long reply": {200, `{"message":"` + strings.Repeat("x", 2*maxFlashLen) + `"}`, "xxxx"},
	} {
		t.Run(name, func(t *testing.T) {
			fs.fail(answering(c.status, c.body), "POST", call)
			res := fs.post("/u/1/scales/1/move", move)
			loc, _ := url.Parse(res.header.Get("Location"))
			if res.code != http.StatusSeeOther || !strings.Contains(loc.Query().Get("msg"), c.want) || len(loc.Query().Get("msg")) > maxFlashLen {
				t.Fatalf("%d %q", res.code, res.header.Get("Location"))
			}
		})
	}
	t.Run("a reading that is gone", func(t *testing.T) {
		fs.fail(answering(404, `{"code":"not_found","error":"not found"}`), "POST", call)
		if res := fs.post("/u/1/scales/1/move", move); res.code != http.StatusNotFound {
			t.Fatalf("%d", res.code)
		}
	})
	t.Run("no message, no flash", func(t *testing.T) {
		fs.fail(answering(200, `{}`), "POST", "/users/1/devices/notices/read")
		if res := fs.post("/u/1/scale-notices/read", nil); res.header.Get("Location") != "/u/1/scales" {
			t.Fatalf("%q", res.header.Get("Location"))
		}
	})
}

func TestScaleFormsAreCheckedBeforeTheBackendIsAsked(t *testing.T) {
	fs := newFaultStack(t)
	fs.failAll(serverError, guards...)
	for name, form := range map[string]url.Values{
		"nobody chosen": {"reading": {"1"}},
		"a bad reading": {"reading": {"x"}, "to": {"2"}},
		"a bad button":  {"back": {"41"}},
	} {
		res := fs.post("/u/1/scales/1/move", form)
		if res.code != http.StatusSeeOther || !strings.Contains(res.header.Get("Location"), "Choose+the+readings") {
			t.Errorf("%s: %d %q", name, res.code, res.header.Get("Location"))
		}
	}
	if res := fs.post("/u/1/scales/1/assign/5", nil); !strings.Contains(res.header.Get("Location"), "Choose+who") {
		t.Errorf("assign without a member: %d", res.code)
	}
	for _, p := range []string{
		"/u/1/scales/x/answer", "/u/1/scales/x/leave", "/u/1/scales/x/readings/1/reject", "/u/1/scales/1/readings/x/reject",
		"/u/1/scale-weighins/x", "/u/1/scales/x/move", "/u/1/scales/x/assign/1", "/u/1/scales/1/assign/x", "/u/1/scales/x/members",
	} {
		if res := fs.post(p, nil); res.code != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.code)
		}
	}
	if res := fs.post("/u/1/scale-notices/read", v("notice", "x")); res.code != http.StatusNotFound {
		t.Errorf("a bad notice: %d", res.code)
	}
	if res := fs.get("/u/1/scales/x"); res.code != http.StatusNotFound {
		t.Errorf("a bad scale: %d", res.code)
	}
	if res := fs.get("/u/1/scales"); res.code != http.StatusServiceUnavailable {
		t.Errorf("the page with a broken backend: %d", res.code)
	}
	if res := fs.get("/u/1/scales/1"); res.code != http.StatusServiceUnavailable {
		t.Errorf("the owner page with a broken backend: %d", res.code)
	}
}

// With a real backend: the person an administrator puts on a new scale owns it.
func TestTheOwnerOfARealScaleSeesItAndCanLeaveItAlone(t *testing.T) {
	fs := newScalesStack(t)
	fs.followed(fs.post("/admin/scales/enroll", enrolForm(strings.Replace(scaleRecord, "%d", strconv.FormatInt(nowUnix()-5, 10), 1))))
	fs.followed(fs.post("/admin/scales/1/slots", url.Values{"slot_user": {"root"}, "slot_short": {"rt"}}))
	contains(t, fs.get("/u/1/scales").body, "Bathroom", `href="/u/1/scales/1"`, "RT")
	contains(t, fs.get("/u/1/scales/1").body, "Bathroom", "root", "No readings of members")
	contains(t, fs.followed(fs.post("/u/1/scales/1/members", v("change", "invite", "login", "nobody"))).body, "If that user exists")
	contains(t, fs.followed(fs.post("/u/1/scales/1/members", v("change", "slot", "member", "1", "short_name", "me"))).body, "Saved.", `value="ME"`)
	// Nobody else is on the scale, so its only owner may go.
	contains(t, fs.followed(fs.post("/u/1/scales/1/leave", nil)).body, "You left the scale.", "You are not on a shared scale")
}

func TestReadingsOfAYowScaleAreNamedSo(t *testing.T) {
	if sourceName("yow") != "YOW scale" || sourceName("withings") != "withings" || sourceName("manual") != "manual" {
		t.Fatal(sourceName("yow"))
	}
}

func TestTheOwnersPageWithdrawsInvitationsAndPagesWeighIns(t *testing.T) {
	fs := newFaultStack(t)
	var sent []string
	body := strings.Replace(ownerScaleJSON, `"next":"cur sor",`, `"waiting_next":"w 1",`, 1)
	fs.fail(recording(&sent, 200, body), "GET", "/users/1/devices/scales/1")
	res := fs.get("/u/1/scales/1")
	contains(t, res.body, "Withdraw invitation", `value="cancel"`, "Older weigh-ins", `?waiting=w%201#unassigned`)
	res = fs.get("/u/1/scales/1?waiting=abc")
	contains(t, res.body, "Newest weigh-ins")
	if last := sent[len(sent)-1]; !strings.Contains(last, "waiting=abc") {
		t.Errorf("sent %q", last)
	}
	fs.fail(recording(&sent, 200, `{"message":"done"}`), "POST", "/users/1/devices/scales/1/members")
	fs.post("/u/1/scales/1/members", url.Values{"change": {"cancel"}, "login": {" pat "}})
	if last := sent[len(sent)-1]; !strings.Contains(last, `{"cancel":"pat"}`) {
		t.Errorf("sent %q", last)
	}
}
