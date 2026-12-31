package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

var errFault = errors.New("injected fault")

// adminFaults makes chosen store methods fail from their k-th call on (1 is the first call).
type adminFaults struct {
	mu    sync.Mutex
	calls map[string]int
	from  map[string]int
}

func (f *adminFaults) set(name string, k int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.from = map[string]int{}, map[string]int{name: k}
}

func (f *adminFaults) hit(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[name]++
	if k, ok := f.from[name]; ok && f.calls[name] >= k {
		return errFault
	}
	return nil
}

type faultYow struct {
	yowstore.YOWStore
	f *adminFaults
}

func (y faultYow) ScaleByMAC(ctx context.Context, mac string) (yowstore.Scale, error) {
	if err := y.f.hit("ScaleByMAC"); err != nil {
		return yowstore.Scale{}, err
	}
	return y.YOWStore.ScaleByMAC(ctx, mac)
}

func (y faultYow) ScaleByDevice(ctx context.Context, id int64) (yowstore.Scale, error) {
	if err := y.f.hit("ScaleByDevice"); err != nil {
		return yowstore.Scale{}, err
	}
	return y.YOWStore.ScaleByDevice(ctx, id)
}

func (y faultYow) ListScales(ctx context.Context) ([]yowstore.Scale, error) {
	if err := y.f.hit("ListScales"); err != nil {
		return nil, err
	}
	return y.YOWStore.ListScales(ctx)
}

func (y faultYow) ListSlots(ctx context.Context, id int64) ([]yowstore.Slot, error) {
	if err := y.f.hit("ListSlots"); err != nil {
		return nil, err
	}
	return y.YOWStore.ListSlots(ctx, id)
}

func (y faultYow) UpsertScale(ctx context.Context, s yowstore.Scale) error {
	if err := y.f.hit("UpsertScale"); err != nil {
		return err
	}
	return y.YOWStore.UpsertScale(ctx, s)
}

func (y faultYow) DeleteScale(ctx context.Context, id int64) error {
	if err := y.f.hit("DeleteScale"); err != nil {
		return err
	}
	return y.YOWStore.DeleteScale(ctx, id)
}

func (y faultYow) DeleteDeviceSessions(ctx context.Context, id int64) error {
	if err := y.f.hit("DeleteDeviceSessions"); err != nil {
		return err
	}
	return y.YOWStore.DeleteDeviceSessions(ctx, id)
}

func (y faultYow) UpdateSlots(ctx context.Context, id int64, change func([]yowstore.Slot) ([]yowstore.Slot, error)) error {
	if err := y.f.hit("UpdateSlots"); err != nil {
		return err
	}
	return y.YOWStore.UpdateSlots(ctx, id, change)
}

func (y faultYow) ReplaceSlots(ctx context.Context, id int64, s []yowstore.Slot) error {
	if err := y.f.hit("ReplaceSlots"); err != nil {
		return err
	}
	return y.YOWStore.ReplaceSlots(ctx, id, s)
}

func (y faultYow) SetCaptureState(ctx context.Context, id int64, state, e string) error {
	if err := y.f.hit("SetCaptureState"); err != nil {
		return err
	}
	return y.YOWStore.SetCaptureState(ctx, id, state, e)
}

type faultStore struct {
	store.Store
	f *adminFaults
}

func (s faultStore) Unwrap() store.Store { return s.Store }

func (s faultStore) ListUsers(ctx context.Context) ([]models.User, error) {
	if err := s.f.hit("ListUsers"); err != nil {
		return nil, err
	}
	return s.Store.ListUsers(ctx)
}

func (s faultStore) ListSharedDevices(ctx context.Context) ([]models.SharedDevice, error) {
	if err := s.f.hit("ListSharedDevices"); err != nil {
		return nil, err
	}
	return s.Store.ListSharedDevices(ctx)
}

func (s faultStore) GetSharedDevice(ctx context.Context, id int64) (models.SharedDevice, error) {
	if err := s.f.hit("GetSharedDevice"); err != nil {
		return models.SharedDevice{}, err
	}
	return s.Store.GetSharedDevice(ctx, id)
}

