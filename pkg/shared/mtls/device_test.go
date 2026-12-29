package mtls

import (
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
)

const year = 365 * 24 * time.Hour

func compactCA(t *testing.T, cn string) (*CA, string) {
	t.Helper()
	cert, key := NewCompactCA(cn)
	ca, err := ParseCompactCA(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	return ca, cert
}

// handshake completes a TLS 1.3 handshake with a server that presents cert to a client that trusts
// caPEM and nothing else, and returns the client's error.
func handshake(t *testing.T, caPEM, cert, key string) error {
	t.Helper()
	pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(caPEM)) {
		t.Fatal("the CA is not a certificate")
	}
	ours, theirs := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		server := tls.Server(theirs, &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13})
		_, _ = server.Write([]byte("x")) // the client's error is the one that counts
		_ = theirs.Close()
	}()
	client := tls.Client(ours, &tls.Config{RootCAs: pool, ServerName: "yow.example.com", MinVersion: tls.VersionTLS13})
	err = client.Handshake()
	if err == nil {
		_, err = io.ReadFull(client, make([]byte, 1))
	}
	_ = ours.Close()
	<-done
	return err
}

func TestACompactCAHasTheSizeAndLayoutOfAStockOne(t *testing.T) {
	// The stock CAs are 230 bytes with a five-letter name, and 232 with "WBS05s".
	for cn, size := range map[string]int{"WBS13": 230, "WBS05s": 232} {
		certPEM, keyPEM := NewCompactCA(cn)
		cert := leafOf(t, certPEM)
		if len(cert.Raw) != size {
			t.Errorf("%s: %d bytes, want %d", cn, len(cert.Raw), size)
		}
		if cert.Version != 3 || cert.Subject.String() != "CN="+cn || cert.Issuer.String() != "CN="+cn {
			t.Errorf("version %d, subject %s, issuer %s", cert.Version, cert.Subject, cert.Issuer)
		}
		if !cert.IsCA || len(cert.Extensions) != 1 || !cert.Extensions[0].Critical {
			t.Errorf("%s: CA %v, extensions %v", cn, cert.IsCA, cert.Extensions)
		}
		if err := cert.CheckSignature(x509.PureEd25519, cert.RawTBSCertificate, cert.Signature); err != nil {
			t.Errorf("%s does not sign itself: %v", cn, err)
		}
		if years := cert.NotAfter.Year() - time.Now().Year(); years < 99 || years > 100 {
			t.Errorf("valid for %d years", years)
		}
		if _, err := ParseCompactCA(certPEM, keyPEM); err != nil {
			t.Error(err)
		}
	}
}

func TestParseCompactCARefusesWhatIsNotOne(t *testing.T) {
	ca, certPEM := compactCA(t, "WBS13")
	_, otherKey := NewCompactCA("WBS13")
	if _, err := ParseCompactCA(certPEM, otherKey); err == nil || !strings.Contains(err.Error(), "belong together") {
		t.Errorf("another CA's key: %v", err)
	}
	ourCert, ourKey := NewCA()
	if _, err := ParseCompactCA(ourCert, ourKey); err == nil || !strings.Contains(err.Error(), "Ed25519") {
		t.Errorf("an ECDSA CA: %v", err)
	}
	leaf, key := ca.IssueCompactServer(nil, year)
	if _, err := ParseCompactCA(leaf, key); err == nil {
		t.Error("a server certificate was taken for a CA")
	}
}

func TestACompactServerCertificateVerifiesAgainstItsCA(t *testing.T) {
	ca, caPEM := compactCA(t, "WBS13")
	names, err := ServerNames([]string{"yow.example.com", "192.0.2.10"})
	if err != nil {
		t.Fatal(err)
	}
	fit, left := ca.FitCompactNames(names, year)
	if len(left) != 0 || len(fit) != len(names) || fit[0] != "yow.example.com" {
		t.Fatalf("fit %v, left %v", fit, left)
	}
	cert, key := ca.IssueCompactServer(fit, year)
	leaf := leafOf(t, cert)
	if _, ok := leaf.PublicKey.(ed25519.PublicKey); !ok || len(leaf.Extensions) != 1 {
		t.Errorf("key %T, extensions %v", leaf.PublicKey, leaf.Extensions)
	}
	if err := handshake(t, caPEM, cert, key); err != nil {
		t.Error(err)
	}
	if !ca.Current(cert, key, fit, year/2) {
		t.Error("a new certificate is not current")
	}
	_, otherPEM := compactCA(t, "WBS13")
	if err := handshake(t, otherPEM, cert, key); err == nil {
		t.Error("another CA of the same name was enough")
	}
}

