package x509anchor

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/overlay"
)

func sha(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func ca(t *testing.T, cn string, dnsNames ...string) []byte {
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
		DNSNames: dnsNames,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func image(t *testing.T, anchor []byte, relocate bool) ([]byte, config) {
	t.Helper()
	const (
		pointerAt = 16
		lengthAt  = 20
		anchorAt  = 256
		relocAt   = 4096
		base      = 0x1000
	)
	if len(anchor) > 1024 {
		t.Fatalf("fixture anchor is %d bytes", len(anchor))
	}
	b := bytes.Repeat([]byte{0x5a}, 8192)
	binary.LittleEndian.PutUint32(b[pointerAt:], uint32(base+anchorAt))
	binary.LittleEndian.PutUint16(b[lengthAt:], uint16(len(anchor)))
	copy(b[anchorAt:], anchor)
	cfg := config{
		Pointer: field{Offset: pointerAt, Width: 4}, PointerBase: base,
		Length:      field{Offset: lengthAt, Width: 2},
		Certificate: site{Offset: anchorAt, Length: len(anchor), SHA256: sha(anchor)},
		Algorithm:   "Ed25519", MaxCertificate: 4096,
	}
	if relocate {
		copy(b[relocAt:], bytes.Repeat([]byte{0xa5}, 2048))
		cfg.Relocate = &relocation{Offset: relocAt, Capacity: 2048, ExpectedSHA256: sha(b[relocAt : relocAt+2048])}
	}
	return b, cfg
}

func selected(t *testing.T, b []byte, cfg config, cert []byte) overlay.Overlay {
	t.Helper()
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r := overlay.RecipeRef{Model: "WBS13", StockVersion: 1311, ID: "df", OutputSHA256: sha(b)}
	return overlay.Overlay{
		Plan:    overlay.Plan{Format: overlay.FormatPlan, ID: "ca", Version: 1, Adapter: Name, Recipe: r, Config: raw},
		Content: overlay.Content{MediaType: "application/x-x509-ca-cert", Data: cert},
	}
}

func TestCheckAcceptsOneEd25519CAAndRejectsOtherCertificates(t *testing.T) {
	b, cfg := image(t, ca(t, "An intentionally longer original common name"), false)
	o := selected(t, b, cfg, ca(t, "New"))
	if err := (Adapter{}).Check(o.Plan, o.Content); err != nil {
		t.Fatal(err)
	}
	pemCert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca(t, "PEM")})
	o.Content.Data = pemCert
	if err := (Adapter{}).Check(o.Plan, o.Content); err != nil {
		t.Fatalf("PEM certificate: %v", err)
	}
	two := append(pemCert, pemCert...)
	for name, data := range map[string][]byte{"two PEM blocks": two} {
		t.Run(name, func(t *testing.T) {
			o.Content.Data = data
			if err := (Adapter{}).Check(o.Plan, o.Content); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestCheckRejectsANonCAAndAnotherKeyType(t *testing.T) {
	b, cfg := image(t, ca(t, "Original"), false)
	o := selected(t, b, cfg, ca(t, "New"))
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	nonCA, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "Leaf"}, NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour),
	}, &x509.Certificate{
		SerialNumber: big.NewInt(3), Subject: pkix.Name{CommonName: "Issuer"}, IsCA: true, BasicConstraintsValid: true,
	}, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	for name, cert := range map[string][]byte{"not a CA": nonCA} {
		t.Run(name, func(t *testing.T) {
			o.Content.Data = cert
			if err := (Adapter{}).Check(o.Plan, o.Content); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestResolveReplacesInPlaceAndUpdatesTheLength(t *testing.T) {
	old := ca(t, "An intentionally longer original common name")
	next := ca(t, "New")
	if len(next) > len(old) {
		t.Fatalf("fixture replacement (%d) is not shorter than the original (%d)", len(next), len(old))
	}
	b, cfg := image(t, old, false)
	o := selected(t, b, cfg, next)
	got, err := overlay.Resolve(b, o.Plan.Recipe, map[string]overlay.Adapter{Name: Adapter{}}, []overlay.Overlay{o})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Image[cfg.Certificate.Offset:cfg.Certificate.Offset+len(next)], next) {
		t.Fatal("certificate not replaced")
	}
	if n := int(binary.LittleEndian.Uint16(got.Image[cfg.Length.Offset:])); n != len(next) {
		t.Fatalf("length is %d, want %d", n, len(next))
	}
}

func TestResolveRelocatesALongerCertificateIntoTheCheckedRegion(t *testing.T) {
	old := ca(t, "Old")
	next := ca(t, "A new certificate with a much longer common name", "a.test", "b.test", "c.test")
	if len(next) <= len(old) {
		t.Fatalf("fixture replacement (%d) is not longer than the original (%d)", len(next), len(old))
	}
	b, cfg := image(t, old, true)
	o := selected(t, b, cfg, next)
	got, err := overlay.Resolve(b, o.Plan.Recipe, map[string]overlay.Adapter{Name: Adapter{}}, []overlay.Overlay{o})
	if err != nil {
		t.Fatal(err)
	}
	at := int(binary.LittleEndian.Uint32(got.Image[cfg.Pointer.Offset:]) - uint32(cfg.PointerBase))
	if at != cfg.Relocate.Offset || !bytes.Equal(got.Image[at:at+len(next)], next) {
		t.Fatal("certificate was not relocated")
	}
}

func TestResolveRefusesAChangedSiteAndUnfitCertificate(t *testing.T) {
	old := ca(t, "Old")
	b, cfg := image(t, old, false)
	long := ca(t, "A new certificate with a much longer common name", "a.test", "b.test", "c.test")
	o := selected(t, b, cfg, long)
	if _, err := overlay.Resolve(b, o.Plan.Recipe, map[string]overlay.Adapter{Name: Adapter{}}, []overlay.Overlay{o}); err == nil {
		t.Fatal("long certificate accepted without room")
	}
	bad := cfg
	bad.Certificate.SHA256 = sha([]byte("not there"))
	o = selected(t, b, bad, ca(t, "New"))
	if _, err := overlay.Resolve(b, o.Plan.Recipe, map[string]overlay.Adapter{Name: Adapter{}}, []overlay.Overlay{o}); err == nil {
		t.Fatal("wrong anchor accepted")
	}
}

func TestRSAIsNotCompatibleWithTheStockVerifier(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "RSA"}, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	b, cfg := image(t, ca(t, "Old"), false)
	o := selected(t, b, cfg, der)
	if err := (Adapter{}).Check(o.Plan, o.Content); err == nil {
		t.Fatal("RSA CA accepted by the Ed25519 adapter")
	}
}
