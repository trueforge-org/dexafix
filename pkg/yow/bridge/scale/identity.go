package scale

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// identity is what the last successful probe found, with the secret.
type identity struct {
	probeData
	model     string
	observed  time.Time
	supported bool
}

// Identity is the probed identity as the server and the panel see it, including the secret.
// Show the scale's secret during probe and save it to the admin list for scale connection attempts.
type Identity struct {
	Name              string       `json:"name"`
	MAC               string       `json:"mac"`
	HardwareVersion   int64        `json:"hardwareVersion"`
	Identifier        string       `json:"identifier"`
	BootloaderVersion int64        `json:"bootloaderVersion"`
	FirmwareVersion   int64        `json:"firmwareVersion"`
	RescueVersion     int64        `json:"rescueVersion"`
	Model             string       `json:"model"`
	ObservedAt        string       `json:"observedAt"`
	Supported         bool         `json:"supported"`
	Transport         string       `json:"transport"`
	ConnectionWarning *string      `json:"connectionWarning"`
	SecretAvailable   bool         `json:"secretAvailable"`
	Secret            string       `json:"secret,omitempty"`
	Capabilities      Capabilities `json:"capabilities"`
}

// Feature is a capability that is either false or says how it works.
type Feature string

// MarshalJSON writes false for the empty value.
func (f Feature) MarshalJSON() ([]byte, error) {
	if f == "" {
		return []byte("false"), nil
	}
	return json.Marshal(string(f))
}

// Capabilities is what the probed scale allows. The pointers are members that YOW leaves out for
// some models.
type Capabilities struct {
	OTA                     bool     `json:"ota"`
	ServerRead              bool     `json:"serverRead"`
	ServerWrite             bool     `json:"serverWrite"`
	ServerTransports        []string `json:"serverTransports"`
	HostnameMaxBytes        int      `json:"hostnameMaxBytes"`
	WifiWrite               bool     `json:"wifiWrite"`
	WifiRead                Feature  `json:"wifiRead"`
	WifiConnectionResult    Feature  `json:"wifiConnectionResult"`
	CompleteSetup           bool     `json:"completeSetup"`
	SetTime                 *bool    `json:"setTime,omitempty"`
	Enrollment              *bool    `json:"enrollment,omitempty"`
	VendorFirmwareOfferRead *bool    `json:"vendorFirmwareOfferRead,omitempty"`
	FirmwareRead            bool     `json:"firmwareRead"`
	OTADestinationRead      bool     `json:"otaDestinationRead"`
}

func flag(b bool) *bool { return &b }

const (
	ssidOnly       = Feature("ssid-only")
	deviceReported = Feature("device-reported")
)

func when(ok bool, f Feature) Feature {
	if ok {
		return f
	}
	return ""
}

func transports(ok, https bool) []string {
	switch {
	case !ok:
		return []string{}
	case https:
		return []string{"http", "https"}
	}
	return []string{"http"}
}

