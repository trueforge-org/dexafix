package mainbackend

// The phone app: signing in from the browser, what its read-only token opens, and every way the
// exchange of a sign-in code refuses.

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
)

const (
	appVerifier = "verifier-0123456789-0123456789-0123456789-abc"
	appState    = "state_0123456789abcdef"
	appDevice   = "Alex's phone"
)

func appChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func appParams() url.Values {
	return url.Values{"challenge": {appChallenge(appVerifier)}, "state": {appState}, "device": {appDevice}}
}

func appAuthorizePath() string { return "/app/authorize?" + appParams().Encode() }

// appDecision is the consent form with what the person filled in.
func appDecision(action string, more ...string) url.Values {
	v := appParams()
	v.Set("action", action)
	for i := 0; i+1 < len(more); i += 2 {
		v.Set(more[i], more[i+1])
	}
	return v
}

// appCallbackOf reads where the success page sends the phone: its Refresh header and its link.
func appCallbackOf(t *testing.T, resp *http.Response, page string) url.Values {
	t.Helper()
	target, ok := strings.CutPrefix(resp.Header.Get("Refresh"), "0; url=")
	if resp.StatusCode != 200 || !ok || resp.Header.Get("Location") != "" {
		t.Fatalf("no page that leads back to the app: %d %v\n%s", resp.StatusCode, resp.Header, page)
	}
	if !strings.Contains(html.UnescapeString(page), `href="`+target+`"`) {
		t.Fatalf("the page has no link to %s:\n%s", target, page)
	}
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "dexafix" || u.Host != "signed-in" || u.Query().Get("state") != appState {
		t.Fatalf("callback %q: %v", target, err)
	}
	return u.Query()
}

func exchange(t *testing.T, base, code, verifier string) (int, appTokenJSON, string) {
	t.Helper()
	payload, _ := json.Marshal(appTokenRequest{Code: code, Verifier: verifier})
	status, b := apiCall(t, noRedirectClient(), "POST", base+"/api/v1/app/token", string(payload), nil)
	var out appTokenJSON
	if status == 200 {
		if err := json.Unmarshal([]byte(b), &out); err != nil {
			t.Fatal(err)
		}
	}
	return status, out, b
}

func returnCookieOf(resp *http.Response) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == apiclient.ReturnCookie {
			return c
		}
	}
	return nil
}

func wantReturnCookie(t *testing.T, resp *http.Response) *http.Cookie {
	t.Helper()
	c := returnCookieOf(resp)
	if c == nil || c.MaxAge != 600 || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" {
		t.Fatalf("return cookie: %+v", c)
	}
	return c
}

func wantCleared(t *testing.T, resp *http.Response) {
	t.Helper()
	if c := returnCookieOf(resp); c == nil || c.MaxAge >= 0 {
		t.Fatalf("the return cookie was not cleared: %+v", c)
	}
}

