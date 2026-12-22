package scalebackend

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	yowcommon "github.com/trueforge-org/dexafix/pkg/yow/common"
)

// MaxRecordBytes is the biggest enrolment record accepted (YOW: 4 KB).
const MaxRecordBytes = 4096

// Record is a checked enrolment record: what a scale was set up with, as exported by the bridge or
// by YOW's own tools. It carries the scale's secret, so it is never logged or returned.
type Record struct {
	Model                                               yowcommon.Model
	Name                                                string
	MAC                                                 string // normalised: 12 hex digits, upper case
	Secret                                              string // 16 hex digits
	HardwareVersion, BootloaderVersion, FirmwareVersion int
	RescueVersion                                       int
	CapturedAt                                          time.Time
	WifiSSID, OwnerHost, OwnerTransport                 string
}

// recordJSON is the wire form. Numbers are read as json.Number so that 1.5 is refused, not rounded.
type recordJSON struct {
	Format          string      `json:"format"`
	Model           string      `json:"model"`
	Name            *string     `json:"name"`
	MAC             string      `json:"mac"`
	SessionSecret   string      `json:"session_secret"`
	HardwareVersion json.Number `json:"hardware_version"`
	BootloaderVer   json.Number `json:"bootloader_version"`
	FirmwareVersion json.Number `json:"firmware_version"`
	RescueVersion   json.Number `json:"rescue_version"`
	CapturedAt      json.Number `json:"captured_at"`
	WifiSSID        *string     `json:"wifi_ssid"`
	OwnerHost       *string     `json:"owner_host"`
	OwnerTransport  *string     `json:"owner_transport"`
	ProbeIdentifier any         `json:"probe_identifier"`
}

var secretRE = regexp.MustCompile(`^[0-9a-fA-F]{16}$`)

func recordInt(n json.Number, what string) (int, error) {
	v, err := n.Int64()
	if n == "" || err != nil || v < 0 || v > 0xffffffff {
		return 0, fmt.Errorf("Invalid device %s", what)
	}
	return int(v), nil
}

// ParseRecord checks an enrolment record the way YOW's parseDeviceRecord does (design section 7.3):
// at most 4 KB; the model, the format and the advertised name agree; the MAC and the 16 hex digit
// secret are valid; the versions are the ones reviewed for the model; the owner target fits the
// model. now is the clock the capture time is held to.
//
// yow:mirror server/ts/app.ts#parseDeviceRecord
func ParseRecord(raw []byte, now time.Time) (Record, error) {
	if len(raw) < 1 || len(raw) > MaxRecordBytes {
		return Record{}, errors.New("Device record must be at most 4 KB")
	}
	var in recordJSON
	if err := json.Unmarshal(raw, &in); err != nil {
		return Record{}, errors.New("Device record is not valid JSON")
	}
	name := in.Model
	if name == "WS50" { // early bridges exported the product name as the model code
		name = "WBS02"
	}
	m, ok := yowcommon.Lookup(name)
	if !ok || in.Format != m.ExportFormat || in.Name == nil || !regexp.MustCompile("(?i)"+m.NamePattern).MatchString(*in.Name) {
		return Record{}, errors.New("Unsupported device enrollment record")
	}
	rec := Record{Model: m, Name: *in.Name}
	if rec.MAC, ok = yowcommon.CanonicalMAC(in.MAC); !ok {
		return Record{}, errors.New("Invalid MAC address")
	}
	if !secretRE.MatchString(in.SessionSecret) {
		return Record{}, errors.New("Invalid device secret")
	}
	rec.Secret = in.SessionSecret
	var err error
	for _, f := range []struct {
		dst  *int
		n    json.Number
		what string
	}{
		{&rec.HardwareVersion, in.HardwareVersion, "hardware_version"}, {&rec.BootloaderVersion, in.BootloaderVer, "bootloader_version"},
		{&rec.FirmwareVersion, in.FirmwareVersion, "firmware_version"}, {&rec.RescueVersion, in.RescueVersion, "rescue_version"},
	} {
		if *f.dst, err = recordInt(f.n, f.what); err != nil {
			return Record{}, err
		}
	}
	at, err := recordInt(in.CapturedAt, "captured_at")
	if err != nil {
		return Record{}, err
	}
	if at < 1 || int64(at) > now.Unix()+300 {
		return Record{}, errors.New("Invalid device capture time")
	}
	rec.CapturedAt = time.Unix(int64(at), 0).UTC()
	knownFirmware := false
	for _, v := range m.EnrolledFirmware {
		knownFirmware = knownFirmware || v == rec.FirmwareVersion
	}
	if m.Transport == yowcommon.BLE && (rec.HardwareVersion != 0xffffff || rec.BootloaderVersion != m.Bootloader || !knownFirmware) {
		return Record{}, fmt.Errorf("BLE identity is outside the reviewed %s profile", in.Model)
	}
	if m.Transport == yowcommon.Classic && (rec.BootloaderVersion != m.Bootloader || !knownFirmware) {
		return Record{}, fmt.Errorf("Classic identity is outside the reviewed %s profile", m.Label)
	}
	if in.WifiSSID != nil {
		if len(*in.WifiSSID) > 32 {
			return Record{}, errors.New("Invalid Wi-Fi SSID")
		}
		rec.WifiSSID = *in.WifiSSID
	}
	if in.OwnerHost != nil {
		if err := checkOwner(m, rec.FirmwareVersion, *in.OwnerHost, in.OwnerTransport); err != nil {
			return Record{}, err
		}
		rec.OwnerHost, rec.OwnerTransport = *in.OwnerHost, *in.OwnerTransport
	} else if in.OwnerTransport != nil {
		return Record{}, errors.New("Owner transport requires a host")
	}
	return rec, nil
}

func checkOwner(m yowcommon.Model, firmware int, host string, transport *string) error {
	bad := errors.New("Invalid owner target")
	pat := fmt.Sprintf("^[a-z0-9.-]{1,%d}$", m.HostnameLimit)
	if m.Transport == yowcommon.BLE {
		pat = "(?i)" + pat
	}
	if !regexp.MustCompile(pat).MatchString(host) || transport == nil {
		return bad
	}
	if m.Transport == yowcommon.Classic {
		ok := *transport == "http"
		fw := false
		for _, v := range m.OwnerFirmware {
			fw = fw || v == firmware
		}
		if !ok || !fw {
			return bad
		}
		return nil
	}
	if *transport != "http" && *transport != "https" {
		return bad
	}
	return nil
}

// NeedsCapture reports whether the model has to be captured from Withings before its first
// session (a WBS06 replays captured settings).
func NeedsCapture(m yowcommon.Model) bool { return m.ReplaysFixtures || m.Name == "WBS04" }
