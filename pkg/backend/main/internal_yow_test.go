package mainbackend

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	"github.com/trueforge-org/dexafix/pkg/shared/mtls"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
)

const (
	testYowSecret    = "yow-secret-0123456789abcdef012345"
	testYowOldSecret = "older-yow-secret-0123456789abcdef0"
	testServiceSec   = "service-secret-0123456789abcdef"
)

func yowDoor(t *testing.T) (*scriptedFixture, http.Handler) {
	t.Helper()
	f := scopedFixture(t)
	f.b.SetServiceSecrets(testServiceSec)
	f.b.SetYowSecrets(testYowSecret, "", testYowOldSecret)
	return f, f.b.InternalHandler()
}

func serve(h http.Handler, path, header, secret string, state *tls.ConnectionState) (int, string) {
	req := httptest.NewRequest("GET", path, nil)
	if header != "" {
		req.Header.Set(header, secret)
	}
	req.TLS = state
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestOnlyTheYowSecretOpensTheGatewaysDoorAndItOpensNothingElse(t *testing.T) {
	_, h := yowDoor(t)
	ping := yowapi.Prefix + "/ping"
	for _, secret := range []string{testYowSecret, testYowOldSecret} {
		if code, body := serve(h, ping, yowapi.HeaderYow, secret, nil); code != 200 || body != "{\"ok\":true}\n" {
			t.Errorf("yow secret %q: %d %q", secret, code, body)
		}
	}
	for name, tc := range map[string]struct{ header, secret string }{
		"no secret":                        {"", ""},
		"the service secret":               {apiclient.HeaderService, testServiceSec},
		"service secret in the yow header": {yowapi.HeaderYow, testServiceSec},
		"a worker secret":                  {workerapi.HeaderWorker, demoWorkerSecret},
		"worker secret in the yow header":  {yowapi.HeaderYow, demoWorkerSecret},
		"a wrong secret":                   {yowapi.HeaderYow, "wrong"},
	} {
		if code, _ := serve(h, ping, tc.header, tc.secret, nil); code != http.StatusUnauthorized {
			t.Errorf("%s at the gateway's door: %d, want 401", name, code)
		}
	}
	if code, _ := serve(h, yowapi.Prefix+"/nothing", yowapi.HeaderYow, testYowSecret, nil); code != http.StatusNotFound {
		t.Errorf("an unknown gateway route: %d, want 404", code)
	}
	// The yow secret opens no other door, whichever header carries it.
	for _, path := range []string{"/internal/v1/session", "/internal/v1/healthz", workerapi.Prefix + "/config"} {
		for _, header := range []string{yowapi.HeaderYow, apiclient.HeaderService, workerapi.HeaderWorker} {
			if code, _ := serve(h, path, header, testYowSecret, nil); code != http.StatusUnauthorized {
				t.Errorf("the yow secret in %s at %s: %d, want 401", header, path, code)
			}
		}
	}
}

func TestAClientCertificateOpensExactlyTheDoorOfItsRole(t *testing.T) {
	_, h := yowDoor(t)
	b, err := mtls.GenerateRoles([]string{"api"}, "DexaFix api", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := mtls.Generate([]string{"api"})
	state := func(pemText string) *tls.ConnectionState {
		block, _ := pem.Decode([]byte(pemText))
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		return &tls.ConnectionState{PeerCertificates: []*x509.Certificate{c}}
	}
	doors := []struct{ role, path, header, secret string }{
		{mtls.RoleWeb, "/internal/v1/healthz", apiclient.HeaderService, testServiceSec},
		{mtls.RoleWorker, workerapi.Prefix + "/healthz", workerapi.HeaderWorker, demoWorkerSecret},
		{mtls.RoleYow, yowapi.Prefix + "/ping", yowapi.HeaderYow, testYowSecret},
	}
	certs := map[string]*tls.ConnectionState{mtls.RoleWeb: state(b.Roles[mtls.RoleWeb].Cert), mtls.RoleWorker: state(b.Roles[mtls.RoleWorker].Cert),
		mtls.RoleYow: state(b.Roles[mtls.RoleYow].Cert), "no role": state(plain.ClientCert), "no TLS": nil}
	for presented, st := range certs {
		for _, d := range doors {
			code, _ := serve(h, d.path, d.header, d.secret, st)
			want := presented == d.role || presented == "no role" || presented == "no TLS"
			if (code == http.StatusOK) != want {
				t.Errorf("the %s certificate at the %s door: %d, opened %v want %v", presented, d.role, code, code == http.StatusOK, want)
			}
		}
	}
}

func TestTheGatewaysDoorHasALoadBudgetOfItsOwn(t *testing.T) {
	f, _ := yowDoor(t)
	f.b.yowBudget = &edge.Limiter{Rate: 0.001, Burst: 1}
	h := f.b.InternalHandler()
	ping := yowapi.Prefix + "/ping"
	if code, _ := serve(h, ping, yowapi.HeaderYow, testYowSecret, nil); code != 200 {
		t.Fatalf("first: %d", code)
	}
	if code, _ := serve(h, ping, yowapi.HeaderYow, testYowSecret, nil); code != http.StatusTooManyRequests {
		t.Errorf("a flood at the gateway's door: %d, want 429", code)
	}
	// The other classes keep their own budgets.
	if code, _ := serve(h, "/internal/v1/healthz", apiclient.HeaderService, testServiceSec, nil); code != 200 {
		t.Errorf("the pages' door while the gateway's is shed: %d", code)
	}
	if code, _ := serve(h, workerapi.Prefix+"/healthz", workerapi.HeaderWorker, demoWorkerSecret, nil); code != 200 {
		t.Errorf("the workers' door while the gateway's is shed: %d", code)
	}
	f.b.DisableInternalBudget()
	h = f.b.InternalHandler()
	for i := 0; i < 3; i++ {
		if code, _ := serve(h, ping, yowapi.HeaderYow, testYowSecret, nil); code != 200 {
			t.Errorf("without a budget: %d", code)
		}
	}
}

func TestWithoutAYowSecretTheGatewaysDoorIsShut(t *testing.T) {
	f := scopedFixture(t)
	f.b.SetServiceSecrets(testServiceSec)
	if code, _ := serve(f.b.InternalHandler(), yowapi.Prefix+"/ping", yowapi.HeaderYow, testYowSecret, nil); code != http.StatusUnauthorized {
		t.Errorf("no yow secret set: %d", code)
	}
}
