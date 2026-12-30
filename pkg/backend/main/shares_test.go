package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// shareRig is a backend with a mailer, called through the client the web process uses.
type shareRig struct {
	*rig
	api  *apiclient.Client
	mail *fakeMailer
}

func newShareRig(t *testing.T) *shareRig {
	t.Helper()
	g := newRig(t)
	api, err := apiclient.New("http://backend.internal", &http.Client{Transport: apiclient.InProcess(g.h)}, rigSecret)
	if err != nil {
		t.Fatal(err)
	}
	r := &shareRig{rig: g, api: api, mail: &fakeMailer{}}
	enableSelfService(t, g.srv, r.mail)
	return r
}

func visitorCtx(cookies ...string) context.Context {
	return apiclient.WithRequest(context.Background(), apiclient.Request{Cookie: strings.Join(cookies, "; "), ClientIP: "203.0.113.8", Host: "dexa.example.com", Secure: true})
}

// sessionOf is the session cookie of a person made by account.
func sessionOf(p person) *http.Cookie {
	ck, _ := p.ctx.Value(sessionKey{}).(*http.Cookie)
	return ck
}

type sessionKey struct{}

var storeAll = store.AuditFilter{Limit: 1000}

// account signs a person up; their address is name@example.com.
func (r *shareRig) account(name string) person {
	r.t.Helper()
	id, ck := r.signUp(name)
	u, err := r.st.GetUser(context.Background(), id)
	if err != nil {
		r.t.Fatal(err)
	}
	return person{u, context.WithValue(visitorCtx(ck.Name+"="+ck.Value), sessionKey{}, ck)}
}

var shareLinkRe = regexp.MustCompile(`https://dexa\.example\.com/share\?t=([0-9a-f]{64})`)

// token is the token of the newest e-mail.
func (r *shareRig) token() string {
	r.t.Helper()
	sent := r.mail.all()
	if len(sent) == 0 {
		r.t.Fatal("no e-mail")
	}
	m := shareLinkRe.FindStringSubmatch(sent[len(sent)-1].body)
	if m == nil {
		r.t.Fatalf("no link in:\n%s", sent[len(sent)-1].body)
	}
	return m[1]
}

func (r *shareRig) create(p person, f apiclient.ShareForm) int64 {
	r.t.Helper()
	if err := r.api.CreateShare(p.ctx, p.ID, f); err != nil {
		r.t.Fatal(err)
	}
	return r.shares(p)[0].ID
}

