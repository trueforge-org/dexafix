package frontend

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

const unsupportedCallsPageJSON = `{
 "observe_calls": true,
 "observe_unverified": true,
 "rows": [
  {"verified":true,"path":"/measure","action":"upload","method":"POST","status":404,"transport":"https","model":"WBS13","firmware":1731,"detail":"verified detail","first_seen":1700000000,"last_seen":1700003600,"count":5},
  {"verified":false,"path":"/v2/x","action":"","method":"GET","status":405,"transport":"ble","claimed_model":"WBS06","claimed_firmware":42,"detail":"<script>alert(1)</script>","first_seen":1700003600,"last_seen":1700007200,"count":2},
  {"verified":false,"path":"/empty","action":"","method":"GET","status":404,"transport":"","claimed_model":"","claimed_firmware":0,"detail":"","first_seen":1700007200,"last_seen":1700007300,"count":1}
 ]
}`

const scaleObservationsPageJSON = `{
 "rows": [
  {"observed_at":1700000000,"finder":"root","model":"WBS13","name":"Bathroom","mac":"020000000021","secret":"s3cret","firmware":1731,"hardware":2,"bootloader":3,"rescue":4,"transport":"ble","supported":true},
  {"observed_at":1700000100,"finder":"","model":"WBS06","name":"","mac":"","secret":"","supported":false},
  {"observed_at":1700000200,"finder":"","model":"","name":"","mac":"","secret":"","transport":"","supported":null}
 ],
 "next": 77
}`

func TestTheUnsupportedScaleCallsPageRendersTheSettingsAndEscapedRows(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(http.StatusOK, unsupportedCallsPageJSON), "GET", "/admin/yow/unsupported-calls")
	res := fs.get("/admin/scale-unsupported-calls")
	if res.code != http.StatusOK {
		t.Fatalf("%d %s", res.code, res.body)
	}
	at := func(unix int64) string { return time.Unix(unix, 0).UTC().Format("2006-01-02 15:04") }
	contains(t, res.body,
		`<title>Unsupported scale calls · DexaFix</title>`,
		`<h1>Unsupported scale calls</h1>`,
		`<nav class="side" aria-label="Admin">`,
		`<a href="/admin/scale-observations" class="active" aria-current="true">Diagnostics</a>`,
		`<a href="/admin/scale-unsupported-calls" class="active" aria-current="page">Unsupported calls</a>`,
		`<form method="post" action="/admin/scale-unsupported-calls">`,
		`<input type="checkbox" name="observe_calls" value="1" checked>`,
		`<input type="checkbox" name="observe_unverified" value="1" checked>`,
		`<form method="post" action="/admin/scale-unsupported-calls/clear">`,
		"Times are in UTC.",
		"<td>"+at(1700003600)+"</td><td>"+at(1700000000)+"</td><td>5</td>",
		`<td>Verified</td><td>POST</td><td><code>/measure</code></td><td>upload</td><td>404</td><td>WBS13</td><td>1731</td><td>https</td>`,
		`<td>Unverified</td><td>GET</td><td><code>/v2/x</code></td><td>—</td><td>405</td><td>WBS06 (claimed)</td><td>42 (claimed)</td><td>ble</td>`,
		`<td>Unverified</td><td>GET</td><td><code>/empty</code></td><td>—</td><td>404</td><td>—</td><td>—</td><td>—</td>`,
		`&lt;script&gt;alert(1)&lt;/script&gt;`,
	)
	if strings.Contains(res.body, "<script>alert(1)</script>") {
		t.Error("the request detail was trusted as HTML")
	}
}

func TestTheUnsupportedScaleCallsPageDisablesUnverifiedWhenObservationIsOff(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(http.StatusOK, `{"observe_calls":false,"observe_unverified":true,"rows":[]}`), "GET", "/admin/yow/unsupported-calls")
	body := fs.get("/admin/scale-unsupported-calls").body
	contains(t, body,
		`<input type="checkbox" name="observe_calls" value="1">`,
		`<input type="checkbox" name="observe_unverified" value="1" checked disabled>`,
		"There are no unsupported scale calls.",
	)
	if strings.Contains(body, `name="observe_calls" value="1" checked`) {
		t.Error("observe_calls is shown checked while observation is off")
	}

	fs.fail(answering(http.StatusOK, `{"observe_calls":true,"observe_unverified":false,"rows":[]}`), "GET", "/admin/yow/unsupported-calls")
	body = fs.get("/admin/scale-unsupported-calls").body
	contains(t, body,
		`<input type="checkbox" name="observe_calls" value="1" checked>`,
		`<input type="checkbox" name="observe_unverified" value="1">`,
	)
	if strings.Contains(body, `name="observe_unverified" value="1" disabled`) {
		t.Error("observe_unverified is disabled while observation is on")
	}
}

