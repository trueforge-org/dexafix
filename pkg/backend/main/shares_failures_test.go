package mainbackend

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	bodybackend "github.com/trueforge-org/dexafix/pkg/backend/body"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/shared/inproc"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// shareFaults is a store whose calls for shares fail on demand.
type shareFaults struct {
	store.Store
	f *adminFaults
}

func (s shareFaults) ListShares(ctx context.Context, id int64) ([]models.Share, error) {
	if err := s.f.hit("ListShares"); err != nil {
		return nil, err
	}
	return s.Store.ListShares(ctx, id)
}

func (s shareFaults) ListReceivedShares(ctx context.Context, id int64) ([]models.Share, error) {
	if err := s.f.hit("ListReceivedShares"); err != nil {
		return nil, err
	}
	return s.Store.ListReceivedShares(ctx, id)
}

func (s shareFaults) GetReceivedShare(ctx context.Context, u, id int64) (models.Share, error) {
	if err := s.f.hit("GetReceivedShare"); err != nil {
		return models.Share{}, err
	}
	return s.Store.GetReceivedShare(ctx, u, id)
}

func (s shareFaults) ShareByToken(ctx context.Context, h string) (models.Share, error) {
	if err := s.f.hit("ShareByToken"); err != nil {
		return models.Share{}, err
	}
	return s.Store.ShareByToken(ctx, h)
}

func (s shareFaults) UpdateShare(ctx context.Context, o, id int64, m []string, since, ends *time.Time) error {
	if err := s.f.hit("UpdateShare"); err != nil {
		return err
	}
	return s.Store.UpdateShare(ctx, o, id, m, since, ends)
}

func (s shareFaults) RenewShare(ctx context.Context, o, id int64, h string, at time.Time) error {
	if err := s.f.hit("RenewShare"); err != nil {
		return err
	}
	return s.Store.RenewShare(ctx, o, id, h, at)
}

func (s shareFaults) CreateShare(ctx context.Context, sh models.Share, h string) (models.Share, error) {
	if err := s.f.hit("CreateShare"); err != nil {
		return sh, err
	}
	return s.Store.CreateShare(ctx, sh, h)
}

func (s shareFaults) DeleteShare(ctx context.Context, o, id int64) error {
	if err := s.f.hit("DeleteShare"); err != nil {
		return err
	}
	return s.Store.DeleteShare(ctx, o, id)
}

func (s shareFaults) AcceptShare(ctx context.Context, u, id int64, v bool) error {
	if err := s.f.hit("AcceptShare"); err != nil {
		return err
	}
	return s.Store.AcceptShare(ctx, u, id, v)
}

func (s shareFaults) DeclineShareByToken(ctx context.Context, h string) error {
	if err := s.f.hit("DeclineShareByToken"); err != nil {
		return err
	}
	return s.Store.DeclineShareByToken(ctx, h)
}

func (s shareFaults) LeaveShare(ctx context.Context, u, id int64) error {
	if err := s.f.hit("LeaveShare"); err != nil {
		return err
	}
	return s.Store.LeaveShare(ctx, u, id)
}

func (s shareFaults) MarkShareViewed(ctx context.Context, id int64) error {
	if err := s.f.hit("MarkShareViewed"); err != nil {
		return err
	}
	return s.Store.MarkShareViewed(ctx, id)
}

func (s shareFaults) PurgeShares(ctx context.Context, before time.Time) (int64, error) {
	if err := s.f.hit("PurgeShares"); err != nil {
		return 0, err
	}
	return s.Store.PurgeShares(ctx, before)
}

func (s shareFaults) GetUser(ctx context.Context, id int64) (models.User, error) {
	if err := s.f.hit("GetUser"); err != nil {
		return models.User{}, err
	}
	if err := s.f.hit("GetUser-gone"); err != nil {
		return models.User{}, store.ErrNotFound
	}
	return s.Store.GetUser(ctx, id)
}

func (s shareFaults) GetUserByEmail(ctx context.Context, e string) (models.User, error) {
	if err := s.f.hit("GetUserByEmail"); err != nil {
		return models.User{}, err
	}
	return s.Store.GetUserByEmail(ctx, e)
}

func (s shareFaults) GetSetting(ctx context.Context, k string) (string, error) {
	if err := s.f.hit("GetSetting"); err != nil {
		return "", err
	}
	return s.Store.GetSetting(ctx, k)
}

