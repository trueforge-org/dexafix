// Package yowcommon holds what the YOW scale and bridge code share and what is pure data: the model
// registry, MAC normalisation and the measure-type table. It imports the standard library only.
package yowcommon

import (
	"crypto/subtle"
	"regexp"
	"strings"
)

// Hash is the function of the login hash.
type Hash string

// The two login hashes: SHA-256 for the Bluetooth-era models and MD5 for the classic ones.
const (
	SHA256 Hash = "sha256"
	MD5    Hash = "md5"
)

// Transport is how a model reaches its host.
type Transport string

// BLE models speak HTTP or HTTPS; classic ones (WS-30, WS-50) speak plain HTTP only.
const (
	BLE     Transport = "ble"
	Classic Transport = "classic"
)

// Ind is the shape of the "ind" member of the session reply.
type Ind string

// IndNone leaves "ind" out (classic models), IndShort sends {stp,fm,ws} (WBS13) and IndFull adds
// tmp and w (WBS06, WBS05, WBS05S and WBS04).
const (
	IndNone  Ind = "none"
	IndShort Ind = "short"
	IndFull  Ind = "full"
)

// Model is one supported scale model.
type Model struct {
	// Name is our name for the model (WS30 and WS50 for what YOW keys WBS03 and WBS02); YOWKey is
	// YOW's registry key.
	Name, YOWKey string
	// Label is the display name on a Scales page.
	Label string
	// Hash is the login hash, and HashLength its length in hex digits. SendsHashMethod says that
	// the form carries hashmethod=sha256 (and must not carry it otherwise).
	Hash            Hash
	HashLength      int
	SendsHashMethod bool
	Transport       Transport
	// HostnameLimit is the longest host name the scale accepts, in bytes.
	HostnameLimit int
	// LocalRoster: the roster is built from our members alone (WBS13, WBS05, WBS05S). Without it a
	// baseline captured from Withings is overlaid, and WBS06 and WBS04 also receive local people.
	LocalRoster bool
	// ClassicRoster: a classic model that takes the roster in the session reply (WS-50).
	ClassicRoster bool
	// ClassicGates: the model keeps its own settings and needs no captured fixtures (WS-30, WS-50).
	ClassicGates bool
	// AppendsLocalUsers: local people are laid over the captured roster (APPENDS_LOCAL_USERS).
	AppendsLocalUsers bool
	// SendsBirthDate: the roster carries "bd" (WBS04).
	SendsBirthDate bool
	// ReplaysFixtures: the captured /v2/screen and /v2/summary replies are replayed (WBS06).
	ReplaysFixtures bool
	// Ind is the shape of "ind" in the session reply.
	Ind Ind
	// IndFM, IndTemp and IndWeight are what "ind" carries (fm, tmp and w) until settings are
	// captured: YOW stores 3, 11 and 1 (ordinary features, Celsius, kilograms) when it enrols a
	// Body+, and 0 for every other model. The mask a scale reports at login is not sent back.
	IndFM, IndTemp, IndWeight int
	// RosterFeatureMask is the "fm" of a local roster entry (3, or 131 on WBS04).
	RosterFeatureMask int
	// Rechargeable: a built-in battery.
	Rechargeable bool
	// Bootloader, EnrolledFirmware and OwnerFirmware are the versions accepted at enrolment.
	Bootloader       int
	EnrolledFirmware []int
	OwnerFirmware    []int
	// Screens are the screens a person can choose on top of the base list; nil turns the choice off.
	Screens []int
	// TrailingNewline: the compact JSON replies end with a newline (the WBS13 capture tool does, the
	// WS-30 one does not; whether any model needs either is unverified).
	TrailingNewline bool
	// ExportFormat is the enrolment record schema and NamePattern the advertised name it must match.
	ExportFormat string
	NamePattern  string
}

const (
	bleExport     = "YOW-BLE-device-v1"
	classicExport = "YOW-Classic-device-v1"
)

