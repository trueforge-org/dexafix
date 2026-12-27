package mainbackend

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

// reviewStore changes single answers of the store for the review user routes.
type reviewStore struct {
	store.Store
	setErr                                       error
	waiting                                      bool
	failWaiting, failProfile, failBirth, failSex bool
	failIdentity                                 bool
	failMemberships, failIntegration             bool
	// afterMark and afterStop run once a mark was set or taken away, as another api process would.
	afterMark, afterStop func()
	failGetAfterMark     bool
	marked               bool
}

func (s *reviewStore) Unwrap() store.Store { return s.Store }

func (s *reviewStore) SetUserReview(ctx context.Context, id int64, on bool) error {
	if s.setErr != nil {
		return s.setErr
	}
	if err := s.Store.SetUserReview(ctx, id, on); err != nil {
		return err
	}
	s.marked = on
	if f := s.afterMark; on && f != nil {
		f()
	}
	if f := s.afterStop; !on && f != nil {
		f()
	}
	return nil
}

func (s *reviewStore) GetUser(ctx context.Context, id int64) (models.User, error) {
	if s.failGetAfterMark && s.marked {
		return models.User{}, errFlaky
	}
	return s.Store.GetUser(ctx, id)
}

func (s *reviewStore) ListUserHouseholdMemberships(ctx context.Context, id int64) ([]models.HouseholdMember, error) {
	if s.failMemberships {
		return nil, errFlaky
	}
	return s.Store.ListUserHouseholdMemberships(ctx, id)
}

func (s *reviewStore) GetIntegration(ctx context.Context, id int64, provider string) ([]byte, error) {
	if s.failIntegration {
		return nil, errFlaky
	}
	return s.Store.GetIntegration(ctx, id, provider)
}

func (s *reviewStore) ListUnattributedRefsForUser(ctx context.Context, id int64) ([]models.UnattributedRef, error) {
	switch {
	case s.failWaiting:
		return nil, errFlaky
	case s.waiting:
		return []models.UnattributedRef{{ID: 1}}, nil
	}
	return s.Store.ListUnattributedRefsForUser(ctx, id)
}

func (s *reviewStore) UpdateUserProfile(ctx context.Context, id int64, username, first, last, email string, height *float64) error {
	if s.failProfile {
		return errFlaky
	}
	return s.Store.UpdateUserProfile(ctx, id, username, first, last, email, height)
}

func (s *reviewStore) UpdateUserBirthDate(ctx context.Context, id int64, birth *time.Time) error {
	if s.failBirth {
		return errFlaky
	}
	return s.Store.UpdateUserBirthDate(ctx, id, birth)
}

func (s *reviewStore) UpdateUserSex(ctx context.Context, id int64, sex string) error {
	if s.failSex {
		return errFlaky
	}
	return s.Store.UpdateUserSex(ctx, id, sex)
}

func (s *reviewStore) GetIdentity(ctx context.Context, provider, subject string) (models.Identity, error) {
	if s.failIdentity {
		return models.Identity{}, errFlaky
	}
	return s.Store.GetIdentity(ctx, provider, subject)
}

type reviewRig struct {
	*rig
	faults *reviewStore
	admin  *http.Cookie
	bob    int64
	bobCk  *http.Cookie
}

func newReviewRig(t *testing.T) *reviewRig {
	t.Helper()
	real, err := sqlstore.Open(context.Background(), sqlstore.DriverSQLite, "file:"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { real.Close() })
	if err := real.PutSetting(context.Background(), settingSignup, valueEnabled); err != nil {
		t.Fatal(err)
	}
	faults := &reviewStore{Store: real}
	g := newRigOn(t, faults, real)
	_, admin := g.signUp("root")
	bob, bobCk := g.signUp("bob")
	return &reviewRig{rig: g, faults: faults, admin: admin, bob: bob, bobCk: bobCk}
}