func (s shareFaults) SetEmailVerified(ctx context.Context, id int64, e string) error {
	if err := s.f.hit("SetEmailVerified"); err != nil {
		return err
	}
	return s.Store.SetEmailVerified(ctx, id, e)
}

func (s shareFaults) AddAuditEvent(ctx context.Context, e *models.AuditEvent) error {
	if err := s.f.hit("AddAuditEvent"); err != nil {
		return err
	}
	return s.Store.AddAuditEvent(ctx, e)
}

func (s shareFaults) AddAuditEventCapped(ctx context.Context, e *models.AuditEvent, cp store.AuditCap) (bool, error) {
	if err := s.f.hit("AddAuditEventCapped"); err != nil {
		return false, err
	}
	return s.Store.AddAuditEventCapped(ctx, e, cp)
}

func TestSharesFailCleanly(t *testing.T) {
	r := newShareRig(t)
	alex, sam := r.account("alex"), r.account("sam")
	active := r.shared(alex, sam, "bmi")
	pending := r.create(sam, apiclient.ShareForm{Email: alex.Email, Metrics: []string{"bmi"}})
	open := r.create(alex, apiclient.ShareForm{Email: "new@example.com", Metrics: []string{"bmi"}})
	tok := r.token()
	faults := &adminFaults{calls: map[string]int{}, from: map[string]int{}}
	r.b.store = shareFaults{r.st, faults}

	broken := func(method string, k int, name string, call func() error) {
		t.Helper()
		faults.set(method, k)
		defer faults.set("", 0)
		if err := call(); apiclient.StatusOf(err) < 500 && err == nil {
			t.Errorf("%s with %s failing: %v", name, method, err)
		}
	}
	survives := func(method, name string, call func() error) {
		t.Helper()
		faults.set(method, 1)
		defer faults.set("", 0)
		if err := call(); err != nil {
			t.Errorf("%s with %s failing: %v", name, method, err)
		}
	}
	list := func() error { _, err := r.api.Shares(alex.ctx, alex.ID); return err }
	broken("ListShares", 1, "list", list)
	broken("GetUser", 1, "list", list)
	friends := func() error { _, err := r.api.Friends(alex.ctx, alex.ID); return err }
	broken("ListReceivedShares", 1, "friends", friends)
	samFriends := func() error { _, err := r.api.Friends(sam.ctx, sam.ID); return err }
	broken("GetUser", 1, "friends", samFriends)
	survives("GetUser-gone", "friends without the owner", samFriends)
	broken("ListReceivedShares", 1, "attention", func() error { _, err := r.api.Attention(alex.ctx, alex.ID); return err })
	form := apiclient.ShareForm{Email: "x@example.com", Metrics: []string{"bmi"}}
	create := func() error { return r.api.CreateShare(alex.ctx, alex.ID, form) }
	broken("AddAuditEventCapped", 1, "create", create)
	broken("CreateShare", 1, "create", create)
	broken("UpdateShare", 1, "update", func() error {
		return r.api.UpdateShare(alex.ctx, alex.ID, open, apiclient.ShareForm{Metrics: []string{"bmi"}})
	})
	resend := func() error { return r.api.ResendShare(alex.ctx, alex.ID, open) }
	broken("RenewShare", 1, "resend", resend)
	broken("AddAuditEventCapped", 1, "resend", resend)
	lapsed, err := r.st.CreateShare(context.Background(), models.Share{OwnerID: alex.ID, Email: "late@example.com", Metrics: []string{"bmi"}, ExpiresAt: time.Now().Add(-time.Hour)}, hashToken("late"))
	if err != nil {
		t.Fatal(err)
	}
	broken("ListShares", 1, "resend an expired one", func() error { return r.api.ResendShare(alex.ctx, alex.ID, lapsed.ID) })
	if f := r.friends(sam); len(f.Active) != 1 {
		t.Errorf("%+v", f)
	}
	survives("DeleteAuditEvent", "unrelated", list)
	answer := func() error { return r.api.AnswerShare(alex.ctx, alex.ID, pending, apiclient.ShareAccept) }
	broken("ListReceivedShares", 1, "answer", answer)
	broken("AcceptShare", 1, "answer", answer)
	broken("ListReceivedShares", 1, "leave", func() error { return r.api.LeaveShare(sam.ctx, sam.ID, active) })
	broken("LeaveShare", 1, "leave", func() error { return r.api.LeaveShare(sam.ctx, sam.ID, active) })
	read := func() error { _, err := r.api.Friend(sam.ctx, sam.ID, active, 0); return err }
	broken("GetReceivedShare", 1, "read", read)
	broken("GetUser", 1, "read", read)
	broken("GetUser-gone", 1, "read", read)
	survives("MarkShareViewed", "read", read)
	survives("AddAuditEventCapped", "read", read)
	link := func(c context.Context) func() error {
		return func() error { _, err := r.api.ShareInvite(c, tok); return err }
	}
	broken("ShareByToken", 1, "link", link(visitorCtx()))
	broken("GetUser", 1, "link", link(visitorCtx()))
	broken("GetUserByEmail", 1, "link", link(visitorCtx()))
	broken("GetSetting", 1, "link", link(visitorCtx()))
	broken("DeclineShareByToken", 1, "decline", func() error { return r.api.DeclineShareLink(visitorCtx(), tok) })

	// What is only logged.
	cookie := r.send("192.0.2.10", "GET", "/pages/share", map[string]string{apiclient.HeaderShareToken: tok}, nil).cookie(shareCookie)
	req, _ := http.NewRequest("GET", "/", nil)
	req.AddCookie(cookie)
	faults.set("ShareByToken", 1)
	if _, ok := r.b.rememberedShare(req); ok {
		t.Error("a share was remembered without the store")
	}
	faults.set("PurgeShares", 1)
	r.b.purgeShares(context.Background())
	faults.set("", 0)

	lee := r.account("new")
	survives("SetEmailVerified", "link", func() error { _, err := r.api.ShareInvite(lee.ctx, tok); return err })
	// The mail goes out when the text cannot be chosen by the sign-up setting.
	survives("GetSetting", "create", create)
	// A share whose mail failed and that cannot be removed again is reported all the same.
	l := *r.srv.cfg()
	l.mailer = shareFailingMailer{errNoWorker}
	r.srv.swapSettings(&l)
	broken("DeleteShare", 1, "create", func() error {
		return r.api.CreateShare(alex.ctx, alex.ID, apiclient.ShareForm{Email: "y@example.com", Metrics: []string{"bmi"}})
	})
	survives("AddAuditEvent", "decline by link", func() error { return r.api.DeclineShareLink(lee.ctx, tok) })
}