// capabilitiesOf is what the identity allows over the framing kind.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.capabilities
func capabilitiesOf(id *identity, spec model, kind string) Capabilities {
	if !id.supported {
		return Capabilities{ServerTransports: []string{}}
	}
	version := id.firmwareVersion
	owner := slices.Contains(spec.ownerFirmware, version)
	known := slices.Contains(spec.knownFirm, version)
	secret := id.secret != ""
	switch {
	case spec.key == "WBS06" && (version == legacyWBS06 || kind == "classic"):
		// Stock v551 fails over BLE; its update goes over classic and nothing else is offered.
		return Capabilities{
			OTA: version == legacyWBS06 && kind == "classic", ServerTransports: []string{},
			SetTime: flag(false), Enrollment: flag(false),
		}
	case spec.key == "WBS05" || spec.key == "WBS05S":
		return Capabilities{
			OTA: known, ServerRead: owner, ServerWrite: owner, ServerTransports: transports(owner, true),
			HostnameMaxBytes: spec.hostnameLimit,
			WifiWrite:        known, WifiRead: when(known, ssidOnly), WifiConnectionResult: when(known, deviceReported),
			CompleteSetup: known, SetTime: flag(known), Enrollment: flag(known && secret), VendorFirmwareOfferRead: flag(false),
		}
	case spec.key == "WBS13":
		limit := 0
		if owner {
			limit = spec.hostnameLimit
		}
		return Capabilities{
			OTA: known, ServerRead: owner, ServerWrite: owner, ServerTransports: transports(owner, true),
			HostnameMaxBytes: limit,
			WifiWrite:        owner, WifiRead: when(owner, ssidOnly), WifiConnectionResult: when(owner, deviceReported),
			CompleteSetup: owner, SetTime: flag(owner), Enrollment: flag(owner && secret), VendorFirmwareOfferRead: flag(false),
		}
	case spec.key == "WBS04":
		// Wi-Fi and setup work on stock firmware; only the server target needs YOW's. v100 is the
		// HTTP-only image.
		return Capabilities{
			OTA: known, ServerRead: owner, ServerWrite: owner, ServerTransports: transports(owner, version >= 101),
			HostnameMaxBytes: spec.hostnameLimit,
			WifiWrite:        true, WifiRead: ssidOnly, WifiConnectionResult: deviceReported,
			CompleteSetup: true, Enrollment: flag(known && secret),
		}
	case spec.key == "WBS08":
		// Stock (3201) and the TLS-only df1 recipe (101) build Withings' host name in their own code
		// and are reached by name redirection, so neither is owner-capable. Only the df2 recipe (102)
		// adds the owner-host WPP command, and it is the sole version in OwnerFirmware, so the owner
		// flag already selects it. Wi-Fi, the clock and setup use the same WPP command family as the
		// other BLE models. The DexaFix versions are below stock on purpose: the A/B bootloader boots
		// the bank with the lowest valid version. Not tried on hardware.
		limit := 0
		if owner {
			limit = spec.hostnameLimit
		}
		return Capabilities{
			OTA: known, ServerRead: owner, ServerWrite: owner, ServerTransports: transports(owner, true),
			HostnameMaxBytes: limit,
			WifiWrite:        known, WifiRead: when(known, ssidOnly), WifiConnectionResult: when(known, deviceReported),
			CompleteSetup: known, SetTime: flag(known), Enrollment: flag(known && secret), VendorFirmwareOfferRead: flag(false),
		}
	}
	body := spec.key == "WBS06"
	limit := spec.hostnameLimit
	if !owner {
		limit = 59
		if body {
			limit = 48
		}
	}
	return Capabilities{
		OTA: known, ServerRead: owner, ServerWrite: owner, ServerTransports: transports(true, body && version >= 124),
		HostnameMaxBytes: limit,
		WifiWrite:        true, WifiRead: ssidOnly, WifiConnectionResult: deviceReported,
		CompleteSetup: true, Enrollment: flag(known && secret),
	}
}

const wbs06ClassicRequired = "WBS06 v551 requires Classic Bluetooth for firmware updates. " +
	"Disconnect, put the scale back in Start App, then use Scan Classic. " +
	"Classic requires a Mac or Linux computer."

// warningFor is what to tell the user about the link to this scale, or "".
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.connection_warning
func warningFor(id *identity, kind string) string {
	if id == nil || !id.supported || id.model != "WBS06" {
		return ""
	}
	if id.firmwareVersion == legacyWBS06 && kind != "classic" {
		return wbs06ClassicRequired
	}
	if id.firmwareVersion != legacyWBS06 && kind == "classic" {
		return "Use Scan BLE to reconnect to this WBS06. Classic is enabled only for the stock v551 firmware update."
	}
	return ""
}

var errNotProbed = protocolError("Probe & Complete Connection first")

// current returns the identity, the model and the capabilities of a probed scale.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.require_identity
func (s *Session) current() (identity, model, Capabilities, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.identity == nil {
		return identity{}, model{}, Capabilities{}, errNotProbed
	}
	return *s.identity, s.spec, capabilitiesOf(s.identity, s.spec, s.kind), nil
}

