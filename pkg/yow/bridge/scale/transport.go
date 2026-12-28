package scale

import (
	"context"
	"slices"
	"strings"
)

// Transport is an open link to one scale: ordered bytes, never model commands.
type Transport interface {
	// Write sends one packet: on BLE one ATT write with response. It must not keep data.
	Write(ctx context.Context, data []byte) error
	// Close disconnects. It must not be called from the receive or disconnected callbacks.
	Close() error
	// MaxWrite is the biggest packet one Write takes (see MaxWriteForMTU).
	MaxWrite() int
	// Info is what discovery of the services said about the scale.
	Info() TransportInfo
}

// TransportInfo is what the transport knows about the scale before it is probed.
type TransportInfo struct {
	// WPPProfile is the model of the service pair that answered (see WPPProfiles), or "".
	WPPProfile string
	// IdentityOnly is set for a service pair that only allows the identity request until the model
	// is confirmed by the probe.
	IdentityOnly bool
}

// Candidate is a scale seen by a scan; its name and model are hints only.
type Candidate struct {
	DeviceID       string `json:"deviceId"`
	Name           string `json:"name"`
	RSSI           *int   `json:"rssi"`
	ModelCandidate string `json:"modelCandidate"`
	Presence       string `json:"presence"`

	// What the advertisement held, for the local diagnostics tool only: never sent to a server.
	AdvertisedServices []string `json:"-"`
	NamePresent        bool     `json:"-"`
}

// Backend discovers scales and connects to them.
//
// yow:mirror bridge/src/yow_bridge/transports/__init__.py#backend
type Backend interface {
	// Scan reports candidates until ctx ends, or until there is nothing more to report. The end of
	// ctx is how a scan is timed and stopped, and is not an error.
	Scan(ctx context.Context, found func(Candidate)) error
	// Connect opens a device that Scan reported. receive gets every notification and disconnected
	// is called when the link is lost or closed; both may be called before Connect returns, and
	// receive may be called from within Write.
	Connect(ctx context.Context, deviceID string, receive func([]byte), disconnected func()) (Transport, error)
}

// WPPService is one GATT service and characteristic pair on which a scale speaks WPP.
type WPPService struct {
	Service, Characteristic string
	// Profile is the transport hint. A shared pair cannot identify a model.
	Profile string
}

// wppServices lists the known pairs, in the order they are tried. The first is the only one that is
// not identity-only.
//
// yow:mirror bridge/src/yow_bridge/transports/ble.py#WPP_SERVICES
var wppServices = []WPPService{
	{"00000020-5749-5448-0007-000000000000", "00000024-5749-5448-0007-000000000000", "WBS06"},
	{"00000020-5749-5448-0010-000000000000", "00000024-5749-5448-0010-000000000000", "WBS13"},
	{"00000020-5749-5448-0005-000000000000", "00000024-5749-5448-0005-000000000000", "WBS05"},
	{"00000020-5749-5448-0006-000000000000", "00000024-5749-5448-0006-000000000000", "WBS04"},
	{"00000020-5749-5448-000d-000000000000", "00000024-5749-5448-000d-000000000000", "WBS05S"},
	{"00000020-5749-5448-000a-000000000000", "00000024-5749-5448-000a-000000000000", "WBS08"},
	{"00000000-0000-5749-5448-494e47530000", "00000004-0000-5749-5448-494e47530000", SharedWPPProfile},
	// The Sleep mat, which is not a scale: Session.Probe refuses it. It may also use the pair above.
	{sleepService, "00000024-5749-5448-003f-000000000000", sleepModel},
}

// SharedWPPProfile names a transport, not a confirmed product.
const SharedWPPProfile = "shared WBS12/WSM02"

const (
	sleepModel   = "WSM02"
	sleepService = "00000020-5749-5448-003f-000000000000"
)

// WPPServices returns the known pairs, in the order they are tried.
func WPPServices() []WPPService { return slices.Clone(wppServices) }

// Info is the TransportInfo of a link over this pair.
func (s WPPService) Info() TransportInfo {
	return TransportInfo{WPPProfile: s.Profile, IdentityOnly: s != wppServices[0]}
}

// ScaleCandidate reports whether an advertisement may be a scale.
//
// yow:mirror bridge/src/yow_bridge/transports/ble.py#scale_candidate
func ScaleCandidate(name string, serviceUUIDs []string) bool {
	for _, s := range wppServices {
		if slices.ContainsFunc(serviceUUIDs, func(u string) bool { return strings.EqualFold(u, s.Service) }) {
			return true
		}
	}
	return strings.HasPrefix(strings.ToLower(name), "body") || SleepCandidate(name, nil)
}

// SleepCandidate reports whether a name or a service UUID points at a Withings Sleep mat. It is a
// hint: other makers use the word too. The service that the mat shares with the WBS12 does not count.
func SleepCandidate(name string, serviceUUIDs []string) bool {
	if slices.ContainsFunc(serviceUUIDs, func(u string) bool { return strings.EqualFold(u, sleepService) }) {
		return true
	}
	name = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(name)), "withings ")
	rest, ok := strings.CutPrefix(name, "sleep")
	return ok && (rest == "" || strings.ContainsRune(" -_", rune(rest[0]))) || strings.HasPrefix(name, "wsm02")
}

// MaxWriteForMTU is the biggest BLE write for a negotiated ATT MTU.
//
// yow:mirror bridge/src/yow_bridge/transports/ble.py#Backend.connect
func MaxWriteForMTU(mtu int) int { return min(512, max(20, mtu-3)) }