// models is the registry, in the order of design section 2.
var models = []Model{
	{
		Name: "WBS13", YOWKey: "WBS13", Label: "Body Smart (WBS13)", Hash: SHA256, HashLength: 64, SendsHashMethod: true,
		Transport: BLE, HostnameLimit: 48, LocalRoster: true, Ind: IndShort, RosterFeatureMask: 3,
		Bootloader: 2, EnrolledFirmware: []int{100, 101, 102, 103}, OwnerFirmware: []int{100, 101, 102, 103},
		TrailingNewline: true, ExportFormat: bleExport, NamePattern: "^Body Smart$",
	},
	{
		Name: "WBS05", YOWKey: "WBS05", IndFM: 3, IndTemp: 11, IndWeight: 1, Label: "Body+ (WBS05)", Hash: SHA256, HashLength: 64, SendsHashMethod: true,
		Transport: BLE, HostnameLimit: 48, LocalRoster: true, Ind: IndFull, RosterFeatureMask: 3,
		Bootloader: 6, EnrolledFirmware: []int{1651, 100}, OwnerFirmware: []int{100},
		TrailingNewline: true, ExportFormat: bleExport, NamePattern: `^Body\+$`,
	},
	{
		Name: "WBS05S", YOWKey: "WBS05S", IndFM: 3, IndTemp: 11, IndWeight: 1, Label: "Body+ (WBS05S)", Hash: SHA256, HashLength: 64, SendsHashMethod: true,
		Transport: BLE, HostnameLimit: 48, LocalRoster: true, Ind: IndFull, RosterFeatureMask: 3,
		Bootloader: 8, EnrolledFirmware: []int{171, 100}, OwnerFirmware: []int{100},
		TrailingNewline: true, ExportFormat: bleExport, NamePattern: `^Body\+$`,
	},
	{
		Name: "WBS04", YOWKey: "WBS04", Label: "Body Cardio (WBS04)", Hash: SHA256, HashLength: 64, SendsHashMethod: true,
		Transport: BLE, HostnameLimit: 48, AppendsLocalUsers: true, SendsBirthDate: true, Ind: IndFull, RosterFeatureMask: 131,
		Rechargeable: true, Bootloader: 12, EnrolledFirmware: []int{2231, 100, 101, 102}, OwnerFirmware: []int{100, 101, 102},
		Screens: []int{3, 12, 6, 1, 14, 15, 16, 10, 2, 8, 18}, TrailingNewline: true, ExportFormat: bleExport, NamePattern: "^Body Cardio$",
	},
	{
		Name: "WBS06", YOWKey: "WBS06", Label: "Body (WBS06)", Hash: SHA256, HashLength: 64, SendsHashMethod: true,
		Transport: BLE, HostnameLimit: 48, AppendsLocalUsers: true, ReplaysFixtures: true, Ind: IndFull, RosterFeatureMask: 3,
		Bootloader: 4, EnrolledFirmware: []int{1181, 123, 124, 125, 126, 127}, OwnerFirmware: []int{123, 124, 125, 126, 127},
		TrailingNewline: true, ExportFormat: bleExport, NamePattern: "^Body$",
	},
	{
		Name: "WS30", YOWKey: "WBS03", Label: "WS-30 (WBS03)", Hash: MD5, HashLength: 32,
		Transport: Classic, HostnameLimit: 59, ClassicGates: true, Ind: IndNone, RosterFeatureMask: 3,
		Bootloader: 15, EnrolledFirmware: []int{921, 100, 101, 102}, OwnerFirmware: []int{100, 101, 102},
		ExportFormat: classicExport, NamePattern: "WS-?30",
	},
	{
		Name: "WS50", YOWKey: "WBS02", Label: "WS-50 (WBS02)", Hash: MD5, HashLength: 32,
		Transport: Classic, HostnameLimit: 59, ClassicGates: true, ClassicRoster: true, Ind: IndNone, RosterFeatureMask: 3,
		Bootloader: 12, EnrolledFirmware: []int{1721, 1023}, OwnerFirmware: []int{1023},
		Screens: []int{6, 1, 10, 3, 4, 5, 8}, ExportFormat: classicExport, NamePattern: "WS-?50",
	},
}

