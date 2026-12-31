package mainbackend

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
)

var confirmLinkRe = regexp.MustCompile(`https://dexa\.example\.com/email/confirm\?t=([0-9a-f]{64})`)

func confirmTokenIn(t *testing.T, m sentMail) string {
	t.Helper()
	x := confirmLinkRe.FindStringSubmatch(m.body)
	if x == nil {
		t.Fatalf("no confirmation link in:\n%s", m.body)
	}
	return x[1]
}

func requireEmail(t *testing.T, st store.Store) {
	t.Helper()
	if err := st.PutSetting(context.Background(), settingVerifyEmail, valueEnabled); err != nil {
		t.Fatal(err)
	}
}

func confirmed(t *testing.T, st store.Store, id int64) bool {
	t.Helper()
	u, err := st.GetUser(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return u.EmailVerifiedAt != nil
}

// verifyRig is a rig with mail, an administrator (root) and bob, and confirmation required.
func verifyRig(t *testing.T, g *rig) (fm *fakeMailer, admin *http.Cookie, bob int64) {
	t.Helper()
	fm = &fakeMailer{}
	enableSelfService(t, g.srv, fm)
	_, admin = g.signUp("root")
	bob, _ = g.signUp("bob")
	requireEmail(t, g.st)
	return fm, admin, bob
}

func outcomeOf(t *testing.T, r reply) apiclient.SignInOutcome {
	t.Helper()
	var o apiclient.SignInOutcome
	r.decode(t, &o)
	return o
}

func emailStepOf(t *testing.T, r reply) apiclient.EmailStep {
	t.Helper()
	var o apiclient.EmailStep
	r.decode(t, &o)
	return o
}

// wantHeld asserts that a sign-in step made no session and sent the visitor to wait for the address.
func wantHeld(t *testing.T, r reply, target string) *http.Cookie {
	t.Helper()
	ck := r.cookie(emailCookie)
	if r.Code != 200 || target != emailConfirmPath || r.cookie(sessionCookie) != nil || ck == nil {
		t.Fatalf("not held: %d %q %s", r.Code, target, r.body())
	}
	if !ck.HttpOnly || ck.Path != "/email/" || ck.SameSite != http.SameSiteLaxMode || ck.MaxAge != 3600 {
		t.Fatalf("cookie %+v", ck)
	}
	return ck
}

func (g *rig) confirm(token string) reply {
	g.t.Helper()
	return g.send("192.0.2.10", "POST", "/auth/email/confirm", map[string]string{apiclient.HeaderEmailToken: token}, nil)
}

func TestAPasswordSignInWaitsForTheAddressToBeConfirmed(t *testing.T) {
	g := newRig(t)
	fm, _, bob := verifyRig(t, g)

	r := g.signIn("bob")
	ck := wantHeld(t, r, outcomeOf(t, r).Redirect)
	mails := fm.waitFor(1)
	if len(mails) != 1 || mails[0].to != "bob@example.com" {
		t.Fatalf("mails %+v", mails)
	}
	if s := emailStepOf(t, g.do("GET", "/pages/email/confirm", nil, ck)); s.Mode != "waiting" {
		t.Fatalf("%+v", s)
	}
	waitAudit(t, g, auditEmailConfirmSent)

	done := g.confirm(confirmTokenIn(t, mails[0]))
	s := emailStepOf(t, done)
	if s.Redirect != flashPath("/", emailConfirmedMessage) || done.cookie(sessionCookie) != nil || !confirmed(t, g.st, bob) || !g.audited(auditEmailConfirmed) {
		t.Fatalf("%+v %s", s, done.body())
	}
	// used up
	if s := emailStepOf(t, g.confirm(confirmTokenIn(t, mails[0]))); s.Mode != "invalid" || s.Status != http.StatusNotFound {
		t.Fatalf("used: %+v", s)
	}
	// nothing left to wait for, on the page and on resend
	for _, rq := range [][2]string{{"GET", "/pages/email/confirm"}, {"POST", "/auth/email/resend"}} {
		if s := emailStepOf(t, g.do(rq[0], rq[1], nil, ck)); s.Redirect != flashPath("/", emailConfirmedMessage) {
			t.Fatalf("%v: %+v", rq, s)
		}
	}
	if r := g.signIn("bob"); r.cookie(sessionCookie) == nil {
		t.Fatalf("after confirming: %s", r.body())
	}
}

func waitAudit(t *testing.T, g *rig, action string) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); !g.audited(action); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no %s in the audit log", action)
		}
	}
}

