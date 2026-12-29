package mainbackend

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/store"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
)

// scaleClientCert makes a self-signed client certificate and its key, both PEM.
func scaleClientCert(t *testing.T) (certPEM, keyPEM string) {
	t.Helper()
	key := must.Value(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "scale"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der := must.Value(x509.CreateCertificate(rand.Reader, tpl, tpl, key.Public(), key))
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: must.Value(x509.MarshalECPrivateKey(key))}))
}

// certSettingFails fails reading or writing the stored client certificates.
type certSettingFails struct {
	store.Store
	get, put bool
}

func (s certSettingFails) GetSetting(ctx context.Context, name string) (string, error) {
	if s.get && name == settingFirmwareClientCerts {
		return "", errors.New("the store lost the certificates")
	}
	return s.Store.GetSetting(ctx, name)
}

func (s certSettingFails) PutSetting(ctx context.Context, name, value string) error {
	if s.put && name == settingFirmwareClientCerts {
		return errors.New("the store cannot write")
	}
	return s.Store.PutSetting(ctx, name, value)
}

func TestAClientCertificateIsStoredSealedAndLeasedToItsModelOnly(t *testing.T) {
	r := newAdminRig(t)
	ctx := context.Background()
	storeOn(t, r.b, "90")
	if err := r.st.TouchWorker(ctx, "w", []string{bridgeapi.KindFirmware}, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM := scaleClientCert(t)
	wbs13 := func() apiclient.YOWFirmwareModel {
		list, err := r.api.AdminYOWFirmware(r.ctx())
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range list.Models {
			if m.Model == "WBS13" {
				return m
			}
		}
		t.Fatalf("no WBS13 in %+v", list.Models)
		return apiclient.YOWFirmwareModel{}
	}
	lookup := apiclient.YOWFirmwareFetch{Mode: "lookup", MAC: "02:00:00:00:00:02", Secret: flowSecret, ModelCode: "WBS13", CurrentFirmware: 1181}
	lease := func(code string) bridgeapi.FirmwarePayload {
		out, err := leaseYowFirmware(ctx, r.b, firmwarePayload(t, firmwareJob{Mode: "lookup", Model: code,
			Identity: &bridgeapi.FirmwareIdentity{MAC: "020000000002", Secret: flowSecret, ModelCode: code}}))
		if err != nil {
			t.Fatal(err)
		}
		return out.(bridgeapi.FirmwarePayload)
	}

	var refused *apiclient.Error
	if _, err := r.api.AdminYOWFirmwareFetch(r.ctx(), lookup); !errors.As(err, &refused) || !strings.Contains(refused.Message, "certificate that only the scale has") {
		t.Fatalf("a lookup without a certificate: %v", err)
	}
	if m := wbs13(); !m.RequiresClientCert || m.ClientCertSet {
		t.Fatalf("%+v", m)
	}

	for in, say := range map[apiclient.YOWFirmwareClientCert]string{
		{Model: "nothing", CertPEM: certPEM, KeyPEM: keyPEM}: "Choose a model.",
		{Model: "WBS13", CertPEM: certPEM}:                   "not a valid client certificate",
	} {
		if res, err := r.api.AdminYOWFirmwareSetClientCert(r.ctx(), in); err != nil || !strings.Contains(res.Message, say) {
			t.Errorf("%q: %+v %v", say, res, err)
		}
	}
	res, err := r.api.AdminYOWFirmwareSetClientCert(r.ctx(), apiclient.YOWFirmwareClientCert{Model: "WBS13", CertPEM: certPEM, KeyPEM: keyPEM})
	if err != nil || res.Message != "The client certificate was saved." || !wbs13().ClientCertSet {
		t.Fatal(res, err)
	}
	// A second model's certificate is stored beside the first.
	if _, err := r.api.AdminYOWFirmwareSetClientCert(r.ctx(), apiclient.YOWFirmwareClientCert{Model: "WBS05", CertPEM: certPEM, KeyPEM: keyPEM}); err != nil || len(r.b.cfg().yow.firmwareClientCerts) != 2 {
		t.Fatal(err)
	}
	if p := lease("WBS13"); p.ClientCertPEM != certPEM || p.ClientKeyPEM != keyPEM {
		t.Error("the lease has no certificate")
	}
	if p := lease("WBS06"); p.ClientCertPEM != "" || p.ClientKeyPEM != "" {
		t.Error("another model got the certificate")
	}
	if _, err := r.api.AdminYOWFirmwareFetch(r.ctx(), lookup); err != nil {
		t.Fatal(err)
	}

	res, err = r.api.AdminYOWFirmwareClearClientCert(r.ctx(), "WBS13")
	if err != nil || res.Message != "The client certificate was removed." || wbs13().ClientCertSet {
		t.Fatal(res, err)
	}
	if _, err := r.api.AdminYOWFirmwareClearClientCert(r.ctx(), "nothing"); !apiclient.IsCode(err, apiclient.CodeNotFound) {
		t.Error(err)
	}
	log := auditText(t, r.b)
	for _, want := range []string{auditYowFirmwareClientCert + ` model="WBS13" action=set`, auditYowFirmwareClientCert + ` model="WBS13" action=clear`} {
		if !strings.Contains(log, want) {
			t.Errorf("no %q in %s", want, log)
		}
	}
	if strings.Contains(log, "PRIVATE KEY") {
		t.Error("a key in the audit log")
	}
	req := must.Value(http.NewRequestWithContext(ctx, http.MethodPost, r.url+"/internal/v1/admin/yow/firmware/client-cert", strings.NewReader("[")))
	req.Header.Set("Authorization", "Bearer current-secret-0123456789abcdef")
	req.Header.Set("Cookie", r.cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Error("garbage was accepted")
	}
}

func TestTheClientCertificateRoutesAnswerCleanlyWhenTheStoreFails(t *testing.T) {
	r := newAdminRig(t)
	ctx := context.Background()
	certPEM, keyPEM := scaleClientCert(t)
	in := apiclient.YOWFirmwareClientCert{Model: "WBS13", CertPEM: certPEM, KeyPEM: keyPEM}
	real := r.b.store

	r.b.store = certSettingFails{Store: real, put: true}
	if _, err := r.api.AdminYOWFirmwareSetClientCert(r.ctx(), in); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Error("set", err)
	}
	if _, err := r.api.AdminYOWFirmwareClearClientCert(r.ctx(), "WBS13"); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Error("clear", err)
	}
	r.b.store = certSettingFails{Store: real, get: true}
	if err := r.b.ReloadSettings(ctx); err == nil {
		t.Error("the settings were loaded without the certificates")
	}
	r.b.store = real

	// A value nobody can read is ignored, so that the other settings still load.
	if err := real.PutSetting(ctx, settingFirmwareClientCerts, "["); err != nil {
		t.Fatal(err)
	}
	if err := r.b.ReloadSettings(ctx); err != nil || len(r.b.cfg().yow.firmwareClientCerts) != 0 {
		t.Fatal(err)
	}
}
