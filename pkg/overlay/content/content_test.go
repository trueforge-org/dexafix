package content

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"testing"
	"time"
)

func ca(t *testing.T) []byte {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test CA"},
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

func TestCertificateAcceptsPEMAndDERAndReturnsDER(t *testing.T) {
	der := ca(t)
	pemData := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	for name, in := range map[string][]byte{
		"DER":                 der,
		"PEM":                 pemData,
		"PEM with whitespace": append([]byte("\n  "), append(pemData, []byte("\n  ")...)...),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Certificate(in)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, der) {
				t.Fatal("not the canonical DER")
			}
			if SHA256(got) != SHA256(der) || len(SHA256(got)) != 64 {
				t.Fatal("unexpected digest")
			}
		})
	}
}

func TestCertificateRefusesPrivateKeys(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	edPub, edKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "Leaf"}, NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour)}
	cert := mustCert(t, tmpl, tmpl, edPub, edKey)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert})
	for name, in := range map[string][]byte{
		"PEM private key":     pemKey,
		"DER private key":     der,
		"certificate and key": append(append([]byte{}, certPEM...), pemKey...),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Certificate(in); !errors.Is(err, ErrPrivateKey) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func mustCert(t *testing.T, tmpl, parent *x509.Certificate, pub any, priv any) []byte {
	t.Helper()
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func TestCertificateRefusesBadInputs(t *testing.T) {
	der := ca(t)
	pemData := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	for name, c := range map[string]struct {
		in   []byte
		want error
	}{
		"empty":             {nil, ErrEmpty},
		"too large":         {bytes.Repeat([]byte("a"), MaxBytes+1), ErrTooLarge},
		"not a certificate": {[]byte("nonsense"), ErrNotCertificate},
		"two certificates":  {append(append([]byte{}, pemData...), pemData...), ErrNotCertificate},
		"trailing bytes":    {append(append([]byte{}, der...), 'x'), ErrNotCertificate},
		"other PEM block":   {pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), ErrNotCertificate},
		"broken PEM":        {[]byte("-----BEGIN CERTIFICATE-----\nbroken"), ErrNotCertificate},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Certificate(c.in); !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
		})
	}
}
