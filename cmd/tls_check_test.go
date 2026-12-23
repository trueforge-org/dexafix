package cmd

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/must"
)

func tlsCheckServer(t *testing.T, key any, pub any) string {
	t.Helper()
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "tlscheck"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
	}
	der := must.Value(x509.CreateCertificate(rand.Reader, tpl, tpl, pub, key))
	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String()
}

func TestTLSCheckCommand(t *testing.T) {
	ec := must.Value(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	good := tlsCheckServer(t, ec, &ec.PublicKey)
	rk := must.Value(rsa.GenerateKey(rand.Reader, 2048))
	bad := tlsCheckServer(t, rk, &rk.PublicKey)

	out, _, err := run(t, "tls-check", good)
	if err != nil || !strings.Contains(out, "result:          ok") || !strings.Contains(out, "ECDSA P-256") {
		t.Errorf("good: %v\n%s", err, out)
	}
	out, _, err = run(t, "tls-check", bad)
	if err == nil || !strings.Contains(out, "problem:") || !strings.Contains(out, "not ECDSA P-256") {
		t.Errorf("bad: %v\n%s", err, out)
	}
	if _, _, err = run(t, "tls-check", good, "--tls-min", "1.3", "--tls-max", "1.3"); err != nil {
		t.Errorf("tls 1.3: %v", err)
	}

	dead := must.Value(net.Listen("tcp", "127.0.0.1:0"))
	deadAddr := dead.Addr().String()
	dead.Close()
	for name, args := range map[string][]string{
		"closed port":   {"tls-check", deadAddr},
		"no argument":   {"tls-check"},
		"rsa key":       {"tls-check", good, "--key", "rsa"},
		"zero record":   {"tls-check", good, "--max-record", "0"},
		"zero chain":    {"tls-check", good, "--max-chain", "0"},
		"bad min":       {"tls-check", good, "--tls-min", "2.0"},
		"bad max":       {"tls-check", good, "--tls-max", "x"},
		"min above max": {"tls-check", good, "--tls-min", "1.3", "--tls-max", "1.2"},
	} {
		if _, _, err := run(t, args...); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
