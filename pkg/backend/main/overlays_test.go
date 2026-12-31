package mainbackend

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/trueforge-org/dexafix/pkg/overlay"
	"github.com/trueforge-org/dexafix/pkg/overlay/catalog"
	"github.com/trueforge-org/dexafix/pkg/overlay/content"
	"github.com/trueforge-org/dexafix/pkg/overlay/x509anchor"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

type testAnchorField struct {
	Offset int `json:"offset"`
	Width  int `json:"width"`
}

type testAnchorSite struct {
	Offset int    `json:"offset"`
	Length int    `json:"length"`
	SHA256 string `json:"sha256"`
}

type testAnchorConfig struct {
	Pointer        testAnchorField `json:"pointer"`
	PointerBase    uint64          `json:"pointerBase"`
	Length         testAnchorField `json:"length"`
	Certificate    testAnchorSite  `json:"certificate"`
	Algorithm      string          `json:"algorithm"`
	MaxCertificate int             `json:"maxCertificateLength"`
}

func testCA(t *testing.T, cn string) []byte {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: cn},
		NotBefore: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:  time.Date(2126, 1, 1, 0, 0, 0, 0, time.UTC),
		IsCA:      true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func testRSACA(t *testing.T) []byte {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "RSA"}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func testPEMOf(der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func testOverlayPlanFor(t *testing.T, id, model, recipe, output string) overlay.Plan {
	t.Helper()
	cfg := testAnchorConfig{
		Pointer: testAnchorField{Offset: 16, Width: 4}, PointerBase: 0x1000,
		Length:      testAnchorField{Offset: 20, Width: 2},
		Certificate: testAnchorSite{Offset: 256, Length: 4096, SHA256: strings.Repeat("a", 64)},
		Algorithm:   "Ed25519", MaxCertificate: 4096,
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return overlay.Plan{Format: overlay.FormatPlan, ID: id, Version: 1, Adapter: x509anchor.Name,
		Recipe: overlay.RecipeRef{Model: model, StockVersion: 1311, ID: recipe, OutputSHA256: output}, Config: raw}
}

func testOverlayCatalog(t *testing.T, plans ...overlay.Plan) catalog.Catalog {
	t.Helper()
	files := fstest.MapFS{}
	for _, p := range plans {
		data, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		files["plans/"+p.ID+".json"] = &fstest.MapFile{Data: data}
	}
	c, err := catalog.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func withOverlayCatalog(t *testing.T, c catalog.Catalog) {
	t.Helper()
	old := overlayPlansCatalog
	overlayPlansCatalog = func() catalog.Catalog { return c }
	t.Cleanup(func() { overlayPlansCatalog = old })
}

// newOverlayRig is an administrator's backend on a fresh database, without the YOW tables.
func newOverlayRig(t *testing.T, opts ...Option) *adminRig {
	t.Helper()
	ctx := context.Background()
	st, err := sqlstore.Open(ctx, sqlstore.DriverSQLite, "file:overlay-"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	b, err := NewBackend(st, append([]Option{testBody(st)}, opts...)...)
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
	r := &adminRig{t: t, st: st, b: b, api: api, url: srv.URL}
	r.admin = r.user("root", true)
	return r
}

func overlayDigest(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func TestAnAdministratorManagesOverlayContentAndBindings(t *testing.T) {
	r := newOverlayRig(t)
	plan := testOverlayPlanFor(t, "ca", "WBS13", "df", strings.Repeat("b", 64))
	withOverlayCatalog(t, testOverlayCatalog(t, plan))
	ctx := context.Background()

	page, err := r.api.AdminOverlays(r.ctx())
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Plans) != 1 || page.Plans[0].ID != "ca" || page.Plans[0].Binding != nil || len(page.Contents) != 0 || len(page.Stale) != 0 {
		t.Fatalf("initial page: %+v", page)
	}

	caDER := testCA(t, "Operator CA")
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	res, err := r.api.AdminUploadOverlayContent(r.ctx(), caPEM)
	if err != nil || res.Message != overlayUploadedMsg {
		t.Fatalf("upload PEM: %+v %v", res, err)
	}
	digest := overlayDigest(caDER)
	if res, err := r.api.AdminUploadOverlayContent(r.ctx(), caDER); err != nil || res.Message != overlayDuplicateMsg {
		t.Fatalf("duplicate: %+v %v", res, err)
	}
	for name, c := range map[string]struct {
		data []byte
		want string
	}{
		"empty":       {nil, "Choose a certificate file or paste a certificate."},
		"garbage":     {[]byte("nonsense"), "not a PEM or DER certificate"},
		"private key": {[]byte("-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"), "Private keys are not accepted"},
		"too large":   {bytes.Repeat([]byte("a"), content.MaxBytes+1), "too large"},
	} {
		t.Run(name, func(t *testing.T) {
			if res, err := r.api.AdminUploadOverlayContent(r.ctx(), c.data); err != nil || !strings.Contains(res.Message, c.want) {
				t.Fatalf("%+v %v", res, err)
			}
		})
	}
	rsaDER := testRSACA(t)
	if res, err := r.api.AdminUploadOverlayContent(r.ctx(), rsaDER); err != nil || res.Message != overlayUploadedMsg {
		t.Fatalf("upload RSA: %+v %v", res, err)
	}
	rsaDigest := overlayDigest(rsaDER)

	page, err = r.api.AdminOverlays(r.ctx())
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Contents) != 2 {
		t.Fatalf("contents: %+v", page.Contents)
	}
	var found bool
	for _, c := range page.Contents {
		if c.SHA256 == digest {
			found = true
			if c.Size != int64(len(caDER)) || c.MediaType != content.MediaTypeX509CA || c.Source != store.OverlaySourceUpload ||
				c.User != "root" || len(c.UsedBy) != 0 {
				t.Fatalf("content: %+v", c)
			}
		}
	}
	if !found {
		t.Fatal("the uploaded certificate is not listed")
	}
	if len(page.Plans[0].Compatible) != 1 || page.Plans[0].Compatible[0] != digest {
		t.Fatalf("compatible: %v (RSA is not compatible with the Ed25519 adapter)", page.Plans[0].Compatible)
	}

	for name, c := range map[string]struct {
		plan, digest string
		want         string
	}{
		"missing plan":         {"gone", digest, "not in the catalog"},
		"bad content digest":   {"ca", "nope", "Choose the content to bind."},
		"unknown content":      {"ca", strings.Repeat("0", 64), "not in the library"},
		"incompatible content": {"ca", rsaDigest, "not compatible with this plan"},
	} {
		t.Run(name, func(t *testing.T) {
			if res, err := r.api.AdminBindOverlay(r.ctx(), c.plan, c.digest); err != nil || !strings.Contains(res.Message, c.want) {
				t.Fatalf("%+v %v", res, err)
			}
		})
	}
	if res, err := r.api.AdminBindOverlay(r.ctx(), "ca", digest); err != nil || res.Message != overlayBoundMsg {
		t.Fatalf("bind: %+v %v", res, err)
	}
	page, err = r.api.AdminOverlays(r.ctx())
	if err != nil {
		t.Fatal(err)
	}
	b := page.Plans[0].Binding
	if b == nil || !b.Current || b.PlanID != "ca" || b.PlanVersion != 1 || b.ContentSHA256 != digest ||
		b.Recipe.OutputSHA256 != plan.Recipe.OutputSHA256 || b.User != "root" || b.CreatedAt == 0 {
		t.Fatalf("binding: %+v", b)
	}
	for _, c := range page.Contents {
		if c.SHA256 == digest && (len(c.UsedBy) != 1 || c.UsedBy[0] != "ca") {
			t.Fatalf("used by: %+v", c)
		}
	}
	if res, err := r.api.AdminDeleteOverlayContent(r.ctx(), digest); err != nil || res.Message != overlayInUseMsg {
		t.Fatalf("delete used: %+v %v", res, err)
	}

	// A later catalog change is visible on the stored binding until it is saved again.
	plan2 := testOverlayPlanFor(t, "ca", "WBS13", "df", strings.Repeat("c", 64))
	plan2.Version = 2
	withOverlayCatalog(t, testOverlayCatalog(t, plan2))
	page, err = r.api.AdminOverlays(r.ctx())
	if err != nil {
		t.Fatal(err)
	}
	if b := page.Plans[0].Binding; b == nil || b.Current || b.PlanVersion != 1 || b.Recipe.OutputSHA256 != plan.Recipe.OutputSHA256 {
		t.Fatalf("changed catalog: %+v", b)
	}
	if res, err := r.api.AdminBindOverlay(r.ctx(), "ca", digest); err != nil || res.Message != overlayBoundMsg {
		t.Fatalf("rebind: %+v %v", res, err)
	}
	got, err := r.st.GetOverlay(ctx, "ca")
	if err != nil || got.PlanVersion != 2 || got.OutputSHA256 != plan2.Recipe.OutputSHA256 {
		t.Fatalf("recorded binding: %+v %v", got, err)
	}
	if res, err := r.api.AdminUnbindOverlay(r.ctx(), "ca"); err != nil || res.Message != overlayUnboundMsg {
		t.Fatalf("unbind: %+v %v", res, err)
	}
	if res, err := r.api.AdminDeleteOverlayContent(r.ctx(), digest); err != nil || res.Message != overlayDeletedMsg {
		t.Fatalf("delete: %+v %v", res, err)
	}
	if _, err := r.api.AdminDeleteOverlayContent(r.ctx(), digest); !apiclient.IsCode(err, apiclient.CodeNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
	if code, _, err := r.rawDo("POST", "/admin/overlays/plans/ca/bind", "{"); err != nil || code != http.StatusBadRequest {
		t.Fatalf("malformed bind: %d %v", code, err)
	}
	if code, _, err := r.rawDo("DELETE", "/admin/overlays/content/nope", ""); err != nil || code != http.StatusNotFound {
		t.Fatalf("bad digest: %d %v", code, err)
	}
	if code, _, err := r.rawDo("DELETE", "/admin/overlays/plans/bad!/bind", ""); err != nil || code != http.StatusNotFound {
		t.Fatalf("bad plan id: %d %v", code, err)
	}

	events, err := r.st.ListAuditEvents(ctx, store.AuditFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range events {
		seen[e.Action] = true
	}
	for _, action := range []string{auditOverlayContentAdded, auditOverlayBound, auditOverlayUnbound, auditOverlayContentDeleted} {
		if !seen[action] {
			t.Errorf("no audit event %s", action)
		}
	}
}

func TestDeviceCAsAreRegisteredAndPlansToggleIndependently(t *testing.T) {
	wbs13 := testCA(t, "WBS13")
	wsm02 := testCA(t, "WSM02")
	wup01 := testCA(t, "WUP01")
	priv := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("not a key")})
	plans := testOverlayCatalog(t,
		testOverlayPlanFor(t, "wbs13-1311-yow103-ca", "WBS13", "yow103", strings.Repeat("1", 64)),
		testOverlayPlanFor(t, "wsm02-6201-ot105-ca", "WSM02", "ot105", strings.Repeat("2", 64)),
		testOverlayPlanFor(t, "wsm02-6201-ot105-ca-wup01", "WSM02", "ot105", strings.Repeat("3", 64)),
	)
	withOverlayCatalog(t, plans)
	r := newOverlayRig(t, WithDeviceCAs([]DeviceCA{
		{Folder: "wbs13", PEM: testPEMOf(wbs13)},
		{Folder: "WSM02", PEM: testPEMOf(wsm02)},
		{Folder: "wup01", PEM: testPEMOf(wup01)},
		{Folder: "", PEM: testPEMOf(testCA(t, "No folder"))},
		{Folder: "bad", PEM: "not a certificate"},
		{Folder: "key", PEM: string(priv)},
	}))
	ctx := context.Background()

	page, err := r.api.AdminOverlays(r.ctx())
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Contents) != 3 {
		t.Fatalf("contents: %+v", page.Contents)
	}
	for _, c := range page.Contents {
		if c.Source != store.OverlaySourceInit || c.DeviceFolder == "" {
			t.Fatalf("content: %+v", c)
		}
	}
	wantInit := map[string]string{
		"wbs13-1311-yow103-ca":      overlayDigest(wbs13),
		"wsm02-6201-ot105-ca":       overlayDigest(wsm02),
		"wsm02-6201-ot105-ca-wup01": overlayDigest(wup01),
	}
	for _, p := range page.Plans {
		if p.InitContent != wantInit[p.ID] {
			t.Errorf("%s init content %q, want %q", p.ID, p.InitContent, wantInit[p.ID])
		}
		if p.Binding != nil {
			t.Errorf("%s is on by default: %+v", p.ID, p.Binding)
		}
	}
	if res, err := r.api.AdminDeleteOverlayContent(r.ctx(), overlayDigest(wbs13)); err != nil || res.Message != overlayInitMsg {
		t.Fatalf("delete init: %+v %v", res, err)
	}

	// Each plan is a separate switch.
	if res, err := r.api.AdminBindOverlay(r.ctx(), "wbs13-1311-yow103-ca", overlayDigest(wbs13)); err != nil || res.Message != overlayBoundMsg {
		t.Fatalf("turn on WBS13: %+v %v", res, err)
	}
	page, err = r.api.AdminOverlays(r.ctx())
	if err != nil {
		t.Fatal(err)
	}
	if page.Plans[0].Binding == nil || page.Plans[1].Binding != nil || page.Plans[2].Binding != nil {
		t.Fatalf("switches are not independent: %+v", page.Plans)
	}
	if res, err := r.api.AdminBindOverlay(r.ctx(), "wsm02-6201-ot105-ca", overlayDigest(wsm02)); err != nil || res.Message != overlayBoundMsg {
		t.Fatalf("turn on WSM02: %+v %v", res, err)
	}
	if res, err := r.api.AdminBindOverlay(r.ctx(), "wsm02-6201-ot105-ca-wup01", overlayDigest(wup01)); err != nil || res.Message != overlayBoundMsg {
		t.Fatalf("turn on WUP01: %+v %v", res, err)
	}
	page, err = r.api.AdminOverlays(r.ctx())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range page.Plans {
		if p.Binding == nil || p.Binding.ContentSHA256 != wantInit[p.ID] {
			t.Errorf("%s: %+v", p.ID, p.Binding)
		}
	}

	// When secrets init no longer supplies a certificate, it becomes ordinary content and can go.
	r.b.deviceCAs = []DeviceCA{{Folder: "wbs13", PEM: testPEMOf(wbs13)}}
	if err := r.b.registerDeviceCAs(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := r.st.GetOverlayContent(ctx, overlayDigest(wsm02)); err != nil || got.Source != store.OverlaySourceUpload || got.DeviceFolder != "" {
		t.Fatalf("no longer supplied: %+v %v", got, err)
	}
	if res, err := r.api.AdminUnbindOverlay(r.ctx(), "wsm02-6201-ot105-ca"); err != nil || res.Message != overlayUnboundMsg {
		t.Fatalf("turn off: %+v %v", res, err)
	}
	if res, err := r.api.AdminDeleteOverlayContent(r.ctx(), overlayDigest(wsm02)); err != nil || res.Message != overlayDeletedMsg {
		t.Fatalf("delete former init: %+v %v", res, err)
	}
}

// The routes exist on a backend without the YOW tables too, behind the administrator guard.
func TestOverlayAdminNeedsAnAdministratorAndWorksWithoutYOW(t *testing.T) {
	bs, _, ck := newInternalServer(t)
	c := splitClient(t, bs)
	anon := apiclient.WithRequest(context.Background(), apiclient.Request{ClientIP: "203.0.113.7"})
	if _, err := c.AdminOverlays(anon); !apiclient.IsCode(err, apiclient.CodeUnauthorized) {
		t.Fatalf("anonymous: %v", err)
	}
	ctx := apiclient.WithRequest(context.Background(), apiclient.Request{Cookie: sessionCookie + "=" + ck.Value, ClientIP: "203.0.113.7", Host: "dexa.example.com", Secure: true})
	if _, err := c.AdminOverlays(ctx); err != nil {
		t.Fatalf("without YOW: %v", err)
	}
}

func TestOverlayRoutesRefuseAnOrdinaryUserAndUnknownPlanUnbind(t *testing.T) {
	r := newOverlayRig(t)
	bob := r.user("bob", false)
	token := "bob-session-token-0123456789abcdef0"
	if err := r.st.CreateSession(context.Background(), hashToken(token), bob.ID, "test", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	as := apiclient.WithRequest(context.Background(), apiclient.Request{Cookie: sessionCookie + "=" + token, ClientIP: "203.0.113.7"})
	if _, err := r.api.AdminOverlays(as); !apiclient.IsCode(err, apiclient.CodeForbidden) {
		t.Fatalf("user: %v", err)
	}
	if _, err := r.api.AdminUnbindOverlay(r.ctx(), "ca"); !apiclient.IsCode(err, apiclient.CodeNotFound) {
		t.Fatalf("unbind missing: %v", err)
	}
	if err := r.b.registerDeviceCAs(context.Background()); err != nil { // no WithDeviceCAs: a no-op
		t.Fatalf("no init options: %v", err)
	}
}

func TestAPlanWithAnUnregisteredAdapterIsNotApplicable(t *testing.T) {
	ca := testCA(t, "UNKNOWN")
	init := DeviceCA{Folder: "unknown", PEM: testPEMOf(ca)}
	r := newOverlayRig(t, WithDeviceCAs([]DeviceCA{init}))
	p := testOverlayPlanFor(t, "unknown-ca", "UNKNOWN", "recipe", strings.Repeat("b", 64))
	p.Adapter = "missing-adapter"
	withOverlayCatalog(t, testOverlayCatalog(t, p))
	got, err := r.api.AdminOverlays(r.ctx())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Plans) != 0 {
		t.Fatalf("unregistered adapter listed: %+v", got.Plans)
	}
	res, err := r.api.AdminBindOverlay(r.ctx(), p.ID, overlayDigest(ca))
	if err != nil || res.Message != "The plan's adapter is not available on this server." {
		t.Fatalf("bind: %+v %v", res, err)
	}
}