func (r *shareRig) shares(p person) []apiclient.Share {
	r.t.Helper()
	page, err := r.api.Shares(p.ctx, p.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	return page.Shares
}

func (r *shareRig) friends(p person) apiclient.FriendsPage {
	r.t.Helper()
	page, err := r.api.Friends(p.ctx, p.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	return page
}

// shared makes a share from the owner that the friend has accepted.
func (r *shareRig) shared(owner, friend person, metrics ...string) int64 {
	r.t.Helper()
	id := r.create(owner, apiclient.ShareForm{Email: friend.Email, Metrics: metrics})
	if err := r.api.AnswerShare(friend.ctx, friend.ID, id, apiclient.ShareAccept); err != nil {
		r.t.Fatal(err)
	}
	return id
}

func wantShare(t *testing.T, what string, err error, status int) {
	t.Helper()
	if got := apiclient.StatusOf(err); got != status {
		t.Errorf("%s: %v (status %d), want %d", what, err, got, status)
	}
}

func codeOf(err error) string {
	var e *apiclient.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func (r *shareRig) auditCount(action string) int {
	r.t.Helper()
	evs := r.events(action)
	return len(evs)
}

func (r *shareRig) events(action string) []models.AuditEvent {
	r.t.Helper()
	all, err := r.st.ListAuditEvents(context.Background(), storeAll)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []models.AuditEvent
	for _, e := range all {
		if e.Action == action {
			out = append(out, e)
		}
	}
	return out
}

func TestAShareIsMadeSeenAcceptedAndEnded(t *testing.T) {
	r := newShareRig(t)
	alex, sam := r.account("alex"), r.account("sam")

	id := r.create(alex, apiclient.ShareForm{Email: " Sam@Example.com ", Metrics: []string{"bmi", "weight_kg"}})
	got := r.shares(alex)
	if len(got) != 1 || got[0].State != models.SharePending || got[0].Email != "sam@example.com" || got[0].Recipient != "" ||
		strings.Join(got[0].Metrics, ",") != "weight_kg,bmi" {
		t.Fatalf("shares: %+v", got)
	}
	if page, _ := r.api.Shares(alex.ctx, alex.ID); !page.CanShare {
		t.Error("cannot share")
	}
	f := r.friends(sam)
	if len(f.Pending) != 1 || len(f.Active) != 0 || f.Pending[0].Owner != "alex" || f.Unverified {
		t.Fatalf("friends: %+v", f)
	}
	if a, err := r.api.Attention(sam.ctx, sam.ID); err != nil || a.Shares != 1 {
		t.Fatalf("attention %+v %v", a, err)
	}
	_, err := r.api.Friend(sam.ctx, sam.ID, id, 0)
	wantShare(t, "read before accepting", err, http.StatusNotFound)
	wantShare(t, "leave before accepting", r.api.LeaveShare(sam.ctx, sam.ID, id), http.StatusNotFound)

	if err := r.api.AnswerShare(sam.ctx, sam.ID, id, apiclient.ShareAccept); err != nil {
		t.Fatal(err)
	}
	wantShare(t, "accept twice", r.api.AnswerShare(sam.ctx, sam.ID, id, apiclient.ShareAccept), http.StatusNotFound)
	if a, _ := r.api.Attention(sam.ctx, sam.ID); a.Shares != 0 {
		t.Error("an accepted share still waits")
	}
	for range 3 {
		if _, err := r.api.Friend(sam.ctx, sam.ID, id, 0); err != nil {
			t.Fatal(err)
		}
	}
	if n := r.auditCount(auditShareView); n != 1 {
		t.Errorf("%d views recorded in a day, want one", n)
	}
	for _, action := range []string{auditShareAccept, auditShareView} {
		e := r.events(action)[0]
		if e.TargetID == nil || *e.TargetID != alex.ID || e.ActorID == nil || *e.ActorID != sam.ID || e.IP != "" || e.Detail != shareDetail(id) {
			t.Errorf("%s: %+v", action, e)
		}
	}
	if e := r.events(auditShareCreate)[0]; e.Detail != shareDetail(id) || e.IP != "203.0.113.8" {
		t.Errorf("create: %+v", e)
	}
	for _, e := range r.events(auditShareMail) {
		if strings.Contains(e.Detail, "sam") {
			t.Errorf("the address is in the log: %q", e.Detail)
		}
	}
	got = r.shares(alex)
	if got[0].State != models.ShareActive || got[0].Recipient != "sam" || got[0].ViewedAt == nil {
		t.Fatalf("shares: %+v", got)
	}
	wantShare(t, "resend an accepted share", r.api.ResendShare(alex.ctx, alex.ID, id), http.StatusBadRequest)

	if err := r.api.LeaveShare(sam.ctx, sam.ID, id); err != nil {
		t.Fatal(err)
	}
	if r.auditCount(auditShareLeave) != 1 || len(r.shares(alex)) != 0 {
		t.Error("leaving was not recorded, or the share stayed")
	}
	_, err = r.api.Friend(sam.ctx, sam.ID, id, 0)
	wantShare(t, "read after leaving", err, http.StatusNotFound)
}

func TestARevokedEndedExpiredOrDeclinedShareShowsNothing(t *testing.T) {
	r := newShareRig(t)
	alex, sam, kim, pat := r.account("alex"), r.account("sam"), r.account("kim"), r.account("pat")
	ctx := context.Background()

	revoked := r.shared(alex, sam, "weight_kg", models.ShareECG)
	if err := r.api.RevokeShare(alex.ctx, alex.ID, revoked); err != nil {
		t.Fatal(err)
	}
	ended := r.shared(alex, kim, "weight_kg", models.ShareECG)
	past := time.Now().Add(-time.Minute)
	if err := r.st.UpdateShare(ctx, alex.ID, ended, []string{"weight_kg", models.ShareECG}, nil, &past); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		p  person
		id int64
	}{"revoked": {sam, revoked}, "ended": {kim, ended}} {
		_, err := r.api.Friend(c.p.ctx, c.p.ID, c.id, 0)
		wantShare(t, name+" data", err, http.StatusNotFound)
		_, err = r.api.FriendECG(c.p.ctx, c.p.ID, c.id, 1)
		wantShare(t, name+" recording", err, http.StatusNotFound)
		if f := r.friends(c.p); len(f.Active)+len(f.Pending) != 0 {
			t.Errorf("%s is listed: %+v", name, f)
		}
	}
	for _, sh := range r.shares(alex) {
		if sh.ID == ended && sh.State != apiclient.ShareEnded {
			t.Errorf("state %q, want ended", sh.State)
		}
	}

	// An expired one cannot be accepted or opened.
	expired, err := r.st.CreateShare(ctx, models.Share{OwnerID: alex.ID, Email: pat.Email, Metrics: []string{"bmi"}, ExpiresAt: time.Now().Add(-time.Second)}, hashToken("old"))
	if err != nil {
		t.Fatal(err)
	}
	wantShare(t, "accept expired", r.api.AnswerShare(pat.ctx, pat.ID, expired.ID, apiclient.ShareAccept), http.StatusNotFound)
	_, err = r.api.ShareInvite(visitorCtx(), "old")
	wantShare(t, "link of expired", err, http.StatusNotFound)
	if got := r.shares(alex); got[0].State != apiclient.ShareExpired {
		t.Errorf("state %q, want expired", got[0].State)
	}

	// Sending it again gives it new life, with a new link.
	if err := r.api.ResendShare(alex.ctx, alex.ID, expired.ID); err != nil {
		t.Fatal(err)
	}
	tok := r.token()
	if _, err := r.api.ShareInvite(visitorCtx(), tok); err != nil {
		t.Fatal(err)
	}
	if err := r.api.AnswerShare(pat.ctx, pat.ID, expired.ID, apiclient.ShareDecline); err != nil {
		t.Fatal(err)
	}
	_, err = r.api.ShareInvite(visitorCtx(), tok)
	wantShare(t, "token after the answer", err, http.StatusNotFound)
	wantShare(t, "decline by token after the answer", r.api.DeclineShareLink(visitorCtx(), tok), http.StatusNotFound)
	wantShare(t, "accept a declined share", r.api.AnswerShare(pat.ctx, pat.ID, expired.ID, apiclient.ShareAccept), http.StatusNotFound)
	_, err = r.api.Friend(pat.ctx, pat.ID, expired.ID, 0)
	wantShare(t, "read a declined share", err, http.StatusNotFound)
	wantShare(t, "revoke a declined share", r.api.RevokeShare(alex.ctx, alex.ID, expired.ID), http.StatusNotFound)
	wantShare(t, "change a declined share", r.api.UpdateShare(alex.ctx, alex.ID, expired.ID, apiclient.ShareForm{Metrics: []string{"bmi"}}), http.StatusNotFound)
	wantShare(t, "resend a declined share", r.api.ResendShare(alex.ctx, alex.ID, expired.ID), http.StatusNotFound)
	err = r.api.CreateShare(alex.ctx, alex.ID, apiclient.ShareForm{Email: pat.Email, Metrics: []string{"bmi"}})
	wantShare(t, "invite again after a no", err, http.StatusConflict)
}

func TestNobodyElseReachesAShare(t *testing.T) {
	r := newShareRig(t)
	alex, sam, mallory := r.account("alex"), r.account("sam"), r.account("mallory")
	pending := r.create(alex, apiclient.ShareForm{Email: "lee@example.com", Metrics: []string{models.ShareECG}})
	id := r.shared(alex, sam, models.ShareECG)
	form := apiclient.ShareForm{Metrics: []string{"bmi"}}

	// As alex, with mallory's session: the path of another user is not found.
	for name, call := range map[string]func(person, int64) error{
		"list":   func(p person, u int64) error { _, err := r.api.Shares(p.ctx, u); return err },
		"create": func(p person, u int64) error { return r.api.CreateShare(p.ctx, u, form) },
		"update": func(p person, u int64) error { return r.api.UpdateShare(p.ctx, u, id, form) },
		"resend": func(p person, u int64) error { return r.api.ResendShare(p.ctx, u, pending) },
		"revoke": func(p person, u int64) error { return r.api.RevokeShare(p.ctx, u, id) },
		"friends": func(p person, u int64) error {
			_, err := r.api.Friends(p.ctx, u)
			return err
		},
		"answer": func(p person, u int64) error { return r.api.AnswerShare(p.ctx, u, pending, apiclient.ShareAccept) },
		"leave":  func(p person, u int64) error { return r.api.LeaveShare(p.ctx, u, id) },
		"data":   func(p person, u int64) error { _, err := r.api.Friend(p.ctx, u, id, 0); return err },
		"recording": func(p person, u int64) error {
			_, err := r.api.FriendECG(p.ctx, u, id, 1)
			return err
		},
	} {
		victim := alex.ID
		if name == "friends" || name == "answer" || name == "leave" || name == "data" || name == "recording" {
			victim = sam.ID
		}
		wantShare(t, name+" as another user", call(mallory, victim), http.StatusNotFound)
		wantShare(t, name+" without a session", call(person{ctx: visitorCtx()}, victim), http.StatusUnauthorized)
	}

	// With the id of a share that is not theirs, in their own path.
	m := mallory.ID
	wantShare(t, "update", r.api.UpdateShare(mallory.ctx, m, id, form), http.StatusNotFound)
	wantShare(t, "resend", r.api.ResendShare(mallory.ctx, m, pending), http.StatusNotFound)
	wantShare(t, "revoke", r.api.RevokeShare(mallory.ctx, m, id), http.StatusNotFound)
	wantShare(t, "accept", r.api.AnswerShare(mallory.ctx, m, pending, apiclient.ShareAccept), http.StatusNotFound)
	wantShare(t, "decline", r.api.AnswerShare(mallory.ctx, m, pending, apiclient.ShareDecline), http.StatusNotFound)
	wantShare(t, "leave", r.api.LeaveShare(mallory.ctx, m, id), http.StatusNotFound)
	_, err := r.api.Friend(mallory.ctx, m, id, 0)
	wantShare(t, "data", err, http.StatusNotFound)
	_, err = r.api.FriendECG(mallory.ctx, m, id, 1)
	wantShare(t, "recording", err, http.StatusNotFound)
	// The owner is not the recipient.
	_, err = r.api.Friend(alex.ctx, alex.ID, id, 0)
	wantShare(t, "the owner reading as a friend", err, http.StatusNotFound)
	if f := r.friends(mallory); len(f.Active)+len(f.Pending) != 0 {
		t.Errorf("mallory sees %+v", f)
	}
	for _, sh := range r.shares(alex) {
		if sh.State != models.SharePending && sh.State != models.ShareActive {
			t.Errorf("changed: %+v", sh)
		}
	}
}

func TestAProfileHasNoShares(t *testing.T) {
	r := newShareRig(t)
	alex := r.account("alex")
	h, err := r.st.CreateHousehold(context.Background(), models.Household{Name: "Home", CreatedBy: alex.ID}, alex.ID)
	if err != nil {
		t.Fatal(err)
	}
	child, err := r.st.CreateProfile(context.Background(), alex.ID, store.Profile{HouseholdID: h.ID, Name: "kid", Timezone: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	// Even the household's owner does not act for the profile, and a profile has no session.
	_, err = r.api.Shares(alex.ctx, child.ID)
	wantShare(t, "shares of a profile", err, http.StatusNotFound)
	wantShare(t, "sharing for a profile", r.api.CreateShare(alex.ctx, child.ID, apiclient.ShareForm{Email: "x@example.com", Metrics: []string{"bmi"}}), http.StatusNotFound)
	_, err = r.api.Friends(alex.ctx, child.ID)
	wantShare(t, "friends of a profile", err, http.StatusNotFound)
}

func TestTheAnswerToANewShareDoesNotTellWhetherTheAddressHasAnAccount(t *testing.T) {
	r := newShareRig(t)
	alex := r.account("alex")
	r.account("sam")
	send := func(email string) (int, string) {
		rep := r.send("192.0.2.10", "POST", fmt.Sprintf("/users/%d/shares", alex.ID), nil,
			apiclient.ShareForm{Email: email, Metrics: []string{"bmi"}}, sessionOf(alex))
		return rep.Code, rep.body()
	}
	c1, b1 := send("sam@example.com")
	c2, b2 := send("nobody@example.com")
	if c1 != c2 || b1 != b2 || c1 >= 300 {
		t.Errorf("%d %q, %d %q", c1, b1, c2, b2)
	}
	// Also when the lookup for the text of the mail fails.
	faults := &adminFaults{calls: map[string]int{}, from: map[string]int{}}
	r.b.store = devFaults{r.st, faults}
	faults.set("GetUserByEmail", 1)
	c3, b3 := send("third@example.com")
	if c3 != c1 || b3 != b1 {
		t.Errorf("a failed lookup showed: %d %q", c3, b3)
	}
}

func TestTheMailNamesTheSenderAndNothingElse(t *testing.T) {
	r := newShareRig(t)
	alex := r.account("alex")
	r.account("sam")
	ctx := context.Background()
	if err := r.st.UpdateUserProfile(ctx, alex.ID, "alex", "Alex", "Lastname", "alex@example.com", nil); err != nil {
		t.Fatal(err)
	}
	r.create(alex, apiclient.ShareForm{Email: "sam@example.com", Metrics: []string{"weight_kg", models.ShareDexa}, Since: "2026-01-02"})
	m := r.mail.all()[0]
	if m.to != "sam@example.com" || !strings.Contains(m.body, "Alex wants to share") || strings.Contains(m.body, "Lastname") {
		t.Errorf("%+v", m)
	}
	for _, bad := range []string{"Weight", "weight", "DEXA", "2026-01-02"} {
		if strings.Contains(m.subject+m.body, bad) {
			t.Errorf("the mail holds %q:\n%s", bad, m.body)
		}
	}
	for _, want := range []string{"Sign in", "30 days", "decline"} {
		if !strings.Contains(m.body, want) {
			t.Errorf("the mail lacks %q", want)
		}
	}
	r.create(alex, apiclient.ShareForm{Email: "new@example.com", Metrics: []string{"bmi"}})
	if m := r.mail.all()[1]; !strings.Contains(m.body, "make a DexaFix account with this e-mail address") {
		t.Errorf("open sign-up:\n%s", m.body)
	}
	if err := r.st.PutSetting(ctx, settingSignup, ""); err != nil {
		t.Fatal(err)
	}
	r.create(alex, apiclient.ShareForm{Email: "other@example.com", Metrics: []string{"bmi"}})
	if m := r.mail.all()[2]; !strings.Contains(m.body, "ask the administrator of this server for an account with this address") {
		t.Errorf("closed sign-up:\n%s", m.body)
	}
}

func TestASenderNameThatLooksLikeALinkIsNotMailed(t *testing.T) {
	for _, c := range []struct{ first, user, want string }{
		{"Sam", "sam1", "Sam"},
		{"", "sam1", "sam1"},
		{"see http://evil", "sam", "sam"},
		{"www.evil", "sam", "sam"},
		{"evil.com", "sam", "sam"},
		{"evil。com", "sam", "sam"},
		{"e\u200bvil.com", "sam", "sam"},
		{"abc1.com", "sam", "sam"},
		{"\u202eSam\u2028", "sam", "Sam"},
		{"evil.com", "evil.org", "A DexaFix user"},
		{strings.Repeat("a", 200), "sam", strings.Repeat("a", maxShareNameRunes)},
	} {
		if got := shareSenderName(models.User{FirstName: c.first, Username: c.user}); got != c.want {
			t.Errorf("%q/%q: %q, want %q", c.first, c.user, got, c.want)
		}
	}
}

func TestNewSharesAreRefusedWithoutMail(t *testing.T) {
	r := newShareRig(t)
	alex := r.account("alex")
	ok := r.create(alex, apiclient.ShareForm{Email: "sam@example.com", Metrics: []string{"bmi"}})
	old := r.token()
	form := apiclient.ShareForm{Email: "kim@example.com", Metrics: []string{"bmi"}}
	check := func(name, msg string) {
		t.Helper()
		err := r.api.CreateShare(alex.ctx, alex.ID, form)
		if codeOf(err) != apiclient.CodeUnavailable || apiclient.StatusOf(err) != http.StatusConflict || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: create: %v", name, err)
		}
		err = r.api.ResendShare(alex.ctx, alex.ID, ok)
		if codeOf(err) != apiclient.CodeUnavailable || apiclient.StatusOf(err) != http.StatusConflict || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: resend: %v", name, err)
		}
		if got := r.shares(alex); len(got) != 1 {
			t.Errorf("%s: left %+v", name, got)
		}
		if _, err := r.api.ShareInvite(visitorCtx(), old); err != nil {
			t.Errorf("%s: the old link stopped working: %v", name, err)
		}
		if n := r.auditCount(auditShareMail); n != 1 {
			t.Errorf("%s: %d reservations, want the one of the sent mail", name, n)
		}
	}
	cfg := *r.srv.cfg()
	for name, c := range map[string]struct {
		change func(*liveSettings)
		msg    string
	}{
		"no mailer":   {func(l *liveSettings) { l.mailer = nil }, shareNoMailMsg},
		"no base URL": {func(l *liveSettings) { l.baseURL = nil }, shareNoMailMsg},
		"no worker":   {func(l *liveSettings) { l.mailer = shareFailingMailer{errNoWorker} }, shareNoWorkerMsg},
		"broken mail": {func(l *liveSettings) { l.mailer = shareFailingMailer{errors.New("boom")} }, shareMailFailedMsg},
	} {
		l := cfg
		c.change(&l)
		r.srv.swapSettings(&l)
		check(name, c.msg)
		if name == "no mailer" {
			if page, _ := r.api.Shares(alex.ctx, alex.ID); page.CanShare {
				t.Error("can share without a mailer")
			}
		}
	}
}

type shareFailingMailer struct{ err error }

func (f shareFailingMailer) Send(context.Context, string, string, string) error { return f.err }

func TestShareLimits(t *testing.T) {
	r := newShareRig(t)
	alex, kim, lee, pat := r.account("alex"), r.account("kim"), r.account("lee"), r.account("pat")
	create := func(p person, email string) error {
		return r.api.CreateShare(p.ctx, p.ID, apiclient.ShareForm{Email: email, Metrics: []string{"bmi"}})
	}
	// Three mails a day to one address over all owners, two of one owner, counting resends.
	if err := create(alex, "v@example.com"); err != nil {
		t.Fatal(err)
	}
	id := r.shares(alex)[0].ID
	if err := r.api.ResendShare(alex.ctx, alex.ID, id); err != nil {
		t.Fatal(err)
	}
	// A third mail of the same owner to the same address is refused, although the address has room.
	if err := r.api.ResendShare(alex.ctx, alex.ID, id); codeOf(err) != apiclient.CodeThrottled {
		t.Errorf("third mail of one owner: %v", err)
	}
	if err := create(kim, "v@example.com"); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{create(lee, "V@example.com"), r.api.ResendShare(alex.ctx, alex.ID, id)} {
		if codeOf(err) != apiclient.CodeThrottled || !strings.Contains(err.Error(), shareLimitMsg) {
			t.Errorf("fourth mail: %v", err)
		}
	}
	if len(r.shares(lee)) != 0 {
		t.Error("a throttled share was kept")
	}
	// Ten a day for one owner.
	for i := range maxShareMails {
		if err := create(pat, fmt.Sprintf("p%d@example.com", i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := create(pat, "p99@example.com"); codeOf(err) != apiclient.CodeThrottled || !strings.Contains(err.Error(), shareLimitMsg) {
		t.Errorf("eleventh: %v", err)
	}
	// A refused share gives its place back.
	if err := create(lee, "w@example.com"); err != nil {
		t.Fatal(err)
	}
	before := r.auditCount(auditShareMail)
	wantShare(t, "again", create(lee, "w@example.com"), http.StatusConflict)
	if r.auditCount(auditShareMail) != before {
		t.Error("the reservation was kept")
	}
}

func TestTheOwnerCannotHaveTooManyPendingShares(t *testing.T) {
	r := newShareRig(t)
	alex := r.account("alex")
	ctx := context.Background()
	mk := func(i int, expires time.Time) models.Share {
		sh, err := r.st.CreateShare(ctx, models.Share{OwnerID: alex.ID, Email: fmt.Sprintf("p%d@example.com", i), Metrics: []string{"bmi"}, ExpiresAt: expires}, hashToken(fmt.Sprint(i)))
		if err != nil {
			t.Fatal(err)
		}
		return sh
	}
	old := mk(100, time.Now().Add(-time.Hour))
	for i := range 20 {
		mk(i, time.Now().Add(time.Hour))
	}
	err := r.api.CreateShare(alex.ctx, alex.ID, apiclient.ShareForm{Email: "x@example.com", Metrics: []string{"bmi"}})
	if codeOf(err) != apiclient.CodeInvalid || !strings.Contains(err.Error(), shareTooManyMsg) {
		t.Errorf("create: %v", err)
	}
	err = r.api.ResendShare(alex.ctx, alex.ID, old.ID)
	if codeOf(err) != apiclient.CodeInvalid || !strings.Contains(err.Error(), shareTooManyMsg) {
		t.Errorf("revive: %v", err)
	}
	if r.auditCount(auditShareMail) != 0 || len(r.mail.all()) != 0 {
		t.Error("something was sent or counted")
	}
}

func TestShareFormsAreChecked(t *testing.T) {
	r := newShareRig(t)
	alex := r.account("alex")
	today := time.Now().UTC()
	ok := apiclient.ShareForm{Email: "sam@example.com", Metrics: []string{"bmi"}}
	for name, change := range map[string]func(*apiclient.ShareForm){
		"no address":    func(f *apiclient.ShareForm) { f.Email = "nope" },
		"own address":   func(f *apiclient.ShareForm) { f.Email = "ALEX@example.com" },
		"no metric":     func(f *apiclient.ShareForm) { f.Metrics = nil },
		"unknown":       func(f *apiclient.ShareForm) { f.Metrics = []string{"bmi", "notes"} },
		"bad since":     func(f *apiclient.ShareForm) { f.Since = "x" },
		"ancient since": func(f *apiclient.ShareForm) { f.Since = "0001-01-01" },
		"future since":  func(f *apiclient.ShareForm) { f.Since = today.AddDate(0, 0, 2).Format(dateLayout) },
		"bad end":       func(f *apiclient.ShareForm) { f.EndsOn = "x" },
		"endless end":   func(f *apiclient.ShareForm) { f.EndsOn = "9999-12-31" },
		"past end":      func(f *apiclient.ShareForm) { f.EndsOn = today.AddDate(0, 0, -2).Format(dateLayout) },
	} {
		f := ok
		change(&f)
		wantShare(t, name, r.api.CreateShare(alex.ctx, alex.ID, f), http.StatusBadRequest)
	}
	rep := r.send("192.0.2.10", "POST", fmt.Sprintf("/users/%d/shares", alex.ID), nil, "{", sessionOf(alex))
	if rep.Code != http.StatusBadRequest || len(r.shares(alex)) != 0 {
		t.Errorf("garbage: %d", rep.Code)
	}
	id := r.create(alex, ok)
	wantShare(t, "bad update", r.api.UpdateShare(alex.ctx, alex.ID, id, apiclient.ShareForm{}), http.StatusBadRequest)
	for _, path := range []string{"shares/" + fmt.Sprint(id), "friends/1/answer"} {
		rep := r.send("192.0.2.10", "POST", fmt.Sprintf("/users/%d/%s", alex.ID, path), nil, "{", sessionOf(alex))
		if rep.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", path, rep.Code)
		}
	}
	wantShare(t, "another answer", r.api.AnswerShare(alex.ctx, alex.ID, id, "maybe"), http.StatusBadRequest)
	for _, path := range []string{"shares/x", "shares/x/resend", "friends/x", "friends/x/ecg/1"} {
		method := "GET"
		if strings.HasPrefix(path, "shares") {
			method = "POST"
		}
		rep := r.send("192.0.2.10", method, fmt.Sprintf("/users/%d/%s", alex.ID, path), nil, "{}", sessionOf(alex))
		if rep.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, rep.Code)
		}
	}
	for _, c := range []struct{ method, path, body string }{{"DELETE", "shares/x", ""}, {"DELETE", "friends/x", ""}, {"POST", "friends/x/answer", `{"answer":"accept"}`}} {
		if rep := r.send("192.0.2.10", c.method, fmt.Sprintf("/users/%d/%s", alex.ID, c.path), nil, c.body, sessionOf(alex)); rep.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d", c.method, c.path, rep.Code)
		}
	}
	for _, q := range []string{"-1", "x", "999999"} {
		rep := r.send("192.0.2.10", "GET", fmt.Sprintf("/users/%d/friends/1?days=%s", alex.ID, q), nil, nil, sessionOf(alex))
		if rep.Code != http.StatusBadRequest {
			t.Errorf("days=%s: %d", q, rep.Code)
		}
	}
}

func TestSharingMoreNeedsASecondFactorCodeAndSharingLessDoesNot(t *testing.T) {
	r := newShareRig(t)
	alex := r.account("alex")
	since := time.Now().UTC().AddDate(0, 0, -10).Format(dateLayout)
	ends := time.Now().UTC().AddDate(0, 0, 10).Format(dateLayout)
	base := apiclient.ShareForm{Email: "sam@example.com", Metrics: []string{"bmi", "weight_kg"}, Since: since, EndsOn: ends}
	id := r.create(alex, base)
	ctx := context.Background()
	if err := r.st.PutPendingTOTP(ctx, alex.ID, "JBSWY3DPEHPK3PXP"); err != nil {
		t.Fatal(err)
	}
	if err := r.st.ConfirmTOTP(ctx, alex.ID, 1); err != nil {
		t.Fatal(err)
	}
	needsCode := func(name string, err error) {
		t.Helper()
		if codeOf(err) != apiclient.CodeStepUp {
			t.Errorf("%s: %v", name, err)
		}
	}
	nf := base
	nf.Email = "kim@example.com"
	needsCode("create", r.api.CreateShare(alex.ctx, alex.ID, nf))
	change := func(f func(*apiclient.ShareForm)) error {
		c := base
		f(&c)
		return r.api.UpdateShare(alex.ctx, alex.ID, id, c)
	}
	needsCode("a metric more", change(func(f *apiclient.ShareForm) { f.Metrics = []string{"bmi", "weight_kg", "fmi"} }))
	needsCode("earlier history", change(func(f *apiclient.ShareForm) { f.Since = time.Now().UTC().AddDate(0, 0, -20).Format(dateLayout) }))
	needsCode("all history", change(func(f *apiclient.ShareForm) { f.Since = "" }))
	needsCode("later end", change(func(f *apiclient.ShareForm) { f.EndsOn = time.Now().UTC().AddDate(0, 0, 20).Format(dateLayout) }))
	needsCode("no end", change(func(f *apiclient.ShareForm) { f.EndsOn = "" }))
	for name, f := range map[string]func(*apiclient.ShareForm){
		"the same":      func(*apiclient.ShareForm) {},
		"a metric less": func(f *apiclient.ShareForm) { f.Metrics = []string{"bmi"} },
		"less history":  func(f *apiclient.ShareForm) { f.Since = time.Now().UTC().AddDate(0, 0, -5).Format(dateLayout) },
		"sooner end":    func(f *apiclient.ShareForm) { f.EndsOn = time.Now().UTC().AddDate(0, 0, 5).Format(dateLayout) },
	} {
		if err := change(f); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if err := r.st.UpdateShare(ctx, alex.ID, id, []string{"bmi", "weight_kg"}, parseDay(t, since), endOf(t, ends)); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.shares(alex)) != 1 {
		t.Error("a share was made without the code")
	}
	// With a recent code it goes through.
	ck := sessionOf(alex)
	sealed, _, err := r.b.sealValue(sealAdminStep, adminStepUp{UID: alex.ID, S: adminSessionBinding(ck.Value)}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	with := person{alex.User, visitorCtx(ck.Name+"="+ck.Value, adminCookie+"="+sealed)}
	if err := r.api.UpdateShare(with.ctx, alex.ID, id, apiclient.ShareForm{Metrics: []string{"bmi", "weight_kg", "fmi"}}); err != nil {
		t.Error(err)
	}
	if got := r.shares(alex)[0]; got.Since != nil || got.EndsAt != nil || len(got.Metrics) != 3 {
		t.Errorf("%+v", got)
	}
}

func parseDay(t *testing.T, s string) *time.Time {
	t.Helper()
	d, err := time.Parse(dateLayout, s)
	if err != nil {
		t.Fatal(err)
	}
	return &d
}

func endOf(t *testing.T, s string) *time.Time {
	t.Helper()
	d := parseDay(t, s).AddDate(0, 0, 1)
	return &d
}

func TestTheLinkOfAShare(t *testing.T) {
	r := newShareRig(t)
	alex := r.account("alex")
	r.create(alex, apiclient.ShareForm{Email: "new@example.com", Metrics: []string{"bmi"}})
	tok := r.token()

	// Nobody signed in: an account can be made, and the link is remembered.
	rep := r.send("192.0.2.10", "GET", "/pages/share", map[string]string{apiclient.HeaderShareToken: tok}, nil)
	var inv apiclient.ShareInvite
	rep.decode(t, &inv)
	if rep.Code != 200 || inv.Owner != "alex" || inv.Email != "new@example.com" || inv.SignedIn || inv.Match || !inv.CanSignUp {
		t.Fatalf("%d %+v", rep.Code, inv)
	}
	ck := rep.cookie(shareCookie)
	if ck == nil || !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode || ck.MaxAge != 3600 || strings.Contains(ck.Value, tok) {
		t.Fatalf("cookie %+v", ck)
	}
	req := func(c *http.Cookie) *http.Request {
		q, _ := http.NewRequest("GET", "/", nil)
		if c != nil {
			q.AddCookie(c)
		}
		return q
	}
	if sh, ok := r.b.rememberedShare(req(ck)); !ok || sh.Email != "new@example.com" {
		t.Fatalf("remembered %+v %v", sh, ok)
	}
	for name, c := range map[string]*http.Cookie{"none": nil, "forged": {Name: shareCookie, Value: "a.b"}} {
		if _, ok := r.b.rememberedShare(req(c)); ok {
			t.Error(name)
		}
	}

	// A forwarded link: another account sees who it was for, and gets nothing.
	mallory := r.account("mallory")
	got, err := r.api.ShareInvite(mallory.ctx, tok)
	if err != nil || !got.SignedIn || got.Match || got.UserID != mallory.ID {
		t.Fatalf("%+v %v", got, err)
	}
	if u, _ := r.st.GetUser(context.Background(), mallory.ID); u.EmailVerifiedAt != nil {
		t.Error("a forwarded link confirmed an address")
	}
	if f := r.friends(mallory); len(f.Pending) != 0 {
		t.Error("a forwarded link gave a share")
	}

	// The account with the address: confirmed, and no sign-up offered.
	lee := r.account("new")
	got, err = r.api.ShareInvite(lee.ctx, tok)
	if err != nil || !got.Match || got.CanSignUp {
		t.Fatalf("%+v %v", got, err)
	}
	if u, _ := r.st.GetUser(context.Background(), lee.ID); u.EmailVerifiedAt == nil {
		t.Error("the address was not confirmed")
	}
	// With sign-up closed nobody is offered an account.
	if err := r.st.PutSetting(context.Background(), settingSignup, ""); err != nil {
		t.Fatal(err)
	}
	r.create(alex, apiclient.ShareForm{Email: "far@example.com", Metrics: []string{"bmi"}})
	if got, err := r.api.ShareInvite(visitorCtx(), r.token()); err != nil || got.CanSignUp {
		t.Errorf("%+v %v", got, err)
	}

	// Declining through the link needs no account.
	if err := r.api.DeclineShareLink(visitorCtx(), tok); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.b.rememberedShare(req(ck)); ok {
		t.Error("a declined share is still remembered")
	}
	e := r.events(auditShareDecline)[0]
	if e.ActorID != nil || e.TargetID == nil || *e.TargetID != alex.ID || e.IP != "" {
		t.Errorf("%+v", e)
	}
	w := r.send("192.0.2.10", "GET", "/pages/share", nil, nil)
	if w.Code != 404 {
		t.Errorf("no token: %d", w.Code)
	}
	clearRememberedShare(w.ResponseRecorder, req(nil))
}

func TestWrongShareTokensCountAgainstTheAddress(t *testing.T) {
	r := newShareRig(t)
	alex := r.account("alex")
	r.create(alex, apiclient.ShareForm{Email: "new@example.com", Metrics: []string{"bmi"}})
	tok := r.token()
	get := func(addr, token string) int {
		return r.send(addr, "GET", "/pages/share", map[string]string{apiclient.HeaderShareToken: token}, nil).Code
	}
	for range maxIPFail {
		if c := get("198.51.100.1", "wrong"); c != 404 {
			t.Fatal(c)
		}
	}
	if c := get("198.51.100.1", tok); c != 429 {
		t.Errorf("blocked address: %d", c)
	}
	if c := r.send("198.51.100.1", "POST", "/share/decline", map[string]string{apiclient.HeaderShareToken: tok}, nil).Code; c != 429 {
		t.Errorf("decline from a blocked address: %d", c)
	}
	if c := get("198.51.100.2", tok); c != 200 {
		t.Errorf("another address: %d", c)
	}
	if c := get("198.51.100.3", strings.Repeat("a", 200)); c != 404 {
		t.Errorf("long token: %d", c)
	}
}

func TestSharesAreInTheExportAndPurged(t *testing.T) {
	r := newShareRig(t)
	alex, sam := r.account("alex"), r.account("sam")
	r.shared(alex, sam, "bmi")
	r.shared(sam, alex, "weight_kg")
	e, err := r.b.buildDataExport(context.Background(), alex.User)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(e)
	for _, want := range []string{`"shares_given":[{`, `"email":"sam@example.com"`, `"shares_received":[{`, `"owner":"sam"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the export lacks %s:\n%s", want, raw)
		}
	}
	past := time.Now().Add(-sharePurgeAge - time.Hour)
	if err := r.st.UpdateShare(context.Background(), alex.ID, r.shares(alex)[0].ID, []string{"bmi"}, nil, &past); err != nil {
		t.Fatal(err)
	}
	r.b.purgeShares(context.Background())
	if len(r.shares(alex)) != 0 || len(r.shares(sam)) != 1 {
		t.Error("the ended share was not purged, or the running one was")
	}
}

// ---- over a real TCP split ----

func TestSplitShares(t *testing.T) {
	bs, srv, ck := newInternalServer(t)
	fm := &fakeMailer{}
	enableSelfService(t, srv, fm)
	c := splitClient(t, bs)
	root, err := srv.store.GetUserByEmail(context.Background(), "root@example.com")
	if err != nil {
		t.Fatal(err)
	}
	ctx := visitorCtx(ck.Name + "=" + ck.Value)
	if err := c.CreateShare(ctx, root.ID, apiclient.ShareForm{Email: "new@example.com", Metrics: []string{"bmi"}}); err != nil {
		t.Fatal(err)
	}
	if e := fm.all(); len(e) != 1 || !strings.Contains(e[0].body, "https://dexa.example.com/share?t=") {
		t.Fatalf("%+v", e)
	}
	wantShare(t, "another user's", c.CreateShare(ctx, root.ID+1, apiclient.ShareForm{}), http.StatusNotFound)
	_, err = c.Shares(context.Background(), root.ID)
	wantShare(t, "no session", err, http.StatusUnauthorized)

	// The token travels in a header and the cookie that remembers it comes back.
	u, _ := url.Parse(shareLinkRe.FindString(fm.all()[0].body))
	var cookies http.Header = http.Header{}
	anon := apiclient.WithRequest(context.Background(), apiclient.Request{ClientIP: "203.0.113.9", Secure: true, Relay: &headerWriter{cookies}})
	inv, err := c.ShareInvite(anon, u.Query().Get("t"))
	if err != nil || inv.Owner != "root" || !inv.CanSignUp {
		t.Fatalf("%+v %v", inv, err)
	}
	if got := cookies.Get("Set-Cookie"); !strings.Contains(got, shareCookie+"=") || !strings.Contains(got, "Secure") {
		t.Errorf("cookie %q", got)
	}
	if err := c.DeclineShareLink(anon, u.Query().Get("t")); err != nil {
		t.Fatal(err)
	}
}

type headerWriter struct{ h http.Header }

func (w *headerWriter) Header() http.Header         { return w.h }
func (w *headerWriter) Write(b []byte) (int, error) { return len(b), nil }
func (w *headerWriter) WriteHeader(int)             {}
