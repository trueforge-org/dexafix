package devicemodel

import "strings"

// CertificateKind is what kind of server certificate a device's TLS code takes.
type CertificateKind string

const (
	// CertCompact: a small Ed25519 certificate from a self-signed Ed25519 CA of the model's own, which
	// takes the place of the CA built into the stock firmware.
	CertCompact CertificateKind = "ed25519"
	// CertECDSA: a P-256 certificate from the deployment's own CA.
	CertECDSA CertificateKind = "ecdsa"
	// CertRSA: an RSA certificate from the deployment's own CA.
	CertRSA CertificateKind = "rsa"
)

// DeviceCertificate is what one device needs so that it could verify this server. Nothing uses the
// certificates yet: no firmware carries these CAs.
type DeviceCertificate struct {
	// Device is the model; CommonName is the name of a compact CA, which is the name in the stock CA.
	Device, CommonName string
	Kind               CertificateKind
	// Analysed: the requirements were read from the device's firmware (never tried on a device). False
	// means a best guess.
	Analysed bool
}

// Folder is the name of the model's folder.
func (d DeviceCertificate) Folder() string { return strings.ToLower(d.Device) }

func compact(device, cn string, analysed bool) DeviceCertificate {
	return DeviceCertificate{Device: device, CommonName: cn, Kind: CertCompact, Analysed: analysed}
}

// deviceCertificates holds the sources: docs/developer/31-stock-tls-verification.md (the scales) and
// the certificates and TLS notes of docs/research/firmware-analysis (the others). Devices without TLS
// are not listed: WS-30, WS-50 (WBS02 and WBS03), WBS01 and WSM01.
var deviceCertificates = []DeviceCertificate{
	compact("WBS04", "WBS04", true), // firmware 2231; 1751 uses RSA and is not covered
	compact("WBS05", "WBS05", true),
	compact("WBS05S", "WBS05s", true),
	compact("WBS06", "WBS06", true),
	compact("WBS13", "WBS13", true),
	// The Sleep mat's firmware carries two CAs.
	compact("WSM02", "WSM02", true),
	compact("WUP01", "WUP01", true),
	// No firmware was analysed: a guess from the models above.
	compact("WBS07", "WBS07", false),
	compact("WBS08", "WBS08", false),
	compact("WBS09", "WBS09", false),
	compact("WBS10", "WBS10", false),
	compact("WBS11", "WBS11", false),
	compact("WBS12", "WBS12", false),
	compact("WBS12C", "WBS12C", false),
	compact("WBS14", "WBS14", false),
	compact("WBS15", "WBS15", false),
	compact("WBS16", "WBS16", false),
	compact("WPM04", "WPM04", false),
	compact("WPM05", "WPM05", false),
	compact("WPM06", "WPM06", false),
	compact("WPM07", "WPM07", false),
	compact("WPM08", "WPM08", false),
	// Linux devices with OpenSSL or LibreSSL (WBP01: a guess from WBP02).
	{Device: "WSD01", Kind: CertECDSA},
	{Device: "WBP01", Kind: CertECDSA},
	{Device: "WBP02", Kind: CertECDSA},
	// Its firmware parses RSA and ECDSA certificates; what it accepts was not traced.
	{Device: "SCT01", Kind: CertRSA},
}

// DeviceCertificates lists the devices that get a certificate.
func DeviceCertificates() []DeviceCertificate {
	return append([]DeviceCertificate(nil), deviceCertificates...)
}
