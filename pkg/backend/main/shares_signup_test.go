package mainbackend

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// closedRig is a server with one account that shares with new@example.com while new accounts are
// closed, and the cookie of somebody who opened the link signed out.
func closedRig(t *testing.T) (r *shareRig, alex person, share int64, link *http.Cookie) {
	t.Helper()
	r = newShareRig(t)
	alex = r.account("alex")
	if err := r.st.DeleteSetting(context.Background(), settingSignup); err != nil {
		t.Fatal(err)
	}
	share = r.create(alex, apiclient.ShareForm{Email: "new@example.com", Metrics: []string{"bmi"}})
	return r, alex, share, r.open(r.token())
}

// open opens a link signed out and returns the cookie that remembers it.
func (r *shareRig) open(token string) *http.Cookie {
	r.t.Helper()
	rep := r.send("192.0.2.10", "GET", "/pages/share", map[string]string{apiclient.HeaderShareToken: token}, nil)
	ck := rep.cookie(shareCookie)
	if rep.Code != 200 || ck == nil {
		r.t.Fatalf("%d %v", rep.Code, ck)
	}
	return ck
}

func (r *shareRig) letIn() {
	r.t.Helper()
	if err := r.st.PutSetting(context.Background(), settingShareSignup, valueEnabled); err != nil {
		r.t.Fatal(err)
	}
}

func signupForm(name, email string) map[string]string {
	return map[string]string{"Username": name, "Email": email, "Password": testPassword, "Confirm": testPassword}
}

func TestAnInvitationOpensAnAccountOnlyWhenAllowedAndOnlyForItsAddress(t *testing.T) {
	r, _, _, link := closedRig(t)
	refused := func(what, email string, cookies ...*http.Cookie) {
		t.Helper()
		rep := r.do("POST", "/auth/signup", signupForm("new", email), cookies...)
		if o := outcomeOf(t, rep); o.Status != http.StatusForbidden || rep.cookie(sessionCookie) != nil {
			t.Errorf("%s: %+v", what, o)
		}
	}
	page := func(cookies ...*http.Cookie) (p apiclient.LoginPage) {
		t.Helper()
		r.do("GET", "/pages/login", nil, cookies...).decode(t, &p)
		return p
	}
	refused("the administrator did not allow it", "new@example.com", link)
	if p := page(link); p.SignupOpen || p.InviteEmail != "new@example.com" {
		t.Errorf("%+v", p)
	}
	r.letIn()
	refused("no link", "new@example.com")
	refused("another address", "other@example.com", link)
	refused("no address", "", link)
	refused("a forged cookie", "new@example.com", &http.Cookie{Name: shareCookie, Value: "a.b"})
	if p := page(link); !p.SignupOpen {
		t.Errorf("%+v", p)
	}
	if p := page(); p.SignupOpen || p.InviteEmail != "" {
		t.Errorf("without the link: %+v", p)
	}
}

func TestSigningUpWithAnInvitationLeadsToTheShare(t *testing.T) {
	ctx := context.Background()
	r, _, share, link := closedRig(t)
	r.letIn()
	requireEmail(t, r.st) // the link came to the address, so nothing more has to be confirmed
	rep := r.do("POST", "/auth/signup", signupForm("new", " New@Example.com "), link)
	o := outcomeOf(t, rep)
	u, err := r.st.GetUserByEmail(ctx, "new@example.com")
	if err != nil {
		t.Fatalf("%+v %v", o, err)
	}
	if o.Redirect != userPath(u.ID, "friends") || rep.cookie(sessionCookie) == nil || u.EmailVerifiedAt == nil || u.IsAdmin() {
		t.Fatalf("%+v %+v", o, u)
	}
	if ck := rep.cookie(shareCookie); ck == nil || ck.MaxAge >= 0 {
		t.Errorf("the link is still remembered: %v", ck)
	}
	if err := r.st.AcceptShare(ctx, u.ID, share, true); err != nil {
		t.Fatal(err)
	}
}

func TestAnInvitationThatIsGoneOpensNoAccount(t *testing.T) {
	r, alex, share, link := closedRig(t)
	r.letIn()
	if err := r.api.RevokeShare(alex.ctx, alex.ID, share); err != nil {
		t.Fatal(err)
	}
	if o := outcomeOf(t, r.do("POST", "/auth/signup", signupForm("new", "new@example.com"), link)); o.Status != http.StatusForbidden {
		t.Fatalf("%+v", o)
	}
}