func (s faultStore) CreateSharedDevice(ctx context.Context, d models.SharedDevice) (models.SharedDevice, error) {
	if err := s.f.hit("CreateSharedDevice"); err != nil {
		return models.SharedDevice{}, err
	}
	return s.Store.CreateSharedDevice(ctx, d)
}

func (s faultStore) UpdateSharedDevice(ctx context.Context, id int64, label, zone string, on bool) error {
	if err := s.f.hit("UpdateSharedDevice"); err != nil {
		return err
	}
	return s.Store.UpdateSharedDevice(ctx, id, label, zone, on)
}

func (s faultStore) DeleteSharedDevice(ctx context.Context, id int64) error {
	if err := s.f.hit("DeleteSharedDevice"); err != nil {
		return err
	}
	return s.Store.DeleteSharedDevice(ctx, id)
}

func (s faultStore) ListHouseholdMembers(ctx context.Context, id int64) ([]models.HouseholdMember, error) {
	if err := s.f.hit("ListHouseholdMembers"); err != nil {
		return nil, err
	}
	return s.Store.ListHouseholdMembers(ctx, id)
}

func (s faultStore) GetHousehold(ctx context.Context, id int64) (models.Household, error) {
	if err := s.f.hit("GetHousehold"); err != nil {
		return models.Household{}, err
	}
	return s.Store.GetHousehold(ctx, id)
}

// adminRig is a backend with the YOW tables, an administrator with a password and a session, and
// the internal API over HTTP.
type adminRig struct {
	t      *testing.T
	st     *sqlstore.Store
	reg    *yowstore.SQL
	mats   *matstore.SQL
	b      *Backend
	api    *apiclient.Client
	url    string
	srv    *httptest.Server
	faults *adminFaults
	admin  models.User
	cookie string
}