// act posts to a review route of a user and returns the status and the message.
func (g *reviewRig) act(uid int64, tail, username string) (int, string) {
	g.t.Helper()
	rep := g.do("POST", fmt.Sprintf("/admin/users/%d/review%s", uid, tail), map[string]string{"Username": username}, g.admin)
	var res apiclient.AdminResult
	if rep.Code == http.StatusOK {
		rep.decode(g.t, &res)
	}
	return rep.Code, res.Message
}

func (g *reviewRig) want(uid int64, tail, username, msg string) {
	g.t.Helper()
	code, got := g.act(uid, tail, username)
	if code != http.StatusOK || !strings.Contains(got, msg) {
		g.t.Fatalf("review%s: %d %q, want %q", tail, code, got, msg)
	}
}

func (g *reviewRig) user(uid int64) models.User {
	g.t.Helper()
	u, err := g.st.GetUser(context.Background(), uid)
	if err != nil {
		g.t.Fatal(err)
	}
	return u
}

// counts is how many readings, scans and measurements the user has.
func (g *reviewRig) counts(uid int64) (int, int, int) {
	g.t.Helper()
	ctx := context.Background()
	rs, err := g.st.ListScaleReadings(ctx, uid)
	if err != nil {
		g.t.Fatal(err)
	}
	scans, err := g.st.ListDexaScans(ctx, uid)
	if err != nil {
		g.t.Fatal(err)
	}
	ms, err := g.st.ListMeasurements(ctx, uid)
	if err != nil {
		g.t.Fatal(err)
	}
	return len(rs), len(scans), len(ms)
}

func (g *reviewRig) noData(uid int64) {
	g.t.Helper()
	if r, s, m := g.counts(uid); r+s+m != 0 {
		g.t.Fatalf("data left: %d readings, %d scans, %d measurements", r, s, m)
	}
}

