package mainbackend

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	scalebackend "github.com/trueforge-org/dexafix/pkg/withings/backend"
	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"

	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scalegateway "github.com/trueforge-org/dexafix/pkg/withings/gateway"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

const (
	flowSecret = "0123456789abcdef"
	flowMAC    = "24:E4:2F:12:34:56"
	flowMACRaw = "24E42F123456"
)

// yowRig is a real gateway (scalegateway, over a real TCP link to the api's gateway door) in front of
// a real Backend on an in-memory SQLite, with the body service in process and a scale that the tests
// enrol by writing through the stores.
type yowRig struct {
	t      *testing.T
	st     *sqlstore.Store
	reg    *yowstore.SQL
	b      *Backend
	addr   string
	dev    models.SharedDevice
	users  map[string]models.User
	logs   *strings.Builder
	secret string
}

func newYowRig(t *testing.T, model scalesim.Model, opts ...Option) *yowRig {
	t.Helper()
	ctx := context.Background()
	st, err := sqlstore.Open(ctx, sqlstore.DriverSQLite, "file:"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)", append(yowstore.Options(), matstore.Options()...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	reg := yowstore.NewSQL(st.DB(), st.Sealer())
	mats := matstore.NewSQL(st.DB(), st.Sealer())
	b, err := NewBackend(st, append([]Option{testBody(st), WithYOW(reg, reg), WithWSM02(mats, mats)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	b.DisableInternalBudget()
	r := &yowRig{t: t, st: st, reg: reg, b: b, users: map[string]models.User{}, secret: "yow-secret-0123456789abcdef012345"}
	b.SetYowSecrets(r.secret)
	r.enable(true)
	srv := httptest.NewServer(b.InternalHandler()) // the gateway reaches the api over TCP
	t.Cleanup(srv.Close)
	c, err := scaleapi.New(srv.URL, nil, r.secret)
	if err != nil {
		t.Fatal(err)
	}
	gw, err := scalegateway.Start(ctx, c, scalegateway.StartOptions{Listen: "127.0.0.1:0", Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gw.Close)
	r.addr = gw.Addrs()[0].String()
	deadline := time.Now().Add(5 * time.Second)
	for gw.G.Ready(ctx) != nil {
		if time.Now().After(deadline) {
			t.Fatal("the gateway never got its settings")
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.dev, err = st.CreateSharedDevice(ctx, models.SharedDevice{Kind: "yow-scale", Label: "Bathroom", TimeZone: "Europe/Amsterdam", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.UpsertScale(ctx, yowstore.Scale{DeviceID: r.dev.ID, MAC: flowMACRaw, Model: string(model), Secret: flowSecret,
		FirmwareVersion: 103, OwnerHost: "yow.example", OwnerTransport: "http"}); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *yowRig) enable(on bool) {
	r.t.Helper()
	v := valueDisabled
	if on {
		v = valueEnabled
	}
	if err := r.st.PutSetting(context.Background(), settingYowEnabled, v); err != nil {
		r.t.Fatal(err)
	}
	if err := r.b.ReloadSettings(context.Background()); err != nil {
		r.t.Fatal(err)
	}
}

// member adds an active member with a slot (the number the scale knows them by).
func (r *yowRig) member(name string, slot int, short string) models.User {
	r.t.Helper()
	ctx := context.Background()
	u, err := r.st.CreateUser(ctx, name)
	if err != nil {
		r.t.Fatal(err)
	}
	h := 180.0
	birth := time.Date(1985, 5, 17, 0, 0, 0, 0, time.UTC)
	if err := r.st.UpdateUserProfile(ctx, u.ID, name, strings.ToUpper(name[:1])+name[1:], "Test", "", &h); err != nil {
		r.t.Fatal(err)
	}
	if err := r.st.UpdateUserBirthDate(ctx, u.ID, &birth); err != nil {
		r.t.Fatal(err)
	}
	if err := r.st.UpdateUserSex(ctx, u.ID, models.SexMale); err != nil {
		r.t.Fatal(err)
	}
	houseMember(r.t, r.st, r.dev.ID, u.ID, models.HouseholdMemberActive)
	slots, err := r.reg.ListSlots(ctx, r.dev.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	slots = append(slots, yowstore.Slot{DeviceID: r.dev.ID, YOWUserID: slot, UserID: u.ID, ShortName: short, Screens: "2,1,3", Reference: scalebackend.Reference(80, 0)})
	if err := r.reg.ReplaceSlots(ctx, r.dev.ID, slots); err != nil {
		r.t.Fatal(err)
	}
	r.b.yow.svc.InvalidateRoster(r.dev.ID)
	u, _ = r.st.GetUser(ctx, u.ID)
	r.users[name] = u
	return u
}

func (r *yowRig) scale(model scalesim.Model) (*scalesim.Scale, *scalesim.Client) {
	r.t.Helper()
	s, err := scalesim.New(model, flowMAC, flowSecret)
	if err != nil {
		r.t.Fatal(err)
	}
	c, err := s.NewClient(r.addr, scalesim.ClientOptions{})
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { c.Close() })
	return s, c
}

func (r *yowRig) run(model scalesim.Model, sc scalesim.Scenario) *scalesim.Result {
	r.t.Helper()
	s, c := r.scale(model)
	res, err := s.Run(context.Background(), c, sc)
	if err != nil {
		r.t.Fatalf("%v (%+v)", err, res)
	}
	return res
}

func (r *yowRig) readings(u models.User) []models.ScaleReading {
	r.t.Helper()
	rs, _, err := r.b.body.Readings(context.Background(), u, bodyapi.Page{})
	if err != nil {
		r.t.Fatal(err)
	}
	return rs
}

func (r *yowRig) measurements(u models.User) []models.Measurement {
	r.t.Helper()
	ms, _, err := r.b.body.Measurements(context.Background(), u, bodyapi.Page{})
	if err != nil {
		r.t.Fatal(err)
	}
	return ms
}

func (r *yowRig) unassigned() []models.UnattributedReading {
	r.t.Helper()
	us, _, err := r.b.body.c.Unattributed(context.Background(), "device:"+yitoa(r.dev.ID), bodyapi.Page{})
	if err != nil {
		r.t.Fatal(err)
	}
	return us
}

func TestAWBS13SessionStoresReadingsAndMeasurementsWithTheImpedance(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	alex := r.member("alex", 17, "ALX")
	res := r.run(scalesim.WBS13, scalesim.Scenario{Steps: []scalesim.Step{{Kind: scalesim.StepLogin}, {Kind: scalesim.StepUpload, User: 17, Impedance: true}}})
	if err := res.Err(); err != nil {
		t.Fatal(err)
	}
	if len(res.Roster) != 1 || res.Roster[0].ID != 17 || res.Roster[0].SN != "ALX" || res.Roster[0].Ht != 1.8 {
		t.Fatalf("roster: %+v", res.Roster)
	}
	rs := r.readings(alex)
	if len(rs) != 1 || rs[0].Source != models.SourceYOW || rs[0].Method != models.MethodScale || rs[0].WeightKg == nil || *rs[0].WeightKg != 73.25 {
		t.Fatalf("readings: %+v", rs)
	}
	if rs[0].Device == nil || rs[0].Device.ID != flowMACRaw || rs[0].Device.Model != "WBS13" {
		t.Fatalf("device: %+v", rs[0].Device)
	}
	if want := "v1:" + yitoa(r.dev.ID) + ":" + yitoa(res.Uploads[0].MeasTime) + ":w"; rs[0].ExternalID == nil || *rs[0].ExternalID != want {
		t.Fatalf("external id: %v, want %s", rs[0].ExternalID, want)
	}
	ms := r.measurements(alex)
	if len(ms) != 1 || ms[0].Source != models.SourceYOW {
		t.Fatalf("measurements: %+v", ms)
	}
	for _, k := range []string{"impedance_6k_ohm", "impedance_50k_ohm", "impedance_250k_ohm", "phase_6k_mrad", "phase_50k_mrad", "phase_250k_mrad", "bodycomp_status", "weight_kg"} {
		if _, ok := ms[0].Values[k]; !ok {
			t.Errorf("no %s in %v", k, ms[0].Values)
		}
	}
	if got := r.unassigned(); len(got) != 0 {
		t.Fatalf("unassigned: %+v", got)
	}
	d, err := r.st.GetSharedDevice(context.Background(), r.dev.ID)
	if err != nil || d.LastSeenAt == nil {
		t.Fatalf("last seen: %+v %v", d, err)
	}
	slots, _ := r.reg.ListSlots(context.Background(), r.dev.ID)
	if slots[0].Reference == "" {
		t.Fatal("the reference weight was not recomputed")
	}
}

func yitoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestAWS30MD5SessionStoresTheReading(t *testing.T) {
	r := newYowRig(t, scalesim.WS30)
	alex := r.member("alex", 5, "ALX")
	res := r.run(scalesim.WS30, scalesim.Scenario{Steps: []scalesim.Step{{Kind: scalesim.StepLogin}, {Kind: scalesim.StepUpload, User: 5, WeightKg: 80.5}}})
	if err := res.Err(); err != nil {
		t.Fatal(err)
	}
	rs := r.readings(alex)
	if len(rs) != 1 || *rs[0].WeightKg != 80.5 || rs[0].Device.Model != "WS30" {
		t.Fatalf("readings: %+v", rs)
	}
	if res.CTP == nil {
		t.Error("a WS-30 with a time zone gets its time-zone triplet")
	}
}

func TestAResendMakesNoDuplicate(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	alex := r.member("alex", 17, "ALX")
	res := r.run(scalesim.WBS13, scalesim.Scenario{Steps: []scalesim.Step{{Kind: scalesim.StepLogin}, {Kind: scalesim.StepUpload, User: 17}, {Kind: scalesim.StepResend}}})
	if err := res.Err(); err != nil {
		t.Fatal(err)
	}
	if n := len(r.readings(alex)); n != 1 {
		t.Fatalf("%d readings after a resend", n)
	}
	if n := len(r.measurements(alex)); n != 1 {
		t.Fatalf("%d measurements after a resend", n)
	}
}

func TestAWeighInThatIsNotSurelyOneUsersGoesToTheUnassignedList(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	alex := r.member("alex", 17, "ALX")
	bob := r.member("bob", 18, "BOB")
	minutes := 0
	for name, step := range map[string]scalesim.Step{
		"two userids":     {Kind: scalesim.StepUpload, Users: []int{17, 18}, WeightKg: 70},
		"no userid":       {Kind: scalesim.StepUpload, WeightKg: 71},
		"an unknown slot": {Kind: scalesim.StepUpload, User: 99, WeightKg: 72},
	} {
		t.Run(name, func(t *testing.T) {
			before := len(r.unassigned())
			// Each at its own time: a group of the same second is the same weigh-in sent again.
			sim, client := r.scale(scalesim.WBS13)
			minutes++
			at := time.Now().Add(time.Duration(-minutes) * time.Minute)
			sim.Clock = func() time.Time { return at }
			res, err := sim.Run(context.Background(), client, scalesim.Scenario{Steps: []scalesim.Step{{Kind: scalesim.StepLogin}, step}})
			if err != nil {
				t.Fatal(err)
			}
			if err := res.Err(); err != nil {
				t.Fatal(err)
			}
			if got := len(r.unassigned()); got != before+1 {
				t.Fatalf("unassigned: %d, want %d", got, before+1)
			}
		})
	}
	for _, u := range []models.User{alex, bob} {
		if n := len(r.readings(u)); n != 0 {
			t.Fatalf("%s got %d readings", u.Username, n)
		}
	}
	refs, err := r.st.ListUnattributedRefs(context.Background(), r.dev.ID)
	if err != nil || len(refs) != 3 {
		t.Fatalf("refs: %+v %v", refs, err)
	}
	var withTwo int
	for _, ref := range refs {
		if len(ref.Candidates) == 2 {
			withTwo++
		}
	}
	if withTwo != 1 {
		t.Fatalf("one group names two candidates, got %d: %+v", withTwo, refs)
	}
	for _, u := range r.unassigned() {
		if u.Group.Reason != "unsure_user" || u.UntrustedTime {
			t.Fatalf("group: %+v", u)
		}
	}
}

func TestAWeighInWithABadClockIsKeptApartAsUntrusted(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	alex := r.member("alex", 17, "ALX")
	res := r.run(scalesim.WBS13, scalesim.Scenario{Steps: []scalesim.Step{{Kind: scalesim.StepLogin}, {Kind: scalesim.StepBadClock, User: 17}}})
	if err := res.Err(); err != nil {
		t.Fatal(err)
	}
	if n := len(r.readings(alex)); n != 0 {
		t.Fatalf("%d readings", n)
	}
	us := r.unassigned()
	if len(us) != 1 || !us[0].UntrustedTime || us[0].Group.Reason != "untrusted_time" {
		t.Fatalf("unassigned: %+v", us)
	}
	slots, _ := r.reg.ListSlots(context.Background(), r.dev.ID)
	if slots[0].Reference != scalebackend.Reference(80, 0) { // the one the rig typed
		t.Fatal("an untrusted time must never become the recognition weight")
	}
}

func TestAWeighInOnADayThatHoldsAnotherSourceGoesToTheUnassignedListAsDayTaken(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	alex := r.member("alex", 17, "ALX")
	w := 80.0
	ext := "manual-1"
	if _, err := r.b.body.UpsertReadings(context.Background(), alex, []models.ScaleReading{{MeasuredAt: time.Now(), WeightKg: &w, Source: "withings", Method: models.MethodScale, ExternalID: &ext}}); err != nil {
		t.Fatal(err)
	}
	res := r.run(scalesim.WBS13, scalesim.Scenario{Steps: []scalesim.Step{{Kind: scalesim.StepLogin}, {Kind: scalesim.StepUpload, User: 17}}})
	if err := res.Err(); err != nil {
		t.Fatal(err)
	}
	us := r.unassigned()
	if len(us) != 1 || us[0].Group.Reason != "day_taken" {
		t.Fatalf("unassigned: %+v", us)
	}
	for _, x := range r.readings(alex) {
		if x.Source == models.SourceYOW {
			t.Fatalf("a YOW reading on a taken day: %+v", x)
		}
	}
}

func TestALoginThatIsWrongReplayedOrLockedOutIsRefused(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	r.member("alex", 17, "ALX")
	wrong := scalesim.Scenario{Steps: []scalesim.Step{{Kind: scalesim.StepLogin, WrongSecret: true, Expect: 403}}}
	if res := r.run(scalesim.WBS13, wrong); res.Calls[1].HTTP != 403 {
		t.Fatalf("a wrong hash: %+v", res.Calls)
	}
	// a replayed code
	s, c := r.scale(scalesim.WBS13)
	once := func() string {
		resp, err := c.Do(context.Background(), "/once", "appliver=1311&appname=WBS13&apppfm=device", "action=get")
		if err != nil || resp.Status != 200 {
			t.Fatalf("once: %v %+v", err, resp)
		}
		return string(resp.Body[strings.Index(string(resp.Body), `"once":"`)+8:][:24])
	}
	login := func(code string) int {
		sum := sha256.Sum256([]byte(flowMAC + ":" + flowSecret + ":" + code))
		form := "action=new&auth=" + flowMAC + "&hash=" + hex.EncodeToString(sum[:]) + "&hashmethod=sha256&batterylvl=77&feature_mask=3"
		resp, err := c.Do(context.Background(), "/session", "appliver=1311&appname=WBS13&apppfm=device", form)
		if err != nil {
			t.Fatal(err)
		}
		return resp.Status
	}
	code := once()
	if got := login(code); got != 200 {
		t.Fatalf("a good login: %d", got)
	}
	if got := login(code); got != 403 {
		t.Fatalf("a replayed code: %d", got)
	}
	d, _ := r.st.GetSharedDevice(context.Background(), r.dev.ID)
	if d.BatteryLevel == nil || *d.BatteryLevel != 77 {
		t.Fatalf("battery: %+v", d.BatteryLevel)
	}
	// ten wrong hashes lock the pair out, and then even the right hash is refused
	for i := 0; i < scalebackend.PairMax; i++ {
		if _, err := s.Run(context.Background(), c, wrong); err != nil {
			t.Fatal(err)
		}
	}
	if got := login(once()); got != 403 {
		t.Fatalf("a locked-out scale: %d", got)
	}
}

func TestTheThirtyThirdCodeFromOneAddressIsRefused(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	_, c := r.scale(scalesim.WBS13)
	var last int
	for i := 0; i < 33; i++ {
		resp, err := c.Do(context.Background(), "/once", "", "action=get")
		if err != nil {
			t.Fatal(err)
		}
		last = resp.Status
	}
	if last != 429 {
		t.Fatalf("the 33rd code: %d", last)
	}
}

func TestAnUnknownOrDisabledScaleGetsTheSameRefusalAsAWrongHash(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	r.member("alex", 17, "ALX")
	other, err := scalesim.New(scalesim.WBS13, "24:E4:2F:AA:BB:CC", flowSecret)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := other.NewClient(r.addr, scalesim.ClientOptions{})
	defer c.Close()
	res, err := other.Run(context.Background(), c, scalesim.Scenario{Steps: []scalesim.Step{{Kind: scalesim.StepLogin, Expect: 403}}})
	if err != nil || res.Calls[1].HTTP != 403 {
		t.Fatalf("an unknown scale: %v %+v", err, res)
	}
	if err := r.st.UpdateSharedDevice(context.Background(), r.dev.ID, "Bathroom", "Europe/Amsterdam", false); err != nil {
		t.Fatal(err)
	}
	if res := r.run(scalesim.WBS13, scalesim.Scenario{Steps: []scalesim.Step{{Kind: scalesim.StepLogin, Expect: 403}}}); res.Calls[1].HTTP != 403 {
		t.Fatalf("a disabled scale: %+v", res.Calls)
	}
}

func TestNeitherASecretNorAHashNorASessionOrAMACIsLogged(t *testing.T) {
	var buf lockedBuffer
	old := log.Logger
	log.Logger = zerolog.New(&buf).Level(zerolog.DebugLevel)
	t.Cleanup(func() { log.Logger = old })
	r := newYowRig(t, scalesim.WBS13)
	r.member("alex", 17, "ALX")
	wrong := scalesim.Scenario{Steps: []scalesim.Step{{Kind: scalesim.StepLogin, WrongSecret: true, Expect: 403}}}
	r.run(scalesim.WBS13, wrong)
	res := r.run(scalesim.WBS13, scalesim.Scenario{Steps: []scalesim.Step{{Kind: scalesim.StepLogin}, {Kind: scalesim.StepUpload, User: 17, Impedance: true}}})
	if err := res.Err(); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if len(out) < 100 {
		t.Fatalf("suspiciously little log: %q", out)
	}
	for _, secret := range []string{flowSecret, res.SessionID, flowMAC, flowMACRaw, strings.ToLower(flowMACRaw)} {
		if strings.Contains(out, secret) {
			t.Errorf("the log holds %q", secret)
		}
	}
	events, err := r.st.ListAuditEvents(context.Background(), store.AuditFilter{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	var upload, failed bool
	for _, e := range events {
		upload = upload || e.Action == "yow_scale_upload" && strings.Contains(e.Detail, "groups=1 stored=1 unassigned=0")
		failed = failed || e.Action == "yow_scale_login_failed"
		if strings.Contains(e.Detail, flowSecret) || strings.Contains(e.Detail, flowMACRaw) {
			t.Errorf("the audit log holds a secret: %+v", e)
		}
	}
	if !upload || !failed {
		t.Fatalf("audit: upload %v, failed login %v: %+v", upload, failed, events)
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestWhenTheBodyServiceIsDownAnUploadGets503BeforeAnythingIsStoredAndTheResendWorks(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	alex := r.member("alex", 17, "ALX")
	good := r.b.body
	r.b.body = bodyService{c: bodyDown(t)}
	s, c := r.scale(scalesim.WBS13)
	res, err := s.Run(context.Background(), c, scalesim.Scenario{Steps: []scalesim.Step{{Kind: scalesim.StepLogin}, {Kind: scalesim.StepUpload, User: 17, Expect: 503}}})
	if err != nil || res.Uploads[0].HTTP != 503 {
		t.Fatalf("%v %+v", err, res)
	}
	r.b.body = good
	if n := len(r.readings(alex)); n != 0 {
		t.Fatalf("%d readings stored while the body service was down", n)
	}
	if res := r.run(scalesim.WBS13, scalesim.Scenario{Steps: []scalesim.Step{{Kind: scalesim.StepLogin}, {Kind: scalesim.StepUpload, User: 17}}}); res.Err() != nil {
		t.Fatal(res.Err())
	}
	if n := len(r.readings(alex)); n != 1 {
		t.Fatalf("%d readings after the retry", n)
	}
}

func TestTheGatewayIsListedWithTheWorkersAndAsksNothingWhileYOWIsOff(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	var seen bool
	for i := 0; i < 200 && !seen; i++ {
		ws, err := r.st.ListWorkers(context.Background(), time.Now().Add(-time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range ws {
			seen = seen || strings.HasPrefix(w.ID, "yow-gateway:") && w.Version == "test"
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !seen {
		t.Fatal("the gateway's heartbeat is not in the worker list")
	}
	r.enable(false)
	h := r.b.InternalHandler()
	for _, tc := range []struct{ method, path, body string }{
		{"POST", "/internal/v1/yow/scale", `{"path":"/once"}`},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set(yowapi.HeaderYow, r.secret)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 404 {
			t.Errorf("%s while YOW is off: %d", tc.path, rec.Code)
		}
	}
}
