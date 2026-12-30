package frontend

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// The backend's side of sharing is faked: what the pages do with its answers is what is tested.

const sharesCall = "/users/1/shares"

func answerJSON(t *testing.T, v any) faultFn {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return answering(http.StatusOK, string(b))
}

// recording answers status with body and keeps what it was sent.
func recorded(got *string, status int, body string) faultFn {
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*got = r.Method + " " + r.URL.RequestURI() + " " + r.Header.Get(apiclient.HeaderShareToken) + " " + string(b)
		answering(status, body)(w, r)
	}
}

func refusal(status int, code, msg string) faultFn {
	return answering(status, `{"code":"`+code+`","message":"`+msg+`"}`)
}

func setProfile(fs *faultStack, kv ...string) {
	fs.t.Helper()
	form := v(append([]string{"username", "root", "email", "root@example.com"}, kv...)...)
	if res := fs.post("/u/1/profile", form); res.code >= 400 {
		fs.t.Fatalf("profile: %d %s", res.code, res.body)
	}
}

const twoShares = `{"can_share":true,"shares":[
 {"id":5,"email":"ann@example.com","state":"active","recipient":"Ann <b>","metrics":["weight_kg","dexa"],"since":"2026-01-01T00:00:00Z","ends_at":"2026-03-01T00:00:00Z","viewed_at":"2026-02-02T10:30:00Z","created_at":"2026-01-01T00:00:00Z","expires_at":"2026-01-31T00:00:00Z"},
 {"id":6,"email":"bob@example.com","state":"pending","metrics":["blood-pressure"],"created_at":"2026-01-01T00:00:00Z","expires_at":"2026-01-31T12:00:00Z"},
 {"id":7,"email":"cy@example.com","state":"declined","metrics":["bmi"],"created_at":"2026-01-01T00:00:00Z","expires_at":"2026-01-31T00:00:00Z"},
 {"id":8,"email":"dee@example.com","state":"expired","metrics":["bmi"],"created_at":"2026-01-01T00:00:00Z","expires_at":"2026-01-31T00:00:00Z"},
 {"id":9,"email":"eve@example.com","state":"ended","metrics":["bmi"],"created_at":"2026-01-01T00:00:00Z","expires_at":"2026-01-31T00:00:00Z"},
 {"id":10,"email":"fay@example.com","state":"odd","metrics":["bmi"],"created_at":"2026-01-01T00:00:00Z","expires_at":"2026-01-31T00:00:00Z"}]}`

// card is the part of a page from the card with the id to the next one.
func card(t *testing.T, body, id string) string {
	t.Helper()
	i := strings.Index(body, `id="`+id+`"`)
	if i < 0 {
		t.Fatalf("no card %s", id)
	}
	end := strings.Index(body[i:], "</section>")
	return body[i : i+end]
}

func TestTheSharesPageListsSharesWithTheirStateAndButtons(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, twoShares), "GET", sharesCall)
	body := fs.get("/u/1/settings/shares").body
	contains(t, body, "Share your health data", "fat mass and body fat % together give the weight", `name="email"`)
	if strings.Contains(card(t, body, "share-new"), " checked") {
		t.Error("something is ticked beforehand")
	}
	ann := card(t, body, "share-5")
	contains(t, ann, "Ann &lt;b&gt;", "ann@example.com", "Active", "Weight, DEXA scans", "2026-01-01", "2026-02-28",
		"Last viewed", `action="/u/1/settings/shares/5/delete" data-confirm="Stop sharing with Ann &lt;b&gt;?"`,
		`action="/u/1/settings/shares/5"`, `value="weight_kg" checked`, `name="since" value="2026-01-01"`, `name="ends_on" value="2026-02-28"`)
	if strings.Contains(ann, "/resend") || strings.Contains(ann, `name="email"`) || strings.Contains(ann, "lapses") {
		t.Errorf("an active share: %s", ann)
	}
	contains(t, card(t, body, "share-6"), "Waiting for an answer", "Everything", "You stop it", "The invitation lapses", "2026-01-31", "/6/resend")
	declined := card(t, body, "share-7")
	contains(t, declined, "Declined", "invite them again 30 days after")
	if strings.Contains(declined, "<form") {
		t.Error("a declined share has buttons")
	}
	contains(t, card(t, body, "share-8"), "Not answered in time", "/8/resend", "/8/delete")
	contains(t, card(t, body, "share-9"), "Ended", "/9/delete")
	contains(t, card(t, body, "share-10"), "odd")

	setProfile(fs, "timezone", "America/New_York")
	contains(t, card(t, fs.get("/u/1/settings/shares").body, "share-5"), "2026-02-28", "2026-01-01")
}

