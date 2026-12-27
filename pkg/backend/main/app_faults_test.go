package mainbackend

// What the phone app's routes answer when the store, the sessions or the backend fail.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/frontend"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// appFaults is a store in which one call of a method fails: the nth from now.
type appFaults struct {
	store.Store
	fail map[string]int
	// during runs inside CreateAccessToken, standing for what happens meanwhile.
	during func()
}

func (f *appFaults) Unwrap() store.Store { return f.Store }

func (f *appFaults) on(method string, nth int) { f.fail = map[string]int{method: nth} }

func (f *appFaults) hit(method string) error {
	n, ok := f.fail[method]
	if !ok {
		return nil
	}
	if f.fail[method] = n - 1; n == 1 {
		return errors.New("the disk is on fire")
	}
	return nil
}

func (f *appFaults) GetUser(ctx context.Context, id int64) (models.User, error) {
	if err := f.hit("GetUser"); err != nil {
		return models.User{}, err
	}
	u, err := f.Store.GetUser(ctx, id)
	if _, profile := f.fail["profile"]; profile {
		u.ProfileHousehold = 1
	}
	return u, err
}

func (f *appFaults) GetSession(ctx context.Context, h string) (models.Session, error) {
	if err := f.hit("GetSession"); err != nil {
		return models.Session{}, err
	}
	return f.Store.GetSession(ctx, h)
}

func (f *appFaults) DeleteSession(ctx context.Context, h string) error {
	if err := f.hit("DeleteSession"); err != nil {
		return err
	}
	return f.Store.DeleteSession(ctx, h)
}

func (f *appFaults) GetIdentity(ctx context.Context, provider, subject string) (models.Identity, error) {
	if err := f.hit("GetIdentity"); err != nil {
		return models.Identity{}, err
	}
	return f.Store.GetIdentity(ctx, provider, subject)
}

func (f *appFaults) GetTOTP(ctx context.Context, uid int64) (models.TOTP, error) {
	if err := f.hit("GetTOTP"); err != nil {
		return models.TOTP{}, err
	}
	return f.Store.GetTOTP(ctx, uid)
}

func (f *appFaults) CreateAccessToken(ctx context.Context, t *models.AccessToken) error {
	if err := f.hit("CreateAccessToken"); err != nil {
		return err
	}
	err := f.Store.CreateAccessToken(ctx, t)
	if f.during != nil {
		f.during()
	}
	return err
}

func (f *appFaults) DeleteAccessToken(ctx context.Context, uid, id int64) error {
	if err := f.hit("DeleteAccessToken"); err != nil {
		return err
	}
	return f.Store.DeleteAccessToken(ctx, uid, id)
}

func (f *appFaults) UseNonce(ctx context.Context, nonce string, expires time.Time) (bool, error) {
	if err := f.hit("UseNonce"); err != nil {
		return false, err
	}
	return f.Store.UseNonce(ctx, nonce, expires)
}

func (f *appFaults) CountFailures(ctx context.Context, key string, since time.Time) (int, error) {
	if err := f.hit("CountFailures"); err != nil {
		return 0, err
	}
	return f.Store.CountFailures(ctx, key, since)
}

func newAppFaultRig(t *testing.T) (*rig, *appFaults, int64, *http.Cookie) {
	t.Helper()
	g := newRig(t)
	f := &appFaults{Store: g.st}
	g = newRigOn(t, f, g.st)
	uid, ck := g.signUp("root")
	return g, f, uid, ck
}

