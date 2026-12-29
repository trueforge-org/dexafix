package mtls

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/must"
)

// The deployment's own CA, for the certificates that people and scales see (the web pages' and the
// YOW gateway's). It has nothing to do with mutual TLS between the processes: those links have CAs of
// their own, whose keys are thrown away. This CA's key is kept, by `dexafix secrets init` only, so
// that somebody who trusts the CA once also trusts every certificate that follows.

// caYears is the validity of the CA: replacing it means trusting a new one on every device.
const caYears = 100

// CA issues server certificates.
type CA struct {
	cert *x509.Certificate
	key  crypto.Signer // ECDSA; Ed25519 for a compact CA (device.go)
}

// NewCA makes a CA and returns its certificate and private key in PEM. It can issue server
// certificates only: no further CA, and no client certificate.
func NewCA() (certPEM, keyPEM string) {
	key := must.Value(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	now := time.Now().Add(-5 * time.Minute) // tolerate small clock differences between hosts
	tmpl := &x509.Certificate{
		SerialNumber:          serial(),
		Subject:               pkix.Name{CommonName: "DexaFix local CA", Organization: []string{"DexaFix"}},
		NotBefore:             now,
		NotAfter:              now.AddDate(caYears, 0, 0),
		IsCA:                  true,
		BasicConstraintsValid: true,
		MaxPathLenZero:        true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der := must.Value(x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key))
	return pemCert(der), pemKey(key)
}

// ParseCA reads what NewCA made.
func ParseCA(certPEM, keyPEM string) (*CA, error) {
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return nil, fmt.Errorf("the CA certificate and its key do not belong together or are not PEM: %w", err)
	}
	key, ok := pair.PrivateKey.(*ecdsa.PrivateKey)
	if !ok || !pair.Leaf.IsCA {
		return nil, errors.New("this is not a CA with an ECDSA key")
	}
	return &CA{cert: pair.Leaf, key: key}, nil
}

var hostNameRE = regexp.MustCompile(`^(\*\.)?[a-z0-9_]([a-z0-9._-]*[a-z0-9_])?$`)

// ServerNames checks the names and addresses for a server certificate and brings them in one form:
// lower case, without duplicates, and with localhost and the loopback addresses.
func ServerNames(names []string) ([]string, error) {
	var out []string
	for _, n := range append([]string{"localhost", "127.0.0.1", "::1"}, names...) {
		n = strings.ToLower(strings.TrimSpace(n))
		if ip := net.ParseIP(n); ip != nil {
			n = ip.String()
		} else if n != "" && (len(n) > 253 || !hostNameRE.MatchString(n)) {
			return nil, fmt.Errorf("%q is not a host name or an IP address: write it without https://, port or path", n)
		}
		if n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out, nil
}

// IssueServer makes a key and a server certificate for names, which come from ServerNames.
func (c *CA) IssueServer(names []string, cn string, validity time.Duration) (certPEM, keyPEM string) {
	return issue(serverTemplate(names, cn, validity), c.cert, c.key)
}

func serverTemplate(names []string, cn string, validity time.Duration) *x509.Certificate {
	now := time.Now().Add(-5 * time.Minute)
	tmpl := &x509.Certificate{
		SerialNumber:          serial(),
		Subject:               pkix.Name{CommonName: cn, Organization: []string{"DexaFix"}},
		NotBefore:             now,
		NotAfter:              now.Add(validity),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	addNames(tmpl, names)
	return tmpl
}

// addNames puts names and addresses in a certificate's subject alternative names.
func addNames(tmpl *x509.Certificate, names []string) {
	for _, n := range names {
		if ip := net.ParseIP(n); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, n)
		}
	}
}

// Current reports whether a certificate and key are still good to serve: they belong together, this
// CA issued them, they are for exactly names, and at least left of their validity remains.
func (c *CA) Current(certPEM, keyPEM string, names []string, left time.Duration) bool {
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return false
	}
	leaf := pair.Leaf
	got := slices.Clone(leaf.DNSNames)
	for _, ip := range leaf.IPAddresses {
		got = append(got, ip.String())
	}
	want := slices.Clone(names)
	slices.Sort(got)
	slices.Sort(want)
	return leaf.CheckSignatureFrom(c.cert) == nil && slices.Equal(got, want) && time.Until(leaf.NotAfter) >= left
}