func TestAReviewUserGetsMadeUpDataThatGivesEstimatesAndCanBeRefreshedAndStopped(t *testing.T) {
	g := newReviewRig(t)
	ctx := context.Background()
	g.want(g.bob, "", "", "bob is a review user now")
	u := g.user(g.bob)
	if !u.ReviewUser || u.HeightCm == nil || u.BirthDate == nil || u.Sex != models.SexMale || !g.audited(auditReviewStarted) {
		t.Fatalf("%+v", u)
	}
	readings, scans, ms := g.counts(g.bob)
	if readings < 290 || scans != 4 || ms < 51 {
		t.Fatalf("%d readings, %d scans, %d measurements", readings, scans, ms)
	}

	// The estimates of the real body service hold what the app exports, up to today or yesterday,
	// corrected by the scans.
	res, err := g.b.computeEstimates(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	full, corrected := 0, false
	for _, d := range res.Days {
		_, w := d.Values["weight_kg"]
		_, f := d.Values["fat_ratio_pct"]
		ffm, m := d.Values["fat_free_mass_kg"]
		if w && f && m {
			full++
			corrected = corrected || ffm.Corrected
		}
	}
	if full < 330 || !corrected || len(res.Calibrations) == 0 || time.Since(res.Days[0].Date) > 48*time.Hour {
		t.Fatalf("%d full days, corrected %v, %d calibrations, newest %v", full, corrected, len(res.Calibrations), res.Days[0].Date)
	}

	g.want(g.bob, "", "", "review user already")

	// Real data that arrived meanwhile stays through a refresh and a stop.
	w := 80.0
	if _, err := g.b.body.UpsertReadings(ctx, u, []models.ScaleReading{{MeasuredAt: time.Now().Add(-time.Hour), Source: models.SourceManual, Method: models.MethodScale, WeightKg: &w}}); err != nil {
		t.Fatal(err)
	}
	if err := g.b.body.CreateScan(ctx, u, &models.DexaScan{MeasuredAt: time.Now().UTC().Truncate(24 * time.Hour), WeightKg: &w, Facility: "a real clinic"}); err != nil {
		t.Fatal(err)
	}

	g.want(g.bob, "/refresh", "wrong", "Type the user name bob")
	g.want(g.bob, "/stop", "", "Type the user name bob")
	g.want(g.bob, "/refresh", "BOB", "up to today")
	if !g.audited(auditReviewRefreshed) {
		t.Fatal("refresh not audited")
	}
	r2, s2, m2 := g.counts(g.bob)
	if s2 != 5 || m2 != ms || r2 < 290 {
		t.Fatalf("after refresh: %d %d %d", r2, s2, m2)
	}

	g.want(g.bob, "/stop", "bob", "no longer a review user")
	if r, s, m := g.counts(g.bob); r != 1 || s != 1 || m != 0 || g.user(g.bob).ReviewUser || !g.audited(auditReviewStopped) {
		t.Fatalf("after stop: %d %d %d", r, s, m)
	}
	g.want(g.bob, "/stop", "bob", "not a review user")
	g.want(g.bob, "/refresh", "bob", "not a review user")
}

func TestOnlyAnEmptyOrdinaryAccountBecomesAReviewUser(t *testing.T) {
	g := newReviewRig(t)
	ctx := context.Background()
	g.want(1, "", "", "administrator cannot be a review user")

	bob := g.user(g.bob)
	w := 80.0
	refused := func(t *testing.T) {
		t.Helper()
		g.want(g.bob, "", "", "has data of their own")
		if g.user(g.bob).ReviewUser {
			t.Fatal("marked all the same")
		}
		if err := g.b.body.c.DeleteUser(ctx, g.bob); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := g.st.UpsertScaleReadings(ctx, g.bob, []models.ScaleReading{{MeasuredAt: time.Now(), Source: models.SourceManual, WeightKg: &w}}); err != nil {
		t.Fatal(err)
	}
	refused(t)
	if err := g.st.CreateDexaScan(ctx, &models.DexaScan{UserID: bob.ID, MeasuredAt: time.Now(), WeightKg: &w}); err != nil {
		t.Fatal(err)
	}
	refused(t)
	if _, err := g.st.UpsertMeasurements(ctx, g.bob, []models.Measurement{{MeasuredAt: time.Now(), Source: "x", ExternalID: "1", Method: models.MethodDevice, Kind: models.KindOther, Values: map[string]float64{"heart_pulse_bpm": 60}}}); err != nil {
		t.Fatal(err)
	}
	refused(t)
	if _, err := g.st.UpsertSeries(ctx, g.bob, []models.Series{{MeasuredAt: time.Now(), Source: "x", Kind: models.SeriesHRIntraday, ExternalID: "1"}}); err != nil {
		t.Fatal(err)
	}
	refused(t)

	g.faults.waiting = true
	g.want(g.bob, "", "", "shared scale")
	g.faults.waiting = false

	// Made an administrator between the look and the write.
	g.faults.setErr = store.ErrInvalid
	g.want(g.bob, "", "", "administrator cannot be a review user")
	g.faults.setErr = nil

	// A profile and an id that is none are not found.
	for _, path := range []string{"/admin/users/999/review", "/admin/users/x/review/stop", "/admin/users/999/review/refresh"} {
		if rep := g.do("POST", path, map[string]string{}, g.admin); rep.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, rep.Code)
		}
	}
	// Not for anyone but an administrator.
	if rep := g.do("POST", fmt.Sprintf("/admin/users/%d/review", g.bob), nil, g.bobCk); rep.Code != http.StatusForbidden {
		t.Errorf("non-admin: %d", rep.Code)
	}
	g.noData(g.bob)
}

func TestAReviewUserCannotBeMadeAdministrator(t *testing.T) {
	g := newReviewRig(t)
	g.want(g.bob, "", "", "review user now")
	rep := g.do("POST", fmt.Sprintf("/admin/users/%d/role", g.bob), map[string]string{"Role": models.RoleAdmin}, g.admin)
	var res apiclient.AdminResult
	rep.decode(t, &res)
	if !strings.Contains(res.Message, "cannot be an administrator") {
		t.Fatal(res.Message)
	}
	if err := g.st.SetUserRole(context.Background(), g.bob, models.RoleAdmin); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("store: %v", err)
	}
	if g.user(g.bob).IsAdmin() {
		t.Fatal("promoted")
	}
}