func TestTheExportFailsWithoutTheShares(t *testing.T) {
	r := newShareRig(t)
	alex := r.account("alex")
	faults := &adminFaults{calls: map[string]int{}, from: map[string]int{}}
	r.b.store = shareFaults{r.st, faults}
	for _, m := range []string{"ListShares", "ListReceivedShares"} {
		faults.set(m, 1)
		if _, err := r.b.buildDataExport(context.Background(), alex.User); err == nil {
			t.Error(m)
		}
	}
}

// A part that cannot be read is left out and the page says so; when nothing can be read the page is
// unavailable.
func TestAPartOfAFriendsPageCanBeDown(t *testing.T) {
	for _, c := range []struct{ table, metric, gone string }{
		{"scale_readings", "bmi", "days"},
		{"dexa_scans", models.ShareDexa, "scans"},
		{"measurements", "temperature", "sections"},
		{"series", models.ShareECG, "ecgs"},
		{"series", models.ShareDailyHeart, "heart_day"},
		{"sleep_hours", models.ShareSleepNights, "nights"},
	} {
		t.Run(c.table+" "+c.metric, func(t *testing.T) {
			r := newShareRig(t)
			alex, sam := r.account("alex"), r.account("sam")
			r.seedEverything(alex)
			// Something else that can still be read.
			with := "bmi"
			switch c.table {
			case "scale_readings", "dexa_scans":
				with = "temperature"
			case "measurements": // the estimates read it too
				with = models.ShareDexa
			}
			id := r.shared(alex, sam, c.metric, with)
			breakTable(t, r.st, c.table)
			body := r.raw(sam, fmt.Sprintf("friends/%d", id))
			var top map[string]json.RawMessage
			if err := json.Unmarshal([]byte(body), &top); err != nil {
				t.Fatal(err)
			}
			if string(top["down"]) != "true" || top[c.gone] != nil {
				t.Errorf("%.600s", body)
			}
		})
	}
	t.Run("everything", func(t *testing.T) {
		r := newShareRig(t)
		alex, sam := r.account("alex"), r.account("sam")
		id := r.shared(alex, sam, models.ShareDexa)
		breakTable(t, r.st, "dexa_scans")
		_, err := r.api.Friend(sam.ctx, sam.ID, id, 0)
		if apiclient.StatusOf(err) < 500 && !strings.Contains(fmt.Sprint(err), "unavailable") {
			t.Errorf("%v", err)
		}
	})
}

