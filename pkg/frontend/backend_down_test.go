package frontend

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// pageCall is one request a visitor makes.
type pageCall struct {
	name   string
	method string
	path   string
	form   url.Values
}

func v(kv ...string) url.Values {
	out := url.Values{}
	for i := 0; i < len(kv); i += 2 {
		out.Set(kv[i], kv[i+1])
	}
	return out
}

// callsThatNeedTheBackend are the requests of a signed-in administrator, each with the form that
// gets past the frontend's own checks to the one call it makes to the backend.
var callsThatNeedTheBackend = []pageCall{
	{"the Add data page", "GET", "/u/1/add", nil},
	{"the DEXA page", "GET", "/u/1/dexa", nil},
	{"saving a DEXA scan", "POST", "/u/1/dexa", v("measured_at", "2026-01-02", "weight_kg", "80")},
	{"the scale page", "GET", "/u/1/scale", nil},
	{"saving a reading", "POST", "/u/1/scale", v("measured_at", "2026-01-02T08:00", "weight_kg", "80")},
	{"deleting a reading", "POST", "/u/1/scale/5/delete", nil},
	{"the estimates page", "GET", "/u/1/estimates", nil},
	{"saving the hidden columns", "POST", "/u/1/estimates/columns", v("column", "weight_kg")},
	{"the settings page", "GET", "/u/1/settings", nil},
	{"the body and method settings", "GET", "/u/1/settings/body", nil},
	{"the security settings", "GET", "/u/1/settings/security", nil},
	{"the data settings", "GET", "/u/1/settings/data", nil},
	{"saving the settings", "POST", "/u/1/settings", v("athlete_default", "1")},
	{"saving the profile", "POST", "/u/1/profile", v("name", "Root")},
	{"changing the password", "POST", "/u/1/password", v("current", testPassword, "password", "another one", "confirm", "another one")},
	{"creating a token", "POST", "/u/1/tokens", v("name", "script")},
	{"revoking a token", "POST", "/u/1/tokens/3/delete", nil},
	{"unlinking an identity", "POST", "/u/1/identities/github/delete", nil},
	{"the first export", "GET", "/u/1/export/profile", nil},
	{"the second export", "GET", "/u/1/export/data", nil},
	{"an import", "POST", "/u/1/import/withings", v("day", "2026-01-02")},
	{"connecting an integration", "GET", "/u/1/integrations/withings/connect", nil},
	{"the integration callback", "GET", "/integrations/withings/callback?state=a&code=b", nil},
	{"disconnecting an integration", "POST", "/u/1/integrations/withings/disconnect", nil},
	{"saving the Strength Level login", "POST", "/u/1/strengthlevel/login", v("email", "a@b.c", "password", "x")},
	{"starting the Strength Level sync", "POST", "/u/1/strengthlevel/sync", v("days", "30")},
	{"the Strength Level status", "GET", "/u/1/strengthlevel/status", nil},
	{"sending a day to Strength Level", "POST", "/u/1/strengthlevel/day", v("day", "2026-01-02")},
	{"switching the daily Withings sync", "POST", "/u/1/withings/auto", v("enabled", "1")},
	{"switching the Withings details", "POST", "/u/1/withings/verbose", v("enabled", "1")},
	{"the Withings details", "GET", "/u/1/withings-details", nil},
	{"switching the automatic send to Strength Level", "POST", "/u/1/strengthlevel/push", v("enabled", "1")},
	{"saving the graphs", "POST", "/u/1/estimates/charts", v("chart", "weight_kg")},
	{"saving the uncertainty options", "POST", "/u/1/estimates/uncertainty", v("chart", "1")},
	{"the Admin page", "GET", "/admin", nil},
	{"the Admin users page", "GET", "/admin/users", nil},
	{"the Admin sign-in page", "GET", "/admin/sign-in", nil},
	{"the Admin server page", "GET", "/admin/server", nil},
	{"the Admin e-mail page", "GET", "/admin/email", nil},
	{"the Admin HTTPS page", "GET", "/admin/https", nil},
	{"the page of a user", "GET", "/admin/users/1", nil},
	{"the Admin households page", "GET", "/admin/households", nil},
	{"the page of a household", "GET", "/admin/households/1", nil},
	{"the page of a scale", "GET", "/admin/scales/1", nil},
	{"the page of a Sleep mat", "GET", "/admin/sleep/1", nil},
	{"the Admin integrations page", "GET", "/admin/integrations", nil},
	{"the Admin site page", "GET", "/admin/site", nil},
	{"the audit log page", "GET", "/admin/audit", nil},
	{"allowing the daily Withings sync", "POST", "/admin/users/2/withings-auto", v("enabled", "1")},
	{"allowing the Withings details", "POST", "/admin/users/2/withings-verbose", v("enabled", "1")},
	{"allowing the automatic send to Strength Level", "POST", "/admin/users/2/strengthlevel-push", v("enabled", "1")},
	{"the hidden Withings versions page", "GET", "/admin/withings-versions", nil},
	{"adding a user", "POST", "/admin/users", v("name", "Bob", "email", "bob@example.com", "password", "secret words")},
	{"changing a role", "POST", "/admin/users/2/role", v("role", "admin")},
	{"switching Strength Level for a user", "POST", "/admin/users/2/strengthlevel", v("enabled", "1")},
	{"switching Strength Level for everyone", "POST", "/admin/users/2/strengthlevel-bulk", v("enabled", "1")},
	{"setting a user's password", "POST", "/admin/users/2/password", v("password", "secret words")},
	{"deleting a user", "POST", "/admin/users/2/delete", nil},
	{"making a reset link", "POST", "/admin/users/2/reset-link", nil},
	{"removing a user's second step", "POST", "/admin/users/2/2fa/delete", nil},
	{"setting a user's priority", "POST", "/admin/users/2/priority", v("priority", "5")},
	{"switching password sign-in", "POST", "/admin/password-login", v("enabled", "1")},
	{"switching sign-up", "POST", "/admin/signup", v("enabled", "1")},
	{"switching sign-up through shares", "POST", "/admin/share-signup", v("enabled", "1")},
	{"requiring confirmed addresses", "POST", "/admin/verify-email", v("enabled", "1")},
	{"confirming a user's address", "POST", "/admin/users/2/email-confirm", nil},
	{"the page that waits for the address", "GET", "/email/confirm", nil},
	{"confirming an address", "POST", "/email/confirm", v("t", "abc")},
	{"sending the confirmation again", "POST", "/email/confirm/resend", nil},
	{"saving a provider", "POST", "/admin/providers", v("slug", "x", "kind", "oidc")},
	{"deleting a provider", "POST", "/admin/providers/x/delete", nil},
	{"saving the Withings app", "POST", "/admin/withings", v("client_id", "a")},
	{"saving the server settings", "POST", "/admin/server", v("base_url", "https://dexa.example.com")},
	{"saving the analytics", "POST", "/admin/analytics", v("scarf_pixel_id", "")},
	{"saving the SMTP settings", "POST", "/admin/smtp", v("host", "smtp.example.com", "port", "25")},
	{"saving the TLS settings", "POST", "/admin/tls", v("mode", "off")},
	{"the two-step policy", "POST", "/admin/two-factor", v("policy", "off")},
	{"the workers page", "GET", "/admin/workers", nil},
	{"saving a kind of job", "POST", "/admin/workers/kinds/withings", workerKindForm()},
	{"resuming a kind of job", "POST", "/admin/workers/kinds/withings/resume", nil},
	{"the Withings model page", "GET", "/admin/withings-model", nil},
	{"fitting the Withings model again", "POST", "/admin/withings-model/refit", nil},
	{"the admin status page", "GET", "/admin/status", nil},
	{"the two-step setup", "POST", "/u/1/2fa/begin", v("current", testPassword)},
	{"confirming the two-step setup", "POST", "/u/1/2fa/confirm", v("code", "123456")},
	{"disabling the two step", "POST", "/u/1/2fa/disable", v("current", testPassword)},
	{"new recovery codes", "POST", "/u/1/2fa/recovery", v("current", testPassword)},
	{"signing out", "POST", "/logout", nil},
}