func TestNamesThatDoNotFitACompactCertificateAreLeftOut(t *testing.T) {
	ca, _ := compactCA(t, "WBS13")
	long := func(c string) string { return strings.Repeat(c, 60) + ".example.com" }
	names, err := ServerNames([]string{long("a"), long("b"), long("c"), long("d")})
	if err != nil {
		t.Fatal(err)
	}
	fit, left := ca.FitCompactNames(names, year)
	if len(left) == 0 || fit[0] != long("a") || len(fit)+len(left) != len(names) || !slices.Contains(left, long("d")) {
		t.Fatalf("fit %v, left %v", fit, left)
	}
	for range 20 { // the size must not depend on the random serial number or key
		cert, _ := ca.IssueCompactServer(fit, year)
		if n := len(leafOf(t, cert).Raw); n > CompactLeafLimit {
			t.Fatalf("%d bytes", n)
		}
	}
}

func TestOurCAIssuesAnRSACertificate(t *testing.T) {
	caPEM, caKey := NewCA()
	ca, err := ParseCA(caPEM, caKey)
	if err != nil {
		t.Fatal(err)
	}
	cert, key := ca.IssueRSAServer([]string{"yow.example.com"}, "DexaFix SCT01", year)
	leaf := leafOf(t, cert)
	if pub, ok := leaf.PublicKey.(*rsa.PublicKey); !ok || pub.N.BitLen() != 2048 || leaf.KeyUsage&x509.KeyUsageKeyEncipherment == 0 {
		t.Errorf("key %T, usage %v", leaf.PublicKey, leaf.KeyUsage)
	}
	if err := handshake(t, caPEM, cert, key); err != nil {
		t.Error(err)
	}
}

func TestAPinnedServerCertificateHasTheLayoutOfTheStockOne(t *testing.T) {
	certPEM, keyPEM := NewPinnedServer("xmpp.example.com")
	cert := leafOf(t, certPEM)
	if pub, ok := cert.PublicKey.(*rsa.PublicKey); !ok || pub.N.BitLen() != 2048 || cert.SignatureAlgorithm != x509.SHA256WithRSA {
		t.Errorf("key %T, signed with %v", cert.PublicKey, cert.SignatureAlgorithm)
	}
	var ids []string
	for _, e := range cert.Extensions {
		if e.Critical {
			t.Errorf("%v is critical", e.Id)
		}
		ids = append(ids, e.Id.String())
	}
	if !slices.Equal(ids, []string{"2.5.29.14", "2.5.29.35", "2.5.29.19"}) || !cert.IsCA || !slices.Equal(cert.SubjectKeyId, cert.AuthorityKeyId) {
		t.Errorf("extensions %v, CA %v", ids, cert.IsCA)
	}
	if cert.Subject.String() != "CN=xmpp.example.com" || cert.NotAfter.Year()-time.Now().Year() < 99 {
		t.Errorf("subject %s until %v", cert.Subject, cert.NotAfter)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	if _, err := cert.Verify(x509.VerifyOptions{Roots: pool}); err != nil {
		t.Error(err)
	}
	if _, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM)); err != nil {
		t.Error(err)
	}
}

func TestPublicKeyPEM(t *testing.T) {
	cert, _ := NewCompactCA("WBS13")
	public, der, err := PublicKeyPEM(cert)
	if err != nil || !slices.Equal(der, leafOf(t, cert).Raw) {
		t.Fatal(err)
	}
	block, _ := pem.Decode([]byte(public))
	if _, err := x509.ParsePKIXPublicKey(block.Bytes); err != nil {
		t.Error(err)
	}
	if _, _, err := PublicKeyPEM("nothing"); err == nil {
		t.Error("text that is not PEM was read")
	}
	if _, _, err := PublicKeyPEM(pemCert([]byte("x"))); err == nil {
		t.Error("damaged DER was read")
	}
}