func TestNothingNewCanBeSharedWithoutEMail(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, `{"can_share":false,"shares":[{"id":6,"email":"b@example.com","state":"pending","metrics":["bmi"]}]}`), "GET", sharesCall)
	body := fs.get("/u/1/settings/shares").body
	contains(t, body, "an administrator has to set up e-mail first", "/6/delete")
	if strings.Contains(body, `name="email"`) || strings.Contains(body, "/resend") {
		t.Error("something can be sent without e-mail")
	}
	fs.fail(answering(200, `{"can_share":true,"shares":[]}`), "GET", sharesCall)
	contains(t, fs.get("/u/1/settings/shares").body, "You do not share anything with anybody.")
}

func TestSharingSendsTheFormAndReturnsWithAMessage(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, `{"can_share":true,"shares":[]}`), "GET", sharesCall)
	form := url.Values{"email": {" ann@example.com "}, "metric": {"weight_kg", "bmi"}, "since": {"2026-01-01"}, "ends_on": {""}}
	for _, c := range []struct {
		name, path, call, method, want, msg string
		form                                url.Values
	}{
		{"create", "/u/1/settings/shares", sharesCall, "POST", `{"email":"ann@example.com","metrics":["weight_kg","bmi"],"since":"2026-01-01","ends_on":""}`, "The invitation is on its way.", form},
		{"update", "/u/1/settings/shares/5", sharesCall + "/5", "POST", `{"metrics":["weight_kg","bmi"],"since":"2026-01-01","ends_on":""}`, "Share changed.", form},
		{"resend", "/u/1/settings/shares/5/resend", sharesCall + "/5/resend", "POST", "", "Sent again.", nil},
		{"revoke", "/u/1/settings/shares/5/delete", sharesCall + "/5", "DELETE", "", "You stopped sharing.", nil},
	} {
		var got string
		fs.fail(recorded(&got, 200, `{}`), c.method, c.call)
		res := fs.post(c.path, c.form)
		loc := res.header.Get("Location")
		if res.code != http.StatusSeeOther || !strings.HasPrefix(loc, "/u/1/settings/shares?msg=") {
			t.Fatalf("%s: %d %q %s", c.name, res.code, loc, res.body)
		}
		if !strings.HasSuffix(got, " "+c.want) || !strings.Contains(got, c.call) {
			t.Errorf("%s sent %q", c.name, got)
		}
		fs.fail(answering(200, `{"can_share":true,"shares":[]}`), "GET", sharesCall)
		contains(t, fs.get(loc).body, c.msg)
	}
}