func TestTheScaleObservationsPageShowsRowsAndPaging(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(http.StatusOK, scaleObservationsPageJSON), "GET", "/admin/yow/scale-observations")
	res := fs.get("/admin/scale-observations?before=99")
	if res.code != http.StatusOK {
		t.Fatalf("%d %s", res.code, res.body)
	}
	at := func(unix int64) string { return time.Unix(unix, 0).UTC().Format("2006-01-02 15:04") }
	contains(t, res.body,
		`<title>Scale observations · DexaFix</title>`,
		`<a href="/admin/scale-observations" class="active" aria-current="page">Scales seen</a>`,
		"<td>"+at(1700000000)+"</td>",
		"<td>root</td>", `<code>s3cret</code>`, "WBS13", "Bathroom", `<code>020000000021</code>`,
		"<td>1731</td>", "<td>2</td>", "<td>3</td>", "<td>4</td>", "<td>ble</td>",
		"<td>Supported</td>", "<td>Not supported</td>",
		`href="/admin/scale-observations">Newest observations</a>`,
		`href="/admin/scale-observations?before=77">Older observations</a>`,
	)
}

func TestTheScalePagesSaySoWhenTheServerHasNoYowSupport(t *testing.T) {
	fs := newFaultStack(t)
	for _, c := range []struct{ path, title, label string }{
		{"/admin/scale-unsupported-calls", "Unsupported scale calls · DexaFix", "Unsupported calls"},
		{"/admin/scale-observations", "Scale observations · DexaFix", "Scales seen"},
	} {
		res := fs.get(c.path)
		if res.code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.path, res.code, res.body)
		}
		contains(t, res.body, `<title>`+c.title+`</title>`, "without support for scales that run YOW firmware.",
			`<nav class="side" aria-label="Admin">`,
			`<a href="`+c.path+`" class="active" aria-current="page">`+c.label+`</a>`)
	}
}

func TestTheScaleUnsupportedCallsAndObservationsPagesSayTheBackendIsUnavailableWhenItFails(t *testing.T) {
	calls := []pageCall{
		{"the unsupported scale calls page", "GET", "/admin/scale-unsupported-calls", nil},
		{"the scale observations page", "GET", "/admin/scale-observations", nil},
		{"saving the observation settings", "POST", "/admin/scale-unsupported-calls", v("observe_calls", "1")},
		{"clearing the observations", "POST", "/admin/scale-unsupported-calls/clear", nil},
	}
	for name, fault := range map[string]faultFn{"answers 500": serverError, "cuts the connection": cutOff} {
		t.Run("a backend that "+name, func(t *testing.T) {
			fs := newFaultStack(t)
			fs.failAll(fault, guards...)
			for _, c := range calls {
				var res result
				if c.method == "GET" {
					res = fs.get(c.path)
				} else {
					res = fs.post(c.path, c.form)
				}
				if res.code != http.StatusServiceUnavailable || res.header.Get("Retry-After") == "" ||
					!strings.Contains(res.body, "temporarily unavailable") {
					t.Errorf("%s: %d %q, Retry-After %q", c.name, res.code, res.body, res.header.Get("Retry-After"))
				}
			}
		})
	}
}

func TestTheUnsupportedScaleCallsPageMapsBackendErrors(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(http.StatusForbidden, `{"status":403,"code":"forbidden","message":"Only an administrator may see this."}`), "GET", "/admin/yow/unsupported-calls")
	if res := fs.get("/admin/scale-unsupported-calls"); res.code != http.StatusForbidden || !strings.Contains(res.body, "Only an administrator may see this.") {
		t.Errorf("read: %d %q", res.code, res.body)
	}

	fs.heal()
	fs.fail(answering(http.StatusBadRequest, `{"status":400,"code":"invalid","message":"Bad observation settings."}`), "POST", "/admin/yow/unsupported-calls/settings")
	if res := fs.post("/admin/scale-unsupported-calls", v("observe_calls", "1")); res.code != http.StatusBadRequest || !strings.Contains(res.body, "Bad observation settings.") {
		t.Errorf("save: %d %q", res.code, res.body)
	}

	fs.heal()
	fs.fail(answering(http.StatusNotFound, `{"status":404,"code":"not_found","message":"No such page."}`), "POST", "/admin/yow/unsupported-calls/clear")
	if res := fs.post("/admin/scale-unsupported-calls/clear", nil); res.code != http.StatusNotFound || !strings.Contains(res.body, "No such page.") {
		t.Errorf("clear: %d %q", res.code, res.body)
	}
}