func TestReviewRoutesNeedTheStepUpProof(t *testing.T) {
	g := newReviewRig(t)
	tfEnable(t, g.srv, 1)
	for _, tail := range []string{"", "/refresh", "/stop"} {
		rep := g.do("POST", fmt.Sprintf("/admin/users/%d/review%s", g.bob, tail), map[string]string{"Username": "bob"}, g.admin)
		if rep.code(t) != apiclient.CodeStepUp {
			t.Errorf("review%s: %d %s", tail, rep.Code, rep.body())
		}
	}
	if g.user(g.bob).ReviewUser {
		t.Fatal("changed without proof")
	}
}

func TestAReviewUserWithAPasswordIsExemptFromTwoStepForEveryone(t *testing.T) {
	g := newReviewRig(t)
	ctx := context.Background()
	if err := g.st.PutSetting(ctx, settingRequire2FA, require2FAEveryone); err != nil {
		t.Fatal(err)
	}
	required := func(uid int64) bool {
		t.Helper()
		req, err := g.b.twoFactorRequired(ctx, g.user(uid))
		if err != nil {
			t.Fatal(err)
		}
		return req
	}
	if !required(g.bob) {
		t.Fatal("control")
	}
	g.want(g.bob, "", "", "review user now")
	if required(g.bob) {
		t.Fatal("a review user with a password must be exempt")
	}
	if rep := g.signIn("bob"); rep.cookie(sessionCookie) == nil {
		t.Fatalf("no session without a second step: %d %s", rep.Code, rep.body())
	}
	rep := g.do("GET", "/admin/page", nil, g.admin)
	var page apiclient.AdminPage
	rep.decode(t, &page)
	for _, x := range page.Users {
		if (x.ID == g.bob) != x.Review || (x.ID == g.bob) != x.TwoFactorExempt {
			t.Errorf("%+v", x)
		}
	}
	// Without a password there is no exemption, and a failed look is an error.
	sam, err := g.st.CreateUser(ctx, "sam")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.st.SetUserReview(ctx, sam.ID, true); err != nil {
		t.Fatal(err)
	}
	if !required(sam.ID) {
		t.Fatal("an account without a password was exempted")
	}
	g.faults.failIdentity = true
	if _, err := g.b.twoFactorRequired(ctx, g.user(sam.ID)); err == nil {
		t.Fatal("a failed look was not reported")
	}
}

func TestTheReviewSourceIsReserved(t *testing.T) {
	g := newReviewRig(t)
	g.want(g.bob, "", "", "review user now")
	req := func(source string) int {
		r := httptest.NewRequest("POST", fmt.Sprintf("/api/v1/users/%d/scale-readings", g.bob),
			strings.NewReader(`[{"measured_at":"2026-01-01T08:00:00Z","weight_kg":80,"method":"scale","source":"`+source+`"}]`))
		r.RemoteAddr = "192.0.2.50:1234"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", basic("bob@example.com", testPassword)["Authorization"])
		rec := httptest.NewRecorder()
		g.b.PublicHandler().ServeHTTP(rec, r)
		return rec.Code
	}
	if code := req(models.SourceReview); code != http.StatusBadRequest {
		t.Fatalf("reserved: %d", code)
	}
	if code := req("script"); code != http.StatusOK {
		t.Fatalf("control: %d", code)
	}
}