func TestSigningInAfterOpeningALink(t *testing.T) {
	ctx := context.Background()
	r := newShareRig(t)
	alex, sam, lee := r.account("alex"), r.account("sam"), r.account("lee")
	requireEmail(t, r.st)
	r.create(alex, apiclient.ShareForm{Email: sam.Email, Metrics: []string{"bmi"}})
	link := r.open(r.token())
	login := func(p person) (reply, apiclient.SignInOutcome) {
		rep := r.do("POST", "/auth/password", map[string]string{"Email": p.Email, "Password": testPassword}, link)
		return rep, outcomeOf(t, rep)
	}
	// Another account gets nothing out of the link, and still has to confirm its own address.
	rep, o := login(lee)
	wantHeld(t, rep, o.Redirect)
	if confirmed(t, r.st, lee.ID) {
		t.Error("a link for somebody else confirmed an address")
	}
	// A mark that cannot be stored: the sign-in waits for the address like any other.
	if err := r.st.ExecForTests(ctx, "CREATE TRIGGER no_mark BEFORE UPDATE OF email_verified_at ON users BEGIN SELECT RAISE(ABORT, 'broken'); END"); err != nil {
		t.Fatal(err)
	}
	rep, o = login(sam)
	wantHeld(t, rep, o.Redirect)
	if err := r.st.ExecForTests(ctx, "DROP TRIGGER no_mark"); err != nil {
		t.Fatal(err)
	}
	if rep, o = login(sam); o.Redirect != userPath(sam.ID, "friends") || rep.cookie(sessionCookie) == nil || !confirmed(t, r.st, sam.ID) {
		t.Errorf("%+v", o)
	}
}

func TestAcceptingNeedsAConfirmedAddressWhileThatIsRequired(t *testing.T) {
	r := newShareRig(t)
	alex, sam := r.account("alex"), r.account("sam")
	id := r.create(alex, apiclient.ShareForm{Email: sam.Email, Metrics: []string{"bmi"}})
	if r.friends(sam).Unverified {
		t.Error("asked for a confirmation that is not required")
	}
	requireEmail(t, r.st)
	if !r.friends(sam).Unverified {
		t.Error("the page does not say that the address must be confirmed")
	}
	err := r.api.AnswerShare(sam.ctx, sam.ID, id, apiclient.ShareAccept)
	wantShare(t, "accept unconfirmed", err, http.StatusForbidden)
	if codeOf(err) != apiclient.CodeForbidden || len(r.friends(sam).Active) != 0 {
		t.Errorf("%v", err)
	}
	// The link proves the address.
	if _, err := r.api.ShareInvite(sam.ctx, r.token()); err != nil {
		t.Fatal(err)
	}
	if err := r.api.AnswerShare(sam.ctx, sam.ID, id, apiclient.ShareAccept); err != nil {
		t.Fatal(err)
	}
}