func TestSavingTheObservationSettingsSendsBothBooleans(t *testing.T) {
	fs := newFaultStack(t)
	var sent []string
	fs.fail(recording(&sent, http.StatusOK, `{"message":"Observation settings saved."}`), "POST", "/admin/yow/unsupported-calls/settings")
	for _, c := range []struct {
		name string
		form url.Values
		body string
	}{
		{"both on", v("observe_calls", "1", "observe_unverified", "1"), `{"observe_calls":true,"observe_unverified":true}`},
		{"only calls", v("observe_calls", "1"), `{"observe_calls":true,"observe_unverified":false}`},
		{"both off", nil, `{"observe_calls":false,"observe_unverified":false}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			sent = nil
			res := fs.post("/admin/scale-unsupported-calls", c.form)
			if !flashed(res, "/admin/scale-unsupported-calls", "Observation+settings+saved.") {
				t.Fatalf("%d %q", res.code, res.header.Get("Location"))
			}
			if want := "/internal/v1/admin/yow/unsupported-calls/settings " + c.body; len(sent) != 1 || sent[0] != want {
				t.Fatalf("sent %q, want %q", sent, want)
			}
		})
	}

	sent = nil
	fs.fail(recording(&sent, http.StatusOK, `{"message":"Observed unsupported scale calls cleared."}`), "POST", "/admin/yow/unsupported-calls/clear")
	res := fs.post("/admin/scale-unsupported-calls/clear", nil)
	if !flashed(res, "/admin/scale-unsupported-calls", "Observed+unsupported+scale+calls+cleared.") {
		t.Fatalf("%d %q", res.code, res.header.Get("Location"))
	}
	if want := "/internal/v1/admin/yow/unsupported-calls/clear"; len(sent) != 1 || sent[0] != want {
		t.Fatalf("sent %q, want %q", sent, want)
	}
}

func TestAnAdministratorSavesAndClearsTheUnsupportedCallObservationSettings(t *testing.T) {
	fs := newScalesStack(t)
	res := fs.post("/admin/scale-unsupported-calls", v("observe_calls", "1", "observe_unverified", "1"))
	if !flashed(res, "/admin/scale-unsupported-calls", "Observation+settings+saved.+The+gateway+picks+them+up+within+30+seconds.") {
		t.Fatalf("%d %q", res.code, res.header.Get("Location"))
	}
	contains(t, fs.get("/admin/scale-unsupported-calls").body,
		`<input type="checkbox" name="observe_calls" value="1" checked>`,
		`<input type="checkbox" name="observe_unverified" value="1" checked>`)

	res = fs.post("/admin/scale-unsupported-calls", nil)
	if !flashed(res, "/admin/scale-unsupported-calls", "Observation+settings+saved.+The+gateway+picks+them+up+within+30+seconds.") {
		t.Fatalf("%d %q", res.code, res.header.Get("Location"))
	}
	page := fs.get("/admin/scale-unsupported-calls").body
	contains(t, page,
		`<input type="checkbox" name="observe_calls" value="1">`,
		`<input type="checkbox" name="observe_unverified" value="1" disabled>`)
	if strings.Contains(page, `name="observe_unverified" value="1" checked`) {
		t.Error("unverified observation is on while observation is off")
	}

	y := yowstore.NewSQL(fs.store.DB(), fs.store.Sealer())
	if _, err := y.RecordUnsupportedCalls(context.Background(), []yowstore.UnsupportedCall{
		{Verified: true, Method: "POST", Path: "/measure", Status: 404, Transport: "ble", Model: "WBS13", Firmware: 1731},
	}, time.Now(), 10, 10); err != nil {
		t.Fatal(err)
	}
	contains(t, fs.get("/admin/scale-unsupported-calls").body, "<td>Verified</td>", "<code>/measure</code>", "WBS13", "1731")

	res = fs.post("/admin/scale-unsupported-calls/clear", nil)
	if !flashed(res, "/admin/scale-unsupported-calls", "Observed+unsupported+scale+calls+cleared.") {
		t.Fatalf("%d %q", res.code, res.header.Get("Location"))
	}
	contains(t, fs.get("/admin/scale-unsupported-calls").body, "There are no unsupported scale calls.")
}