func TestAHeldSignInIsNotRecordedAsASignIn(t *testing.T) {
	g := newRig(t)
	_, _, bob := verifyRig(t, g)
	logins := func() (n int) {
		evs, err := g.st.ListAuditEvents(context.Background(), store.AuditFilter{UserID: bob})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range evs {
			if e.Action == auditLogin {
				n++
			}
		}
		return n
	}
	before := logins()
	g.signIn("bob")
	if logins() != before {
		t.Fatal("a sign-in was recorded")
	}
}

func TestWhoIsNotHeld(t *testing.T) {
	g := newRig(t)
	fm, _, bob := verifyRig(t, g)

	if r := g.signIn("root"); r.cookie(sessionCookie) == nil {
		t.Fatalf("an administrator: %s", r.body())
	}
	if err := g.st.UpdateUserProfile(context.Background(), bob, "bob", "", "", "", nil); err != nil {
		t.Fatal(err)
	}
	u, _ := g.st.GetUser(context.Background(), bob)
	if blocks, err := g.b.emailBlocks(context.Background(), u); blocks || err != nil {
		t.Fatalf("an account without an address: %v %v", blocks, err)
	}
	if err := g.st.DeleteSetting(context.Background(), settingVerifyEmail); err != nil {
		t.Fatal(err)
	}
	g.signUp("carol")
	if r := g.signIn("carol"); r.cookie(sessionCookie) == nil || r.cookie(emailCookie) != nil {
		t.Fatalf("setting off: %s", r.body())
	}
	if len(fm.all()) != 0 {
		t.Fatalf("mails %+v", fm.all())
	}
}

