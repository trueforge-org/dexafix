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

	"github.com/trueforge-org/dexafix/pkg/models"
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
		{Model: "nothing", CertPEM: certPEM, KeyPEM: keyPEM}:        "Choose a model.",
		{Model: "WBS13", CertPEM: certPEM}:                          "not a valid client certificate",
		{Model: "WBS13", MAC: "02:00:00:00:00:02"}:                  "Give both the scale's MAC address and its secret, or neither.",
		{Model: "WBS13", Secret: flowSecret}:                        "Give both the scale's MAC address and its secret, or neither.",
		{Model: "WBS13", MAC: "not a mac", Secret: flowSecret}:      "Give a MAC address and a secret of 16 hexadecimal characters.",
		{Model: "WBS13", MAC: "02:00:00:00:00:02", Secret: "short"}: "Give a MAC address and a secret of 16 hexadecimal characters.",
		{Model: "WBS13"}: "Give the client certificate and its key, or the scale's MAC address and secret.",
	} {
		if res, err := r.api.AdminYOWFirmwareSetClientCert(r.ctx(), in); err != nil || !strings.Contains(res.Message, say) {
			t.Errorf("%q: %+v %v", say, res, err)
		}
	}
	if m := wbs13(); m.ClientCertSet || m.DeviceSet || m.MAC != "" {
		t.Errorf("a refused save changed the page: %+v", m)
	}
	res, err := r.api.AdminYOWFirmwareSetClientCert(r.ctx(), apiclient.YOWFirmwareClientCert{Model: "WBS13", CertPEM: certPEM, KeyPEM: keyPEM})
	if err != nil || res.Message != "The lookup settings were saved." || !wbs13().ClientCertSet || wbs13().DeviceSet {
		t.Fatal(res, err)
	}
	// Saving only a scale's MAC address and secret keeps the certificate that is already stored.
	res, err = r.api.AdminYOWFirmwareSetClientCert(r.ctx(), apiclient.YOWFirmwareClientCert{Model: "WBS13", MAC: "02:00:00:00:00:02", Secret: flowSecret})
	if err != nil || res.Message != "The lookup settings were saved." {
		t.Fatal(res, err)
	}
	if m := wbs13(); !m.ClientCertSet || !m.DeviceSet || m.MAC != "020000000002" {
		t.Fatalf("%+v", m)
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
	if err != nil || res.Message != "The lookup settings were removed." || wbs13().ClientCertSet || wbs13().DeviceSet {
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

func TestTheSavedScaleIdentityIsUsedForItsModelsLookup(t *testing.T) {
	r := newAdminRig(t)
	ctx := context.Background()
	storeOn(t, r.b, "90")
	if err := r.st.TouchWorker(ctx, "w", []string{bridgeapi.KindFirmware}, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM := scaleClientCert(t)
	// A model that needs no certificate: the MAC address and secret alone.
	if res, err := r.api.AdminYOWFirmwareSetClientCert(r.ctx(), apiclient.YOWFirmwareClientCert{Model: "WBS06", MAC: "02:00:00:00:00:02", Secret: flowSecret}); err != nil || res.Message != "The lookup settings were saved." {
		t.Fatal(res, err)
	}
	// A model that needs one is still refused until the certificate is there too.
	if _, err := r.api.AdminYOWFirmwareSetClientCert(r.ctx(), apiclient.YOWFirmwareClientCert{Model: "WBS13", MAC: "02:00:00:00:00:03", Secret: flowSecret}); err != nil {
		t.Fatal(err)
	}
	var refused *apiclient.Error
	if _, err := r.api.AdminYOWFirmwareFetch(r.ctx(), apiclient.YOWFirmwareFetch{Mode: "lookup", Model: "WBS13"}); !errors.As(err, &refused) || !strings.Contains(refused.Message, "certificate that only the scale has") {
		t.Fatalf("a lookup without a certificate: %v", err)
	}
	if _, err := r.api.AdminYOWFirmwareSetClientCert(r.ctx(), apiclient.YOWFirmwareClientCert{Model: "WBS13", CertPEM: certPEM, KeyPEM: keyPEM}); err != nil {
		t.Fatal(err)
	}
	// Naming only the model uses the saved scale.
	if _, err := r.api.AdminYOWFirmwareFetch(r.ctx(), apiclient.YOWFirmwareFetch{Mode: "lookup", Model: "WBS13", CurrentFirmware: 123}); err != nil {
		t.Fatal(err)
	}
	jobs, err := r.st.ListJobs(ctx, models.JobFilter{Kinds: []string{bridgeapi.KindFirmware}})
	if err != nil || len(jobs) != 1 {
		t.Fatalf("%v %v", jobs, err)
	}
	full, err := r.st.GetJob(ctx, jobs[0].PublicID)
	if err != nil {
		t.Fatal(err)
	}
	job, err := firmwareJobOf(full)
	if err != nil {
		t.Fatal(err)
	}
	if job.Identity == nil || job.Identity.MAC != "020000000003" || job.Identity.Secret != flowSecret || job.Identity.ModelCode != "WBS13" ||
		job.Identity.CurrentFirmware != 123 || job.Model != "WBS13" {
		t.Fatalf("%+v", job)
	}
	out, err := leaseYowFirmware(ctx, r.b, full)
	if err != nil {
		t.Fatal(err)
	}
	if p := out.(bridgeapi.FirmwarePayload); p.ClientCertPEM != certPEM || p.ClientKeyPEM != keyPEM {
		t.Error("the lease has no certificate")
	}
	// A scale typed in is used as given, over the saved one.
	if _, err := r.api.AdminYOWFirmwareFetch(r.ctx(), apiclient.YOWFirmwareFetch{Mode: "lookup", MAC: "02:00:00:00:00:04", Secret: flowSecret, ModelCode: "WBS06"}); err != nil {
		t.Fatal(err)
	}
	jobs, err = r.st.ListJobs(ctx, models.JobFilter{Kinds: []string{bridgeapi.KindFirmware}})
	if err != nil || len(jobs) != 2 {
		t.Fatalf("%v %v", jobs, err)
	}
	typed := ""
	for _, j := range jobs {
		full, err := r.st.GetJob(ctx, j.PublicID)
		if err != nil {
			t.Fatal(err)
		}
		if p, _ := firmwareJobOf(full); p.Identity != nil && p.Identity.MAC == "020000000004" {
			typed = p.Identity.MAC
		}
	}
	if typed == "" {
		t.Error("the typed-in scale was not used")
	}
	if log := auditText(t, r.b); strings.Contains(log, flowSecret) {
		t.Errorf("the secret is in the audit log: %s", log)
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
