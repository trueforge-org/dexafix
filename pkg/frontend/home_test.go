package frontend

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/estimate"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

func lacks(t *testing.T, body string, absent ...string) {
	t.Helper()
	for _, a := range absent {
		if strings.Contains(body, a) {
			t.Errorf("the page has %q", a)
		}
	}
}

func TestHomeGuidesANewUserThroughThreeSteps(t *testing.T) {
	fs := newFaultStack(t)
	res := fs.get("/u/1")
	if res.code != http.StatusOK || strings.Count(res.body, "<h1") != 1 {
		t.Fatalf("home: %d", res.code)
	}
	contains(t, res.body, "Welcome, root", `<a href="/u/1" class="active" aria-current="page">Home</a>`,
		"Three steps to your first corrected estimate", "Enter your height", `href="/u/1/settings">Open profile`,
		`href="/u/1/add/reading">Type one in`, `href="/admin/integrations#withings">Set up Withings`, `href="/u/1/add/dexa">Add scan`,
		"No DEXA scan yet? Your scale readings are shown and averaged, but not corrected.",
		"Heart and temperature appear here after a Withings import.", "How it works")
	lacks(t, res.body, `class="subtabs"`, "Needs attention", "Body composition", "home-cards", "(done)", "Connect Withings", "data-consent-open")
}

func TestHomeTicksTheStepsThatAreDoneAndDropsTheListAfterTheLast(t *testing.T) {
	fs := newFaultStack(t)
	today := time.Now().UTC()
	fs.post("/u/1/scale", v("measured_at", today.AddDate(0, 0, -1).Format(dateLayout)+"T08:00", "weight_kg", "80"))
	body := fs.get("/u/1").body
	contains(t, body, "Good to see you, root", "Add scale readings<span class=\"sr-only\"> (done)</span>",
		"Body composition", `href="/u/1/estimates">Open Body`, `class="tile"`, "Last reading or scan: yesterday")
	lacks(t, body, "Type one in", "Graphs</summary>")

	fs.post("/u/1/dexa", v("measured_at", today.Format(dateLayout), "weight_kg", "80", "fat_ratio_pct", "20"))
	contains(t, fs.get("/u/1").body, "Add a DEXA scan<span class=\"sr-only\"> (done)</span>", "Enter your height<span class=\"sr-only\"> (to do)</span>")

	fs.fail(answering(200, `{"id":1,"username":"root","height_cm":180,"chart_fields":[]}`), "GET", "/session")
	body = fs.get("/u/1").body
	contains(t, body, "Body composition")
	lacks(t, body, "Three steps", "No graph is selected")
}

func TestHomeShowsWhatWaitsAndTheNewestHealthValues(t *testing.T) {
	fs := newFaultStack(t)
	now := time.Now().UTC()
	at := now.Format(time.RFC3339)
	old := now.AddDate(0, 0, -3).Format(time.RFC3339)
	point := func(when, key, value string) string {
		return `{"t":"` + when + `","key":"` + key + `","v":` + value + `}`
	}
	fs.fail(answering(200, `{"points":[`+strings.Join([]string{
		point(old, "systolic_bp_mmhg", "130"), point(old, "diastolic_bp_mmhg", "85"),
		point(at, "systolic_bp_mmhg", "121"), point(at, "diastolic_bp_mmhg", "78"),
		point(at, "heart_pulse_bpm", "70"), point(at, "sleep_hr_min_bpm", "58"), point(at, "sleep_hr_average_bpm", "61"),
		point(at, "sleep_rr_average", "14"), point(old, "body_temperature_c", "36.6"),
	}, ",")+`]}`), "GET", "/users/1/pages/points")
	fs.fail(answering(200, `{"series":[{"id":3,"measured_at":"`+old+`","values":{"ecg_afib_class":0}}]}`), "GET", "/users/1/pages/ecg")
	fs.fail(answering(200, `{"invites":1,"weigh_ins":2,"notices":1}`), "GET", "/users/1/attention")
	fs.fail(answering(200, `{"result":{},"withings":{"Configured":true,"Connected":true,"AutoPaused":"Stopped.","NeedsReconnect":true}}`), "GET", "/users/1/pages/estimates")
	body := fs.get("/u/1").body
	contains(t, body, "Needs attention", "1 invitation to a household", "2 weigh-ins to claim", "1 unread notice",
		`href="/u/1/scales#weigh-ins"`, "Withings imports are paused", "Withings needs to be reconnected", `href="/u/1/add#withings"`,
		`href="/u/1/add#withings">Import from Withings`,
		"121/78 mmHg", "Resting pulse", "58 bpm", "Last ECG", `href="/u/1/heart/ecg/3"`, "3 days ago",
		"14 br/min", "61 bpm", "36.6 °C", `href="/u/1/sleep"`, `href="/u/1/wellbeing"`)
	lacks(t, body, "130/85", "70 bpm", "Heart and temperature appear here")

	// Without a sleep minimum it is just a pulse, and the other temperatures stand in.
	fs.fail(answering(200, `{"points":[`+point(at, "heart_pulse_bpm", "70")+`,`+point(at, "skin_temperature_c", "33")+`]}`), "GET", "/users/1/pages/points")
	fs.fail(answering(200, `{"series":[]}`), "GET", "/users/1/pages/ecg")
	body = fs.get("/u/1").body
	contains(t, body, "<span>Pulse</span>", "70 bpm", "Skin temperature", "33.0 °C")
	lacks(t, body, "Resting pulse", "Last ECG", "<h2>Sleep</h2>")
}