func TestEveryOtherWayOfSigningInWaitsForTheAddressToo(t *testing.T) {
	t.Run("sign-up", func(t *testing.T) {
		g := newRig(t)
		fm, _, _ := verifyRig(t, g)
		r := g.do("POST", "/auth/signup", map[string]string{"Username": "carol", "Email": "carol@example.com", "Password": testPassword, "Confirm": testPassword})
		wantHeld(t, r, outcomeOf(t, r).Redirect)
		if m := fm.waitFor(1); len(m) != 1 || m[0].to != "carol@example.com" {
			t.Fatalf("%+v", m)
		}
	})
	t.Run("two-step code", func(t *testing.T) {
		g := newRig(t)
		_, _, bob := verifyRig(t, g)
		tfEnable(t, g.srv, bob)
		first := g.signIn("bob")
		if first.cookie(emailCookie) != nil {
			t.Fatal("held before the second step")
		}
		r := g.do("POST", "/auth/2fa", map[string]string{"Code": tfCode(t, g.srv, bob)}, first.cookie(mfaCookie))
		var o apiclient.SecondStep
		r.decode(t, &o)
		wantHeld(t, r, o.Redirect)
	})
	t.Run("forced two-step set-up", func(t *testing.T) {
		g := newRig(t)
		_, _, bob := verifyRig(t, g)
		if err := g.st.PutSetting(context.Background(), settingRequire2FA, require2FAEveryone); err != nil {
			t.Fatal(err)
		}
		mfa := g.signIn("bob").cookie(mfaCookie)
		g.do("GET", "/pages/login/2fa/setup", nil, mfa)
		r := g.do("POST", "/auth/2fa/setup", map[string]string{"Code": tfCode(t, g.srv, bob)}, mfa)
		var o apiclient.SecondStep
		r.decode(t, &o)
		if o.Mode != "codes" {
			t.Fatalf("%s", r.body())
		}
		wantHeld(t, r, o.Continue)
	})
	for _, two := range []bool{false, true} {
		t.Run(fmt.Sprintf("password reset, two-step %v", two), func(t *testing.T) {
			g := newRig(t)
			_, _, bob := verifyRig(t, g)
			in := map[string]string{"password": "another password", "confirm": "another password"}
			if two {
				tfEnable(t, g.srv, bob)
				in["code"] = tfCode(t, g.srv, bob)
			}
			token, _, err := g.b.newResetToken(context.Background(), bob, nil, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			r := g.doWithToken("POST", "/auth/password/reset", token, in)
			var o apiclient.ResetStep
			r.decode(t, &o)
			wantHeld(t, r, o.Redirect)
		})
	}
}

func TestAPasskeySignInWaitsForTheAddressToo(t *testing.T) {
	ts, _, st := newAuthServer(t)
	srv := serverOf(ts)
	site := pkSiteOf(t, ts)
	pkSignUp(t, ts, "root")
	uid, sess := pkSignUp(t, ts, "alice")
	k := pkNewKey(t)
	pkRegister(t, site, uid, sess, "Laptop", testPassword, k)
	requireEmail(t, st)
	handle := pkHandle(t, srv, uid)
	ch, ceremony := pkBeginLogin(t, site)
	resp, body := site.postJSON(t, "/passkey/login/finish", pkAssertionJSON(t, pkGood(site, k, ch, handle, 1)), ceremony)
	if resp.StatusCode != 200 || !strings.Contains(body, `"redirect":"/email/confirm"`) || pkHasCookie(resp, sessionCookie) || !pkHasCookie(resp, emailCookie) {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
}

func TestAProviderSignInAndTheAddressItVouchesFor(t *testing.T) {
	ctx := context.Background()
	signIn := func(t *testing.T, g *rig) (reply, apiclient.SignInOutcome) {
		t.Helper()
		state, cookie, _ := g.beginProvider("idp", map[string]any{})
		r := g.do("POST", "/auth/providers/idp/callback", map[string]string{"state": state, "code": "the-code"}, cookie)
		return r, outcomeOf(t, r)
	}
	setup := func(t *testing.T, claims string) (*rig, *oauthFake) {
		g := newProviderRig(t)
		idp := newOAuthFake(t)
		g.addProvider(idp.provider())
		idp.set(func(f *oauthFake) { f.userinfoBody = claims })
		return g, idp
	}
	const vouched = `{"sub":"subject-1","name":"Pat","email":"Bob@Example.com","email_verified":true}`
	link := func(t *testing.T, g *rig, id int64) {
		t.Helper()
		if err := g.st.PutIdentity(ctx, models.Identity{UserID: id, Provider: "idp", Subject: "subject-1"}); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("a new account starts confirmed, with the setting off", func(t *testing.T) {
		g, _ := setup(t, vouched)
		if _, o := signIn(t, g); o.Error != "" {
			t.Fatalf("%+v", o)
		}
		u, err := g.st.GetUserByEmail(ctx, "bob@example.com")
		if err != nil || u.EmailVerifiedAt == nil {
			t.Fatalf("%+v %v", u, err)
		}
	})
	t.Run("an account whose address is vouched for passes", func(t *testing.T) {
		g, _ := setup(t, vouched)
		_, _, bob := verifyRig(t, g)
		link(t, g, bob)
		if r, o := signIn(t, g); r.cookie(sessionCookie) == nil || !confirmed(t, g.st, bob) {
			t.Fatalf("%+v", o)
		}
	})
	for name, claims := range map[string]string{
		"another address": `{"sub":"subject-1","email":"other@example.com","email_verified":true}`,
		"not vouched for": `{"sub":"subject-1","email":"bob@example.com","email_verified":false}`,
	} {
		t.Run(name, func(t *testing.T) {
			g, _ := setup(t, claims)
			_, _, bob := verifyRig(t, g)
			link(t, g, bob)
			r, o := signIn(t, g)
			wantHeld(t, r, o.Redirect)
			if confirmed(t, g.st, bob) {
				t.Fatal("confirmed")
			}
		})
	}
	t.Run("a mark that cannot be stored leaves the sign-in waiting", func(t *testing.T) {
		g, _ := setup(t, vouched)
		_, _, bob := verifyRig(t, g)
		link(t, g, bob)
		if err := g.st.ExecForTests(ctx, "CREATE TRIGGER no_mark BEFORE UPDATE OF email_verified_at ON users BEGIN SELECT RAISE(ABORT, 'broken'); END"); err != nil {
			t.Fatal(err)
		}
		r, o := signIn(t, g)
		wantHeld(t, r, o.Redirect)
	})
}

func TestConfirmationMailsToOneAddressAreLimited(t *testing.T) {
	g := newRig(t)
	fm, _, _ := verifyRig(t, g)
	var ck *http.Cookie
	for range maxVerifyAddr {
		ck = g.signIn("bob").cookie(emailCookie)
	}
	s := emailStepOf(t, g.do("POST", "/auth/email/resend", nil, ck))
	if s.Status != http.StatusTooManyRequests || s.Error == "" {
		t.Fatalf("%+v", s)
	}
	if n := len(fm.waitFor(maxVerifyAddr)); n != maxVerifyAddr {
		t.Fatalf("%d mails to one address", n)
	}
}

func TestConfirmationMailsFromOneClientAreLimited(t *testing.T) {
	g2 := newRig(t)
	fm2 := &fakeMailer{}
	enableSelfService(t, g2.srv, fm2)
	names := []string{"root", "a1", "a2", "a3", "a4"}
	for _, n := range names {
		g2.signUp(n)
	}
	requireEmail(t, g2.st)
	for range maxVerifyAddr {
		for _, n := range names[1:] {
			g2.signIn(n)
		}
	}
	if n := len(fm2.waitFor(maxVerifyIP)); n != maxVerifyIP {
		t.Fatalf("%d mails from one client", n)
	}
}

func TestResendingSendsAnotherLink(t *testing.T) {
	g := newRig(t)
	fm, _, bob := verifyRig(t, g)
	ck := g.signIn("bob").cookie(emailCookie)
	if s := emailStepOf(t, g.do("POST", "/auth/email/resend", nil, ck)); s.Notice == "" || s.Error != "" {
		t.Fatalf("%+v", s)
	}
	m := fm.waitFor(2)
	if len(m) != 2 {
		t.Fatalf("%+v", m)
	}
	g.confirm(confirmTokenIn(t, m[1]))
	if !confirmed(t, g.st, bob) {
		t.Fatal("not confirmed")
	}
}

func TestLinksThatDoNotWork(t *testing.T) {
	g := newRig(t)
	_, _, bob := verifyRig(t, g)
	expired := strings.Repeat("a", 64)
	if err := g.st.CreateEmailVerification(context.Background(), hashToken(expired), bob, "bob@example.com", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	for name, token := range map[string]string{"expired": expired, "unknown": strings.Repeat("b", 64), "empty": "", "too long": strings.Repeat("c", 129)} {
		if s := emailStepOf(t, g.confirm(token)); s.Mode != "invalid" || s.Status != http.StatusNotFound {
			t.Errorf("%s: %+v", name, s)
		}
	}
	for range maxIPFail {
		g.confirm("")
	}
	if s := emailStepOf(t, g.confirm(expired)); s.Status != http.StatusTooManyRequests {
		t.Fatalf("%+v", s)
	}
	g.b.purgeState(context.Background())
	if n, err := g.st.PurgeEmailVerifications(context.Background(), time.Now()); err != nil || n != 0 {
		t.Fatalf("maintenance left %d expired links (%v)", n, err)
	}
}

func TestTheCookieOfAHeldSignIn(t *testing.T) {
	g := newRig(t)
	_, _, bob := verifyRig(t, g)
	ck := g.signIn("bob").cookie(emailCookie)
	for name, c := range map[string]*http.Cookie{
		"none":      nil,
		"forged":    {Name: emailCookie, Value: base64.RawURLEncoding.EncodeToString([]byte("x")) + ".y"},
		"of no one": {Name: emailCookie, Value: ""},
	} {
		for _, rq := range [][2]string{{"GET", "/pages/email/confirm"}, {"POST", "/auth/email/resend"}} {
			if s := emailStepOf(t, g.do(rq[0], rq[1], nil, c)); s.Redirect != "/" {
				t.Errorf("%s %v: %+v", name, rq, s)
			}
		}
	}
	if err := g.st.DeleteUser(context.Background(), bob); err != nil {
		t.Fatal(err)
	}
	if s := emailStepOf(t, g.do("GET", "/pages/email/confirm", nil, ck)); s.Redirect != "/" {
		t.Errorf("deleted account: %+v", s)
	}
}

func TestChangingTheAddressAsksToConfirmTheNewOne(t *testing.T) {
	g := newRig(t)
	fm, admin, bob := verifyRig(t, g)
	g.signIn("bob")
	old := confirmTokenIn(t, fm.waitFor(1)[0])
	g.confirm(old)
	session := g.signIn("bob").cookie(sessionCookie)

	save := func(who int64, c *http.Cookie, name, email string) (reply, string) {
		r := g.do("POST", userPathOf(who, "profile"), apiclient.Profile{Username: name, Email: email, Current: testPassword}, c)
		var res apiclient.ProfileResult
		if r.Code == 200 {
			r.decode(t, &res)
		}
		return r, res.Message
	}
	if r, _ := save(bob, session, "bob", "bob@example.com"); r.Code != 204 {
		t.Fatalf("unchanged address: %d %s", r.Code, r.body())
	}
	r, msg := save(bob, session, "bob", "new@example.com")
	if r.Code != 200 || !strings.Contains(msg, "We sent a link") || confirmed(t, g.st, bob) {
		t.Fatalf("%d %q", r.Code, msg)
	}
	m := fm.waitFor(2)
	if len(m) != 2 || m[1].to != "new@example.com" {
		t.Fatalf("%+v", m)
	}
	done := g.send("192.0.2.10", "POST", "/auth/email/confirm", map[string]string{apiclient.HeaderEmailToken: confirmTokenIn(t, m[1])}, nil, session)
	if s := emailStepOf(t, done); s.Redirect != settingsPath(bob, "Your e-mail address is confirmed.") || !confirmed(t, g.st, bob) {
		t.Fatalf("signed in: %+v", s)
	}

	// A link for an address that has changed since is dead.
	save(bob, session, "bob", "third@example.com")
	stale := confirmTokenIn(t, fm.waitFor(3)[2])
	save(bob, session, "bob", "fourth@example.com")
	if s := emailStepOf(t, g.confirm(stale)); s.Mode != "invalid" || confirmed(t, g.st, bob) {
		t.Fatalf("stale link: %+v", s)
	}

	// Mail that cannot be sent is said, and the profile is saved all the same.
	l := *g.srv.cfg()
	l.mailer = nil
	g.srv.swapSettings(&l)
	if _, msg := save(bob, session, "bob", "fifth@example.com"); !strings.Contains(msg, "at your next sign-in") {
		t.Fatalf("%q", msg)
	}
	root, _ := g.st.GetUserByEmail(context.Background(), "root@example.com")
	if _, msg := save(root.ID, admin, "root", "boss@example.com"); !strings.Contains(msg, "could not send") || strings.Contains(msg, "sign-in") {
		t.Fatalf("%q", msg)
	}
}

func TestAHeldSignInWhenTheMailCannotGoOut(t *testing.T) {
	t.Run("no mail server any more", func(t *testing.T) {
		g := newRig(t)
		verifyRig(t, g)
		l := *g.srv.cfg()
		l.mailer = nil
		g.srv.swapSettings(&l)
		r := g.signIn("bob")
		ck := wantHeld(t, r, outcomeOf(t, r).Redirect)
		if s := emailStepOf(t, g.do("POST", "/auth/email/resend", nil, ck)); s.Error != "" || s.Mode != "waiting" {
			t.Fatalf("%+v", s)
		}
	})
	t.Run("the mail server refuses", func(t *testing.T) {
		g := newRig(t)
		verifyRig(t, g)
		l := *g.srv.cfg()
		m := signallingMailer{make(chan struct{}, 1)}
		l.mailer = m
		g.srv.swapSettings(&l)
		r := g.signIn("bob")
		wantHeld(t, r, outcomeOf(t, r).Redirect)
		<-m.tried
		g.b.Close() // waits for the background job
		if g.audited(auditEmailConfirmSent) {
			t.Fatal("recorded as sent")
		}
		if !g.audited(auditEmailConfirmRequested) {
			t.Fatal("refused handoff did not count toward the daily quota")
		}
	})
	t.Run("the link cannot be stored", func(t *testing.T) {
		g := newRig(t)
		fm, _, _ := verifyRig(t, g)
		breakTable(t, g.st, "email_verifications")
		r := g.signIn("bob")
		wantHeld(t, r, outcomeOf(t, r).Redirect)
		g.b.purgeState(context.Background()) // logged, no more
		if r := g.confirm("abc"); r.Code != 500 {
			t.Fatalf("confirm without the table: %d %s", r.Code, r.body())
		}
		if len(fm.all()) != 0 {
			t.Fatal("a mail with a dead link")
		}
	})
}

// signallingMailer refuses every mail and says that it was asked.
type signallingMailer struct{ tried chan struct{} }

func (m signallingMailer) Send(context.Context, string, string, string) error {
	m.tried <- struct{}{}
	return errVerifyFault
}

// verifyFaults fails chosen calls of the store.
type verifyFaults struct {
	store.Store
	setting, getUser, put, del, mark bool
}

var errVerifyFault = errors.New("the test broke the store")

func (f *verifyFaults) Unwrap() store.Store { return f.Store }

func (f *verifyFaults) GetSetting(ctx context.Context, name string) (string, error) {
	if f.setting && name == settingVerifyEmail {
		return "", errVerifyFault
	}
	return f.Store.GetSetting(ctx, name)
}

func (f *verifyFaults) GetUser(ctx context.Context, id int64) (models.User, error) {
	if f.getUser {
		return models.User{}, errVerifyFault
	}
	return f.Store.GetUser(ctx, id)
}

func (f *verifyFaults) PutSetting(ctx context.Context, name, value string) error {
	if f.put && name == settingVerifyEmail {
		return errVerifyFault
	}
	return f.Store.PutSetting(ctx, name, value)
}

func (f *verifyFaults) DeleteSetting(ctx context.Context, name string) error {
	if f.del && name == settingVerifyEmail {
		return errVerifyFault
	}
	return f.Store.DeleteSetting(ctx, name)
}

func (f *verifyFaults) SetEmailVerified(ctx context.Context, id int64, email string) error {
	if f.mark {
		return errVerifyFault
	}
	return f.Store.SetEmailVerified(ctx, id, email)
}

func faultyVerifyRig(t *testing.T) (*rig, *verifyFaults) {
	base := newRig(t)
	f := &verifyFaults{Store: base.st}
	return newRigOn(t, f, base.st), f
}

func TestAnUnreadableSettingLetsNobodyThrough(t *testing.T) {
	g, f := faultyVerifyRig(t)
	_, admin, bob := verifyRig(t, g)
	if err := g.st.SetEmailVerified(context.Background(), bob, "bob@example.com"); err != nil {
		t.Fatal(err)
	}
	session := g.signIn("bob").cookie(sessionCookie)
	g.signUpUnconfirmed(t, "carol")
	f.setting = true

	if r := g.signIn("carol"); r.Code != 500 || r.cookie(sessionCookie) != nil {
		t.Fatalf("sign-in: %d %s", r.Code, r.body())
	}
	r := g.do("POST", userPathOf(bob, "profile"), apiclient.Profile{Username: "bob", Email: "new@example.com", Current: testPassword}, session)
	if u, _ := g.st.GetUser(context.Background(), bob); r.Code != 500 || u.Email != "bob@example.com" {
		t.Fatalf("profile: %d %s", r.Code, u.Email)
	}
	if r := g.do("GET", "/admin/page", nil, admin); r.Code != 500 {
		t.Fatalf("admin page: %d", r.Code)
	}

	pub := httptest.NewServer(g.b.PublicHandler())
	defer pub.Close()
	if code := basicCode(t, pub.URL, "carol"); code != 401 {
		t.Fatalf("basic: %d", code)
	}
}

// signUpUnconfirmed makes an account while confirmation is required; it gets no session.
func (g *rig) signUpUnconfirmed(t *testing.T, name string) {
	t.Helper()
	r := g.do("POST", "/auth/signup", map[string]string{"Username": name, "Email": name + "@example.com", "Password": testPassword, "Confirm": testPassword})
	if r.cookie(sessionCookie) != nil {
		t.Fatalf("signed in: %s", r.body())
	}
}

func basicCode(t *testing.T, base, name string) int {
	t.Helper()
	req, _ := http.NewRequest("GET", base+"/api/v1/users", nil)
	req.SetBasicAuth(name+"@example.com", testPassword)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestConfirmationStoreFailures(t *testing.T) {
	g, f := faultyVerifyRig(t)
	_, admin, bob := verifyRig(t, g)
	ck := g.signIn("bob").cookie(emailCookie)
	f.getUser = true
	// The admin's own session is looked up another way, so only the handlers fail.
	if r := g.do("GET", "/pages/email/confirm", nil, ck); r.Code != 500 {
		t.Errorf("page: %d", r.Code)
	}
	f.getUser = false
	f.put, f.del, f.mark = true, true, true
	for _, on := range []bool{true, false} {
		if r := g.do("POST", "/admin/verify-email", map[string]bool{"Enabled": on}, admin); r.Code != 500 {
			t.Errorf("switch %v: %d %s", on, r.Code, r.body())
		}
	}
	if r := g.do("POST", fmt.Sprintf("/admin/users/%d/email-confirm", bob), nil, admin); r.Code != 500 {
		t.Errorf("admin confirm: %d", r.Code)
	}
	if r := g.do("POST", "/admin/verify-email", "nonsense", admin); r.Code != 400 {
		t.Errorf("garbled: %d", r.Code)
	}
}

func TestTheAdministratorSwitchAndConfirmation(t *testing.T) {
	g := newRig(t)
	_, admin := g.signUp("root")
	bob, _ := g.signUp("bob")
	toggle := func(on bool) string {
		var res apiclient.AdminResult
		g.do("POST", "/admin/verify-email", map[string]bool{"Enabled": on}, admin).decode(t, &res)
		return res.Message
	}
	state := func() apiclient.AdminPage {
		var p apiclient.AdminPage
		g.do("GET", "/admin/page", nil, admin).decode(t, &p)
		return p
	}
	if msg := toggle(true); !strings.Contains(msg, "Set up e-mail") || state().VerifyEmail {
		t.Fatalf("without mail: %q", msg)
	}
	l := *g.srv.cfg()
	l.mailer = &fakeMailer{}
	g.srv.swapSettings(&l)
	if msg := toggle(true); !strings.Contains(msg, "Set up e-mail") {
		t.Fatalf("without a base URL: %q", msg)
	}
	enableSelfService(t, g.srv, &fakeMailer{})
	toggle(true)
	if !state().VerifyEmail || !g.auditedWith(auditSettingChanged, "verify_email=on") {
		t.Fatal("not on")
	}

	confirm := func(id int64) (reply, string) {
		r := g.do("POST", fmt.Sprintf("/admin/users/%d/email-confirm", id), nil, admin)
		var res apiclient.AdminResult
		if r.Code == 200 {
			r.decode(t, &res)
		}
		return r, res.Message
	}
	if _, msg := confirm(bob); !strings.Contains(msg, "marked as confirmed") || !confirmed(t, g.st, bob) || !g.audited(auditEmailConfirmedByAdmin) {
		t.Fatalf("%q", msg)
	}
	for _, u := range state().Users {
		if u.ID == bob && !u.EmailConfirmed {
			t.Fatal("the page does not say confirmed")
		}
	}
	if r, _ := confirm(999); r.Code != 404 {
		t.Fatalf("unknown: %d", r.Code)
	}
	nobody, err := g.st.CreateUser(context.Background(), "noaddress")
	if err != nil {
		t.Fatal(err)
	}
	if _, msg := confirm(nobody.ID); !strings.Contains(msg, "no e-mail address") {
		t.Fatalf("%q", msg)
	}
	toggle(false)
	if state().VerifyEmail || !g.auditedWith(auditSettingChanged, "verify_email=off") {
		t.Fatal("not off")
	}

	var e profileExport
	g.do("GET", userPathOf(bob, "export/profile"), nil, g.signIn("bob").cookie(sessionCookie)).decode(t, &e)
	if e.Account.EmailConfirmedAt == nil {
		t.Fatal("the export does not say when")
	}
}

func TestBasicCredentialsWaitButSessionsAndTokensGoOn(t *testing.T) {
	ts, admin, st := newAuthServer(t)
	signup(t, ts, admin, "root")
	bob := noRedirectClient()
	signup(t, ts, bob, "bob")
	token := createPAT(t, ts, bob, 2, url.Values{"name": {"script"}, "expires": {"never"}})
	settings := func(h http.Header) int {
		code, _ := apiCall(t, noRedirectClient(), "GET", ts.URL+"/api/v1/users/2/settings", "", h)
		return code
	}
	basic := http.Header{"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte("bob@example.com:"+testPassword))}}
	if c := settings(basic); c != 200 {
		t.Fatalf("before: %d", c)
	}
	requireEmail(t, st)
	if c := settings(basic); c != 401 {
		t.Fatalf("basic: %d", c)
	}
	if c := settings(bearer(token)); c != 200 {
		t.Fatalf("token: %d", c)
	}
	if code, _ := body(t, bob, ts.URL+"/u/2/settings"); code != 200 {
		t.Fatalf("session: %d", code)
	}
	if err := st.SetEmailVerified(context.Background(), 2, "bob@example.com"); err != nil {
		t.Fatal(err)
	}
	if c := settings(basic); c != 200 {
		t.Fatalf("after: %d", c)
	}
}

// The pages, against the whole stack (a real TCP split with DEXAFIX_TEST_SPLIT=1).
func TestConfirmingAnAddressThroughThePages(t *testing.T) {
	ts, admin, st := newAuthServer(t)
	signup(t, ts, admin, "root")
	fm := &fakeMailer{}
	enableSelfService(t, serverOf(ts), fm)
	requireEmail(t, st)
	bob := noRedirectClient()
	resp, _ := tfRequest(t, bob, "POST", ts.URL+"/signup", url.Values{"username": {"bob"}, "email": {"bob@example.com"}, "password": {testPassword}, "confirm": {testPassword}})
	if resp.StatusCode != 303 || resp.Header.Get("Location") != "/email/confirm" || tfHasSession(resp) {
		t.Fatalf("%d %v", resp.StatusCode, resp.Header)
	}
	ck := pkCookie(t, resp, emailCookie)
	if _, page := tfRequest(t, bob, "GET", ts.URL+"/email/confirm", nil, ck); !strings.Contains(page, "Send the e-mail again") {
		t.Fatal(page)
	}
	if _, page := tfRequest(t, bob, "POST", ts.URL+"/email/confirm/resend", url.Values{}, ck); !strings.Contains(page, "sent the e-mail again") {
		t.Fatal(page)
	}
	token := confirmTokenIn(t, fm.waitFor(2)[1])
	if _, page := tfRequest(t, bob, "GET", ts.URL+"/email/confirm?t="+token, nil); !strings.Contains(page, "Confirm my e-mail address") || confirmed(t, st, 2) {
		t.Fatal("opening the link must only show the button")
	}
	resp, _ = tfRequest(t, bob, "POST", ts.URL+"/email/confirm", url.Values{"t": {token}})
	if resp.StatusCode != 303 || !confirmed(t, st, 2) {
		t.Fatalf("%d", resp.StatusCode)
	}
	if _, page := tfRequest(t, bob, "GET", ts.URL+resp.Header.Get("Location"), nil); !strings.Contains(page, emailConfirmedMessage) {
		t.Fatal("the sign-in page does not say it")
	}
}

func TestSplitEmailConfirmationCrossesTheProcessBoundary(t *testing.T) {
	bs, srv, _ := newInternalServer(t)
	fm := &fakeMailer{}
	enableSelfService(t, srv, fm)
	c := splitClient(t, bs)
	requireEmail(t, srv.store)
	rec := httptest.NewRecorder()
	visitor := apiclient.Request{ClientIP: "198.51.100.7", Secure: true, Relay: rec}
	ctx := apiclient.WithRequest(context.Background(), visitor)
	o, err := c.Signup(ctx, "bob", "bob@example.com", testPassword, testPassword)
	if err != nil || o.Redirect != emailConfirmPath {
		t.Fatalf("%+v %v", o, err)
	}
	ck := relayedCookie(rec, emailCookie)
	if ck == nil || !ck.Secure || relayedCookie(rec, sessionCookie) != nil {
		t.Fatalf("cookies %v", rec.Header())
	}
	visitor.Cookie = emailCookie + "=" + ck.Value
	ctx = apiclient.WithRequest(context.Background(), visitor)
	if s, err := c.EmailConfirmPage(ctx); err != nil || s.Mode != "waiting" {
		t.Fatalf("%+v %v", s, err)
	}
	if s, err := c.EmailResend(ctx); err != nil || s.Notice == "" {
		t.Fatalf("%+v %v", s, err)
	}
	if s, err := c.EmailConfirm(ctx, confirmTokenIn(t, fm.waitFor(2)[0])); err != nil || s.Redirect == "" {
		t.Fatalf("%+v %v", s, err)
	}
	var refused *apiclient.Error
	if _, err := c.AdminVerifyEmail(ctx, false); !errors.As(err, &refused) || refused.Status != http.StatusUnauthorized {
		t.Fatalf("the switch without a session: %v", err)
	}
	if _, err := c.AdminConfirmEmail(ctx, 1); !errors.As(err, &refused) || refused.Status != http.StatusUnauthorized {
		t.Fatalf("confirming without a session: %v", err)
	}
}

func TestAProvidersTokenOnTheAPIWaitsForTheAddressToo(t *testing.T) {
	ctx := context.Background()
	g, _, idp, _ := faultyRig(t)
	g.signUp("root") // the first account is the administrator
	bob, _ := g.signUp("bob")
	if err := g.st.PutIdentity(ctx, models.Identity{UserID: bob, Provider: "idp", Subject: "sub-1"}); err != nil {
		t.Fatal(err)
	}
	get := func() int {
		hdr := map[string]string{"Authorization": "Bearer " + idp.token(t, "client-1", "sub-1", "")}
		return g.publicGet(ctx, "/api/v1/users/"+itoa(bob)+"/settings", hdr).Code
	}
	if c := get(); c != http.StatusOK {
		t.Fatalf("before the rule: %d", c)
	}
	requireEmail(t, g.st)
	if c := get(); c != http.StatusUnauthorized {
		t.Fatalf("unconfirmed: %d", c)
	}
	u, err := g.st.GetUser(ctx, bob)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.st.SetEmailVerified(ctx, bob, u.Email); err != nil {
		t.Fatal(err)
	}
	if c := get(); c != http.StatusOK {
		t.Fatalf("confirmed: %d", c)
	}
}
