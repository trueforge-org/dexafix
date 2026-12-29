package mainbackend

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	"github.com/trueforge-org/dexafix/pkg/store/valkeystate"
	scalebackend "github.com/trueforge-org/dexafix/pkg/withings/backend"
	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
	"github.com/trueforge-org/dexafix/pkg/workers/builtin"

	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

// yowCert makes a self-signed certificate: kind is "p256", "p384" or "rsa"; names are its DNS names.
func yowCert(t *testing.T, kind string, names ...string) (certPEM, keyPEM string) {
	t.Helper()
	var priv any
	var pub any
	switch kind {
	case "p384":
		k, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		priv, pub = k, &k.PublicKey
	case "rsa":
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		priv, pub = k, &k.PublicKey
	default:
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		priv, pub = k, &k.PublicKey
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "yow.example"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true, DNSNames: names,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
}

// ---- faults ----

// yowFaults fails the store calls of the YOW ports that a test names (see flakyStore.failOn).
type yowFaults struct {
	*flakyStore
	missing map[int64]bool // GetUser answers "not found" for these
}

func (f *yowFaults) GetSharedDevice(ctx context.Context, id int64) (models.SharedDevice, error) {
	if f.fails("GetSharedDevice") {
		return models.SharedDevice{}, errFlaky
	}
	return f.Store.GetSharedDevice(ctx, id)
}

func (f *yowFaults) ListHouseholdMembers(ctx context.Context, id int64) ([]models.HouseholdMember, error) {
	if f.fails("ListHouseholdMembers") {
		return nil, errFlaky
	}
	return f.Store.ListHouseholdMembers(ctx, id)
}

func (f *yowFaults) GetUser(ctx context.Context, id int64) (models.User, error) {
	if f.fails("GetUser") {
		return models.User{}, errFlaky
	}
	if f.missing[id] {
		return models.User{}, store.ErrNotFound
	}
	return f.Store.GetUser(ctx, id)
}

func (f *yowFaults) AddUnattributedRef(ctx context.Context, ref models.UnattributedRef) error {
	if f.fails("AddUnattributedRef") {
		return errFlaky
	}
	return f.Store.AddUnattributedRef(ctx, ref)
}

func (f *yowFaults) AddAuditEvent(ctx context.Context, e *models.AuditEvent) error {
	if f.fails("AddAuditEvent") {
		return errFlaky
	}
	return f.Store.AddAuditEvent(ctx, e)
}

func (f *yowFaults) TouchWorker(ctx context.Context, id string, kinds []string, version string, at time.Time) error {
	if f.fails("TouchWorker") {
		return errFlaky
	}
	return f.Store.TouchWorker(ctx, id, kinds, version, at)
}

// faultReg and faultState fail the YOW tables' calls that a test names.
type faultReg struct {
	yowstore.Registry
	fail map[string]bool
}

func (f *faultReg) SlotsOfUser(ctx context.Context, id int64) ([]yowstore.Slot, error) {
	if f.fail["SlotsOfUser"] {
		return nil, errFlaky
	}
	return f.Registry.SlotsOfUser(ctx, id)
}

func (f *faultReg) ListSlots(ctx context.Context, id int64) ([]yowstore.Slot, error) {
	if f.fail["ListSlots"] {
		return nil, errFlaky
	}
	return f.Registry.ListSlots(ctx, id)
}

func (f *faultReg) UpdateSlots(ctx context.Context, id int64, change func([]yowstore.Slot) ([]yowstore.Slot, error)) error {
	if f.fail["UpdateSlots"] {
		return errors.New("broken")
	}
	return f.Registry.UpdateSlots(ctx, id, change)
}

func (f *faultReg) ReplaceSlots(ctx context.Context, id int64, s []yowstore.Slot) error {
	if f.fail["ReplaceSlots"] {
		return errFlaky
	}
	return f.Registry.ReplaceSlots(ctx, id, s)
}

func (f *faultReg) PurgeInvitations(ctx context.Context, now time.Time) (int64, error) {
	if f.fail["PurgeInvitations"] {
		return 0, errFlaky
	}
	return f.Registry.PurgeInvitations(ctx, now)
}

type faultState struct {
	yowstore.State
	fail bool
}

func (f *faultState) PurgeExpired(ctx context.Context, now time.Time, ttl time.Duration) (int64, error) {
	if f.fail {
		return 0, errFlaky
	}
	return f.State.PurgeExpired(ctx, now, ttl)
}

type yowEnv struct {
	b   *Backend
	f   *yowFaults
	st  *sqlstore.Store
	reg *yowstore.SQL
	fr  *faultReg
	fs  *faultState
}

// newYowEnv is a backend with the YOW tables over a store and registry that a test can make fail.
func newYowEnv(t *testing.T) *yowEnv {
	t.Helper()
	st, err := sqlstore.Open(context.Background(), sqlstore.DriverSQLite, "file:"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)", append(yowstore.Options(), matstore.Options()...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := &yowEnv{st: st, reg: yowstore.NewSQL(st.DB(), st.Sealer())}
	mats := matstore.NewSQL(st.DB(), st.Sealer())
	e.f = &yowFaults{flakyStore: &flakyStore{Store: st}}
	e.fr = &faultReg{Registry: e.reg, fail: map[string]bool{}}
	e.fs = &faultState{State: e.reg}
	e.b, err = NewBackend(e.f, testBody(st), WithYOW(e.fr, e.fs), WithWSM02(mats, mats))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.b.Close)
	return e
}

