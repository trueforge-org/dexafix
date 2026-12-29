package bridgeapi

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/must"
)

func TestAFirmwareIdentityIsChecked(t *testing.T) {
	good := FirmwareIdentity{MAC: "00:24:e4:aa:bb:cc", Secret: "0123456789abcdef", ModelCode: "WBS06", CurrentFirmware: 1181}
	if err := good.Valid(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*FirmwareIdentity){
		"mac":           func(i *FirmwareIdentity) { i.MAC = "x" },
		"secret":        func(i *FirmwareIdentity) { i.Secret = "0123456789abcdeg" },
		"model":         func(i *FirmwareIdentity) { i.ModelCode = "WBS05S" },
		"low version":   func(i *FirmwareIdentity) { i.CurrentFirmware = -1 },
		"high version":  func(i *FirmwareIdentity) { i.CurrentFirmware = 65536 },
		"low maker":     func(i *FirmwareIdentity) { i.ManufacturerID = -1 },
		"too big maker": func(i *FirmwareIdentity) { i.ManufacturerID = 1 << 31 },
	} {
		bad := good
		change(&bad)
		if err := bad.Valid(); err == nil || strings.Contains(err.Error(), good.Secret) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// clientCertPEM makes a self-signed PEM certificate and key for the test, as a leaf (CA:FALSE) or a
// certificate authority (CA:TRUE).
func clientCertPEM(t *testing.T, isCA bool) (certPEM, keyPEM string) {
	t.Helper()
	key := must.Value(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: isCA, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
	}
	der := must.Value(x509.CreateCertificate(rand.Reader, tpl, tpl, key.Public(), key))
	certPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	keyDER := must.Value(x509.MarshalECPrivateKey(key))
	keyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	return certPEM, keyPEM
}

func TestValidClientIdentityAcceptsALeafWithItsKey(t *testing.T) {
	cert, key := clientCertPEM(t, false)
	if err := ValidClientIdentity(cert, key); err != nil {
		t.Fatal(err)
	}
}

func TestValidClientIdentityRefusesACertificateAuthority(t *testing.T) {
	cert, key := clientCertPEM(t, true)
	if err := ValidClientIdentity(cert, key); err == nil {
		t.Fatal("a certificate authority was accepted as a client identity")
	}
}

func TestValidClientIdentityRefusesAMismatchedKey(t *testing.T) {
	cert, _ := clientCertPEM(t, false)
	_, otherKey := clientCertPEM(t, false)
	if err := ValidClientIdentity(cert, otherKey); err == nil {
		t.Fatal("a certificate and an unrelated key were accepted together")
	}
}

func TestValidClientIdentityRefusesGarbage(t *testing.T) {
	for name, certPEM := range map[string]string{"empty": "", "not pem": "garbage", "no key": func() string { c, _ := clientCertPEM(t, false); return c }()} {
		if err := ValidClientIdentity(certPEM, "not pem either"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestOnlyAddressesOfTheFirmwareHostAreAccepted(t *testing.T) {
	u, err := ParseFirmwareURL("https://cdnfw.withings.net/a/b.bin#f", "https")
	if err != nil || u.String() != "https://cdnfw.withings.net/a/b.bin" {
		t.Fatalf("%v %v", u, err)
	}
	for _, raw := range []string{
		"http://cdnfw.withings.net/a.bin", "https://cdnfw.withings.net:444/a.bin", "https://u@cdnfw.withings.net/a.bin",
		"https://cdnfw.withings.net.evil.example/a.bin", "https://scalews.withings.net/a.bin", "https://cdnfw.withings.net/",
		"https://cdnfw.withings.net/" + strings.Repeat("a", 1100), "://", "cdnfw.withings.net/a.bin",
	} {
		if _, err := ParseFirmwareURL(raw, "https"); err == nil {
			t.Errorf("accepted %.80s", raw)
		}
	}
}