func newAdminRig(t *testing.T) *adminRig {
	t.Helper()
	ctx := context.Background()
	st, err := sqlstore.Open(ctx, sqlstore.DriverSQLite, "file:"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)", append(yowstore.Options(), matstore.Options()...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	reg := yowstore.NewSQL(st.DB(), st.Sealer())
	mats := matstore.NewSQL(st.DB(), st.Sealer())
	f := &adminFaults{calls: map[string]int{}, from: map[string]int{}}
	fs := faultStore{st, f}
	b, err := NewBackend(fs, testBody(fs), WithYOW(faultYow{reg, f}, faultYow{reg, f}), WithWSM02(mats, mats))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	b.DisableInternalBudget()
	b.SetServiceSecrets("current-secret-0123456789abcdef")
	srv := httptest.NewServer(b.InternalHandler())
	t.Cleanup(srv.Close)
	api, err := apiclient.New(srv.URL, nil, "current-secret-0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	r := &adminRig{t: t, st: st, reg: reg, mats: mats, b: b, api: api, url: srv.URL, srv: srv, faults: f}
	r.admin = r.user("root", true)
	return r
}

// user makes a user with a password; an administrator also gets a session, which is the rig's.
func (r *adminRig) user(name string, admin bool) models.User {
	r.t.Helper()
	ctx := context.Background()
	u, err := r.st.CreateUser(ctx, name)
	if err != nil {
		r.t.Fatal(err)
	}
	if admin {
		if err := r.st.SetUserRole(ctx, u.ID, models.RoleAdmin); err != nil {
			r.t.Fatal(err)
		}
		hash, _ := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
		if err := r.st.PutIdentity(ctx, models.Identity{UserID: u.ID, Provider: models.ProviderLocal, Subject: localSubject(u.ID), Secret: string(hash)}); err != nil {
			r.t.Fatal(err)
		}
		token := "root-session-token-0123456789abcdef"
		if err := r.st.CreateSession(ctx, hashToken(token), u.ID, "test", time.Now().Add(time.Hour)); err != nil {
			r.t.Fatal(err)
		}
		r.cookie = sessionCookie + "=" + token
	}
	u, _ = r.st.GetUser(ctx, u.ID)
	return u
}

func (r *adminRig) ctx() context.Context {
	return apiclient.WithRequest(context.Background(), apiclient.Request{Cookie: r.cookie, ClientIP: "203.0.113.7", Host: "dexa.example.com", Secure: true})
}

// home puts the scale in a household of these users, the first of them its owner.
func (r *adminRig) home(scaleID int64, owner models.User, members ...models.User) int64 {
	r.t.Helper()
	ctx := context.Background()
	h, err := r.st.CreateHousehold(ctx, models.Household{Name: "Home", CreatedBy: owner.ID}, owner.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, u := range members {
		if err := r.st.InviteHouseholdMember(ctx, r.admin.ID, models.HouseholdMember{HouseholdID: h.ID, UserID: u.ID, State: models.HouseholdMemberActive}); err != nil {
			r.t.Fatal(err)
		}
	}
	if err := r.st.BindSharedDevice(ctx, scaleID, h.ID); err != nil {
		r.t.Fatal(err)
	}
	return h.ID
}

// houseMember gives the user a place in the household of the scale, which the first one makes and owns.
func houseMember(t *testing.T, st *sqlstore.Store, scaleID, userID int64, state string) {
	t.Helper()
	ctx := context.Background()
	d, err := st.GetSharedDevice(ctx, scaleID)
	if err != nil {
		t.Fatal(err)
	}
	if d.HouseholdID == 0 {
		h, err := st.CreateHousehold(ctx, models.Household{Name: "Home", CreatedBy: userID}, userID)
		if err == nil {
			err = st.BindSharedDevice(ctx, scaleID, h.ID)
		}
		if err != nil || state != models.HouseholdMemberActive {
			t.Fatal(err, state)
		}
		return
	}
	members, err := st.ListHouseholdMembers(ctx, d.HouseholdID)
	if err != nil {
		t.Fatal(err)
	}
	owner := members[slices.IndexFunc(members, func(m models.HouseholdMember) bool { return m.Owner })].UserID
	if err := st.InviteHouseholdMember(ctx, owner, models.HouseholdMember{HouseholdID: d.HouseholdID, UserID: userID, State: state}); err != nil {
		t.Fatal(err)
	}
}

// record makes an enrolment record for a model.
func yowRecord(t *testing.T, model, mac string, edit func(map[string]any)) json.RawMessage {
	t.Helper()
	m, ok := devicemodel.Lookup(model)
	if !ok {
		t.Fatal(model)
	}
	names := map[string]string{"WBS06": "Body", "WS30": "WS-30", "WS50": "WS-50", "WBS04": "Body Cardio", "WBS05": "Body+", "WBS05S": "Body+", "WBS13": "Body Smart", "WBS08": "Body Scan"}
	rec := map[string]any{
		"format": m.ExportFormat, "model": m.YOWKey, "name": names[m.Name], "mac": mac, "session_secret": "0123456789abcdef",
		"hardware_version": 0xffffff, "bootloader_version": m.Bootloader, "firmware_version": m.EnrolledFirmware[0],
		"rescue_version": 0xffffff, "captured_at": time.Now().Unix() - 5,
	}
	if m.Classic() {
		rec["hardware_version"] = 1
	}
	if edit != nil {
		edit(rec)
	}
	b, _ := json.Marshal(rec)
	return b
}

func (r *adminRig) enroll(model, mac, label string) apiclient.YOWScale {
	r.t.Helper()
	res, err := r.api.AdminYOWEnroll(r.ctx(), apiclient.YOWEnrollForm{Device: yowRecord(r.t, model, mac, nil), Label: label, TimeZone: "Europe/Amsterdam"})
	if err != nil || res.Scale == nil {
		r.t.Fatalf("enrol: %+v %v", res, err)
	}
	return *res.Scale
}

func TestAdminEnrolsListsAndNeverReturnsTheSecret(t *testing.T) {
	r := newAdminRig(t)
	got := r.enroll("WBS13", "02:00:00:00:00:01", "Bathroom")
	if got.Label != "Bathroom" || got.Model != "WBS13" || got.Transport != "ble" || got.MAC != "020000000001" || !got.Enabled ||
		got.TimeZone != "Europe/Amsterdam" || got.NeedsCapture || got.Capture.State != "" || len(got.Slots) != 0 || got.Firmware != 100 {
		t.Fatalf("%+v", got)
	}
	bedroom := r.enroll("WBS06", "02:00:00:00:00:02", "")
	if bedroom.Label != "Body (WBS06)" || bedroom.Capture.State != "pending" || !bedroom.NeedsCapture {
		t.Fatalf("%+v", bedroom)
	}
	battery := 80
	if err := r.st.TouchSharedDevice(context.Background(), got.ID, &battery, time.Date(2026, 12, 1, 8, 30, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	list, err := r.api.AdminYOWScales(r.ctx())
	if err != nil || len(list) != 2 || list[0].LastSeen != "2026-12-01 08:30" || list[0].Battery == nil || *list[0].Battery != 80 {
		t.Fatal(list, err)
	}
	// The secret is sealed in the database and is nowhere in what the API answers.
	if sc, err := r.reg.ScaleByDevice(context.Background(), got.ID); err != nil || sc.Secret != "0123456789abcdef" {
		t.Fatal(sc, err)
	}
	raw, _ := json.Marshal(list)
	if strings.Contains(string(raw), "0123456789abcdef") {
		t.Fatalf("the secret is in the list: %s", raw)
	}
	// Enrolling the same MAC again updates the scale in place and keeps its label and settings.
	res, err := r.api.AdminYOWEnroll(r.ctx(), apiclient.YOWEnrollForm{Device: yowRecord(t, "WBS13", "020000000001", func(m map[string]any) { m["session_secret"] = "fedcba9876543210" })})
	if err != nil || res.Scale == nil || res.Scale.ID != got.ID || res.Scale.Label != "Bathroom" || res.Scale.TimeZone != "Europe/Amsterdam" || !strings.Contains(res.Message, "already known") {
		t.Fatal(res, err)
	}
	if sc, _ := r.reg.ScaleByDevice(context.Background(), got.ID); sc.Secret != "fedcba9876543210" {
		t.Fatal("the secret was not replaced")
	}
	if list, _ = r.api.AdminYOWScales(r.ctx()); len(list) != 2 {
		t.Fatal(len(list))
	}
	events, _ := r.st.ListAuditEvents(context.Background(), store.AuditFilter{})
	var enrolled int
	for _, e := range events {
		if e.Action == auditYowEnroll {
			enrolled++
			if strings.Contains(e.Detail, "0123456789abcdef") || strings.Contains(e.Detail, "fedcba") {
				t.Fatal("a secret in the audit log")
			}
		}
	}
	if enrolled != 3 {
		t.Fatalf("%d enrol events", enrolled)
	}
}

func TestEnrolmentRefusalsAreMessagesAndAWrongPasswordIsRefused(t *testing.T) {
	r := newAdminRig(t)
	good := yowRecord(t, "WBS13", "02:00:00:00:00:01", nil)
	for name, f := range map[string]apiclient.YOWEnrollForm{
		"long label":   {Device: good, Label: strings.Repeat("x", 65)},
		"control":      {Device: good, Label: "a\x07b"},
		"bad zone":     {Device: good, TimeZone: "Mars/Base"},
		"local zone":   {Device: good, TimeZone: "Local"},
		"bad record":   {Device: json.RawMessage(`{"format":"x"}`)},
		"not an obj":   {Device: json.RawMessage(`"x"`)},
		"missing body": {},
	} {
		res, err := r.api.AdminYOWEnroll(r.ctx(), f)
		if name == "missing body" {
			if err == nil && res.Message == "" {
				t.Errorf("%s: %+v", name, res)
			}
			continue
		}
		if err != nil || res.Scale != nil || res.Message == "" {
			t.Errorf("%s: %+v %v", name, res, err)
		}
	}
	if list, _ := r.api.AdminYOWScales(r.ctx()); len(list) != 0 {
		t.Fatal("a scale exists after refusals", list)
	}
}

func TestOnlyAnAdministratorWithTheYowTablesCanManageScales(t *testing.T) {
	r := newAdminRig(t)
	anon := apiclient.WithRequest(context.Background(), apiclient.Request{ClientIP: "203.0.113.7"})
	if _, err := r.api.AdminYOWScales(anon); !apiclient.IsCode(err, apiclient.CodeUnauthorized) {
		t.Fatalf("anonymous: %v", err)
	}
	bob := r.user("bob", false)
	token := "bob-session-token-0123456789abcdef0"
	if err := r.st.CreateSession(context.Background(), hashToken(token), bob.ID, "test", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	as := apiclient.WithRequest(context.Background(), apiclient.Request{Cookie: sessionCookie + "=" + token, ClientIP: "203.0.113.7"})
	if _, err := r.api.AdminYOWScales(as); !apiclient.IsCode(err, apiclient.CodeForbidden) {
		t.Fatalf("user: %v", err)
	}
	// A backend without the YOW tables has no such routes.
	t.Run("without the tables", func(t *testing.T) {
		bs, _, ck := newInternalServer(t)
		c := splitClient(t, bs)
		ctx := apiclient.WithRequest(context.Background(), apiclient.Request{Cookie: sessionCookie + "=" + ck.Value, ClientIP: "203.0.113.7", Host: "dexa.example.com", Secure: true})
		if _, err := c.AdminYOWScales(ctx); !apiclient.IsCode(err, apiclient.CodeNotFound) {
			t.Fatalf("without YOW: %v", err)
		}
	})
}

func TestAdminSavesAScaleAndSwitchesItOff(t *testing.T) {
	r := newAdminRig(t)
	sc := r.enroll("WBS13", "02:00:00:00:00:01", "Bathroom")
	if err := r.reg.CreateSession(context.Background(), yowstore.Session{TokenHash: "h1", DeviceID: sc.ID, AddrKey: "a", ExpiresAt: time.Now().Add(time.Hour)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	res, err := r.api.AdminYOWSaveScale(r.ctx(), sc.ID, apiclient.YOWScaleForm{Label: " Kitchen ", TimeZone: "Europe/Berlin", Enabled: false})
	if err != nil || !strings.Contains(res.Message, "saved") {
		t.Fatal(res, err)
	}
	dev, _ := r.st.GetSharedDevice(context.Background(), sc.ID)
	if dev.Label != "Kitchen" || dev.TimeZone != "Europe/Berlin" || dev.Enabled {
		t.Fatalf("%+v", dev)
	}
	if _, err := r.reg.Session(context.Background(), "h1", time.Now()); !errors.Is(err, yowstore.ErrNotFound) {
		t.Fatal("a disabled scale kept its session", err)
	}
	for name, f := range map[string]apiclient.YOWScaleForm{
		"no label": {TimeZone: "Europe/Berlin"}, "long label": {Label: strings.Repeat("x", 65)}, "bad zone": {Label: "x", TimeZone: "Nowhere"},
	} {
		if res, err := r.api.AdminYOWSaveScale(r.ctx(), sc.ID, f); err != nil || strings.Contains(res.Message, "saved") {
			t.Errorf("%s: %+v %v", name, res, err)
		}
	}
	if dev, _ = r.st.GetSharedDevice(context.Background(), sc.ID); dev.Label != "Kitchen" {
		t.Fatal("a refused change was applied")
	}
	if _, err := r.api.AdminYOWSaveScale(r.ctx(), 9999, apiclient.YOWScaleForm{Label: "x"}); !apiclient.IsCode(err, apiclient.CodeNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	if code, _, err := r.rawDo("POST", "/admin/yow/scales/"+strconv.FormatInt(sc.ID, 10), "{"); err != nil || code != 400 {
		t.Fatal(code, err)
	}
	if code, _, err := r.rawDo("POST", "/admin/yow/scales/abc", "{}"); err != nil || code != 404 {
		t.Fatal(code, err)
	}
}

// rawDo sends a request to the internal API as the administrator and returns the status.
func (r *adminRig) rawDo(method, path, body string) (int, string, error) {
	req, _ := http.NewRequest(method, r.url+apiclient.Prefix+path, strings.NewReader(body))
	req.Header.Set(apiclient.HeaderService, "current-secret-0123456789abcdef")
	req.Header.Set(apiclient.HeaderCookie, r.cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	var sb strings.Builder
	b := make([]byte, 4096)
	for {
		n, e := resp.Body.Read(b)
		sb.Write(b[:n])
		if e != nil {
			break
		}
	}
	return resp.StatusCode, sb.String(), nil
}

func (y faultYow) SetCaptured(ctx context.Context, id int64, text string, at time.Time) error {
	if err := y.f.hit("SetCaptured"); err != nil {
		return err
	}
	return y.YOWStore.SetCaptured(ctx, id, text, at)
}