func TestThePhoneAppSignsInReadsAndSignsOut(t *testing.T) {
	ts, c, st := newAuthServer(t)
	signup(t, ts, c, "root")

	resp, page := tfRequest(t, c, "GET", ts.URL+appAuthorizePath(), nil)
	if resp.StatusCode != 200 || !strings.Contains(page, "Allow this phone?") || !strings.Contains(page, "Alex&#39;s phone") ||
		!strings.Contains(page, "root@example.com") || !strings.Contains(page, "It cannot change anything.") || strings.Contains(page, `name="current"`) {
		t.Fatalf("consent page after a fresh sign-in: %d\n%s", resp.StatusCode, page)
	}
	if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatal("the consent page can be framed")
	}
	resp, page = tfRequest(t, c, "POST", ts.URL+"/app/authorize", appDecision("allow"))
	q := appCallbackOf(t, resp, page)
	status, got, b := exchange(t, ts.URL, q.Get("code"), appVerifier)
	if status != 200 || !strings.HasPrefix(got.Token, tokenPrefix) || got.User.Username != "root" || got.User.Scope != "app" {
		t.Fatalf("exchange: %d %s", status, b)
	}
	if d := time.Until(got.ExpiresAt); d < 364*24*time.Hour || d > 367*24*time.Hour {
		t.Fatalf("the token expires in %s", d)
	}
	if status, _, b := exchange(t, ts.URL, q.Get("code"), appVerifier); status != 400 || !strings.Contains(b, appCodeRefused) {
		t.Fatalf("a code used twice: %d %s", status, b)
	}

	anon := noRedirectClient()
	id := strconv.FormatInt(got.User.ID, 10)
	if status, b := apiCall(t, anon, "GET", ts.URL+"/api/v1/info", "", nil); status != 200 || b != `{"product":"dexafix","api":1,"features":["app-sign-in"]}`+"\n" {
		t.Fatalf("info: %d %q", status, b)
	}
	if status, b := apiCall(t, anon, "GET", ts.URL+"/api/v1/me", "", bearer(got.Token)); status != 200 || !strings.Contains(b, `"scope":"app"`) {
		t.Fatalf("me: %d %s", status, b)
	}
	resp = get(t, anon, ts.URL+"/api/v1/users/"+id+"/estimates", map[string]string{"Authorization": "Bearer " + got.Token})
	if readBody(resp); resp.StatusCode != 200 || resp.Header.Get("ETag") == "" {
		t.Fatalf("estimates: %d %v", resp.StatusCode, resp.Header)
	}
	etag := resp.Header.Get("ETag")
	resp = get(t, anon, ts.URL+"/api/v1/users/"+id+"/estimates", map[string]string{"Authorization": "Bearer " + got.Token, "If-None-Match": etag})
	if readBody(resp); resp.StatusCode != 304 {
		t.Fatalf("estimates with the ETag: %d", resp.StatusCode)
	}
	// The token is for the API only: the pages do not know it.
	if resp := get(t, anon, ts.URL+"/u/"+id, map[string]string{"Authorization": "Bearer " + got.Token}); resp.StatusCode != 303 {
		t.Fatalf("a page with the app token: %d", resp.StatusCode)
	}

	// Settings, Security shows which token is the phone's; the export lists the scope.
	if _, b := body(t, c, ts.URL+"/u/"+id+"/settings/security"); !strings.Contains(b, `Alex&#39;s phone <span class="badge">Phone app</span>`) {
		t.Fatalf("token list:\n%s", b)
	}
	if status, b := apiCall(t, c, "GET", ts.URL+"/api/v1/users/"+id+"/export/profile", "", nil); status != 200 || !strings.Contains(b, `"scope": "app"`) {
		t.Fatalf("export: %d %s", status, b)
	}
	tokens, err := st.ListAccessTokens(context.Background(), got.User.ID)
	if err != nil || len(tokens) != 1 || tokens[0].Scope != models.ScopeApp || tokens[0].Name != appDevice || tokens[0].Hash != "" {
		t.Fatalf("tokens: %+v %v", tokens, err)
	}
	evs, err := st.ListAuditEvents(context.Background(), store.AuditFilter{UserID: got.User.ID})
	if err != nil || !hasEvent(evs, auditTokenCreated, tokens[0].Prefix+" app") {
		t.Fatalf("audit: %+v %v", evs, err)
	}

	// A full token cannot sign "the app" out, nor can the session, nor nobody.
	full := createPAT(t, ts, c, int(got.User.ID), url.Values{"name": {"script"}})
	for name, h := range map[string]http.Header{"a full token": bearer(full), "a session": nil} {
		client := anon
		if h == nil {
			client = c
		}
		if status, b := apiCall(t, client, "DELETE", ts.URL+"/api/v1/app/token", "", h); status != 403 || !strings.Contains(b, appScopeRefused) {
			t.Fatalf("%s: %d %s", name, status, b)
		}
	}
	if status, b := apiCall(t, anon, "GET", ts.URL+"/api/v1/me", "", bearer(full)); status != 200 || !strings.Contains(b, `"scope":"full"`) {
		t.Fatalf("me with a full token: %d %s", status, b)
	}
	for _, path := range []string{"/api/v1/me", "/api/v1/app/token"} {
		method := "GET"
		if path == "/api/v1/app/token" {
			method = "DELETE"
		}
		if status, _ := apiCall(t, anon, method, ts.URL+path, "", nil); status != 401 {
			t.Fatalf("%s without sign-in: %d", path, status)
		}
	}
	if status, b := apiCall(t, anon, "DELETE", ts.URL+"/api/v1/app/token", "", bearer(got.Token)); status != 204 {
		t.Fatalf("sign out: %d %s", status, b)
	}
	if status, _ := apiCall(t, anon, "GET", ts.URL+"/api/v1/me", "", bearer(got.Token)); status != 401 {
		t.Fatalf("the signed out token still works: %d", status)
	}
}