// Models returns the supported models, in the order of design section 2. The slices inside are
// copies.
//
// yow:mirror server/ts/models.ts#SCALE_MODELS
func Models() []Model {
	out := make([]Model, len(models))
	for i, m := range models {
		out[i] = m.clone()
	}
	return out
}

func (m Model) clone() Model {
	m.EnrolledFirmware = append([]int(nil), m.EnrolledFirmware...)
	m.OwnerFirmware = append([]int(nil), m.OwnerFirmware...)
	m.Screens = append([]int(nil), m.Screens...)
	if len(m.Screens) == 0 {
		m.Screens = nil
	}
	return m
}

// Lookup finds a model by our name or by YOW's key. The protocol is always chosen from the model
// stored for a scale, never from the request.
//
// yow:mirror server/ts/models.ts#scaleModel
func Lookup(name string) (Model, bool) {
	for _, m := range models {
		if m.Name == name || m.YOWKey == name {
			return m.clone(), true
		}
	}
	return Model{}, false
}

// IsBodyPlus reports whether the model is a WBS05 or its later WBS05S revision: one product with no
// heart-rate sensor.
//
// yow:mirror server/ts/models.ts#isBodyPlus
func IsBodyPlus(name string) bool { return name == "WBS05" || name == "WBS05S" }

// AppendsLocalUsers reports whether local people are laid over the captured roster of the model. In
// YOW's code the set is {WBS06, WBS04}; WS-50 is not in it (its roster is a local roster of its
// own, see Model.ClassicRoster).
//
// yow:mirror server/ts/scale_api.ts#APPENDS_LOCAL_USERS
func AppendsLocalUsers(name string) bool {
	m, ok := Lookup(name)
	return ok && m.AppendsLocalUsers
}

// Classic reports whether the model uses the classic transport (plain HTTP, MD5).
func (m Model) Classic() bool { return m.Transport == Classic }

// SendsRoster reports whether a session reply carries "sp" for this model, given that a roster
// delivery was asked for (rosterEnabled): classic models take the roster only when they accept one,
// and a local roster is always sent.
func (m Model) SendsRoster(rosterEnabled bool) bool {
	return (!m.Classic() || m.ClassicRoster) && (rosterEnabled || m.LocalRoster)
}

// SendsTimeZone reports whether a session reply carries "ctp": always, except on a classic model
// that has no time zone set (it keeps the settings it has).
func (m Model) SendsTimeZone(hasTimeZone bool) bool { return !m.Classic() || hasTimeZone }

// ScreensFromRoster reports whether /v2/screen is built from the roster (WBS13, WBS05, WBS05S and
// WBS04) instead of a captured reply.
func (m Model) ScreensFromRoster() bool { return m.LocalRoster || m.Name == "WBS04" }

var macRE = regexp.MustCompile(`(?i)^(?:(?:[0-9a-f]{2}[:-]){5}[0-9a-f]{2}|[0-9a-f]{12})$`)

// CanonicalMAC normalises a MAC address: it must be six hex pairs, separated by ":" or "-" or not
// at all (surrounding white space is tolerated). The result has no separators and is upper case.
//
// yow:mirror server/ts/scale_api.ts#canonicalMac
func CanonicalMAC(value string) (string, bool) {
	if !macRE.MatchString(strings.TrimSpace(value)) {
		return "", false
	}
	return strings.ToUpper(strings.NewReplacer(":", "", "-", "").Replace(strings.TrimSpace(value))), true
}

// SameHex compares two strings in constant time (for equal lengths); strings of different length
// are never equal.
//
// yow:mirror server/ts/scale_api.ts#sameHex
func SameHex(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
