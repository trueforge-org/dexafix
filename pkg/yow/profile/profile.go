// Package yowprofile holds the firmware side of the supported scales: the names, the versions and the
// enrolment record that YOW's firmware and bridge know a scale by. It is pure data and imports the
// standard library only. What a scale speaks to a server is in pkg/withings/model.
package yowprofile

import (
	"regexp"
	"strings"
)

// Transport is how a model reaches its host.
type Transport string

// BLE models speak HTTP or HTTPS; classic ones (WS-30, WS-50) speak plain HTTP only.
const (
	BLE     Transport = "ble"
	Classic Transport = "classic"
)

// Profile is the firmware profile of one supported scale model.
type Profile struct {
	// Name is our name for the model (WS30 and WS50 for what YOW keys WBS03 and WBS02); YOWKey is
	// YOW's registry key.
	Name, YOWKey string
	// Label is the display name on a Scales page.
	Label     string
	Transport Transport
	// HostnameLimit is the longest host name the scale accepts, in bytes.
	HostnameLimit int
	// Bootloader, EnrolledFirmware and OwnerFirmware are the versions accepted at enrolment.
	Bootloader       int
	EnrolledFirmware []int
	OwnerFirmware    []int
	// UpdatableStock are stock versions that can be updated but not enrolled, besides the pinned one
	// (FirmwareFor): the scale core knows them without reading a recipe. A recipe for another stock
	// version than the pinned or an enrolled one needs it here.
	UpdatableStock []int
	// ExportFormat is the enrolment record schema and NamePattern the advertised name it must match.
	ExportFormat string
	NamePattern  string
	// DetectionOnly marks a model known to the bridge but not served: it is detected and identified,
	// with no firmware, recipes or server protocol.
	DetectionOnly bool
	// Served marks a detection-only model whose readings the server nevertheless accepts (the WBS08):
	// it can be enrolled from a pasted record and speaks the scale protocol, but the bridge refuses to
	// set it up and there is no firmware for it.
	Served bool
	// RequiresClientCert marks a model whose firmware lookup (logging in to Withings as the scale to
	// read its firmware offer) needs a TLS client certificate: Withings asks the scale for one during
	// the handshake. The per-device certificate and key are not in any public firmware image, so an
	// administrator must supply them (the admin page); without one the lookup is refused with
	// guidance to give the firmware address instead. Not tested on hardware.
	RequiresClientCert bool
}

const (
	bleExport     = "YOW-BLE-device-v1"
	classicExport = "YOW-Classic-device-v1"
)

// profiles is the registry, in the order of design section 2.
var profiles = []Profile{
	{
		Name: "WBS13", YOWKey: "WBS13", Label: "Body Smart (WBS13)", Transport: BLE, HostnameLimit: 48,
		Bootloader: 2, EnrolledFirmware: []int{100, 101, 102, 103}, OwnerFirmware: []int{100, 101, 102, 103},
		ExportFormat: bleExport, NamePattern: "^Body Smart$", RequiresClientCert: true,
	},
	{
		Name: "WBS05", YOWKey: "WBS05", Label: "Body+ (WBS05)", Transport: BLE, HostnameLimit: 48,
		Bootloader: 6, EnrolledFirmware: []int{1651, 100}, OwnerFirmware: []int{100},
		ExportFormat: bleExport, NamePattern: `^Body\+$`,
	},
	{
		Name: "WBS05S", YOWKey: "WBS05S", Label: "Body+ (WBS05S)", Transport: BLE, HostnameLimit: 48,
		Bootloader: 8, EnrolledFirmware: []int{171, 100}, OwnerFirmware: []int{100},
		ExportFormat: bleExport, NamePattern: `^Body\+$`,
	},
	{
		Name: "WBS04", YOWKey: "WBS04", Label: "Body Cardio (WBS04)", Transport: BLE, HostnameLimit: 48,
		Bootloader: 12, EnrolledFirmware: []int{2231, 100, 101, 102}, OwnerFirmware: []int{100, 101, 102},
		ExportFormat: bleExport, NamePattern: "^Body Cardio$",
	},
	{
		Name: "WBS06", YOWKey: "WBS06", Label: "Body (WBS06)", Transport: BLE, HostnameLimit: 48,
		Bootloader: 4, EnrolledFirmware: []int{1181, 123, 124, 125, 126, 127}, OwnerFirmware: []int{123, 124, 125, 126, 127},
		UpdatableStock: []int{551}, // over classic Bluetooth only
		ExportFormat:   bleExport, NamePattern: "^Body$",
	},
	{
		Name: "WBS08", YOWKey: "WBS08", Label: "Body Scan (WBS08)", Transport: BLE, HostnameLimit: 48,
		Bootloader: 12, EnrolledFirmware: []int{3201}, OwnerFirmware: nil,
		ExportFormat: bleExport, NamePattern: "^Body Scan$", DetectionOnly: true, Served: true,
	},
	{
		Name: "WBS12", YOWKey: "WBS12", Label: "Body Comp (WBS12)", Transport: BLE, HostnameLimit: 48,
		Bootloader: 0, EnrolledFirmware: nil, OwnerFirmware: nil,
		ExportFormat: bleExport, NamePattern: "^Body Comp$", DetectionOnly: true,
	},
	{
		Name: "WS30", YOWKey: "WBS03", Label: "WS-30 (WBS03)", Transport: Classic, HostnameLimit: 59,
		Bootloader: 15, EnrolledFirmware: []int{921, 100, 101, 102}, OwnerFirmware: []int{100, 101, 102},
		ExportFormat: classicExport, NamePattern: "WS-?30",
	},
	{
		Name: "WS50", YOWKey: "WBS02", Label: "WS-50 (WBS02)", Transport: Classic, HostnameLimit: 59,
		Bootloader: 12, EnrolledFirmware: []int{1721, 1023}, OwnerFirmware: []int{1023},
		ExportFormat: classicExport, NamePattern: "WS-?50",
	},
}

// Profiles returns the profiles of the supported models, in the order of design section 2. The
// slices inside are copies.
//
// yow:mirror server/ts/models.ts#SCALE_MODELS
func Profiles() []Profile {
	out := make([]Profile, len(profiles))
	for i, p := range profiles {
		out[i] = p.clone()
	}
	return out
}

func (p Profile) clone() Profile {
	p.EnrolledFirmware = append([]int(nil), p.EnrolledFirmware...)
	p.OwnerFirmware = append([]int(nil), p.OwnerFirmware...)
	p.UpdatableStock = append([]int(nil), p.UpdatableStock...)
	return p
}

// Lookup finds a profile by our name or by YOW's key.
func Lookup(name string) (Profile, bool) {
	for _, p := range profiles {
		if p.Name == name || p.YOWKey == name {
			return p.clone(), true
		}
	}
	return Profile{}, false
}

// Classic reports whether the model uses the classic transport (plain HTTP, MD5).
func (p Profile) Classic() bool { return p.Transport == Classic }

var macRE = regexp.MustCompile(`(?i)^(?:(?:[0-9a-f]{2}[:-]){5}[0-9a-f]{2}|[0-9a-f]{12})$`)

// CanonicalMAC normalises a MAC address: it must be six hex pairs, separated by ":" or "-" or not
// at all (surrounding white space is tolerated). The result has no separators and is upper case.
func CanonicalMAC(value string) (string, bool) {
	if !macRE.MatchString(strings.TrimSpace(value)) {
		return "", false
	}
	return strings.ToUpper(strings.NewReplacer(":", "", "-", "").Replace(strings.TrimSpace(value))), true
}