func TestAProviderAccountThroughAnInvitation(t *testing.T) {
	for name, c := range map[string]struct {
		claims string
		in     bool
	}{
		"the invited address": {`{"sub":"s-1","name":"New","email":"new@example.com","email_verified":true}`, true},
		"another address":     {`{"sub":"s-1","name":"New","email":"other@example.com","email_verified":true}`, false},
		"nobody vouches":      {`{"sub":"s-1","name":"New","email":"new@example.com","email_verified":false}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			g := newProviderRig(t)
			idp := newOAuthFake(t)
			g.addProvider(idp.provider())
			idp.set(func(f *oauthFake) { f.userinfoBody = c.claims })
			enableSelfService(t, g.srv, &fakeMailer{})
			alex, _ := g.signUp("alex")
			ctx := context.Background()
			if err := g.st.DeleteSetting(ctx, settingSignup); err != nil {
				t.Fatal(err)
			}
			if err := g.st.PutSetting(ctx, settingShareSignup, valueEnabled); err != nil {
				t.Fatal(err)
			}
			tok := strings.Repeat("ab", 32)
			if _, err := g.st.CreateShare(ctx, models.Share{OwnerID: alex, Email: "new@example.com", Metrics: []string{"bmi"}, ExpiresAt: time.Now().Add(shareLife)}, hashToken(tok)); err != nil {
				t.Fatal(err)
			}
			link := g.send("192.0.2.10", "GET", "/pages/share", map[string]string{apiclient.HeaderShareToken: tok}, nil).cookie(shareCookie)
			state, cookie, _ := g.beginProvider("idp", map[string]any{})
			rep := g.do("POST", "/auth/providers/idp/callback", map[string]string{"state": state, "code": "the-code"}, cookie, link)
			o := outcomeOf(t, rep)
			if in := rep.cookie(sessionCookie) != nil; in != c.in || c.in != strings.HasSuffix(o.Redirect, "/friends") {
				t.Fatalf("%+v", o)
			}
		})
	}
}

// settingFault cannot read one setting.
type settingFault struct {
	store.Store
	name string
}

func (f settingFault) GetSetting(ctx context.Context, name string) (string, error) {
	if name == f.name {
		return "", errors.New("the settings cannot be read")
	}
	return f.Store.GetSetting(ctx, name)
}

func TestAnUnreadableSettingOpensNoAccountAndAcceptsNothing(t *testing.T) {
	r, alex, _, link := closedRig(t)
	r.letIn()
	real := r.b.store
	r.b.store = settingFault{real, settingShareSignup}
	wantStatus(t, r.do("POST", "/auth/signup", signupForm("new", "new@example.com"), link), http.StatusInternalServerError, "sign-up")
	wantStatus(t, r.do("GET", "/pages/login", nil, link), http.StatusInternalServerError, "the sign-in page")
	wantStatus(t, r.do("GET", "/admin/page", nil, sessionOf(alex)), http.StatusInternalServerError, "the Admin page")
	r.b.store = settingFault{real, settingVerifyEmail}
	if _, err := r.api.Friends(alex.ctx, alex.ID); err == nil {
		t.Error("the Friends page did not notice")
	}
}

func TestAnUnconfirmedAddressSeesAndDeclinesNothing(t *testing.T) {
	r := newShareRig(t)
	alex, sam := r.account("alex"), r.account("sam")
	id := r.create(alex, apiclient.ShareForm{Email: sam.Email, Metrics: []string{"bmi"}})
	requireEmail(t, r.st)
	f := r.friends(sam)
	if !f.Unverified || len(f.Pending) != 0 {
		t.Errorf("%+v", f)
	}
	if a, err := r.api.Attention(sam.ctx, sam.ID); err != nil || a.Shares != 0 {
		t.Errorf("%+v %v", a, err)
	}
	wantShare(t, "decline unconfirmed", r.api.AnswerShare(sam.ctx, sam.ID, id, apiclient.ShareDecline), http.StatusForbidden)
}

func TestOneInvitationMakesOneAccount(t *testing.T) {
	r, _, _, link := closedRig(t)
	r.letIn()
	if o := outcomeOf(t, r.do("POST", "/auth/signup", signupForm("new", "new@example.com"), link)); o.Redirect == "" {
		t.Fatalf("%+v", o)
	}
	u, err := r.st.GetUserByEmail(context.Background(), "new@example.com")
	if err != nil {
		t.Fatal(err)
	}
	// The address is freed, and the same link does not give it an account again.
	if err := r.st.UpdateUserProfile(context.Background(), u.ID, u.Username, "", "", "else@example.com", nil); err != nil {
		t.Fatal(err)
	}
	if o := outcomeOf(t, r.do("POST", "/auth/signup", signupForm("again", "new@example.com"), link)); o.Status != http.StatusForbidden {
		t.Fatalf("%+v", o)
	}
}

func TestAResetOfAnUnconfirmedAddressRemovesTheOtherWaysIn(t *testing.T) {
	ctx := context.Background()
	r := newShareRig(t)
	r.account("root") // the administrator, who is exempt
	bob := r.account("bob")
	requireEmail(t, r.st)
	if err := r.st.PutIdentity(ctx, models.Identity{UserID: bob.ID, Provider: "idp", Subject: "intruder"}); err != nil {
		t.Fatal(err)
	}
	u, err := r.st.GetUser(ctx, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.srv.removeUnprovenSignIns(httptest.NewRequest("POST", "/", nil), u); err != nil {
		t.Fatal(err)
	}
	ids, err := r.st.ListUserIdentities(ctx, bob.ID)
	if err != nil || len(ids) != 1 || ids[0].Provider != models.ProviderLocal {
		t.Fatalf("%+v %v", ids, err)
	}
}