func TestARefusedShareKeepsWhatWasTyped(t *testing.T) {
	fs := newFaultStack(t)
	// The list and the new share are the same path with another method.
	fs.fail(answering(200, twoShares), "GET", sharesCall)
	form := url.Values{"email": {"typed@example.com"}, "metric": {"bmi"}, "since": {"2025-05-05"}, "ends_on": {"2027-01-01"}}
	for code, status := range map[string]int{apiclient.CodeInvalid: 400, apiclient.CodeExists: 409, apiclient.CodeThrottled: 429, apiclient.CodeUnavailable: 409} {
		fs.fail(refusal(status, code, "Refused: "+code+"."), "POST", sharesCall)
		res := fs.post("/u/1/settings/shares", form)
		want := http.StatusUnprocessableEntity
		if status == 429 {
			want = status
		}
		if res.code != want {
			t.Errorf("%s: %d", code, res.code)
		}
		contains(t, res.body, "Refused: "+code+".")
		contains(t, card(t, res.body, "share-new"), `value="typed@example.com"`, `value="bmi" checked`, `value="2025-05-05"`, `value="2027-01-01"`)
		if strings.Contains(card(t, res.body, "share-6"), "typed@") || strings.Contains(card(t, res.body, "share-6"), "2025-05-05") {
			t.Errorf("%s: what was typed is on another share", code)
		}
	}
	fs.fail(refusal(400, apiclient.CodeInvalid, "No such day."), "POST", sharesCall+"/6")
	res := fs.post("/u/1/settings/shares/6", form)
	contains(t, res.body, "No such day.")
	contains(t, card(t, res.body, "share-6"), "<details open>", `value="2025-05-05"`, `value="bmi" checked`)
	if strings.Contains(card(t, res.body, "share-new"), "2025-05-05") {
		t.Error("an edit filled the new form")
	}
}

func TestSharingAsksForTheTwoStepCode(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(refusal(403, apiclient.CodeStepUp, "Enter your code."), "POST", sharesCall)
	res := fs.post("/u/1/settings/shares", v("email", "a@b.example", "metric", "bmi"))
	const verify = "/u/1/settings/shares/verify"
	if res.code != http.StatusSeeOther || res.header.Get("Location") != verify {
		t.Fatalf("%d %q", res.code, res.header.Get("Location"))
	}
	const step = "/users/1/step-up"
	fs.fail(answering(200, `{"needed":true}`), "GET", step)
	contains(t, fs.get(verify).body, "Sharing health data asks for your two-step code.", `action="`+verify+`"`)
	fs.fail(answering(200, `{"mode":"admin","error":"Wrong code.","status":422}`), "POST", step)
	if res := fs.post(verify, v("code", "1")); res.code != http.StatusUnprocessableEntity {
		t.Errorf("%d", res.code)
	} else {
		contains(t, res.body, "Wrong code.", `action="`+verify+`"`)
	}
	fs.fail(answering(200, `{"redirect":"/u/1/households"}`), "POST", step)
	if res := fs.post(verify, v("code", "1")); res.code != http.StatusSeeOther || !strings.HasPrefix(res.header.Get("Location"), "/u/1/settings/shares?msg=Code+accepted") {
		t.Errorf("%d %q", res.code, res.header.Get("Location"))
	}
	fs.fail(answering(200, `{"needed":false}`), "GET", step)
	if res := fs.get(verify); res.header.Get("Location") != "/u/1/settings/shares" {
		t.Errorf("%d %q", res.code, res.header.Get("Location"))
	}
	for _, method := range []string{"GET", "POST"} {
		fs.fail(serverError, method, step)
	}
	if a, b := fs.get(verify).code, fs.post(verify, v("code", "1")).code; a != 503 || b != 503 {
		t.Errorf("%d %d", a, b)
	}
}

func TestSharePagesFailAsTheBackendDoes(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(serverError, "GET", sharesCall)
	if res := fs.get("/u/1/settings/shares"); res.code != http.StatusServiceUnavailable {
		t.Errorf("list: %d", res.code)
	}
	fs.fail(refusal(404, apiclient.CodeNotFound, "No such share."), "DELETE", sharesCall+"/5")
	if res := fs.post("/u/1/settings/shares/5/delete", nil); res.code != http.StatusNotFound {
		t.Errorf("revoke: %d", res.code)
	}
	for _, p := range []string{"x", "x/resend", "x/delete"} {
		if res := fs.post("/u/1/settings/shares/"+p, nil); res.code != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.code)
		}
	}
	if res := fs.get("/u/2/settings/shares"); res.code != http.StatusNotFound {
		t.Errorf("another user: %d", res.code)
	}
}
