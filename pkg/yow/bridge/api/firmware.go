package bridgeapi

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/url"
	"regexp"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// The provider and the kind of the firmware job: a stock firmware image is downloaded from Withings by
// a worker (pkg/yow/bridge/firmware). The provider's name is what "serve worker --providers" takes.
// The kind does not start with it, so the backend must not derive the provider from the kind.
const (
	ProviderFirmware = "yow-firmware"
	KindFirmware     = "yow.firmware"
)

// The ways to say which image is wanted.
const (
	// FirmwarePinned is the stock image that the recipe of Model pins.
	FirmwarePinned = "pinned"
	// FirmwareLookup asks Withings, logged in as the scale of Identity, what it offers that scale.
	FirmwareLookup = "lookup"
	// FirmwareURL is the address URL, pasted by an administrator. Nothing checks the bytes.
	FirmwareURL = "url"
	// FirmwareKnown is an image of the server's list of known ones: the lease has its address, and its
	// size and hash when they are known.
	FirmwareKnown = "known"
)

// What a downloaded image was checked against (yow_firmware.verified).
const (
	VerifiedPinned = "pinned" // the pinned size and SHA-256
	VerifiedSHA1   = "sha1"   // the SHA-1 Withings sent over verified HTTPS
	VerifiedNone   = "none"
)

const (
	// FirmwareHost is the only host an image is downloaded from.
	FirmwareHost = "cdnfw.withings.net"
	// MaxFirmwareBytes is the biggest image that is downloaded and stored. It must equal
	// yowstore.MaxFirmwareBytes; it fits the largest known image (the Aura dock, about 34 MB) and
	// keeps the base64 job result under the api's 64 MiB worker body limit.
	MaxFirmwareBytes = 40 << 20
	// maxFirmwareURL bounds an address.
	maxFirmwareURL = 1024
)

// FirmwarePayload is what a lease of a yow.firmware job gives the worker.
type FirmwarePayload struct {
	Mode string `json:"mode"`
	// Model is our name of the model: required for FirmwarePinned, else only echoed in the result.
	Model string `json:"model,omitempty"`
	// URL is the address of FirmwareURL, an https address on FirmwareHost, or of FirmwareKnown, which
	// may be http when SHA256 is set.
	URL string `json:"url,omitempty"`
	// Version, Size and SHA256 describe the image of FirmwareKnown. Size and SHA256 are empty when no
	// hash of it is known.
	Version int    `json:"version,omitempty"`
	Size    int    `json:"size,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
	// Identity is the scale of FirmwareLookup.
	Identity *FirmwareIdentity `json:"identity,omitempty"`
	// ClientCertPEM and ClientKeyPEM are an administrator-supplied TLS client certificate and private
	// key (PEM), presented to Withings when FirmwareLookup needs one (yowprofile.Profile.
	// RequiresClientCert). They exist outside the sealed payload only inside the lease, and are never
	// logged or put in an error.
	ClientCertPEM string `json:"client_cert_pem,omitempty"`
	ClientKeyPEM  string `json:"client_key_pem,omitempty"`
}

// FirmwareIdentity is a real scale, as Withings knows it. Secret is the scale's device secret: it
// exists outside the sealed payload only inside the lease, and is never logged or put in an error.
type FirmwareIdentity struct {
	MAC    string `json:"mac"`
	Secret string `json:"secret"`
	// ModelCode is Withings' code of the model, such as WBS06 (two to four letters and two digits).
	ModelCode       string `json:"model_code"`
	CurrentFirmware int    `json:"current_firmware"`
	ManufacturerID  int    `json:"manufacturer_id,omitempty"`
}

var (
	firmwareSecretRE = regexp.MustCompile(`^[0-9a-fA-F]{16}$`)
	firmwareModelRE  = regexp.MustCompile(`^[A-Z]{2,4}[0-9]{2}$`)
)

// Valid checks the values a lookup is made with. The error names no value.
func (i FirmwareIdentity) Valid() error {
	if _, ok := yowprofile.CanonicalMAC(i.MAC); !ok || !firmwareSecretRE.MatchString(i.Secret) || !firmwareModelRE.MatchString(i.ModelCode) ||
		i.CurrentFirmware < 0 || i.CurrentFirmware > 0xffff || i.ManufacturerID < 0 || i.ManufacturerID > 0x7fffffff {
		return errors.New("invalid scale identity or firmware lookup values")
	}
	return nil
}

// ValidClientIdentity checks a PEM client certificate and private key an administrator gives for a
// firmware lookup that needs one. It refuses a certificate with no matching key, and a certificate
// that is a certificate authority (CA:TRUE) rather than a leaf: a CA has no private key of its own
// and cannot be presented as a client identity. The error says only what is wrong, never the values.
func ValidClientIdentity(certPEM, keyPEM string) error {
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return errors.New("the certificate and key do not form a valid pair")
	}
	if len(pair.Certificate) == 0 {
		return errors.New("no certificate was given")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return errors.New("the certificate could not be parsed")
	}
	if leaf.IsCA {
		return errors.New("this is a certificate authority, not the scale's own client certificate")
	}
	return nil
}

// ParseFirmwareURL accepts an address an image may be downloaded from: on FirmwareHost, without a
// port or a login, with one of the schemes. The error does not repeat the address.
func ParseFirmwareURL(raw string, schemes ...string) (*url.URL, error) {
	bad := errors.New("the firmware address is not an address of " + FirmwareHost)
	u, err := url.Parse(raw)
	if err != nil || len(raw) > maxFirmwareURL || u.Host != FirmwareHost || u.User != nil || len(u.Path) < 2 {
		return nil, bad
	}
	for _, s := range schemes {
		if u.Scheme == s {
			u.Fragment, u.RawFragment = "", ""
			return u, nil
		}
	}
	return nil, bad
}

// FirmwareResult is what the worker downloaded. The backend checks it again (size, hashes, the pins)
// before it stores the image, and keeps only hash and size in the stored job result.
type FirmwareResult struct {
	// Offered is false when a lookup succeeded and Withings offered no firmware: the rest but Model
	// is then empty.
	Offered bool   `json:"offered"`
	Model   string `json:"model,omitempty"`
	// Version is the stock version, known for FirmwarePinned and FirmwareKnown only.
	Version int `json:"version,omitempty"`
	// SourceURL is the address the bytes came from.
	SourceURL string `json:"source_url,omitempty"`
	Verified  string `json:"verified,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
	Size      int    `json:"size,omitempty"`
	Image     []byte `json:"image,omitempty"` // base64 in JSON
}