func TestHomeLeavesOutWhatCannotBeHad(t *testing.T) {
	for call, absent := range map[string]string{
		"/users/1/pages/estimates": "Body composition</h2>",
		"/users/1/attention":       "Needs attention",
		"/users/1/pages/scale":     "Three steps",
		"/users/1/pages/dexa":      "Three steps",
		"/users/1/pages/points":    "Heart and temperature appear here",
		"/users/1/pages/ecg":       "Heart and temperature appear here",
	} {
		t.Run(call, func(t *testing.T) {
			fs := newFaultStack(t)
			fs.fail(serverError, "GET", call)
			res := fs.get("/u/1")
			if res.code != http.StatusOK {
				t.Fatalf("%d", res.code)
			}
			lacks(t, res.body, absent)
			notice := "Your body composition figures are not available right now."
			if got := strings.Contains(res.body, notice); got != (call == "/users/1/pages/estimates") {
				t.Errorf("notice: %v", got)
			}
		})
	}
}

func TestTheStepsOfferWhatTheServerAndThePersonCanDo(t *testing.T) {
	height := 180.0
	u := models.User{ID: 1}
	labels := func(w *integrationView) (out []string) {
		for _, l := range homeSteps(u, false, false, w)[1].Links {
			out = append(out, l.Label)
		}
		return out
	}
	for want, w := range map[string]*integrationView{
		"Connect Withings,Type one in,Add a device": {Configured: true},
		"Type one in,Add a device":                  {},
	} {
		if got := strings.Join(labels(w), ","); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	if got := strings.Join(labels(nil), ","); got != "Type one in,Add a device" {
		t.Errorf("unknown Withings: %q", got)
	}
	u.HeightCm = &height
	if homeSteps(u, true, true, nil) != nil {
		t.Error("the list stays after the last step")
	}
}

func TestAgesAreInCalendarDays(t *testing.T) {
	now := time.Date(2026, 5, 10, 1, 0, 0, 0, time.UTC)
	for want, then := range map[string]time.Time{
		"today":      now.Add(time.Hour),
		"yesterday":  now.Add(-2 * time.Hour),
		"9 days ago": now.AddDate(0, 0, -9),
	} {
		if got := ageOf(then, now); got != want {
			t.Errorf("%v: %q, want %q", then, got, want)
		}
	}
	held := []estimate.DayEstimate{{Date: now, Values: map[string]estimate.Value{weightKey: {V: 80, Origin: estimate.OriginHeld}}}}
	if got := measuredAge(held, now); got != "No reading or scan in the last 90 days" {
		t.Errorf("%q", got)
	}
	if got := measuredAge(nil, now); got != "" {
		t.Errorf("%q", got)
	}
	if got := waitingTodo(1, apiclient.Attention{}); got != nil {
		t.Errorf("%v", got)
	}
}
