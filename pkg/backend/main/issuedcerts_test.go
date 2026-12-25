package mainbackend

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/mtls"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
)

// issuedDir is the api directory of secrets init, with its CA.
type issuedDir struct {
	IssuedCertificates
	ca            *mtls.CA
	caPEM, caKey  string
	webPEM, yowPM string // as issued last
}

func (d *issuedDir) write(t *testing.T, file, content string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (d *issuedDir) issueWeb(t *testing.T) {
	t.Helper()
	names, _ := mtls.ServerNames(nil)
	cert, key := d.ca.IssueServer(names, "DexaFix web", 24*time.Hour)
	d.write(t, d.WebKey, key)
	d.write(t, d.WebCert, cert)
	d.webPEM = cert
}

func newIssuedDir(t *testing.T) *issuedDir {
	t.Helper()
	dir := t.TempDir()
	p := func(n string) string { return filepath.Join(dir, n) }
	d := &issuedDir{IssuedCertificates: IssuedCertificates{WebCert: p("wc"), WebKey: p("wk"), YowCert: p("yc"), YowKey: p("yk"), CA: p("ca")}}
	d.caPEM, d.caKey = mtls.NewCA()
	var err error
	if d.ca, err = mtls.ParseCA(d.caPEM, d.caKey); err != nil {
		t.Fatal(err)
	}
	d.issueWeb(t)
	names, _ := mtls.ServerNames(nil)
	cert, key := d.ca.IssueServer(names, "DexaFix YOW", 24*time.Hour)
	d.write(t, d.YowCert, cert)
	d.write(t, d.YowKey, key)
	d.write(t, d.CA, d.caPEM)
	d.yowPM = cert
	return d
}

func TestTheDefaultWebCertificateIsTheOneSecretsInitIssued(t *testing.T) {
	d := newIssuedDir(t)
	bs, srv, _ := newInternalServer(t, WithIssuedCertificates(d.IssuedCertificates))
	ctx := context.Background()
	c := splitClient(t, bs)
	shipped := func() apiclient.FrontendConfig {
		t.Helper()
		cfg, _, err := c.FrontendConfig(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		return *cfg
	}
	if cfg := shipped(); cfg.CertPEM != "" || cfg.TLSMode != apiclient.TLSOff {
		t.Fatalf("HTTPS is on before an administrator turned it on: %+v", cfg)
	}
	if err := srv.store.PutSetting(ctx, settingTLSMode, apiclient.TLSSelfSigned); err != nil {
		t.Fatal(err)
	}
	if err := srv.Backend.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	cfg := shipped()
	if cfg.CertPEM != d.webPEM || cfg.KeyPEM == "" {
		t.Fatal("the web process does not get the issued certificate")
	}
	srv.Backend.renewCertificate(ctx) // maintenance: nothing to generate
	if v, _ := srv.store.GetSetting(ctx, settingTLSCert); v != "" {
		t.Error("a certificate was generated beside the issued one")
	}
	view, err := srv.Backend.tlsViewFor(httptest.NewRequest("GET", "/", nil))
	if err != nil || view.CACert != d.caPEM || strings.Contains(view.CACert, "PRIVATE") {
		t.Errorf("view %+v, %v", view, err)
	}
}

func TestACertificateIssuedAgainIsServedWithoutARestart(t *testing.T) {
	old := settingsPollInterval
	settingsPollInterval = 10 * time.Millisecond
	t.Cleanup(func() { settingsPollInterval = old })
	lines := captureLog(t)
	d := newIssuedDir(t)
	r := newJobRig(t)
	if err := r.st.PutSetting(context.Background(), settingTLSMode, apiclient.TLSSelfSigned); err != nil {
		t.Fatal(err)
	}
	b, err := NewBackend(r.st, testBody(r.st), WithIssuedCertificates(d.IssuedCertificates))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	b.StartSettingsPoll()

	// Init replaces the key first: until the certificate follows, the old pair stays in force.
	first := b.cfg().tlsIssued.certPEM
	_, otherKey := mtls.NewCA()
	d.write(t, d.WebKey, otherKey)
	lines.waitFor(t, "cannot be used")
	if got := b.cfg(); got.tlsCert == nil || got.tlsIssued.certPEM != first {
		t.Fatal("a half-replaced pair took the certificate away")
	}
	d.issueWeb(t)
	deadline := time.Now().Add(5 * time.Second)
	for b.cfg().tlsIssued.certPEM != d.webPEM {
		if time.Now().After(deadline) {
			t.Fatal("the new certificate was not picked up")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestIssuedFilesThatCannotBeUsedAreLoggedOnceAndLeaveWhatWasThere(t *testing.T) {
	d := newIssuedDir(t)
	c := &issuedCerts{files: d.IssuedCertificates}
	if !c.refresh() || c.refresh() {
		t.Fatal("the first read must change something and the second nothing")
	}
	web, yow, ca := c.get()
	rsaCert, rsaKey := yowCert(t, "rsa", "yow.example")
	for name, spoil := range map[string]func(){
		"the web key is gone":              func() { os.Remove(d.WebKey) },
		"the web certificate is gone":      func() { os.Remove(d.WebCert) },
		"the scale certificate is RSA":     func() { d.write(t, d.YowCert, rsaCert); d.write(t, d.YowKey, rsaKey) },
		"the CA file is the CA's key":      func() { d.write(t, d.CA, d.caKey) },
		"the CA file is gone":              func() { os.Remove(d.CA) },
		"the web certificate is not a PEM": func() { d.write(t, d.WebCert, "nonsense") },
	} {
		spoil()
		if c.refresh() {
			t.Errorf("%s: something else came in force", name)
		}
		if w, y, a := c.get(); w.cert != web.cert || y.cert != yow.cert || a != ca {
			t.Errorf("%s: what was in force is gone", name)
		}
	}
	warned := len(c.warned)
	c.refresh()
	if warned != 3 || len(c.warned) != 3 {
		t.Errorf("%d problems noted, then %d, want one for each file", warned, len(c.warned))
	}
}

func TestTheScaleListenerUsesTheDefaultCertificateUntilAnAdministratorChoosesAnother(t *testing.T) {
	d := newIssuedDir(t)
	e := newYowEnv(t)
	WithIssuedCertificates(d.IssuedCertificates)(e.b)
	ctx := context.Background()
	reload := func() {
		t.Helper()
		if err := e.b.ReloadSettings(ctx); err != nil {
			t.Fatal(err)
		}
	}
	inUse := func() string {
		t.Helper()
		rec := httptest.NewRecorder()
		e.b.yowConfig(rec, httptest.NewRequest("GET", scaleapi.PathConfig, nil))
		return e.b.cfg().yow.cert
	}
	reload()
	if v := e.b.yowView(); inUse() != d.yowPM || !v.DefaultCert || v.CertSaved || !strings.Contains(v.DefaultInfo, "expires") {
		t.Fatalf("nothing was set up: %+v", v)
	}

	own, ownKey := yowCert(t, "p256", "yow.example")
	own, ownKey = strings.TrimSpace(own), strings.TrimSpace(ownKey)
	if _, msg := yowSave(t, e.b, apiclient.YOWForm{DefaultCert: true, CertPEM: own, KeyPEM: ownKey}); !strings.Contains(msg, "Turn off the default") {
		t.Errorf("a certificate typed beside the default one: %q", msg)
	}
	if _, msg := yowSave(t, e.b, apiclient.YOWForm{CertPEM: own, KeyPEM: ownKey}); !strings.Contains(msg, "saved") || inUse() != own {
		t.Errorf("an own certificate is not used: %q", msg)
	}
	if _, msg := yowSave(t, e.b, apiclient.YOWForm{DefaultCert: true}); !strings.Contains(msg, "saved") || inUse() != d.yowPM || !e.b.yowView().CertSaved {
		t.Errorf("back to the default one, keeping the own one: %q", msg)
	}
	if yowSave(t, e.b, apiclient.YOWForm{}); inUse() != own {
		t.Error("the kept certificate is not used again")
	}
	if yowSave(t, e.b, apiclient.YOWForm{ClearCert: true}); inUse() != "" || e.b.yowView().DefaultCert {
		t.Error("turned off and cleared, there must be no certificate")
	}

	// A server from before the choice existed keeps the certificate its administrator saved.
	for name, v := range map[string]string{settingYowDefaultCert: "", settingYowCert: own, settingYowKey: ownKey} {
		if err := e.b.putOrClear(ctx, name, v); err != nil {
			t.Fatal(err)
		}
	}
	reload()
	if inUse() != own {
		t.Error("an upgrade replaced the saved certificate")
	}
}
