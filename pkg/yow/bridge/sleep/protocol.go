// Package sleep is the Bluetooth WPP core for a Withings Sleep mat (WSM02) that has been factory
// reset. It probes the mat, transfers patched firmware, configures the owner server and Wi-Fi,
// installs an account secret, completes set-up and reboots. It does no I/O of its own: bytes go
// through a Transport, as in pkg/yow/bridge/scale.
package sleep

import (
	"encoding/binary"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// Model is the product name the probe must carry.
const Model = "WSM02"

// Bootloader is the bootloader version of a WSM02.
const Bootloader = 6

// Limits of the Sleep mat commands.
const (
	MaxImageBytes      = 1_024_000
	MaxServerHostBytes = 48
	AccountSecretLen   = 32
)

// firmwareSpec is what one accepted firmware version can do.
type firmwareSpec struct {
	Version        uint32
	Patched        bool // has the 0x0170 owner target command
	JoinTestsOwner bool // build 116 and later: 0x0103 resolves and probes the owner target
}

// firmwareSpecs is the small table of firmware versions we accept. Add a row to support another
// patched build. Stock 6201 has no owner target; 105 tests the factory name during Wi-Fi join; 129
// is the recommended build and 105 remains the fallback.
var firmwareSpecs = []firmwareSpec{
	{Version: 6201, Patched: false, JoinTestsOwner: false},
	{Version: 105, Patched: true, JoinTestsOwner: false},
	{Version: 129, Patched: true, JoinTestsOwner: true},
}

func lookupFirmware(version uint32) (firmwareSpec, bool) {
	for _, spec := range firmwareSpecs {
		if spec.Version == version {
			return spec, true
		}
	}
	return firmwareSpec{}, false
}

// Capabilities is what the probed mat allows.
type Capabilities struct {
	OTA                bool `json:"ota"`
	ServerTarget       bool `json:"serverTarget"`
	Wifi               bool `json:"wifi"`
	AccountSecret      bool `json:"accountSecret"`
	CompleteSetup      bool `json:"completeSetup"`
	Reboot             bool `json:"reboot"`
	WifiJoinTestsOwner bool `json:"wifiJoinTestsOwner"`
}

func capabilitiesFor(spec firmwareSpec) Capabilities {
	return Capabilities{
		OTA: true, ServerTarget: spec.Patched, Wifi: true, AccountSecret: true,
		CompleteSetup: true, Reboot: true, WifiJoinTestsOwner: spec.JoinTestsOwner,
	}
}

// Identity is the probed mat, without its secret.
type Identity struct {
	Name              string       `json:"name"`
	Model             string       `json:"model"`
	MAC               string       `json:"mac"`
	HardwareVersion   uint32       `json:"hardwareVersion"`
	Identifier        string       `json:"identifier"`
	BootloaderVersion uint32       `json:"bootloaderVersion"`
	FirmwareVersion   uint32       `json:"firmwareVersion"`
	RescueVersion     uint32       `json:"rescueVersion"`
	FactoryState      *uint32      `json:"factoryState,omitempty"`
	ObservedAt        string       `json:"observedAt"`
	Supported         bool         `json:"supported"`
	Transport         string       `json:"transport"`
	SecretAvailable   bool         `json:"secretAvailable"`
	Capabilities      Capabilities `json:"capabilities"`
}

// deviceIdentity is the probed identity with the secret and the firmware row (internal only).
type deviceIdentity struct {
	Identity
	secret string
	spec   firmwareSpec
}

// probeData is the raw identity reply before validation.
type probeData struct {
	name, mac, secret, identifier                       string
	hardwareVersion, bootloaderVersion, firmwareVersion uint32
	rescueVersion                                       uint32
	factoryState                                        *uint32
}

// decodeProbeFrame reads TLV 0x0101 and the optional factory state TLV 0x012c. The reply is
// untrusted: every length is checked before slicing.
func decodeProbeFrame(f scale.Frame) (probeData, error) {
	var p probeData
	data, err := f.Value(0x101)
	if err != nil {
		return p, err
	}
	if len(data) < 4 {
		return p, protocolError("Truncated probe reply")
	}
	offset := 4
	text := func() (string, error) {
		if offset >= len(data) {
			return "", protocolError("Truncated probe string")
		}
		n := int(data[offset])
		offset++
		if offset+n > len(data) {
			return "", protocolError("Truncated probe string")
		}
		value := data[offset : offset+n]
		offset += n
		if !utf8.Valid(value) {
			return "", protocolError("Invalid UTF-8 in probe reply")
		}
		return string(value), nil
	}
	number := func() (uint32, error) {
		if offset+4 > len(data) {
			return 0, protocolError("Truncated probe number")
		}
		value := binary.BigEndian.Uint32(data[offset:])
		offset += 4
		return value, nil
	}
	if p.name, err = text(); err != nil {
		return probeData{}, err
	}
	if p.mac, err = text(); err != nil {
		return probeData{}, err
	}
	if p.secret, err = text(); err != nil {
		return probeData{}, err
	}
	if p.hardwareVersion, err = number(); err != nil {
		return probeData{}, err
	}
	if p.identifier, err = text(); err != nil {
		return probeData{}, err
	}
	if p.bootloaderVersion, err = number(); err != nil {
		return probeData{}, err
	}
	if p.firmwareVersion, err = number(); err != nil {
		return probeData{}, err
	}
	if p.rescueVersion, err = number(); err != nil {
		return probeData{}, err
	}
	if offset != len(data) {
		return probeData{}, protocolError("Unexpected probe trailing data")
	}
	tlvs, _ := f.TLVs() // Value above has read the whole payload
	for _, tlv := range tlvs {
		if tlv.Kind != 0x12c {
			continue
		}
		if len(tlv.Value) == 0 || len(tlv.Value) > 4 {
			return probeData{}, protocolError("Invalid factory state in probe reply")
		}
		var state uint32
		for _, b := range tlv.Value {
			state = state<<8 | uint32(b)
		}
		p.factoryState = &state
	}
	return p, nil
}

var (
	macSeparators = strings.NewReplacer(":", "", "-", "")
	macHex        = regexp.MustCompile(`^[0-9A-F]{12}$`)
	secretHex     = regexp.MustCompile(`^[0-9a-fA-F]{16}$`)
)

// normalizeMAC strips separators and uppercases a MAC, as the rest of the bridge stores it.
func normalizeMAC(value string) (string, error) {
	mac := strings.ToUpper(macSeparators.Replace(value))
	if !macHex.MatchString(mac) {
		return "", protocolError("Probe contains an invalid device identity")
	}
	return mac, nil
}

// A mat that we signed in to need not report its factory secret any more.
func validateProbeIdentity(p probeData, signedIn bool) (Identity, firmwareSpec, error) {
	if !scale.SleepCandidate(p.name, nil) {
		return Identity{}, firmwareSpec{}, ErrNotAMat
	}
	if p.bootloaderVersion != Bootloader {
		return Identity{}, firmwareSpec{}, &Error{
			Kind:    UnsupportedFirmwareError,
			Code:    ErrUnsupportedFirmware.Code,
			Message: fmt.Sprintf("Unsupported Sleep mat bootloader %d (expected %d)", p.bootloaderVersion, Bootloader),
		}
	}
	spec, ok := lookupFirmware(p.firmwareVersion)
	if !ok {
		return Identity{}, firmwareSpec{}, &Error{
			Kind:    UnsupportedFirmwareError,
			Code:    ErrUnsupportedFirmware.Code,
			Message: fmt.Sprintf("Unsupported Sleep mat firmware %d", p.firmwareVersion),
		}
	}
	mac, err := normalizeMAC(p.mac)
	if err != nil {
		return Identity{}, firmwareSpec{}, err
	}
	available := secretHex.MatchString(p.secret)
	if !available && !signedIn {
		return Identity{}, firmwareSpec{}, protocolError("Probe contains an invalid device identity")
	}
	return Identity{
		Name: p.name, Model: Model, MAC: mac, HardwareVersion: p.hardwareVersion,
		Identifier: p.identifier, BootloaderVersion: p.bootloaderVersion,
		FirmwareVersion: p.firmwareVersion, RescueVersion: p.rescueVersion,
		FactoryState: p.factoryState, Supported: true, Transport: "ble",
		SecretAvailable: available, Capabilities: capabilitiesFor(spec),
	}, spec, nil
}

// timestamp formats a UTC time in the bridge contract's Python isoformat style.
func timestamp(t time.Time) string {
	layout := "2006-01-02T15:04:05.000000-07:00"
	if t.Nanosecond() < 1000 {
		layout = "2006-01-02T15:04:05-07:00"
	}
	return t.UTC().Format(layout)
}