func hasEvent(evs []models.AuditEvent, action, detail string) bool {
	for _, e := range evs {
		if e.Action == action && e.Detail == detail {
			return true
		}
	}
	return false
}

func TestTheConsentPageRefusesABadRequestAndCanBeCancelled(t *testing.T) {
	ts, c, _ := newAuthServer(t)
	signup(t, ts, c, "root")
	for name, change := range map[string]func(url.Values){
		"a short challenge":               func(v url.Values) { v.Set("challenge", "abc") },
		"a challenge with a plus":         func(v url.Values) { v.Set("challenge", strings.Repeat("+", 43)) },
		"a short state":                   func(v url.Values) { v.Set("state", "abc") },
		"a long state":                    func(v url.Values) { v.Set("state", strings.Repeat("a", 129)) },
		"no device":                       func(v url.Values) { v.Del("device") },
		"a blank device":                  func(v url.Values) { v.Set("device", "  ") },
		"a long device":                   func(v url.Values) { v.Set("device", strings.Repeat("é", 65)) },
		"a device with a newline":         func(v url.Values) { v.Set("device", "a\nb") },
		"a device that turns text around": func(v url.Values) { v.Set("device", "a\u202eb") },
		"a device that is not text":       func(v url.Values) { v.Set("device", "\xff") },
	} {
		t.Run(name, func(t *testing.T) {
			q := appParams()
			change(q)
			q.Set("action", "allow")
			for _, visit := range []struct {
				client *http.Client
				method string
				path   string
				form   url.Values
			}{
				{c, "GET", "/app/authorize?" + q.Encode(), nil},
				{c, "POST", "/app/authorize", q},
				{noRedirectClient(), "GET", "/app/authorize?" + q.Encode(), nil},
				{noRedirectClient(), "POST", "/app/authorize", q},
			} {
				resp, page := tfRequest(t, visit.client, visit.method, ts.URL+visit.path, visit.form)
				if resp.StatusCode != 400 || resp.Header.Get("Refresh") != "" || resp.Header.Get("Location") != "" ||
					returnCookieOf(resp) != nil || strings.Contains(page, "dexafix://") || !strings.Contains(page, "not valid") {
					t.Fatalf("%s: %d %v\n%s", visit.method, resp.StatusCode, resp.Header, page)
				}
			}
		})
	}
	resp, page := tfRequest(t, c, "POST", ts.URL+"/app/authorize", appDecision("deny"))
	if q := appCallbackOf(t, resp, page); q.Get("error") != "access_denied" || q.Has("code") || !strings.Contains(page, "Phone not allowed") {
		t.Fatalf("cancelled: %v\n%s", q, page)
	}
	if resp, _ := tfRequest(t, c, "POST", ts.URL+"/app/authorize", appDecision("nonsense")); resp.StatusCode != 400 || resp.Header.Get("Refresh") != "" {
		t.Fatalf("an unknown action: %d", resp.StatusCode)
	}
	// Another site cannot press the button.
	req, _ := http.NewRequest("POST", ts.URL+"/app/authorize", strings.NewReader(appDecision("allow").Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if readBody(resp); resp.StatusCode != 403 || resp.Header.Get("Refresh") != "" {
		t.Fatalf("cross-site approval: %d", resp.StatusCode)
	}
}

func TestEverySignInReturnsToTheConsentPage(t *testing.T) {
	want := appAuthorizePath()
	visit := func(t *testing.T, ts *httptest.Server) *http.Cookie {
		t.Helper()
		anon := noRedirectClient()
		var ck *http.Cookie
		for _, form := range []url.Values{nil, appDecision("allow")} {
			method, path := "GET", want
			if form != nil {
				method, path = "POST", "/app/authorize"
			}
			resp, _ := tfRequest(t, anon, method, ts.URL+path, form)
			if resp.StatusCode != 303 || resp.Header.Get("Location") != "/" || resp.Header.Get("Refresh") != "" {
				t.Fatalf("%s signed out: %d %v", method, resp.StatusCode, resp.Header)
			}
			if form == nil {
				ck = wantReturnCookie(t, resp)
			}
		}
		return ck
	}
	back := func(t *testing.T, resp *http.Response) {
		t.Helper()
		if resp.StatusCode != 303 || resp.Header.Get("Location") != want {
			t.Fatalf("after signing in: %d %q, want %q", resp.StatusCode, resp.Header.Get("Location"), want)
		}
		wantCleared(t, resp)
	}

	t.Run("sign-up and password", func(t *testing.T) {
		ts, c, _ := newAuthServer(t)
		ck := visit(t, ts)
		resp, _ := tfRequest(t, noRedirectClient(), "POST", ts.URL+"/signup",
			url.Values{"username": {"root"}, "email": {"root@example.com"}, "password": {testPassword}, "confirm": {testPassword}}, ck)
		back(t, resp)
		resp, _ = tfRequest(t, c, "POST", ts.URL+"/login", url.Values{"email": {"root@example.com"}, "password": {testPassword}}, ck)
		back(t, resp)
		// Signing in without the cookie goes home.
		if resp := tfPasswordLogin(t, c, ts.URL, "root@example.com"); !strings.HasPrefix(resp.Header.Get("Location"), "/u/") {
			t.Fatalf("without the cookie: %q", resp.Header.Get("Location"))
		}
	})
	t.Run("second step", func(t *testing.T) {
		ts, c, _ := newAuthServer(t)
		signup(t, ts, c, "root")
		srv := serverOf(ts)
		u, err := srv.store.GetUserByEmail(context.Background(), "root@example.com")
		if err != nil {
			t.Fatal(err)
		}
		tfEnable(t, srv, u.ID)
		ck := visit(t, ts)
		anon := noRedirectClient()
		resp, _ := tfRequest(t, anon, "POST", ts.URL+"/login", url.Values{"email": {"root@example.com"}, "password": {testPassword}}, ck)
		if returnCookieOf(resp) != nil {
			t.Fatal("the way back was used before the sign-in was complete")
		}
		resp, _ = tfRequest(t, anon, "POST", ts.URL+"/login/2fa", url.Values{"code": {tfCode(t, srv, u.ID)}}, tfMFACookie(t, resp), ck)
		back(t, resp)
	})
	t.Run("forced enrolment reaches it from the recovery codes", func(t *testing.T) {
		ts, c, st := newAuthServer(t)
		signup(t, ts, c, "root")
		srv := serverOf(ts)
		u, err := srv.store.GetUserByEmail(context.Background(), "root@example.com")
		if err != nil {
			t.Fatal(err)
		}
		if err := st.PutSetting(context.Background(), settingRequire2FA, require2FAEveryone); err != nil {
			t.Fatal(err)
		}
		ck := visit(t, ts)
		anon := noRedirectClient()
		resp, _ := tfRequest(t, anon, "POST", ts.URL+"/login", url.Values{"email": {"root@example.com"}, "password": {testPassword}}, ck)
		mfa := tfMFACookie(t, resp)
		tfRequest(t, anon, "GET", ts.URL+"/login/2fa/setup", nil, mfa)
		resp, page := tfRequest(t, anon, "POST", ts.URL+"/login/2fa/setup", url.Values{"code": {tfCode(t, srv, u.ID)}}, mfa, ck)
		if resp.StatusCode != 200 || !strings.Contains(html.UnescapeString(page), `href="`+want+`"`) {
			t.Fatalf("continue link: %d\n%s", resp.StatusCode, page)
		}
		wantCleared(t, resp)
	})
	t.Run("a provider, and the landing page", func(t *testing.T) {
		idp := newFakeIdP(t)
		ts, admin, _ := newAuthServer(t)
		signup(t, ts, admin, "root")
		addProvider(t, ts, admin, idp, true)
		ck := visit(t, ts)
		// The provider's answer arrives without the Lax cookie when it is a cross-site POST.
		resp := idp.signInVia(t, ts, noRedirectClient(), "idp")
		home := resp.Header.Get("Location")
		if resp.StatusCode != 303 || !strings.HasPrefix(home, "/u/") || returnCookieOf(resp) != nil {
			t.Fatalf("provider sign-in without the cookie: %d %q", resp.StatusCode, home)
		}
		client := noRedirectClient()
		useSession(t, client, resp)
		for _, path := range []string{"/", strings.SplitN(home, "?", 2)[0]} {
			if strings.HasSuffix(path, "/settings") {
				path = strings.TrimSuffix(path, "/settings")
			}
			resp, _ := tfRequest(t, client, "GET", ts.URL+path, nil, ck)
			back(t, resp)
		}
		// Arriving at the page itself forgets the way back too.
		resp, _ = tfRequest(t, client, "GET", ts.URL+want, nil, ck)
		wantCleared(t, resp)
		if resp.StatusCode != 200 {
			t.Fatalf("consent page: %d", resp.StatusCode)
		}
		// A cookie somebody made up leads nowhere and is dropped.
		forged := &http.Cookie{Name: apiclient.ReturnCookie, Value: "https://example.org/"}
		resp, _ = tfRequest(t, client, "GET", ts.URL+"/", nil, forged)
		if resp.StatusCode != 303 || !strings.HasPrefix(resp.Header.Get("Location"), "/u/") {
			t.Fatalf("forged cookie: %d %q", resp.StatusCode, resp.Header.Get("Location"))
		}
		wantCleared(t, resp)
		sealed, _, err := serverOf(ts).sealValue(sealReturn, apiclient.AppRequest{Challenge: "x"}, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		forged.Value = sealed
		if resp, _ = tfRequest(t, client, "GET", ts.URL+"/", nil, forged); !strings.HasPrefix(resp.Header.Get("Location"), "/u/") {
			t.Fatalf("a sealed bad request: %q", resp.Header.Get("Location"))
		}
	})
}

func TestAnOldSessionConfirmsBeforeItAllowsAPhone(t *testing.T) {
	ts, c, st := newAuthServer(t)
	signup(t, ts, c, "root")
	ctx := context.Background()
	srv := serverOf(ts)
	u, err := srv.store.GetUserByEmail(ctx, "root@example.com")
	if err != nil {
		t.Fatal(err)
	}
	age := func() {
		if err := st.ExecForTests(ctx, "UPDATE sessions SET created_at = ?", time.Now().Add(-reauthWindow-time.Minute).UTC()); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(t *testing.T, form url.Values, status int, message string) {
		t.Helper()
		resp, page := tfRequest(t, c, "POST", ts.URL+"/app/authorize", form)
		if resp.StatusCode != status || resp.Header.Get("Refresh") != "" || strings.Contains(page, "dexafix://") || !strings.Contains(page, message) {
			t.Fatalf("%d, want %d %q\n%s", resp.StatusCode, status, message, page)
		}
	}
	age()
	if _, page := tfRequest(t, c, "GET", ts.URL+appAuthorizePath(), nil); !strings.Contains(page, `name="current"`) || strings.Contains(page, `name="code"`) {
		t.Fatalf("an old session is not asked for the password:\n%s", page)
	}
	refused(t, appDecision("allow"), 422, "Enter your current password")
	refused(t, appDecision("allow", "current", "wrong password"), 422, "Enter your current password")

	tfEnable(t, srv, u.ID)
	if _, page := tfRequest(t, c, "GET", ts.URL+appAuthorizePath(), nil); !strings.Contains(page, `name="code"`) {
		t.Fatalf("two-step verification is not asked for:\n%s", page)
	}
	refused(t, appDecision("allow", "current", testPassword, "code", "000000x"), 401, secondFactorMessage)
	resp, page := tfRequest(t, c, "POST", ts.URL+"/app/authorize", appDecision("allow", "current", testPassword, "code", tfCode(t, srv, u.ID)))
	if q := appCallbackOf(t, resp, page); q.Get("code") == "" {
		t.Fatalf("approved without a code: %v", q)
	}
	for range maxMFAFail {
		tfRequest(t, c, "POST", ts.URL+"/app/authorize", appDecision("allow", "current", testPassword, "code", "111111x"))
	}
	refused(t, appDecision("allow", "current", testPassword, "code", "111111x"), 429, "Too many wrong codes")

	// Without a password only a new sign-in helps, which ends the old one and comes back.
	if err := st.DeleteIdentity(ctx, u.ID, models.ProviderLocal); err != nil {
		t.Fatal(err)
	}
	if _, page := tfRequest(t, c, "GET", ts.URL+appAuthorizePath(), nil); !strings.Contains(page, `value="signin"`) || strings.Contains(page, `value="allow"`) {
		t.Fatalf("no way to sign in again:\n%s", page)
	}
	refused(t, appDecision("allow"), 403, "Sign in again to make this change.")
	resp, _ = tfRequest(t, c, "POST", ts.URL+"/app/authorize", appDecision("signin"))
	if resp.StatusCode != 303 || resp.Header.Get("Location") != "/" {
		t.Fatalf("sign in again: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	wantReturnCookie(t, resp)
	if resp, _ := tfRequest(t, c, "GET", ts.URL+appAuthorizePath(), nil); resp.StatusCode != 303 {
		t.Fatalf("the old session still works: %d", resp.StatusCode)
	}
}

// A code is worth nothing once the session that approved it is gone.
func TestACodeDiesWithTheSessionThatApprovedIt(t *testing.T) {
	for name, end := range map[string]func(t *testing.T, ts *httptest.Server, c *http.Client, id string){
		"sign-out": func(t *testing.T, ts *httptest.Server, c *http.Client, _ string) {
			post(t, c, ts.URL+"/logout", nil)
		},
		"password change": func(t *testing.T, ts *httptest.Server, c *http.Client, id string) {
			r := post(t, c, ts.URL+"/u/"+id+"/password", url.Values{"current": {testPassword}, "password": {"another horse"}, "confirm": {"another horse"}})
			if r.StatusCode >= 400 {
				t.Fatalf("change password: %d", r.StatusCode)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			ts, c, _ := newAuthServer(t)
			signup(t, ts, c, "root")
			u, err := serverOf(ts).store.GetUserByEmail(context.Background(), "root@example.com")
			if err != nil {
				t.Fatal(err)
			}
			resp, page := tfRequest(t, c, "POST", ts.URL+"/app/authorize", appDecision("allow"))
			code := appCallbackOf(t, resp, page).Get("code")
			end(t, ts, c, strconv.FormatInt(u.ID, 10))
			if status, _, b := exchange(t, ts.URL, code, appVerifier); status != 400 || !strings.Contains(b, appCodeRefused) {
				t.Fatalf("exchange: %d %s", status, b)
			}
		})
	}
}

// routeRecorder collects what publicRoutes registers.
type routeRecorder struct{ patterns []string }

func (r *routeRecorder) HandleFunc(pattern string, _ func(http.ResponseWriter, *http.Request)) {
	r.patterns = append(r.patterns, pattern)
}

// apiDo sends one request to a handler of the public API.
func apiDo(h http.Handler, addr, method, path, payload, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(payload))
	req.RemoteAddr = addr + ":1234"
	if payload != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func (g *rig) token(uid int64, scope string) string {
	g.t.Helper()
	token := tokenPrefix + randomHex(32)
	if err := g.st.CreateAccessToken(context.Background(), &models.AccessToken{UserID: uid, Name: "t", Prefix: token[:tokenPrefixShown], Hash: hashToken(token), Scope: scope}); err != nil {
		g.t.Fatal(err)
	}
	return token
}

// Every route of the public API is walked with an app token of an administrator: what is not in the
// list below is refused, so a new route is closed until it is added here and to appRoutes.
func TestTheAppTokenOpensOnlyItsRoutes(t *testing.T) {
	open := map[string]bool{
		"GET /api/v1/info": true, "GET /api/v1/me": true, "DELETE /api/v1/app/token": true, "GET /api/v1/users/{id}/estimates": true,
	}
	g := newRig(t)
	uid, _ := g.signUp("root") // the first account: an administrator
	id := strconv.FormatInt(uid, 10)
	rec := &routeRecorder{}
	g.b.publicRoutes(rec)
	walked := 0
	fill := regexp.MustCompile(`\{[a-z]+\}`)
	for _, h := range []http.Handler{g.b.APIHandler(), g.b.PublicHandler()} {
		for i, pattern := range rec.patterns {
			method, path, ok := strings.Cut(pattern, " ")
			if !ok {
				t.Fatalf("route %q names no method", pattern)
			}
			path = fill.ReplaceAllString(strings.ReplaceAll(path, "{id}", id), "1")
			token := g.token(uid, models.ScopeApp)
			got := apiDo(h, "198.51.100."+strconv.Itoa(i+1), method, path, "", token)
			refused := got.Code == 403 && strings.Contains(got.Body.String(), appScopeRefused)
			if open[pattern] {
				if refused || got.Code >= 400 {
					t.Errorf("%s: %d %s", pattern, got.Code, got.Body)
				}
				walked++
			} else if !refused {
				t.Errorf("%s is open to the app token: %d %s", pattern, got.Code, got.Body)
			}
		}
	}
	if walked != 2*len(open) || len(rec.patterns) <= len(open) {
		t.Fatalf("walked %d open routes of %d routes", walked, len(rec.patterns))
	}

	token := g.token(uid, models.ScopeApp)
	h := g.b.APIHandler()
	base := "/api/v1/users/" + id
	for _, c := range []struct {
		method, path string
		status       int
	}{
		{"HEAD", "/api/v1/me", 200},
		{"HEAD", base + "/estimates", 200},
		{"HEAD", base + "/settings", 403},
		{"HEAD", base + "/scale-readings", 403},
		{"POST", base + "/estimates", 403},
		{"OPTIONS", "/api/v1/me", 403},
		{"PUT", "/api/v1/me", 403},
		{"GET", "/api/v1/me/", 403},
		{"GET", base + "/estimates/", 403},
		{"GET", "/API/v1/me", 404}, // no such path: the token does not count
		{"GET", base + "/estimates/../settings", 403},
		{"GET", base + "//settings", 403},
		{"GET", "//api/v1/users", http.StatusTemporaryRedirect}, // the same, and only a redirect
		{"GET", base + "%2Fsettings", 403},
		{"GET", base + "/estimates%2F..%2Fsettings", 403},
		{"GET", base + "/%73ettings", 403},
		{"POST", base + "/scale-readings", 403},
		{"DELETE", base + "/scale-readings/1", 403},
		{"GET", "/api/v1/nothing", 403},
		// The mux cleans this to a route that is open and only redirects there.
		{"GET", base + "/settings/../estimates", http.StatusTemporaryRedirect},
	} {
		got := apiDo(h, "192.0.2.1", c.method, c.path, "", token)
		if got.Code != c.status && !(c.status == http.StatusTemporaryRedirect && got.Code == http.StatusMovedPermanently) {
			t.Errorf("%s %s: %d, want %d: %s", c.method, c.path, got.Code, c.status, got.Body)
		}
	}
	// Without the mux of the public API such a token opens nothing at all.
	closed := g.b.withAuth(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("an app token passed") }), nil)
	if got := apiDo(closed, "192.0.2.1", "GET", "/api/v1/me", "", token); got.Code != 403 {
		t.Errorf("without routes: %d", got.Code)
	}
	// A scope nobody knows is as limited.
	if got := apiDo(h, "192.0.2.1", "GET", base+"/settings", "", g.token(uid, "something-new")); got.Code != 403 {
		t.Errorf("unknown scope: %d", got.Code)
	}
	if got := apiDo(h, "192.0.2.1", "GET", base+"/settings", "", g.token(uid, "")); got.Code != 200 {
		t.Errorf("a full token: %d", got.Code)
	}
	// The internal API takes no token at all.
	req := httptest.NewRequest("GET", apiclient.Prefix+"/session", nil)
	req.Header.Set(apiclient.HeaderService, rigSecret)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	g.h.ServeHTTP(w, req)
	if w.Code != 401 {
		t.Errorf("internal API with the app token: %d", w.Code)
	}
}

// code makes a sign-in code as the consent page does, for the session of ck.
func (g *rig) code(uid int64, ck *http.Cookie, ttl time.Duration) string {
	g.t.Helper()
	sealed, _, err := g.b.sealValue(sealAppCode, appCode{UID: uid, Challenge: appChallenge(appVerifier), Device: appDevice, Session: hashToken(ck.Value)}, ttl)
	if err != nil {
		g.t.Fatal(err)
	}
	return sealed
}

func exchangeOn(h http.Handler, addr, code, verifier string) *httptest.ResponseRecorder {
	payload, _ := json.Marshal(appTokenRequest{Code: code, Verifier: verifier})
	return apiDo(h, addr, "POST", "/api/v1/app/token", string(payload), "")
}

func TestASignInCodeIsRefused(t *testing.T) {
	g := newRig(t)
	uid, ck := g.signUp("root")
	other, _ := g.signUp("other")
	h := g.b.PublicHandler()
	n := 0
	try := func(t *testing.T, code, verifier string) *httptest.ResponseRecorder {
		n++
		return exchangeOn(h, "198.51.100."+strconv.Itoa(n), code, verifier)
	}
	refused := func(t *testing.T, code, verifier string) {
		t.Helper()
		if got := try(t, code, verifier); got.Code != 400 || got.Body.String() != `{"error":"`+appCodeRefused+`"}`+"\n" {
			t.Fatalf("%d %s", got.Code, got.Body)
		}
	}
	t.Run("expired", func(t *testing.T) { refused(t, g.code(uid, ck, -2*time.Second), appVerifier) })
	t.Run("altered", func(t *testing.T) {
		code := []byte(g.code(uid, ck, time.Minute))
		code[5] ^= 1
		refused(t, string(code), appVerifier)
	})
	t.Run("made for another purpose", func(t *testing.T) {
		sealed, _, err := g.b.sealValue(sealReturn, appCode{UID: uid, Challenge: appChallenge(appVerifier), Session: hashToken(ck.Value)}, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		refused(t, sealed, appVerifier)
	})
	t.Run("none", func(t *testing.T) { refused(t, "", "") })
	t.Run("a wrong verifier spends it", func(t *testing.T) {
		code := g.code(uid, ck, time.Minute)
		refused(t, code, strings.Repeat("w", 43))
		refused(t, code, appVerifier)
	})
	t.Run("a verifier that is too short, though it matches", func(t *testing.T) {
		sealed, _, err := g.b.sealValue(sealAppCode, appCode{UID: uid, Challenge: appChallenge("short"), Session: hashToken(ck.Value)}, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		refused(t, sealed, "short")
	})
	t.Run("another person's session", func(t *testing.T) { refused(t, g.code(other, ck, time.Minute), appVerifier) })
	t.Run("an account that is gone", func(t *testing.T) { refused(t, g.code(uid+1, ck, time.Minute), appVerifier) })
	t.Run("a session that is gone", func(t *testing.T) {
		refused(t, g.code(uid, &http.Cookie{Value: "nobody"}, time.Minute), appVerifier)
	})
	for name, c := range map[string]struct {
		payload, contentType string
		status               int
	}{
		"a form":            {"code=x", "application/x-www-form-urlencoded", 415},
		"an unknown field":  {`{"code":"x","verifier":"y","scope":"full"}`, "application/json", 400},
		"far too much body": {`{"code":"` + strings.Repeat("x", maxAppTokenBody) + `"}`, "application/json", 400},
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/api/v1/app/token", strings.NewReader(c.payload))
			req.Header.Set("Content-Type", c.contentType)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != c.status {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
		})
	}
	if tokens, err := g.st.ListAccessTokens(context.Background(), uid); err != nil || len(tokens) != 0 {
		t.Fatalf("a refusal left a token: %v %v", tokens, err)
	}
}

func TestWrongCodesBlockAnAddressForOneWindowOnly(t *testing.T) {
	g := newRig(t)
	uid, ck := g.signUp("root")
	ctx := context.Background()
	h := g.b.PublicHandler()
	now := time.Now()
	g.b.limiter.now = func() time.Time { return now }
	// Each try from a fresh budget of the listener, so that only the failure limiter answers.
	try := func(code string) int { return exchangeOn(g.b.APIHandler(), "203.0.113.5", code, appVerifier).Code }
	for range maxIPFail {
		if got := try("wrong"); got != 400 {
			t.Fatalf("a wrong code: %d", got)
		}
	}
	for range 2 * maxIPFail {
		if got := try(g.code(uid, ck, time.Minute)); got != 429 {
			t.Fatalf("a blocked address: %d", got)
		}
	}
	// Nothing else is blocked: not another address, and not this one's passwords.
	if got := exchangeOn(h, "203.0.113.6", "wrong", appVerifier).Code; got != 400 {
		t.Fatalf("another address: %d", got)
	}
	from := httptest.NewRequest("GET", "/", nil)
	from.RemoteAddr = "203.0.113.5:1"
	if g.b.limiter.Blocked(ctx, ipKey(from), 1) {
		t.Fatal("wrong codes counted against passwords")
	}
	// The blocked tries were not counted, so the block ends a window after the last counted one.
	now = now.Add(failWindow + time.Second)
	for range maxIPFail - 1 {
		try("wrong")
	}
	// A success forgets this exchange's failures only.
	g.b.limiter.Fail(ctx, ipKey(from))
	if got := try(g.code(uid, ck, time.Minute)); got != 200 {
		t.Fatalf("after the window: %d", got)
	}
	if !g.b.limiter.Blocked(ctx, ipKey(from), 1) || g.b.limiter.Blocked(ctx, "app-token:"+ipKey(from), 1) {
		t.Fatal("the wrong counter was reset")
	}
}
