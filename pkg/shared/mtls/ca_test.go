package mtls

import (
	"crypto/x509"
	"encoding/pem"
	"slices"
	"strings"
	"testing"
	"time"
)

func leafOf(t *testing.T, certPEM string) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil {
		t.Fatal("not PEM")
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTheOwnCAIsGoodForAHundredYearsAndIssuesOnlyServerCertificates(t *testing.T) {
	certPEM, keyPEM := NewCA()
	cert := leafOf(t, certPEM)
	if years := cert.NotAfter.Year() - time.Now().Year(); years < 99 || years > 100 {
		t.Errorf("valid for %d years", years)
	}
	if !cert.IsCA || !cert.MaxPathLenZero || !slices.Equal(cert.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}) {
		t.Errorf("CA %v, path length zero %v, usage %v", cert.IsCA, cert.MaxPathLenZero, cert.ExtKeyUsage)
	}
	ca, err := ParseCA(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	names, err := ServerNames([]string{" Dexa.Example.com ", "10.0.0.5", "", "localhost", "dexa.example.com"})
	if err != nil || !slices.Equal(names, []string{"localhost", "127.0.0.1", "::1", "dexa.example.com", "10.0.0.5"}) {
		t.Fatalf("%v %v", names, err)
	}
	issued, key := ca.IssueServer(names, "DexaFix web", 90*24*time.Hour)
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM([]byte(certPEM))
	for _, n := range names {
		if _, err := leafOf(t, issued).Verify(x509.VerifyOptions{Roots: pool, DNSName: n}); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}

	if !ca.Current(issued, key, names, 45*24*time.Hour) {
		t.Error("a new certificate is not current")
	}
	if ca.Current(issued, key, names, 91*24*time.Hour) {
		t.Error("a certificate with too little time left is current")
	}
	if ca.Current(issued, key, names[:3], 0) {
		t.Error("a certificate for other names is current")
	}
	if ca.Current(issued, keyPEM, names, 0) {
		t.Error("a certificate with another key is current")
	}
	otherCert, otherKey := NewCA()
	other, err := ParseCA(otherCert, otherKey)
	if err != nil {
		t.Fatal(err)
	}
	if other.Current(issued, key, names, 0) {
		t.Error("another CA's certificate is current")
	}
	if _, err := ParseCA(certPEM, otherKey); err == nil || !strings.Contains(err.Error(), "belong together") {
		t.Errorf("a CA with another CA's key: %v", err)
	}
	if _, err := ParseCA(issued, key); err == nil || !strings.Contains(err.Error(), "not a CA") {
		t.Errorf("a server certificate as the CA: %v", err)
	}
}

func TestServerNamesRefusesWhatIsNotAName(t *testing.T) {
	for _, bad := range []string{"https://dexa.example.com", "dexa.example.com:8443", "a b", "dexa/x", "é.example", strings.Repeat("a", 254)} {
		if _, err := ServerNames([]string{bad}); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
