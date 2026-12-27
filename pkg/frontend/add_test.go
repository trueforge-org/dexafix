package frontend

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestAddDataIsAButtonOfTheBarWithSubTabs(t *testing.T) {
	fs := newFaultStack(t)
	contains(t, fs.get("/u/1/estimates").body, `<a href="/u/1/add" class="add"><span aria-hidden="true">+ </span>Add<span class="add-more"> data</span></a>`)
	for path, tab := range map[string]string{"/u/1/add": "Overview", "/u/1/add/dexa": "DEXA scan", "/u/1/add/reading": "Scale reading"} {
		res := fs.get(path)
		if res.code != http.StatusOK || strings.Count(res.body, "<h1") != 1 {
			t.Errorf("%s: %d", path, res.code)
		}
		contains(t, res.body, `<nav class="subtabs" aria-label="Add data">`, `<a href="`+path+`" class="active" aria-current="page">`+tab+`</a>`)
	}
	if strings.Contains(fs.get("/u/1/estimates").body, ">Withings details</a>") {
		t.Error("the user menu still links the Withings details")
	}
}

func TestTheAddDataOverviewShowsWhatThereIs(t *testing.T) {
	fs := newFaultStack(t)
	body := fs.get("/u/1/add").body
	contains(t, body, "By hand", "Nothing yet", `href="/u/1/add/dexa"`, `href="/u/1/add/reading"`, `id="withings"`, "Not set up",
		`href="/u/1/settings/security#tokens"`)
	for _, absent := range []string{`id="strengthlevel"`, `id="sending-scales"`} {
		if strings.Contains(body, absent) {
			t.Errorf("a card that does not apply is shown: %s", absent)
		}
	}

	fs.post("/u/1/dexa", v("measured_at", "2026-01-02", "weight_kg", "80"))
	fs.post("/u/1/dexa", v("measured_at", "2025-11-02", "weight_kg", "81"))
	fs.post("/u/1/scale", v("measured_at", "2026-02-03T08:00", "weight_kg", "80"))
	fs.fail(answering(200, `{"devices":[{"device_id":4,"household_id":7,"label":"Bathroom"}]}`), "GET", "/users/1/devices")
	contains(t, fs.get("/u/1/add").body, "Last: 2026-01-02", "Last: 2026-02-03", "Scales that send by themselves", "Bathroom",
		`href="/u/1/households/7"`, `href="/u/1/scales"`)
}

// Only the settings are needed to show the page. The dates and the scales are extras, so that a
// connection can still be managed while the body service is down.
func TestTheAddDataOverviewNeedsOnlyItsSettings(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(serverError, "GET", "/users/1/pages/settings")
	if res := fs.get("/u/1/add"); res.code != http.StatusServiceUnavailable {
		t.Errorf("without the settings: %d", res.code)
	}
	for call, unknown := range map[string]int{"/users/1/pages/dexa": 1, "/users/1/pages/scale": 1, "/users/1/devices": 0} {
		fs.heal()
		fs.fail(serverError, "GET", call)
		res := fs.get("/u/1/add")
		if res.code != http.StatusOK || strings.Count(res.body, "Last: not available right now") != unknown ||
			strings.Contains(res.body, `id="sending-scales"`) {
			t.Errorf("%s: %d %s", call, res.code, res.body)
		}
		contains(t, res.body, `id="withings"`)
	}
}

func TestASavedEntryLandsOnItsList(t *testing.T) {
	fs := newFaultStack(t)
	for _, c := range []struct {
		path, saved string
		form        url.Values
	}{
		{"/u/1/dexa", "DEXA scan saved.", v("measured_at", "2026-01-02", "weight_kg", "80")},
		{"/u/1/scale", "Reading saved.", v("measured_at", "2026-01-02T08:00", "weight_kg", "80")},
	} {
		res := fs.post(c.path, c.form)
		to := res.header.Get("Location")
		if res.code != http.StatusSeeOther || !strings.HasPrefix(to, c.path+"?msg=") {
			t.Fatalf("%s: %d %q", c.path, res.code, to)
		}
		contains(t, fs.get(to).body, `<p class="notice" role="status">`+c.saved+`</p>`)

		// htmx would swap the list into the form's page, so it is told to load it instead.
		req, _ := http.NewRequest("POST", fs.web.URL+c.path, strings.NewReader(c.form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		res = fs.do(req)
		if res.code != http.StatusNoContent || !strings.HasPrefix(res.header.Get("HX-Redirect"), c.path+"?msg=") {
			t.Errorf("%s with htmx: %d %q", c.path, res.code, res.header.Get("HX-Redirect"))
		}
	}
}

func TestARefusedEntryShowsTheFormAgain(t *testing.T) {
	fs := newFaultStack(t)
	res := fs.post("/u/1/dexa", v("measured_at", "nope", "units", "lb"))
	if res.code != http.StatusUnprocessableEntity {
		t.Fatalf("dexa: %d", res.code)
	}
	contains(t, res.body, "Add a DEXA scan", `name="units" value="lb"`, `aria-current="page">DEXA scan</a>`)
	res = fs.post("/u/1/scale", v("measured_at", "nope"))
	if res.code != http.StatusUnprocessableEntity {
		t.Fatalf("reading: %d", res.code)
	}
	contains(t, res.body, "Add a reading", `aria-current="page">Scale reading</a>`)
}

func TestConnectionsLandOnAddDataAndTheEstimatesButtonsOnBody(t *testing.T) {
	fs := newFaultStack(t)
	const flash = `{"message":"done","user_id":1}`
	for _, c := range []struct {
		method, path, call string
		form               url.Values
		want               string
	}{
		{"POST", "/u/1/import/withings", "POST /users/1/import/withings", nil, "/u/1/add"},
		{"POST", "/u/1/import/withings", "POST /users/1/import/withings", v("back", "body"), "/u/1/estimates"},
		{"POST", "/u/1/import/withings", "POST /users/1/import/withings", v("back", "https://example.com"), "/u/1/add"},
		{"GET", "/integrations/withings/callback?state=a&code=b", "POST /integrations/withings/callback", nil, "/u/1/add"},
		{"POST", "/u/1/integrations/withings/disconnect", "POST /users/1/integrations/withings/disconnect", nil, "/u/1/add"},
		{"POST", "/u/1/withings/auto", "POST /users/1/withings/auto", v("enabled", "1"), "/u/1/add"},
		{"POST", "/u/1/withings/verbose", "POST /users/1/withings/verbose", v("enabled", "1"), "/u/1/add"},
		{"POST", "/u/1/strengthlevel/push", "POST /users/1/strengthlevel/push", v("enabled", "1"), "/u/1/add"},
		{"POST", "/u/1/strengthlevel/day", "POST /users/1/strengthlevel/day", v("day", "2026-01-02"), "/u/1/estimates"},
	} {
		method, path, _ := strings.Cut(c.call, " ")
		fs.heal()
		fs.fail(answering(200, flash), method, path)
		var res result
		if c.method == "GET" {
			res = fs.get(c.path)
		} else {
			res = fs.post(c.path, c.form)
		}
		if to := res.header.Get("Location"); res.code != http.StatusSeeOther || !strings.HasPrefix(to, c.want+"?msg=done&") {
			t.Errorf("%s %v: %d %q", c.path, c.form, res.code, to)
		}
	}
}