// supported is current for what only a recognised scale may do.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.require_probe
func (s *Session) supported() (identity, model, Capabilities, error) {
	id, spec, caps, err := s.current()
	if err == nil && !id.supported {
		err = protocolError("This scale is unrecognised; only the read-only firmware lookup is available")
	}
	return id, spec, caps, err
}

// Capabilities returns what the probed scale allows.
func (s *Session) Capabilities() (Capabilities, error) {
	_, _, caps, err := s.current()
	return caps, err
}

// Model is YOW's key of the model: the candidate, or what the probe made of it.
func (s *Session) Model() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.spec.key
}

// Identity returns the probed identity without the secret.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.public_identity
func (s *Session) Identity() (Identity, error) {
	id, _, caps, err := s.current()
	if err != nil {
		return Identity{}, err
	}
	var warning *string
	if w := warningFor(&id, s.kind); w != "" {
		warning = &w
	}
	return Identity{
		Name: id.name, MAC: id.mac, HardwareVersion: id.hardwareVersion, Identifier: id.identifier,
		BootloaderVersion: id.bootloaderVersion, FirmwareVersion: id.firmwareVersion, RescueVersion: id.rescueVersion,
		Model: id.model, ObservedAt: timestamp(id.observed), Supported: id.supported, Transport: s.kind,
		ConnectionWarning: warning, SecretAvailable: id.secret != "", Secret: id.secret, Capabilities: caps,
	}, nil
}

// ForgetIdentity makes a new probe necessary, as after a firmware transfer whose START was sent.
func (s *Session) ForgetIdentity() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.identity = nil
}

// Secret returns the scale's secret, for device.reveal_secret.
//
// yow:mirror bridge/src/yow_bridge/application.py#Application.execute
func (s *Session) Secret() (string, error) {
	id, _, _, err := s.current()
	if err == nil && id.secret == "" {
		err = protocolError("This scale did not provide a secret in its identity response")
	}
	return id.secret, err
}

// Record is the enrolment record of a scale. It holds the secret. The Wi-Fi and server members are
// filled in by the caller from what it read of the scale, and are null until then.
type Record struct {
	Format            string  `json:"format"`
	Model             string  `json:"model"`
	Name              string  `json:"name"`
	MAC               string  `json:"mac"`
	SessionSecret     string  `json:"session_secret"`
	FirmwareVersion   int64   `json:"firmware_version"`
	BootloaderVersion int64   `json:"bootloader_version"`
	HardwareVersion   int64   `json:"hardware_version"`
	RescueVersion     int64   `json:"rescue_version"`
	ProbeIdentifier   string  `json:"probe_identifier"`
	CapturedAt        int64   `json:"captured_at"`
	WifiSSID          *string `json:"wifi_ssid"`
	OwnerHost         *string `json:"owner_host"`
	OwnerTransport    *string `json:"owner_transport"`
}

// Export returns the enrolment record.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#ScaleSession.export
func (s *Session) Export() (Record, error) {
	id, spec, caps, err := s.supported()
	if err != nil {
		return Record{}, err
	}
	if caps.Enrollment == nil || !*caps.Enrollment {
		firmware := "supported firmware"
		if spec.key == "WBS13" {
			firmware = "supported YOW firmware"
		}
		return Record{}, protocolError(fmt.Sprintf("%s import requires %s and a device secret", spec.key, firmware))
	}
	return Record{
		Format: spec.exportFormat, Model: spec.key, Name: id.name, MAC: id.mac, SessionSecret: id.secret,
		FirmwareVersion: id.firmwareVersion, BootloaderVersion: id.bootloaderVersion,
		HardwareVersion: id.hardwareVersion, RescueVersion: id.rescueVersion,
		ProbeIdentifier: id.identifier, CapturedAt: id.observed.Unix(),
	}, nil
}

// timestamp is Python's isoformat of a UTC time: microseconds, left out when zero.
//
// yow:mirror bridge/src/yow_bridge/models/session.py#timestamp
func timestamp(t time.Time) string {
	layout := "2006-01-02T15:04:05.000000-07:00"
	if t.Nanosecond() < 1000 {
		layout = "2006-01-02T15:04:05-07:00"
	}
	return t.UTC().Format(layout)
}
