package mtls

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1" // #nosec G505 -- a key identifier, not a signature
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/must"
)

// Certificates for devices whose TLS code cannot take the ones of the deployment's CA. Such a device
// trusts one self-signed Ed25519 certificate, built into its firmware in a slot of a few hundred
// bytes, and reads a server's certificate with a small buffer. So the CA and the server certificate
// made here carry nothing that such a device does not need.

// CompactLeafLimit is the largest server certificate, in DER bytes, that a compact CA issues. Stock
// firmware reads 512 bytes at a time, and the handshake message adds a few to the certificate.
const CompactLeafLimit = 480

var (
	oidEd25519          = asn1.ObjectIdentifier{1, 3, 101, 112}
	oidCommonName       = asn1.ObjectIdentifier{2, 5, 4, 3}
	oidBasicConstraints = asn1.ObjectIdentifier{2, 5, 29, 19}
)

// NewCompactCA makes a self-signed Ed25519 CA named cn and returns its certificate and private key in
// PEM. It has the layout of the CAs that the scales' firmware carries: a one-byte serial number, a
// common name and a critical "CA:TRUE". It is encoded here because x509.CreateCertificate always adds
// a subject key identifier to a CA, which does not fit in the firmware's slot.
func NewCompactCA(cn string) (certPEM, keyPEM string) {
	pub, key := must.Value2(ed25519.GenerateKey(rand.Reader))
	name := asn1.RawValue{FullBytes: must.Value(asn1.Marshal(pkix.RDNSequence{
		{{Type: oidCommonName, Value: asn1.RawValue{Tag: asn1.TagUTF8String, Bytes: []byte(cn)}}},
	}))}
	algorithm := pkix.AlgorithmIdentifier{Algorithm: oidEd25519}
	now := time.Now().Add(-5 * time.Minute).UTC().Truncate(time.Second)

	tbs := must.Value(asn1.Marshal(struct {
		Version    int `asn1:"explicit,tag:0"`
		Serial     *big.Int
		Algorithm  pkix.AlgorithmIdentifier
		Issuer     asn1.RawValue
		Validity   struct{ NotBefore, NotAfter time.Time }
		Subject    asn1.RawValue
		PublicKey  asn1.RawValue
		Extensions []pkix.Extension `asn1:"explicit,tag:3"`
	}{
		Version:   2, // v3
		Serial:    big.NewInt(int64(1 + must.Value(rand.Int(rand.Reader, big.NewInt(127))).Int64())),
		Algorithm: algorithm,
		Issuer:    name,
		Validity:  struct{ NotBefore, NotAfter time.Time }{now, now.AddDate(caYears, 0, 0)},
		Subject:   name,
		PublicKey: asn1.RawValue{FullBytes: must.Value(x509.MarshalPKIXPublicKey(pub))},
		// SEQUENCE { BOOLEAN TRUE }
		Extensions: []pkix.Extension{{Id: oidBasicConstraints, Critical: true, Value: []byte{0x30, 0x03, 0x01, 0x01, 0xff}}},
	}))
	signature := ed25519.Sign(key, tbs)
	der := must.Value(asn1.Marshal(struct {
		TBS       asn1.RawValue
		Algorithm pkix.AlgorithmIdentifier
		Signature asn1.BitString
	}{asn1.RawValue{FullBytes: tbs}, algorithm, asn1.BitString{Bytes: signature, BitLength: 8 * len(signature)}}))
	return pemCert(der), pemKey(key)
}

// ParseCompactCA reads what NewCompactCA made.
func ParseCompactCA(certPEM, keyPEM string) (*CA, error) {
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return nil, fmt.Errorf("the CA certificate and its key do not belong together or are not PEM: %w", err)
	}
	key, ok := pair.PrivateKey.(ed25519.PrivateKey)
	if !ok || !pair.Leaf.IsCA {
		return nil, errors.New("this is not a CA with an Ed25519 key")
	}
	return &CA{cert: pair.Leaf, key: key}, nil
}

