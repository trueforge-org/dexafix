package frontend

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

const friendsCall = "/users/1/friends"

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func ptr(f float64) *float64 { return &f }

// mainOf is the content of a page, without the header's sign-out form and the footer.
func mainOf(t *testing.T, body string) string {
	t.Helper()
	i, j := strings.Index(body, "<main"), strings.Index(body, "</main>")
	if i < 0 || j < i {
		t.Fatalf("no main: %s", body)
	}
	return body[i:j]
}

func TestTheFriendsPageOffersWhatWaitsAndListsWhatIsShared(t *testing.T) {
	fs := newFaultStack(t)
	ends := at("2026-03-01T00:00:00Z")
	page := apiclient.FriendsPage{
		Pending: []apiclient.ReceivedShare{{ID: 4, Owner: "<i>Ann</i>", Metrics: []string{"bmi", "weight_kg"}, ExpiresAt: at("2026-01-31T12:00:00Z"), EndsAt: &ends}},
		Active:  []apiclient.ReceivedShare{{ID: 5, Owner: "Bob", Metrics: []string{"dexa"}, EndsAt: &ends}},
	}
	fs.fail(answerJSON(t, page), "GET", friendsCall)
	body := fs.get("/u/1/friends").body
	contains(t, body, "&lt;i&gt;Ann&lt;/i&gt; wants to share", "Weight, BMI", "lapses 2026-01-31", "until 2026-02-28",
		`action="/u/1/friends/4/answer"`, `value="accept"`, `value="decline"`,
		`<a href="/u/1/friends/5">Bob</a>`, "DEXA scans", `href="/u/1/friends" class="active" aria-current="page">Friends</a>`)

	page.Unverified = true
	fs.fail(answerJSON(t, page), "GET", friendsCall)
	body = fs.get("/u/1/friends").body
	contains(t, body, "must be confirmed before you can accept", `value="decline"`)
	if strings.Contains(body, `value="accept"`) {
		t.Error("an unconfirmed address may accept")
	}

	fs.fail(answering(200, `{}`), "GET", friendsCall)
	contains(t, fs.get("/u/1/friends").body, "Nobody shares health data with you yet.")
	fs.fail(serverError, "GET", friendsCall)
	if res := fs.get("/u/1/friends"); res.code != http.StatusServiceUnavailable {
		t.Errorf("%d", res.code)
	}
}

func TestAnsweringAndRemovingAShare(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, `{}`), "GET", friendsCall)
	follow := func(res result, msg string) {
		t.Helper()
		loc := res.header.Get("Location")
		if res.code != http.StatusSeeOther || !strings.HasPrefix(loc, "/u/1/friends?msg=") {
			t.Fatalf("%d %q %s", res.code, loc, res.body)
		}
		contains(t, fs.get(loc).body, msg)
	}
	const answer = friendsCall + "/4/answer"
	var got string
	fs.fail(recorded(&got, 200, `{}`), "POST", answer)
	follow(fs.post("/u/1/friends/4/answer", v("answer", "accept")), "Accepted.")
	contains(t, got, `{"answer":"accept"}`)
	follow(fs.post("/u/1/friends/4/answer", v("answer", "decline")), "Declined.")
	fs.fail(answering(204, ``), "DELETE", friendsCall+"/4")
	follow(fs.post("/u/1/friends/4/remove", nil), "Removed.")

	for code, status := range map[string]int{apiclient.CodeForbidden: 403, apiclient.CodeInvalid: 400} {
		fs.fail(refusal(status, code, "Confirm your address first."), "POST", answer)
		res := fs.post("/u/1/friends/4/answer", v("answer", "accept"))
		if res.code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", code, res.code)
		}
		contains(t, res.body, "Confirm your address first.")
	}
	gone := refusal(404, apiclient.CodeNotFound, "not found")
	fs.fail(gone, "POST", answer)
	follow(fs.post("/u/1/friends/4/answer", v("answer", "accept")), notSharedAnyMore)
	fs.fail(gone, "DELETE", friendsCall+"/4")
	follow(fs.post("/u/1/friends/4/remove", nil), notSharedAnyMore)
	fs.fail(serverError, "DELETE", friendsCall+"/4")
	if res := fs.post("/u/1/friends/4/remove", nil); res.code != http.StatusServiceUnavailable {
		t.Errorf("%d", res.code)
	}
	for _, p := range []string{"x/answer", "x/remove"} {
		if res := fs.post("/u/1/friends/"+p, nil); res.code != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.code)
		}
	}
}