func TestMoreOrLessOfAShare(t *testing.T) {
	day := func(n int) *time.Time { return new(time.Date(2026, 1, n, 0, 0, 0, 0, time.UTC)) }
	sh := func(since, ends *time.Time, m ...string) models.Share {
		return models.Share{Metrics: m, Since: since, EndsAt: ends}
	}
	for i, c := range []struct {
		old, next models.Share
		want      bool
	}{
		{sh(nil, nil, "a"), sh(nil, nil, "a"), false},
		{sh(nil, nil, "a", "b"), sh(day(2), day(3), "a"), false},
		{sh(nil, nil, "a"), sh(nil, nil, "b"), true},
		{sh(day(2), nil, "a"), sh(day(1), nil, "a"), true},
		{sh(day(2), nil, "a"), sh(nil, nil, "a"), true},
		{sh(day(2), nil, "a"), sh(day(3), nil, "a"), false},
		{sh(nil, day(2), "a"), sh(nil, day(3), "a"), true},
		{sh(nil, day(2), "a"), sh(nil, nil, "a"), true},
		{sh(nil, day(2), "a"), sh(nil, day(1), "a"), false},
	} {
		if got := widens(c.old, c.next); got != c.want {
			t.Errorf("case %d: %v", i, got)
		}
	}
}

func TestResendingChecksTheEndDateAndTheState(t *testing.T) {
	r := newShareRig(t)
	alex := r.account("alex")
	id := r.create(alex, apiclient.ShareForm{Email: "sam@example.com", Metrics: []string{"bmi"}})
	tok := r.token()
	past := time.Now().Add(-time.Minute)
	if err := r.st.UpdateShare(context.Background(), alex.ID, id, []string{"bmi"}, nil, &past); err != nil {
		t.Fatal(err)
	}
	wantShare(t, "resend after the end", r.api.ResendShare(alex.ctx, alex.ID, id), http.StatusBadRequest)
	// A share that ended before it was answered cannot be accepted, so it is not listed.
	sam := r.account("sam")
	if f := r.friends(sam); len(f.Pending) != 0 {
		t.Errorf("%+v", f)
	}
	_, err := r.api.ShareInvite(visitorCtx(), tok)
	wantShare(t, "link after the end", err, http.StatusNotFound)
}

// The list of days with a heart rate can be read and the day itself cannot.
func TestADayOfHeartRateThatCannotBeRead(t *testing.T) {
	r := newShareRig(t)
	alex, sam := r.account("alex"), r.account("sam")
	r.seedEverything(alex)
	id := r.shared(alex, sam, models.ShareDailyHeart)
	_, pub, priv := bodyapi.GenerateKey()
	const secret = "body-secret-0123456789abcdef0123456789"
	svc, err := bodybackend.New(r.st, secret, bodyapi.NewVerifier(pub))
	if err != nil {
		t.Fatal(err)
	}
	oneSeries := regexp.MustCompile(`/series/\d+$`)
	h := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if oneSeries.MatchString(req.URL.Path) {
			http.Error(w, "no", http.StatusServiceUnavailable)
			return
		}
		svc.Handler().ServeHTTP(w, req)
	})
	c, err := bodyapi.New("http://body.internal", &http.Client{Transport: inproc.Transport(h)}, secret, bodyapi.NewSigner(priv))
	if err != nil {
		t.Fatal(err)
	}
	r.b.body = bodyService{c: c}
	d, err := r.api.Friend(sam.ctx, sam.ID, id, 0)
	if err != nil || !d.Down || d.HeartDay != nil {
		t.Errorf("%+v %v", d, err)
	}
}
