package bridgefirmware

import (
	"crypto/x509"
	"encoding/pem"

	"github.com/trueforge-org/dexafix/pkg/shared/must"
)

// wbs08ModelCAPEM is the public CN=WBS08 model CA embedded in the stock WBS08 image (230-byte
// DER, SHA-256 03c1e3947f491418d6c97452c43fd4650dd51c4ef18aa588b9eb04194e7b0ac6). it is
// the trust anchor of wbs08-ws.withings.net, whose server sends only its leaf certificate.
const wbs08ModelCAPEM = `-----BEGIN CERTIFICATE-----
MIHjMIGWoAMCAQICAQowBQYDK2VwMBAxDjAMBgNVBAMMBVdCUzA4MCAXDTIxMDIx
NjAwMDAwMFoYDzIxMjEwMjE1MjM1OTU5WjAQMQ4wDAYDVQQDDAVXQlMwODAqMAUG
AytlcAMhAGpYo+I0dwgE+U31Ry8fd5amHforIUpPwWHsbXT9fzRCoxMwETAPBgNV
HRMBAf8EBTADAQH/MAUGAytlcANBAKEBV3zLIOXL6kCHQMunUMm+zyLbNm+2KUsv
ilG3xEqr+o5jv3OtS8NUFMbHHzFN1TR8QWIRZRYzTfRrHyI94wE=
-----END CERTIFICATE-----
`

var wbs08ModelCA = parseModelCA()

func parseModelCA() *x509.Certificate {
	block, _ := pem.Decode([]byte(wbs08ModelCAPEM))
	return must.Value(x509.ParseCertificate(block.Bytes))
}

// rootsFor returns the trusted server roots of a model's lookup host, or nil to use the system
// roots. The WBS08 factory host is signed by its model CA, not a public one.
func rootsFor(modelCode string) *x509.CertPool {
	if modelCode != "WBS08" {
		return nil
	}
	pool := x509.NewCertPool()
	pool.AddCert(wbs08ModelCA)
	return pool
}