func TestTheExchangeFailsClosed(t *testing.T) {
	g, f, uid, ck := newAppFaultRig(t)
	ctx := context.Background()
	h := g.b.APIHandler()
	tokens := func() int {
		list, err := g.st.ListAccessTokens(ctx, uid)
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	for name, c := range map[string]struct {
		method string
		nth    int
		status int
	}{
		"the failure counter cannot be read":       {"CountFailures", 1, 429},
		"the count after the attempt fails":        {"CountFailures", 2, 429},
		"the code cannot be marked as spent":       {"UseNonce", 1, 400},
		"the account cannot be read":               {"GetUser", 1, 500},
		"the account is a profile":                 {"profile", 1, 400},
		"the session cannot be read":               {"GetSession", 1, 500},
		"the token cannot be stored":               {"CreateAccessToken", 1, 500},
		"the session cannot be read the next time": {"GetSession", 2, 500},
	} {
		t.Run(name, func(t *testing.T) {
			code := g.code(uid, ck, time.Minute)
			f.on(c.method, c.nth)
			defer func() { f.fail = nil }()
			if got := exchangeOn(h, "192.0.2.20", code, appVerifier); got.Code != c.status {
				t.Fatalf("%d %s", got.Code, got.Body)
			}
			if n := tokens(); n != 0 {
				t.Fatalf("%d tokens were left behind", n)
			}
		})
	}
	// The password is changed between the check of the session and the new token.
	gone := func() {
		if err := g.st.DeleteUserSessions(ctx, uid); err != nil {
			t.Fatal(err)
		}
		if err := g.st.CreateSession(ctx, hashToken(ck.Value), uid, models.ProviderLocal, time.Now().Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	restore := func() {
		if err := g.st.DeleteUserSessions(ctx, uid); err != nil {
			t.Fatal(err)
		}
		if err := g.st.CreateSession(ctx, hashToken(ck.Value), uid, models.ProviderLocal, time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	f.during = gone
	if got := exchangeOn(h, "192.0.2.21", g.code(uid, ck, time.Minute), appVerifier); got.Code != 400 || tokens() != 0 {
		t.Fatalf("a session that ended meanwhile: %d %s, %d tokens", got.Code, got.Body, tokens())
	}
	restore()
	f.on("DeleteAccessToken", 1)
	if got := exchangeOn(h, "192.0.2.22", g.code(uid, ck, time.Minute), appVerifier); got.Code != 500 || strings.Contains(got.Body.String(), tokenPrefix) {
		t.Fatalf("the token cannot be taken back: %d %s", got.Code, got.Body)
	}
	f.during, f.fail = nil, nil

	app := g.token(uid, models.ScopeApp)
	f.on("DeleteAccessToken", 1)
	if got := apiDo(h, "192.0.2.23", "DELETE", "/api/v1/app/token", "", app); got.Code != 500 {
		t.Fatalf("sign out: %d %s", got.Code, got.Body)
	}
}

func TestTheConsentEndpointsFailCleanly(t *testing.T) {
	g, f, uid, ck := newAppFaultRig(t)
	ctx := context.Background()
	decision := func(action string) apiclient.AppDecision {
		p := appParams()
		return apiclient.AppDecision{AppRequest: apiclient.AppRequest{Challenge: p.Get("challenge"), State: p.Get("state"), Device: p.Get("device")},
			Action: action, Password: testPassword, Code: "000000"}
	}
	page := "/pages/app-authorize?" + appParams().Encode()
	broken := func(t *testing.T, method string, nth int, rep func() reply) {
		t.Helper()
		f.on(method, nth)
		defer func() { f.fail = nil }()
		if got := rep(); got.Code != 500 || got.code(t) != apiclient.CodeInternal {
			t.Fatalf("%s %d: %d %s", method, nth, got.Code, got.body())
		}
	}
	get := func() reply { return g.do("GET", page, nil, ck) }
	allow := func() reply { return g.do("POST", "/app/authorize", decision(apiclient.AppAllow), ck) }

	broken(t, "GetSession", 1, get)
	broken(t, "GetSession", 1, allow)
	broken(t, "DeleteSession", 1, func() reply { return g.do("POST", "/app/authorize", decision(apiclient.AppSignInAgain), ck) })
	if err := g.st.ExecForTests(ctx, "UPDATE sessions SET created_at = ?", time.Now().Add(-time.Hour).UTC()); err != nil {
		t.Fatal(err)
	}
	broken(t, "GetIdentity", 1, get)
	broken(t, "GetTOTP", 1, get)
	broken(t, "GetIdentity", 2, allow) // the password check
	tfEnable(t, g.srv, uid)
	broken(t, "GetTOTP", 2, allow) // the check of the code

	wantStatus(t, g.do("POST", "/app/authorize", "not json", ck), 400, "a body that is not JSON")
	var out apiclient.AppConsent
	bad := decision(apiclient.AppAllow)
	bad.State = "x"
	g.do("POST", "/app/authorize", bad, ck).decode(t, &out)
	if !out.Invalid || out.Callback != "" {
		t.Fatalf("a bad request: %+v", out)
	}
	wantStatus(t, g.do("POST", "/app/authorize", decision(apiclient.AppAllow)), 401, "nobody signed in")
	wantStatus(t, g.do("POST", "/app/return", nil), 401, "nobody signed in")
}

// failingPath is the link to the backend, on which one path answers 500.
type failingPath struct {
	next http.RoundTripper
	path *string
}

func (p failingPath) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Path == *p.path {
		w := httptest.NewRecorder()
		internalFail(w, http.StatusInternalServerError, apiclient.CodeInternal, "internal error")
		return w.Result(), nil
	}
	return p.next.RoundTrip(r)
}

func TestTheAppPagesSayWhenTheBackendFails(t *testing.T) {
	g := newRig(t)
	uid, ck := g.signUp("root")
	broken := ""
	client, err := apiclient.New("http://backend.internal", &http.Client{Transport: failingPath{apiclient.InProcess(g.h), &broken}}, rigSecret)
	if err != nil {
		t.Fatal(err)
	}
	front, err := frontend.NewFrontend(client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(front.Close)
	front.DisableLimits()
	ts := httptest.NewServer(front.Handler())
	t.Cleanup(ts.Close)
	c := noRedirectClient()
	back := &http.Cookie{Name: apiclient.ReturnCookie, Value: "x"}

	broken = apiclient.Prefix + "/pages/app-authorize"
	for name, form := range map[string]url.Values{"the page": nil, "the button, signed out": appDecision("allow")} {
		method := "GET"
		if form != nil {
			method = "POST"
		}
		path := "/app/authorize"
		if form == nil {
			path = appAuthorizePath()
		}
		if resp, _ := tfRequest(t, c, method, ts.URL+path, form); resp.StatusCode != 503 {
			t.Fatalf("%s: %d", name, resp.StatusCode)
		}
	}
	broken = apiclient.Prefix + "/app/authorize"
	if resp, _ := tfRequest(t, c, "POST", ts.URL+"/app/authorize", appDecision("allow"), ck); resp.StatusCode != 503 || resp.Header.Get("Refresh") != "" {
		t.Fatalf("the button: %d", resp.StatusCode)
	}
	// Not knowing where to return to is no reason to keep somebody from their own pages.
	broken = apiclient.Prefix + "/app/return"
	if resp, _ := tfRequest(t, c, "GET", ts.URL+"/", nil, ck, back); resp.StatusCode != 303 || !strings.HasPrefix(resp.Header.Get("Location"), "/u/") {
		t.Fatalf("landing: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	// The address of the account is named beside the person's name.
	if err := g.st.UpdateUserProfile(context.Background(), uid, "root", "Alex", "Example", "root@example.com", nil); err != nil {
		t.Fatal(err)
	}
	broken = ""
	if _, page := tfRequest(t, c, "GET", ts.URL+appAuthorizePath(), nil, ck); !strings.Contains(page, "Alex Example (root@example.com)") {
		t.Fatalf("account:\n%s", page)
	}
}