func TestAReviewRouteFailsCleanlyAndARefreshRepairsAHalfWrite(t *testing.T) {
	t.Run("looking for data", func(t *testing.T) {
		for _, table := range []string{"dexa_scans", "scale_readings", "measurements", "series"} {
			t.Run(table, func(t *testing.T) {
				g := newReviewRig(t)
				breakTable(t, g.st, table)
				if code, _ := g.act(g.bob, "", ""); code < 500 {
					t.Fatal(code)
				}
				if g.user(g.bob).ReviewUser {
					t.Fatal("marked")
				}
			})
		}
	})
	t.Run("waiting weigh-ins", func(t *testing.T) {
		g := newReviewRig(t)
		g.faults.failWaiting = true
		if code, _ := g.act(g.bob, "", ""); code != 500 {
			t.Fatal(code)
		}
	})
	t.Run("the mark", func(t *testing.T) {
		g := newReviewRig(t)
		g.faults.setErr = errFlaky
		if code, _ := g.act(g.bob, "", ""); code != 500 {
			t.Fatal(code)
		}
		g.noData(g.bob)
	})
	for name, set := range map[string]func(*reviewStore){
		"the height":     func(s *reviewStore) { s.failProfile = true },
		"the birth date": func(s *reviewStore) { s.failBirth = true },
		"the sex":        func(s *reviewStore) { s.failSex = true },
	} {
		t.Run(name, func(t *testing.T) {
			g := newReviewRig(t)
			set(g.faults)
			g.want(g.bob, "", "", "not all of the data")
			if !g.user(g.bob).ReviewUser {
				t.Fatal("the mark comes first")
			}
			if code, _ := g.act(g.bob, "/refresh", "bob"); code != 500 {
				t.Fatal(code)
			}
		})
	}
	for _, table := range []string{"scale_readings", "dexa_scans"} {
		t.Run("writing "+table, func(t *testing.T) {
			g := newReviewRig(t)
			rejectWritesOn(t, g.st, table, "INSERT")
			g.want(g.bob, "", "", "not all of the data")
			if err := g.st.ExecForTests(context.Background(), "DROP TRIGGER reject_insert_"+table); err != nil {
				t.Fatal(err)
			}
			g.want(g.bob, "/refresh", "bob", "up to today")
			if r, s, m := g.counts(g.bob); r < 290 || s != 4 || m < 51 {
				t.Fatalf("not repaired: %d %d %d", r, s, m)
			}
		})
	}
	t.Run("removing", func(t *testing.T) {
		g := newReviewRig(t)
		g.want(g.bob, "", "", "review user now")
		rejectWritesOn(t, g.st, "scale_readings", "DELETE")
		for _, tail := range []string{"/refresh", "/stop"} {
			if code, _ := g.act(g.bob, tail, "bob"); code < 500 {
				t.Fatal(tail, code)
			}
		}
		if !g.user(g.bob).ReviewUser {
			t.Fatal("unmarked although the data is still there")
		}
	})
	t.Run("unmarking", func(t *testing.T) {
		g := newReviewRig(t)
		g.want(g.bob, "", "", "review user now")
		g.faults.setErr = errFlaky
		if code, _ := g.act(g.bob, "/stop", "bob"); code != 500 {
			t.Fatal(code)
		}
	})
	t.Run("an unreadable request", func(t *testing.T) {
		g := newReviewRig(t)
		if rep := g.do("POST", fmt.Sprintf("/admin/users/%d/review/stop", g.bob), "{", g.admin); rep.Code != http.StatusBadRequest {
			t.Fatal(rep.Code)
		}
	})
}