func (e *yowEnv) device(t *testing.T) models.SharedDevice {
	t.Helper()
	d, err := e.st.CreateSharedDevice(context.Background(), models.SharedDevice{Kind: "yow-scale", Label: "Hall", TimeZone: "Europe/Amsterdam", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func (e *yowEnv) member(t *testing.T, d models.SharedDevice, name, state string) models.User {
	t.Helper()
	u, err := e.st.CreateUser(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	houseMember(t, e.st, d.ID, u.ID, state)
	return u
}

func yowSave(t *testing.T, b *Backend, f apiclient.YOWForm) (int, string) {
	t.Helper()
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	b.internalAdminSaveYow(rec, httptest.NewRequest("POST", "/internal/v1/admin/yow/settings", bytes.NewReader(raw)), models.User{})
	var res apiclient.AdminResult
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	return rec.Code, res.Message
}

// ---- the YOW settings ----

func TestTheYowSettingsAreSavedShownAndClearedAndABadValueChangesNothing(t *testing.T) {
	e := newYowEnv(t)
	ctx := context.Background()
	good, goodKey := yowCert(t, "p256", "yow.example")
	form := apiclient.YOWForm{Enabled: true, BindAddress: true, Host: " yow.example:8443 ", PublicOrigin: "https://yow.example/", CertPEM: good, KeyPEM: goodKey}
	if code, msg := yowSave(t, e.b, form); code != 200 || !strings.Contains(msg, "saved") {
		t.Fatalf("a valid save: %d %q", code, msg)
	}
	y := e.b.cfg().yow
	if !y.enabled || !y.bind || y.host != "yow.example:8443" || y.origin != "https://yow.example" || y.cert == "" || y.key == "" {
		t.Fatalf("settings in force: %+v", y)
	}
	v := e.b.yowView()
	if !v.Available || !v.CertSaved || !strings.Contains(v.CertInfo, "expires") || v.Host != "yow.example:8443" || v.PublicOrigin != "https://yow.example" {
		t.Fatalf("view: %+v", v)
	}

	t.Run("the gateway's config carries the certificate and the trusted proxies", func(t *testing.T) {
		if err := e.st.PutSetting(ctx, settingTrustedProxies, "10.0.0.0/8"); err != nil {
			t.Fatal(err)
		}
		if err := e.b.ReloadSettings(ctx); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		e.b.yowConfig(rec, httptest.NewRequest("GET", "/internal/v1/yow/config", nil))
		var cfg struct {
			Enabled        bool     `json:"enabled"`
			Host           string   `json:"host"`
			TLSCert        string   `json:"tls_cert"`
			TrustedProxies []string `json:"trusted_proxies"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &cfg); err != nil || !cfg.Enabled || cfg.Host != "yow.example:8443" || cfg.TLSCert == "" || len(cfg.TrustedProxies) != 1 {
			t.Fatalf("config %s (%v)", rec.Body.String(), err)
		}
	})

	t.Run("saving without a certificate keeps the saved one", func(t *testing.T) {
		if code, _ := yowSave(t, e.b, apiclient.YOWForm{Enabled: true}); code != 200 {
			t.Fatal(code)
		}
		if y := e.b.cfg().yow; y.cert == "" || y.host != "" || y.bind {
			t.Fatalf("%+v", y)
		}
	})

	refused := []struct {
		name string
		form apiclient.YOWForm
		want string
	}{
		{"a host with a scheme", apiclient.YOWForm{Host: "https://yow.example"}, "YOW host"},
		{"a host that is too long", apiclient.YOWForm{Host: strings.Repeat("a", 254)}, "YOW host"},
		{"an origin that is not a URL", apiclient.YOWForm{PublicOrigin: "ftp://yow.example"}, "public origin"},
		{"an origin with a path", apiclient.YOWForm{PublicOrigin: "https://yow.example/x"}, "public origin"},
		{"an origin on another host than the YOW host", apiclient.YOWForm{Host: "yow.example:8443", PublicOrigin: "https://other.example"}, "same host name"},
		{"a certificate without its key", apiclient.YOWForm{CertPEM: good}, "YOW certificate"},
		{"a key without its certificate", apiclient.YOWForm{KeyPEM: goodKey}, "YOW certificate"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			if code, msg := yowSave(t, e.b, tc.form); code != 200 || !strings.Contains(msg, tc.want) {
				t.Fatalf("%d %q", code, msg)
			}
			if !e.b.cfg().yow.enabled {
				t.Fatal("a refused save changed the settings")
			}
		})
	}

	unfit := []struct {
		name, kind string
		names      []string
	}{
		{"an RSA certificate", "rsa", []string{"yow.example"}},
		{"a P-384 certificate", "p384", []string{"yow.example"}},
	}
	big := make([]string, 120)
	for i := range big {
		big[i] = fmt.Sprintf("host-%03d-%s.example", i, strings.Repeat("x", 40))
	}
	unfit = append(unfit, struct {
		name, kind string
		names      []string
	}{"a certificate whose handshake record is over 4096 bytes", "p256", big})
	for _, tc := range unfit {
		t.Run(tc.name, func(t *testing.T) {
			c, k := yowCert(t, tc.kind, tc.names...)
			code, msg := yowSave(t, e.b, apiclient.YOWForm{Enabled: true, CertPEM: c, KeyPEM: k})
			if code != 200 || !(strings.Contains(msg, "cannot be used for a scale") || strings.Contains(msg, "does not suit a scale")) {
				t.Fatalf("%d %q", code, msg)
			}
			if e.b.cfg().yow.cert != strings.TrimSpace(good) {
				t.Fatal("an unfit certificate replaced the saved one")
			}
		})
	}

	t.Run("a stored certificate that no longer parses is shown with its error", func(t *testing.T) {
		if err := e.st.PutSetting(ctx, settingYowCert, "not a certificate"); err != nil {
			t.Fatal(err)
		}
		if err := e.b.ReloadSettings(ctx); err != nil {
			t.Fatal(err)
		}
		if v := e.b.yowView(); !v.CertSaved || v.CertInfo == "" || strings.Contains(v.CertInfo, "expires") {
			t.Fatalf("%+v", v)
		}
	})

	t.Run("clearing removes the certificate and the key", func(t *testing.T) {
		if code, _ := yowSave(t, e.b, apiclient.YOWForm{Enabled: true, ClearCert: true, CertPEM: good, KeyPEM: goodKey}); code != 200 {
			t.Fatal(code)
		}
		if y := e.b.cfg().yow; y.cert != "" || y.key != "" {
			t.Fatalf("%+v", y)
		}
		rec := httptest.NewRecorder()
		e.b.yowConfig(rec, httptest.NewRequest("GET", "/internal/v1/yow/config", nil))
		if strings.Contains(rec.Body.String(), "BEGIN") {
			t.Fatal("the config still carries a certificate")
		}
	})
}

func TestTheYowSettingsFailCleanlyWhenTheRequestOrTheStoreIsBad(t *testing.T) {
	e := newYowEnv(t)
	rec := httptest.NewRecorder()
	e.b.internalAdminSaveYow(rec, httptest.NewRequest("POST", "/x", strings.NewReader("{")), models.User{})
	if rec.Code != 400 {
		t.Fatalf("a bad body: %d", rec.Code)
	}
	e.f.failOn("PutSetting:yow_host")
	if code, _ := yowSave(t, e.b, apiclient.YOWForm{Host: "a.example"}); code != 500 {
		t.Fatalf("a setting that cannot be written: %d", code)
	}
	for _, name := range []string{"GetSetting:yow_enabled", "GetSetting:yow_tls_key"} {
		e.f.heal()
		e.f.failOn(name)
		if code, _ := yowSave(t, e.b, apiclient.YOWForm{Host: "a.example"}); code != 500 {
			t.Fatalf("settings that cannot be read back (%s): %d", name, code)
		}
	}
}

func TestABackendWithoutTheYowTablesHasNoYowSettingsAndNothingToPurge(t *testing.T) {
	st, err := sqlstore.Open(context.Background(), sqlstore.DriverSQLite, "file:"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	b, err := NewBackend(st, testBody(st))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	if code, _ := yowSave(t, b, apiclient.YOWForm{}); code != 404 {
		t.Fatalf("saving: %d", code)
	}
	if v := b.yowView(); v.Available {
		t.Fatalf("%+v", v)
	}
	b.purgeYow(context.Background(), time.Now())
	b.yowRemoveUser(context.Background(), 1)
}

// ---- the gateway's endpoints ----

func TestTheYowEndpointsRefuseBadInputAndReportStoreFailures(t *testing.T) {
	e := newYowEnv(t)
	ctx := context.Background()
	call := func(h http.HandlerFunc, body string) int {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest("POST", "/x", strings.NewReader(body)))
		return rec.Code
	}
	if code := call(e.b.yowScale, `{}`); code != 404 {
		t.Errorf("a scale call while YOW is off: %d", code)
	}
	if err := e.st.PutSetting(ctx, settingYowEnabled, valueEnabled); err != nil {
		t.Fatal(err)
	}
	if err := e.b.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if code := call(e.b.yowScale, `{`); code != 400 {
		t.Errorf("a scale call that is not JSON: %d", code)
	}
	for name, body := range map[string]string{
		"not JSON": `{`, "an address that is too long": `{"addr":"` + strings.Repeat("a", 129) + `"}`,
		"a version that is too long": `{"version":"` + strings.Repeat("v", 65) + `"}`,
	} {
		if code := call(e.b.yowHeartbeat, body); code != 400 {
			t.Errorf("a heartbeat with %s: %d", name, code)
		}
	}
	e.f.failOn("TouchWorker")
	if code := call(e.b.yowHeartbeat, `{"addr":"1.2.3.4","version":"v"}`); code != 500 {
		t.Errorf("a heartbeat the store cannot take: %d", code)
	}
}

func TestTheDailyQuotaCountsPerKeyAndStartsAgainAfterTheWindow(t *testing.T) {
	q := &windowQuota{counts: map[string]*windowCount{}}
	ctx := context.Background()
	if !q.Allow(ctx, "a", 1, 2, time.Hour) || !q.Allow(ctx, "a", 1, 2, time.Hour) || q.Allow(ctx, "a", 1, 2, time.Hour) {
		t.Fatal("the quota of two did not stop the third")
	}
	if !q.Allow(ctx, "b", 2, 2, time.Hour) {
		t.Fatal("another key shares the count")
	}
	if q.Allow(ctx, "c", 3, 2, time.Hour) {
		t.Fatal("a batch over the quota was allowed")
	}
	// Giving back makes room again, and never goes below nothing.
	q.Allow(ctx, "a", -10, 2, time.Hour)
	if !q.Allow(ctx, "a", 2, 2, time.Hour) || q.Allow(ctx, "a", 1, 2, time.Hour) {
		t.Fatal("what was given back is not the whole quota")
	}
	time.Sleep(3 * time.Millisecond)
	if !q.Allow(ctx, "a", 1, 2, time.Millisecond) {
		t.Fatal("the window did not start again")
	}
}

// ---- the adapters ----

func TestTheYowMembersPortMapsDevicesAndActiveMembersAndPassesErrors(t *testing.T) {
	e := newYowEnv(t)
	ctx := context.Background()
	m := yowMembers{e.b}
	d := e.device(t)
	if got, err := m.Device(ctx, d.ID); err != nil || got.ID != d.ID || got.Label != "Hall" || !got.Enabled {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := m.Device(ctx, 9999); !errors.Is(err, yowstore.ErrNotFound) {
		t.Fatalf("an unknown device: %v", err)
	}
	e.f.failOn("GetSharedDevice")
	if _, err := m.Device(ctx, d.ID); !errors.Is(err, errFlaky) {
		t.Fatalf("a store failure: %v", err)
	}
	e.f.heal()

	plain := e.member(t, d, "plain", models.HouseholdMemberActive) // no name, height or birth date
	full := e.member(t, d, "full", models.HouseholdMemberActive)
	h := 165.5
	birth := time.Date(1990, 2, 3, 0, 0, 0, 0, time.UTC)
	if err := e.st.UpdateUserProfile(ctx, full.ID, "full", "Ann", "Test", "", &h); err != nil {
		t.Fatal(err)
	}
	if err := e.st.UpdateUserBirthDate(ctx, full.ID, &birth); err != nil {
		t.Fatal(err)
	}
	if err := e.st.UpdateUserSex(ctx, full.ID, models.SexFemale); err != nil {
		t.Fatal(err)
	}
	gone := e.member(t, d, "gone", models.HouseholdMemberActive)
	e.member(t, d, "pending", models.HouseholdMemberPending)
	e.f.missing = map[int64]bool{gone.ID: true}
	got, err := m.Active(ctx, d.ID)
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	byID := map[int64]scalebackend.Member{got[0].UserID: got[0], got[1].UserID: got[1]}
	if p := byID[plain.ID]; p.Name != "plain" || p.HeightCM != 0 || p.Birth != "" || p.Sex != 0 {
		t.Errorf("plain: %+v", p)
	}
	if f := byID[full.ID]; f.Name != "Ann Test" || f.HeightCM != 165.5 || f.Birth != "1990-02-03" || f.Sex != 1 {
		t.Errorf("full: %+v", f)
	}
	e.f.missing = nil
	e.f.failOn("GetUser")
	if _, err := m.Active(ctx, d.ID); !errors.Is(err, errFlaky) {
		t.Errorf("a user that cannot be read: %v", err)
	}
	e.f.heal()
	e.f.failOn("ListHouseholdMembers")
	if _, err := m.Active(ctx, d.ID); !errors.Is(err, errFlaky) {
		t.Errorf("members that cannot be listed: %v", err)
	}
}

func TestTheYowReadingsPortReconcilesParksAndFindsTheLatestWeightAndPassesErrors(t *testing.T) {
	e := newYowEnv(t)
	ctx := context.Background()
	r := yowReadings{e.b}
	d := e.device(t)
	u := e.member(t, d, "alex", models.HouseholdMemberActive)
	if err := r.Healthy(ctx); err != nil {
		t.Fatal(err)
	}
	kg := func(v float64) *float64 { return &v }
	ext := func(s string) *string { return &s }
	now := time.Now().UTC().Truncate(time.Second)
	req := bodyapi.ReconcileRequest{Source: models.SourceYOW, DeviceRef: scalebackend.DeviceRef(d.ID), Fetched: []models.ScaleReading{
		{MeasuredAt: now.Add(-48 * time.Hour), WeightKg: kg(80), Source: models.SourceYOW, Method: models.MethodScale, ExternalID: ext("a")},
		{MeasuredAt: now.Add(-24 * time.Hour), WeightKg: kg(81), Source: models.SourceYOW, Method: models.MethodScale, ExternalID: ext("b")},
		{MeasuredAt: now.Add(-72 * time.Hour), WeightKg: kg(79), Source: models.SourceYOW, Method: models.MethodScale, ExternalID: ext("c")},
		{MeasuredAt: now.Add(-96 * time.Hour), Source: models.SourceYOW, Method: models.MethodScale, ExternalID: ext("d")}, // no weight
	}}
	if res, err := r.Reconcile(ctx, u.ID, req); err != nil || res.Imported != 4 {
		t.Fatalf("%+v %v", res, err)
	}
	if w, at, ok, err := r.LatestWeight(ctx, u.ID); err != nil || !ok || w != 81 || !at.Equal(now.Add(-24*time.Hour)) {
		t.Fatalf("latest: %v %v %v %v", w, at, ok, err)
	}
	if _, err := r.Reconcile(ctx, 99999, req); err == nil {
		t.Error("a user that is not there")
	}
	if _, _, _, err := r.LatestWeight(ctx, 99999); err == nil {
		t.Error("the weight of a user that is not there")
	}

	in := bodyapi.UnattributedInput{MeasuredAt: now, Group: models.UnattributedGroup{Reading: &models.ScaleReading{MeasuredAt: now, WeightKg: kg(70), Source: models.SourceYOW, Method: models.MethodScale, ExternalID: ext("u1")}, Reason: "ambiguous"}}
	if err := r.Unattributed(ctx, d.ID, in, []int64{u.ID}); err != nil {
		t.Fatal(err)
	}
	e.f.failOn("AddUnattributedRef")
	in.Group.Reading.ExternalID = ext("u2")
	if err := r.Unattributed(ctx, d.ID, in, nil); !errors.Is(err, errFlaky) {
		t.Errorf("a pointer that cannot be stored: %v", err)
	}
	e.f.heal()

	good := e.b.body
	e.b.body = bodyService{c: bodyDown(t)}
	defer func() { e.b.body = good }()
	if err := r.Unattributed(ctx, d.ID, in, nil); err == nil {
		t.Error("the body service is down")
	}
	if _, _, _, err := r.LatestWeight(ctx, u.ID); err == nil {
		t.Error("the body service is down: the weight")
	}
	if _, err := r.Reconcile(ctx, u.ID, req); err == nil {
		t.Error("the body service is down: reconcile")
	}
	if err := r.Healthy(ctx); err == nil {
		t.Error("the body service is down: health")
	}
}

func TestTheYowAuditPortWritesOnceForNoisyEventsAndSurvivesAStoreFailure(t *testing.T) {
	e := newYowEnv(t)
	a := yowAudit{e.b}
	ctx := context.Background()
	ev := scalebackend.Event{Action: scalebackend.AuditLoginFailed, DeviceID: 7, Addr: "1.2.3.4", Detail: "x"}
	a.Record(ctx, ev)
	a.Record(ctx, ev) // the same address again: left out
	if n := e.f.called("AddAuditEvent"); n != 1 {
		t.Fatalf("%d audit writes for a repeated noisy event", n)
	}
	// IPv6 addresses of one /64 are one source, whichever scale they name.
	for i, addr := range []string{"2001:db8::1", "2001:db8::2", "2001:db8::ffff:1"} {
		a.Record(ctx, scalebackend.Event{Action: scalebackend.AuditLoginFailed, DeviceID: int64(i), Addr: addr})
	}
	if n := e.f.called("AddAuditEvent"); n != 2 {
		t.Fatalf("%d audit writes after three addresses of one /64", n)
	}
	e.f.failOn("AddAuditEvent")
	a.Record(ctx, scalebackend.Event{Action: scalebackend.AuditUpload, DeviceID: 7, Addr: "1.2.3.4"})
	if n := e.f.called("AddAuditEvent"); n != 3 {
		t.Fatalf("%d audit writes", n)
	}
}

// ---- maintenance and user deletion ----

func TestTheMaintenanceSweepPurgesYowStateAndLogsAFailureOfEitherTable(t *testing.T) {
	e := newYowEnv(t)
	ctx := context.Background()
	e.b.purgeSharedDevices(ctx)
	e.fs.fail = true
	e.b.purgeYow(ctx, time.Now())
	e.fs.fail = false
	e.fr.fail["PurgeInvitations"] = true
	e.b.purgeYow(ctx, time.Now())
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	e.fs.fail = true
	e.b.purgeYow(cancelled, time.Now()) // a stopping server logs nothing
}

func TestADeletedUserIsTakenOffEveryScaleAndALookupFailureIsSurvived(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	ctx := context.Background()
	alex := r.member("alex", 17, "ALX")
	bob := r.member("bob", 18, "BOB")
	r.b.yowRemoveUser(ctx, alex.ID)
	slots, err := r.reg.ListSlots(ctx, r.dev.ID)
	if err != nil || len(slots) != 1 || slots[0].UserID != bob.ID {
		t.Fatalf("%+v %v", slots, err)
	}
	r.b.yowRemoveUser(ctx, 99999) // no slots: nothing happens

	e := newYowEnv(t)
	d := e.device(t)
	u := e.member(t, d, "carol", models.HouseholdMemberActive)
	if err := e.reg.UpsertScale(ctx, yowstore.Scale{DeviceID: d.ID, MAC: "24E42F000001", Model: string(scalesim.WBS13), Secret: flowSecret, FirmwareVersion: 103, OwnerHost: "yow.example", OwnerTransport: "http"}); err != nil {
		t.Fatal(err)
	}
	if err := e.reg.ReplaceSlots(ctx, d.ID, []yowstore.Slot{{DeviceID: d.ID, YOWUserID: 5, UserID: u.ID, ShortName: "CAR", Screens: "2,1,3"}}); err != nil {
		t.Fatal(err)
	}
	for _, call := range []string{"SlotsOfUser", "UpdateSlots"} {
		e.fr.fail = map[string]bool{call: true}
		e.b.yowRemoveUser(ctx, u.ID)
		if s, _ := e.reg.ListSlots(ctx, d.ID); len(s) != 1 {
			t.Fatalf("%s failed and the slot is gone", call)
		}
	}
	e.fr.fail = nil
	e.b.yowRemoveUser(ctx, u.ID)
	if s, _ := e.reg.ListSlots(ctx, d.ID); len(s) != 0 {
		t.Fatalf("%+v", s)
	}
}

// ---- end to end ----

func TestAScaleKeepsWorkingWithTheBindAddressOnAndWithTheStateInValkey(t *testing.T) {
	skipInSplit(t)
	mr := miniredis.RunT(t)
	vs, err := valkeystate.Open(context.Background(), "redis://"+mr.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(vs.Close)
	inValkey := func(b *Backend) {
		st := b.store.(*sqlstore.Store)
		mats := matstore.NewSQL(st.DB(), st.Sealer())
		WithYOW(yowstore.NewSQL(st.DB(), st.Sealer()), yowstore.NewValkey(vs.Raw()))(b)
		WithWSM02(mats, matstore.NewValkey(vs.Raw()))(b)
	}
	r := newYowRig(t, scalesim.WBS13, inValkey)
	alex := r.member("alex", 17, "ALX")
	if code, msg := yowSave(t, r.b, apiclient.YOWForm{Enabled: true, BindAddress: true}); code != 200 || !strings.Contains(msg, "saved") {
		t.Fatalf("%d %q", code, msg)
	}
	if !r.b.cfg().yow.bind {
		t.Fatal("the bind address is not in force")
	}
	if res := r.run(scalesim.WBS13, scalesim.Scenario{Steps: []scalesim.Step{{Kind: scalesim.StepLogin}, {Kind: scalesim.StepUpload, User: 17}}}); res.Err() != nil {
		t.Fatal(res.Err())
	}
	if n := len(r.readings(alex)); n != 1 {
		t.Fatalf("%d readings", n)
	}
	if len(mr.Keys()) == 0 {
		t.Fatal("nothing of the scale session is in Valkey")
	}
}

func TestTheAdminPageSavesTheYowSettingsThroughTheFrontendAndRefusesWithoutTheTables(t *testing.T) {
	skipInSplit(t)
	st, err := sqlstore.Open(context.Background(), sqlstore.DriverSQLite, "file:"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)", append(yowstore.Options(), matstore.Options()...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.PutSetting(context.Background(), settingSignup, valueEnabled); err != nil {
		t.Fatal(err)
	}
	reg := yowstore.NewSQL(st.DB(), st.Sealer())
	mats := matstore.NewSQL(st.DB(), st.Sealer())
	srv, err := newStack(st, builtin.Options{}, WithYOW(reg, reg), WithWSM02(mats, mats))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	testServers.Store(ts, srv)
	root := noRedirectClient()
	signup(t, ts, root, "root")
	c, k := yowCert(t, "p256", "yow.example")
	resp := post(t, root, ts.URL+"/admin/yow", url.Values{"yow_enabled": {"1"}, "yow_host": {"yow.example"}, "yow_bind_address": {"1"},
		"yow_public_origin": {"https://yow.example"}, "yow_tls_cert": {c}, "yow_tls_key": {k}})
	if resp.StatusCode != 303 {
		t.Fatalf("%d", resp.StatusCode)
	}
	if v, _ := st.GetSetting(context.Background(), settingYowHost); v != "yow.example" {
		t.Fatalf("host %q", v)
	}
	if _, page := body(t, root, ts.URL+"/admin/integrations"); !strings.Contains(page, "YOW scales") || !strings.Contains(page, "Saved:") {
		t.Fatal("the Admin page does not show the YOW card with the saved certificate")
	}
	post(t, root, ts.URL+"/admin/yow", url.Values{"yow_host": {"https://bad"}})
	if v, _ := st.GetSetting(context.Background(), settingYowHost); v != "yow.example" {
		t.Fatalf("a refused form changed the host to %q", v)
	}

	pst, err := sqlstore.Open(context.Background(), sqlstore.DriverSQLite, "file:"+t.Name()+"plain?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pst.Close() })
	if err := pst.PutSetting(context.Background(), settingSignup, valueEnabled); err != nil {
		t.Fatal(err)
	}
	psrv, err := newStack(pst, builtin.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(psrv.Close)
	plain := httptest.NewServer(psrv.Handler())
	t.Cleanup(plain.Close)
	testServers.Store(plain, psrv)
	pc := noRedirectClient()
	signup(t, plain, pc, "root")
	if resp := post(t, pc, plain.URL+"/admin/yow", url.Values{}); resp.StatusCode != 404 {
		t.Fatalf("without the tables: %d", resp.StatusCode)
	}
}