func workerKindForm() url.Values {
	f := url.Values{}
	for _, k := range []string{"max_running", "max_attempts", "retry_base_seconds", "timeout_seconds", "schedule_hours", "pause_after", "breaker"} {
		f.Set(k, "1")
	}
	f.Set("opt_pause_ms", "5")
	return f
}

// guards keep working while the handlers' own calls fail: they decide who is signed in.
var guards = []string{"GET /session", "GET /admin/step-up"}

func TestEveryPageSaysTheBackendIsUnavailableWhenItFails(t *testing.T) {
	for name, fault := range map[string]faultFn{"answers 500": serverError, "cuts the connection": cutOff} {
		t.Run("a backend that "+name, func(t *testing.T) {
			fs := newFaultStack(t)
			fs.failAll(fault, guards...)
			for _, c := range callsThatNeedTheBackend {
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

// The status page is where a visitor finds out what is down: it answers, as itself, while the
// backend cannot say who is signed in, and every other page still says it is unavailable.
func TestTheStatusPageAnswersWhenTheBackendCannotSayWhoIsSignedIn(t *testing.T) {
	fs := newFaultStack(t)
	fs.failAll(serverError)
	res := fs.get("/status")
	if strings.Contains(res.body, "temporarily unavailable, try again") || !strings.Contains(strings.ToLower(res.body), "status") {
		t.Fatalf("status: %d %q", res.code, res.body)
	}
	if res := fs.get("/u/1/settings"); res.code != http.StatusServiceUnavailable {
		t.Errorf("another page: %d", res.code)
	}
}

// A new token is shown once, on the Security page. When that page cannot be fetched after the token
// was made, the answer says so.
func TestANewTokenWhenTheSecurityPageCannotBeFetched(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(serverError, "GET", "/users/1/pages/settings")
	res := fs.post("/u/1/tokens", v("name", "script", "current", testPassword))
	if res.code != http.StatusServiceUnavailable || strings.Contains(res.body, "Token created.") {
		t.Errorf("%d %s", res.code, res.body)
	}
}