// The same through the Admin page (and over a real TCP split in that mode).
func TestTheAdminPageManagesAReviewUser(t *testing.T) {
	ts, admin, st := newAuthServer(t)
	signup(t, ts, admin, "root")
	if msg := redirectMsg(t, post(t, admin, ts.URL+"/admin/users", url.Values{"username": {"apple"}, "email": {"apple@example.com"}, "password": {testPassword}})); !strings.Contains(msg, "added") {
		t.Fatal(msg)
	}
	page := func() string {
		t.Helper()
		code, html := body(t, admin, ts.URL+"/admin/users")
		if code != http.StatusOK {
			t.Fatal(code)
		}
		return html
	}
	if html := page(); !strings.Contains(html, "Make review user") || strings.Contains(html, "Refresh review data") {
		t.Fatal("before")
	}
	do := func(tail, name, want string) {
		t.Helper()
		if msg := redirectMsg(t, post(t, admin, ts.URL+"/admin/users/2/review"+tail, url.Values{"username": {name}})); !strings.Contains(msg, want) {
			t.Fatalf("review%s: %q", tail, msg)
		}
	}
	do("", "", "apple is a review user now")
	html := page()
	for _, want := range []string{"review user</span>", "Refresh review data", "Stop being a review user", "all their data is made up"} {
		if !strings.Contains(html, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(html, `/admin/users/2/role"`) {
		t.Error("a review user is offered Make admin")
	}
	do("/refresh", "apple", "up to today")
	do("/stop", "apple", "no longer a review user")
	if u, err := st.GetUser(context.Background(), 2); err != nil || u.ReviewUser {
		t.Fatal(u, err)
	}
	for _, tail := range []string{"/review", "/review/refresh", "/review/stop"} {
		if r := post(t, admin, ts.URL+"/admin/users/abc"+tail, nil); r.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", tail, r.StatusCode)
		}
	}
}

// The password of a review user goes to strangers, so nothing of other people may be behind it.
func TestAnAccountWithAHouseholdOrAProviderIsNoReviewUser(t *testing.T) {
	g := newReviewRig(t)
	ctx := context.Background()
	h, err := g.st.CreateHousehold(ctx, models.Household{Name: "Home"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	by := int64(1)
	if err := g.st.InviteHouseholdMember(ctx, 1, models.HouseholdMember{HouseholdID: h.ID, UserID: g.bob, State: models.HouseholdMemberPending, InvitedBy: &by}); err != nil {
		t.Fatal(err)
	}
	g.want(g.bob, "", "", "household")
	if err := g.st.AcceptHouseholdInvite(ctx, h.ID, g.bob); err != nil {
		t.Fatal(err)
	}
	g.want(g.bob, "", "", "household")
	if err := g.st.RemoveHouseholdMember(ctx, 1, h.ID, g.bob); err != nil {
		t.Fatal(err)
	}
	if err := g.st.PutIntegration(ctx, g.bob, providerWithings, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	g.want(g.bob, "", "", "Disconnect it first")
	if err := g.st.DeleteIntegration(ctx, g.bob, providerWithings); err != nil {
		t.Fatal(err)
	}
	for _, fail := range []*bool{&g.faults.failMemberships, &g.faults.failIntegration} {
		*fail = true
		if code, _ := g.act(g.bob, "", ""); code != 500 {
			t.Fatal(code)
		}
		*fail = false
	}
	if g.user(g.bob).ReviewUser {
		t.Fatal("marked all the same")
	}
	g.want(g.bob, "", "", "review user now")
}

// The lock is that of one process: another one may stop a review user while this one writes, or
// write while this one stops. Neither may leave made-up data on an account without the mark.
func TestStoppingAndWritingAtTheSameTimeLeavesNoMadeUpData(t *testing.T) {
	ctx := context.Background()
	t.Run("stopped while writing", func(t *testing.T) {
		g := newReviewRig(t)
		g.faults.afterMark = func() {
			if err := g.st.SetUserReview(ctx, g.bob, false); err != nil {
				t.Error(err)
			}
		}
		g.act(g.bob, "", "")
		g.noData(g.bob)
	})
	t.Run("written while stopping", func(t *testing.T) {
		g := newReviewRig(t)
		g.want(g.bob, "", "", "review user now")
		w, ext := 80.0, "late"
		g.faults.afterStop = func() {
			if _, err := g.st.UpsertScaleReadings(ctx, g.bob, []models.ScaleReading{{MeasuredAt: time.Now(), Source: models.SourceReview, ExternalID: &ext, WeightKg: &w}}); err != nil {
				t.Error(err)
			}
		}
		g.want(g.bob, "/stop", "bob", "no longer a review user")
		g.noData(g.bob)
	})
	t.Run("the second look fails", func(t *testing.T) {
		g := newReviewRig(t)
		g.faults.failGetAfterMark = true
		g.want(g.bob, "", "", "not all of the data")
	})
	t.Run("the second removal fails", func(t *testing.T) {
		g := newReviewRig(t)
		g.want(g.bob, "", "", "review user now")
		g.faults.afterStop = func() { breakTable(t, g.st, "scale_readings") }
		if code, _ := g.act(g.bob, "/stop", "bob"); code < 500 {
			t.Fatal(code)
		}
	})
}
