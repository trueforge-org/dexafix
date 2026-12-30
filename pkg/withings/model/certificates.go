package devicemodel

import (
	"slices"
	"strings"
)

// CertificateKind is what kind of server certificate a device's TLS code takes.
type CertificateKind string

const (
	// CertCompact: a small Ed25519 certificate from a self-signed Ed25519 CA of the model's own, which
	// takes the place of the CA built into the stock firmware.
	CertCompact CertificateKind = "ed25519"
	// CertRSA: an RSA certificate from the deployment's own CA.
	CertRSA CertificateKind = "rsa"
	// CertPinned: a self-signed RSA certificate that takes the place of the one server certificate the
	// stock firmware pins.
	CertPinned CertificateKind = "rsa-pinned"
)

// DeviceCertificate is what one device needs so that it could verify this server. secrets init makes
// it, and a reverse proxy presents it on the host name of the device's model. No firmware carries
// these CAs yet.
type DeviceCertificate struct {
	// Device is the model. CommonName is the name in the stock certificate that ours takes the place of
	// (compact and pinned). Use tells apart the certificates of a device that needs more than one.
	Device, CommonName, Use string
	Kind                    CertificateKind
	// Analysed: the requirements were read from the device's firmware (never tried on a device). False
	// means a best guess.
	Analysed bool
}

// Folder is the name of the certificate's folder.
func (d DeviceCertificate) Folder() string {
	if d.Use != "" {
		return strings.ToLower(d.Device) + "-" + d.Use
	}
	return strings.ToLower(d.Device)
}

// Anchored reports whether the certificate has an anchor of its own, made once, rather than being
// issued by the deployment's CA.
func (d DeviceCertificate) Anchored() bool { return d.Kind == CertCompact || d.Kind == CertPinned }

// CarriesHost reports whether the certificate can be for a host name of ours. A pinned one is only for
// the name in the firmware.
func (d DeviceCertificate) CarriesHost() bool { return d.Kind != CertPinned }

// xmppHost is the name in the certificate that the camera and the clock pin.
const xmppHost = "xmpp.withings.net"

func pinned(device, use string, analysed bool) DeviceCertificate {
	return DeviceCertificate{Device: device, CommonName: xmppHost, Use: use, Kind: CertPinned, Analysed: analysed}
}

func compact(device, cn string, analysed bool) DeviceCertificate {
	return DeviceCertificate{Device: device, CommonName: cn, Kind: CertCompact, Analysed: analysed}
}

// deviceCertificates holds the sources: docs/developer/31-stock-tls-verification.md (the scales) and
// the certificates and TLS notes of docs/research/firmware-analysis (the others). Devices without TLS
// are not listed: WS-30, WS-50 (WBS02 and WBS03), WBS01 and WSM01.
var deviceCertificates = []DeviceCertificate{
	compact("WBS04", "WBS04", true), // firmware 2231
	compact("WBS05", "WBS05", true),
	compact("WBS05S", "WBS05s", true),
	compact("WBS06", "WBS06", true),
	compact("WBS08", "WBS08", true), // firmware 3201: the CA was found, the verifier was not traced
	compact("WBS13", "WBS13", true),
	// The Sleep mat's firmware carries two CAs.
	compact("WSM02", "WSM02", true),
	compact("WUP01", "WUP01", true),
	// No firmware was analysed: a guess from the models above.
	compact("WBS07", "WBS07", false),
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
	// Older firmware (1751 of the scale, 1531 of the mat) offers RSA cipher suites only and carries no
	// CA. What it accepts was not traced. The model's host needs both of its certificates, as the
	// firmware decides which one fits.
	{Device: "WBS04", Use: "rsa", Kind: CertRSA},
	{Device: "WSM02", Use: "rsa", Kind: CertRSA},
	// The clock and the camera pin one self-signed certificate for XMPP (the clock up to firmware 905),
	// the same in both images. WBP01: a guess from the camera.
	pinned("WBP02", "", true),
	pinned("WBP01", "", false),
	pinned("WSD01", "xmpp", true),
	// The clock also checks servers against its bundle of public CAs, where ours would be added.
	{Device: "WSD01", Kind: CertRSA},
	// Its firmware parses RSA and ECDSA certificates; what it accepts was not traced.
	{Device: "SCT01", Kind: CertRSA},
}

// DeviceCertificates lists the devices that get a certificate.
func DeviceCertificates() []DeviceCertificate {
	return append([]DeviceCertificate(nil), deviceCertificates...)
}

// HostModels lists the models that can have a host name of their own in a certificate, each once.
func HostModels() (out []string) {
	for _, d := range deviceCertificates {
		if d.CarriesHost() && !slices.Contains(out, d.Device) {
			out = append(out, d.Device)
		}
	}
	return out
}