// compactTemplate is a server certificate with its names and no other extension.
func compactTemplate(names []string, validity time.Duration) *x509.Certificate {
	now := time.Now().Add(-5 * time.Minute)
	// A serial number of always eight bytes, so that the size depends on the names alone.
	number := must.Value(rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62)))
	tmpl := &x509.Certificate{
		SerialNumber: number.SetBit(number, 62, 1),
		Subject:      pkix.Name{CommonName: "DexaFix"},
		NotBefore:    now,
		NotAfter:     now.Add(validity),
	}
	addNames(tmpl, names)
	return tmpl
}

// FitCompactNames splits names, which come from ServerNames, into those that a compact server
// certificate has room for and those left out. The names that were asked for come before localhost and
// the loopback addresses, which ServerNames puts in front.
func (c *CA) FitCompactNames(names []string, validity time.Duration) (fit, left []string) {
	ordered := append(slices.Clone(names[min(3, len(names)):]), names[:min(3, len(names))]...)
	_, key := must.Value2(ed25519.GenerateKey(rand.Reader))
	for _, n := range ordered {
		der := must.Value(x509.CreateCertificate(rand.Reader, compactTemplate(append(slices.Clone(fit), n), validity), c.cert, key.Public(), c.key))
		if len(der) <= CompactLeafLimit {
			fit = append(fit, n)
		} else {
			left = append(left, n)
		}
	}
	return fit, left
}

// IssueCompactServer makes an Ed25519 key and a server certificate for names, which come from
// FitCompactNames.
func (c *CA) IssueCompactServer(names []string, validity time.Duration) (certPEM, keyPEM string) {
	_, key := must.Value2(ed25519.GenerateKey(rand.Reader))
	return issueFor(key, compactTemplate(names, validity), c.cert, c.key)
}

// IssueRSAServer is IssueServer with an RSA key, for a device that knows no elliptic curves.
func (c *CA) IssueRSAServer(names []string, cn string, validity time.Duration) (certPEM, keyPEM string) {
	tmpl := serverTemplate(names, cn, validity)
	tmpl.KeyUsage |= x509.KeyUsageKeyEncipherment
	return issueFor(must.Value(rsa.GenerateKey(rand.Reader, 2048)), tmpl, c.cert, c.key)
}

// NewPinnedServer makes a self-signed RSA server certificate for cn and returns it and its private key
// in PEM. It has the layout of the certificate that the camera and the clock pin for their XMPP server:
// the subject and authority key identifiers and a "CA:TRUE", none of them critical, and no other
// extension. The device trusts this one certificate, so it is valid as long as a CA.
func NewPinnedServer(cn string) (certPEM, keyPEM string) {
	key := must.Value(rsa.GenerateKey(rand.Reader, 2048))
	id := sha1.Sum(x509.MarshalPKCS1PublicKey(&key.PublicKey)) // RFC 5280, method 1, as the stock one
	now := time.Now().Add(-5 * time.Minute)
	tmpl := &x509.Certificate{
		SerialNumber:   serial(),
		Subject:        pkix.Name{CommonName: cn},
		NotBefore:      now,
		NotAfter:       now.AddDate(caYears, 0, 0),
		SubjectKeyId:   id[:],
		AuthorityKeyId: id[:],
		ExtraExtensions: []pkix.Extension{
			{Id: oidBasicConstraints, Value: []byte{0x30, 0x03, 0x01, 0x01, 0xff}},
		},
	}
	return issueFor(key, tmpl, tmpl, key)
}

// PublicKeyPEM returns the public key of a certificate in PEM, and its DER bytes.
func PublicKeyPEM(certPEM string) (publicKey string, certDER []byte, err error) {
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil {
		return "", nil, errors.New("not a certificate in PEM")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "", nil, err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: cert.RawSubjectPublicKeyInfo})), block.Bytes, nil
}
