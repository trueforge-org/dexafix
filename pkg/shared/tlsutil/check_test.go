package tlsutil

import (
	"context"
	"crypto"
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
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/must"
)

var (
	rsaOnce sync.Once
	rsaKey  *rsa.PrivateKey
)

func bigRSA() *rsa.PrivateKey {
	rsaOnce.Do(func() { rsaKey = must.Value(rsa.GenerateKey(rand.Reader, 4096)) })
	return rsaKey
}

// chain makes a leaf signed by `inter` intermediates (each signed by the one above, the first by
// a root that is not sent) and returns what a server sends.
func chain(t *testing.T, leafKey crypto.Signer, inter int, mkKey func() crypto.Signer) tls.Certificate {
	t.Helper()
	serial := int64(1)
	mk := func(isCA bool, pub crypto.PublicKey, parent *x509.Certificate, parentKey crypto.Signer) (*x509.Certificate, []byte) {
		serial++
		tpl := &x509.Certificate{
			SerialNumber:          big.NewInt(serial),
			Subject:               pkix.Name{CommonName: "tlscheck test"},
			NotBefore:             time.Now().Add(-time.Hour),
			NotAfter:              time.Now().Add(time.Hour),
			IsCA:                  isCA,
			BasicConstraintsValid: true,
			KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
			DNSNames:              []string{"localhost"},
			IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		}
		if parent == nil {
			parent = tpl
		}
		der := must.Value(x509.CreateCertificate(rand.Reader, tpl, parent, pub, parentKey))
		return must.Value(x509.ParseCertificate(der)), der
	}
	rootKey := mkKey()
	root, _ := mk(true, rootKey.Public(), nil, rootKey)
	parent, parentKey := root, rootKey
	var ders [][]byte
	for range inter {
		k := mkKey()
		c, der := mk(true, k.Public(), parent, parentKey)
		ders = append([][]byte{der}, ders...)
		parent, parentKey = c, k
	}
	_, leafDER := mk(false, leafKey.Public(), parent, parentKey)
	return tls.Certificate{Certificate: append([][]byte{leafDER}, ders...), PrivateKey: leafKey}
}

func p256Key() crypto.Signer { return must.Value(ecdsa.GenerateKey(elliptic.P256(), rand.Reader)) }

func tlsServer(t *testing.T, c tls.Certificate) string {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{c}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String()
}

func hasProblem(r *CheckReport, sub string) bool {
	for _, p := range r.Problems {
		if strings.Contains(p, sub) {
			return true
		}
	}
	return false
}

func TestCheckP256ChainPasses(t *testing.T) {
	addr := tlsServer(t, chain(t, p256Key(), 1, p256Key))
	rep, err := Check(context.Background(), addr, CheckOptions{MaxRecord: 4096, MaxChain: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Problems) != 0 {
		t.Errorf("problems: %v", rep.Problems)
	}
	if rep.KeyType != "ECDSA" || rep.Curve != "P-256" || rep.ChainLength != 2 || len(rep.CertSizes) != 2 {
		t.Errorf("report: %+v", rep)
	}
	if rep.TLSVersion != "TLS 1.2" || !strings.Contains(rep.CipherSuite, "ECDSA") || rep.MaxRecord == 0 || len(rep.Records) == 0 {
		t.Errorf("report: %+v", rep)
	}
	// A host name gets a server name, an address does not; both connect.
	if _, err := Check(context.Background(), strings.Replace(addr, "127.0.0.1", "localhost", 1), CheckOptions{}); err != nil {
		t.Errorf("by name: %v", err)
	}
}

func TestCheckVersions(t *testing.T) {
	addr := tlsServer(t, chain(t, p256Key(), 0, p256Key))
	rep, err := Check(context.Background(), addr, CheckOptions{MinVersion: tls.VersionTLS13, MaxVersion: tls.VersionTLS13})
	if err != nil || rep.TLSVersion != "TLS 1.3" {
		t.Errorf("tls 1.3: %v %+v", err, rep)
	}
}

func TestCheckRSAChainFailsForEachReason(t *testing.T) {
	rsaP := func() crypto.Signer { return bigRSA() }
	addr := tlsServer(t, chain(t, bigRSA(), 4, rsaP))
	rep, err := Check(context.Background(), addr, CheckOptions{MaxRecord: 4096, MaxChain: 2})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"not ECDSA P-256", "5 certificates", "handshake record"} {
		if !hasProblem(rep, want) {
			t.Errorf("missing problem %q in %v", want, rep.Problems)
		}
	}
	if rep.KeyType != "rsa.PublicKey" {
		t.Errorf("key type %q", rep.KeyType)
	}
}

func TestCheckEachReasonAlone(t *testing.T) {
	// P-384 key: only the curve is wrong.
	p384 := func() crypto.Signer { return must.Value(ecdsa.GenerateKey(elliptic.P384(), rand.Reader)) }
	rep, err := Check(context.Background(), tlsServer(t, chain(t, p384(), 0, p384)), CheckOptions{MaxRecord: 4096, MaxChain: 2})
	if err != nil || len(rep.Problems) != 1 || !hasProblem(rep, "P-384, not P-256") {
		t.Errorf("p384: %v %v", err, rep)
	}
	// A short chain with a limit lower than any record.
	addr := tlsServer(t, chain(t, p256Key(), 1, p256Key))
	rep, err = Check(context.Background(), addr, CheckOptions{MaxRecord: 50, MaxChain: 2})
	if err != nil || len(rep.Problems) != 1 || !hasProblem(rep, "handshake record") {
		t.Errorf("record: %v %v", err, rep)
	}
	// A chain longer than allowed.
	rep, err = Check(context.Background(), addr, CheckOptions{MaxChain: 1})
	if err != nil || len(rep.Problems) != 1 || !hasProblem(rep, "2 certificates, at most 1") {
		t.Errorf("chain: %v %v", err, rep)
	}
}

func TestCheckErrors(t *testing.T) {
	// Not TLS at all.
	ln := must.Value(net.Listen("tcp", "127.0.0.1:0"))
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
			c.Close()
		}
	}()
	if _, err := Check(context.Background(), ln.Addr().String(), CheckOptions{}); err == nil {
		t.Error("a plain TCP server is an error")
	}
	// A closed port.
	dead := must.Value(net.Listen("tcp", "127.0.0.1:0"))
	deadAddr := dead.Addr().String()
	dead.Close()
	if _, err := Check(context.Background(), deadAddr, CheckOptions{}); err == nil {
		t.Error("a closed port is an error")
	}
	// No host, and a bare host (port 443 defaults; nothing answers on this loopback port).
	for _, a := range []string{"", ":443", " "} {
		if _, err := Check(context.Background(), a, CheckOptions{}); err == nil || !strings.Contains(err.Error(), "host name") {
			t.Errorf("%q: %v", a, err)
		}
	}
	if _, err := Check(context.Background(), "[::1]", CheckOptions{Timeout: time.Second}); err == nil {
		t.Skip("something answers TLS on [::1]:443")
	}
}

func TestRecordCounterSplitReads(t *testing.T) {
	stream := []byte{22, 3, 3, 0, 3, 1, 2, 3, 22, 3, 3, 1, 0}
	stream = append(stream, make([]byte, 256)...)
	rc := &recordCounter{}
	for _, b := range stream {
		rc.feed([]byte{b})
	}
	if len(rc.records) != 2 || rc.records[0] != 3 || rc.records[1] != 256 {
		t.Errorf("records %v", rc.records)
	}
	whole := &recordCounter{}
	whole.feed(stream)
	if len(whole.records) != 2 {
		t.Errorf("whole: %v", whole.records)
	}
}