// fullFriend is a share of everything, with the owner's id nowhere in it (it is not in the contract).
func fullFriend() apiclient.FriendData {
	since, ends := at("2026-01-01T00:00:00Z"), at("2027-01-02T05:00:00Z")
	var all []string
	for _, m := range models.ShareMetrics {
		all = append(all, m.Key)
	}
	val := func(x float64, o estimate.Origin) estimate.Value { return estimate.Value{V: x, Origin: o} }
	sd := val(80, estimate.OriginMeasured)
	sd.SD = ptr(0.5)
	score := 81
	return apiclient.FriendData{
		Share:    apiclient.ReceivedShare{ID: 5, Owner: "<script>Ann</script>", State: models.ShareActive, Metrics: all, Since: &since, EndsAt: &ends},
		Timezone: "America/New_York",
		Days: []estimate.DayEstimate{
			{Date: at("2026-06-03T00:00:00Z"), Values: map[string]estimate.Value{"weight_kg": sd, "bmi": val(24, estimate.OriginInterpolated)}},
			{Date: at("2026-06-02T00:00:00Z"), Values: map[string]estimate.Value{"weight_kg": val(81, estimate.OriginMeasured)}},
		},
		Scans: []apiclient.FriendScan{{Date: at("2026-05-01T00:00:00Z"), WeightKg: ptr(82), BMDGCm2: ptr(1.2)}},
		Sections: map[string][]apiclient.FriendMeasurement{
			"blood-pressure": {{At: at("2026-06-03T02:00:00Z"), Values: map[string]float64{"systolic_bp_mmhg": 120}}, {At: at("2026-06-01T02:00:00Z"), Values: map[string]float64{"heart_pulse_bpm": 61}}},
			"impedance":      {{At: at("2026-06-03T02:00:00Z"), Values: map[string]float64{"impedance": 500}}},
		},
		Points: []apiclient.ChartPoint{
			{T: at("2026-06-01T02:00:00Z"), Key: "systolic_bp_mmhg", V: 118},
			{T: at("2026-06-03T02:00:00Z"), Key: "systolic_bp_mmhg", V: 120},
		},
		ECGs:     []apiclient.FriendECG{{ID: 31, At: at("2026-06-03T02:00:00Z"), N: 600, SamplingHz: 300, Values: map[string]float64{"ecg_heart_rate_bpm": 62, "ecg_afib_class": 0}}},
		HeartDay: []models.SeriesPoint{{T: at("2026-06-03T12:00:00Z").Unix(), V: 60}, {T: at("2026-06-03T12:05:00Z").Unix(), V: 70}},
		Nights: []apiclient.SleepNightSummary{
			{Start: at("2026-06-03T03:00:00Z"), Kind: "night", AsleepMinutes: 420, SleepScore: apiclient.SleepScore{Value: &score}, Source: "Sleep mat (Bed)"},
			{Start: at("2026-01-01T03:00:00Z"), Kind: "nap"},
		},
	}
}

var formRe = regexp.MustCompile(`<form[^>]*>`)
var linkRe = regexp.MustCompile(`(?:href|action|hx-get|hx-post)="([^"]*)"`)

// readOnly checks that a friend's page changes nothing but the share and leads nowhere else.
func readOnly(t *testing.T, body string, remove bool) {
	t.Helper()
	m := mainOf(t, body)
	forms := formRe.FindAllString(m, -1)
	if remove && (len(forms) != 1 || !strings.Contains(forms[0], `action="/u/1/friends/5/remove"`)) {
		t.Errorf("forms: %q", forms)
	}
	if !remove && len(forms) != 0 {
		t.Errorf("forms: %q", forms)
	}
	for _, l := range linkRe.FindAllStringSubmatch(m, -1) {
		if !strings.HasPrefix(l[1], "/u/1/friends/5") {
			t.Errorf("a link out of the share: %q", l[1])
		}
	}
}

func TestAFriendsPageShowsWhatIsSharedReadOnly(t *testing.T) {
	fs := newFaultStack(t)
	var got string
	full := answerJSON(t, fullFriend())
	fs.fail(func(w http.ResponseWriter, r *http.Request) { got = r.URL.RawQuery; full(w, r) }, "GET", friendsCall+"/5")
	body := fs.get("/u/1/friends/5").body
	if got != "days=90" {
		t.Errorf("asked %q", got)
	}
	readOnly(t, body, true)
	contains(t, body, "&lt;script&gt;Ann&lt;/script&gt;", "Shared with you, read only", "America/New_York",
		"Shared from 2026-01-01.", "Until 2027-01-01.", `<div class="tile-label">Weight</div>`, "80.0 <small>kg</small>",
		"<h3>Weight</h3>", "80.00", "24.00", `class="num filled"`, `id="scans"`, "82.00", "1.20",
		"Blood pressure", "Systolic", "2026-06-02 22:00", "<td class=\"num\">–</td>",
		`href="/u/1/friends/5/ecg/31">View trace`, "62 bpm", "Continuous heart rate", "Heart rate on 2026-06-03",
		"2026-06-02 23:00", "7h 00m", "81", "No Temperature measurements.")
	for _, absent := range []string{"<script>Ann", "Fat mass</th>", "Diastolic", "Impedance", "Sleep mat (Bed)", "2025-12-31 22:00", "Delete"} {
		if strings.Contains(mainOf(t, body), absent) {
			t.Errorf("the page shows %q", absent)
		}
	}

	setProfile(fs, "timezone", "Europe/Amsterdam")
	fs.post("/u/1/units", v("preset", "us"))
	body = fs.get("/u/1/friends/5?range=all").body
	if got != "days=0" {
		t.Errorf("asked %q", got)
	}
	// The viewer's units, the owner's time zone.
	contains(t, body, "176.4 <small>lb</small>", "America/New_York", "2025-12-31 22:00", "180.8")
	contains(t, body, `class="active" aria-current="true">All</a>`)
}

func TestAFriendsPageWithOneMetricInventsNothing(t *testing.T) {
	fs := newFaultStack(t)
	d := apiclient.FriendData{Share: apiclient.ReceivedShare{ID: 5, Owner: "Ann", Metrics: []string{"weight_kg"}}, Timezone: "nowhere", Down: true}
	fs.fail(answerJSON(t, d), "GET", friendsCall+"/5")
	body := fs.get("/u/1/friends/5").body
	contains(t, body, "There is nothing to show in this range.", "could not be read right now", "Times are in UTC.")
	for _, absent := range []string{"<table", "<svg class", `class="tile"`, "ECG", "Sleep mat", "heart rate", "DEXA"} {
		if strings.Contains(mainOf(t, body), absent) {
			t.Errorf("the page shows %q", absent)
		}
	}
	d.Share.Metrics, d.Down = []string{models.ShareECG, models.ShareDailyHeart, models.ShareSleepNights}, false
	fs.fail(answerJSON(t, d), "GET", friendsCall+"/5")
	body = fs.get("/u/1/friends/5").body
	contains(t, body, "No ECG recordings.", "No heart rate through a day.", "No Sleep mat nights in this range.")
}

func TestASharedRecordingIsDrawnAndLinksOnlyToTheShare(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answerJSON(t, fullFriend()), "GET", friendsCall+"/5")
	samples := make([]float64, 900)
	for i := range samples {
		samples[i] = float64(i % 30)
	}
	x := fullFriend().ECGs[0]
	x.Samples = samples
	fs.fail(answerJSON(t, x), "GET", friendsCall+"/5/ecg/31")
	body := fs.get("/u/1/friends/5/ecg/31").body
	readOnly(t, body, false)
	contains(t, body, "ECG 2026-06-02 22:00", `class="ecg-line"`, "62 bpm", `<a href="/u/1/friends/5">`)

	gone := refusal(404, apiclient.CodeNotFound, "not found")
	for name, set := range map[string]func(){
		"the recording": func() { fs.fail(gone, "GET", friendsCall+"/5/ecg/31") },
		"the share": func() {
			fs.fail(answerJSON(t, x), "GET", friendsCall+"/5/ecg/31")
			fs.fail(gone, "GET", friendsCall+"/5")
		},
		"the page": func() { fs.fail(gone, "GET", friendsCall+"/5") },
	} {
		set()
		path := "/u/1/friends/5/ecg/31"
		if name == "the page" {
			path = "/u/1/friends/5"
		}
		res := fs.get(path)
		loc := res.header.Get("Location")
		if res.code != http.StatusSeeOther || !strings.HasPrefix(loc, "/u/1/friends?"+url.Values{"msg": {notSharedAnyMore}}.Encode()) {
			t.Errorf("%s: %d %q", name, res.code, loc)
		}
	}
	for _, p := range []string{"x", "x/ecg/1", "5/ecg/x"} {
		if res := fs.get("/u/1/friends/" + p); res.code != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.code)
		}
	}
}

func TestSharesThatWaitAreCountedAndOnHome(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, `{"shares":2,"invites":1}`), "GET", "/users/1/attention")
	contains(t, fs.get("/u/1/attention").body, "3 items need attention")
	contains(t, fs.get("/u/1").body, "2 shares to answer", `href="/u/1/friends">Review`)
	fs.fail(answering(200, `{"shares":1}`), "GET", "/users/1/attention")
	contains(t, fs.get("/u/1").body, "1 share to answer")
}
