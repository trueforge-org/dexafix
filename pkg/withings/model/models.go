// Package devicemodel holds what the Withings scale protocol differs in per model, and the measure
// types. It is pure data: it imports the standard library and pkg/yow/profile only.
package devicemodel

import (
	"crypto/subtle"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// Hash is the function of the login hash.
type Hash string

// The two login hashes: SHA-256 for the Bluetooth-era models and MD5 for the classic ones.
const (
	SHA256 Hash = "sha256"
	MD5    Hash = "md5"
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

// SetupSettings are what a scale gets when it is first set up: whether it measures impedance
// ("imt"), "f", and the local gravity "g" in 1e-4 m/s².
type SetupSettings struct{ IMT, F, G int64 }

// defaultSetup is what YOW sends: impedance on and standard gravity.
var defaultSetup = SetupSettings{IMT: 1, F: 0, G: 98067}

// Model is one supported scale model: its firmware profile and how it speaks.
type Model struct {
	yowprofile.Profile
	// Hash is the login hash, and HashLength its length in hex digits. SendsHashMethod says that
	// the form carries hashmethod=sha256 (and must not carry it otherwise).
	Hash            Hash
	HashLength      int
	SendsHashMethod bool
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
	// RosterFeatureMask is the "fm" of a local roster entry (3, or 131 on WBS04): the body-fat
	// calculation the scale uses for the person (models.FatMethodOf), despite the name.
	RosterFeatureMask int
	// BodyTypes: the scale picks its body-fat calculation from each person's "fm", so a body type
	// can be chosen per person.
	BodyTypes bool
	// SetupSettings are the scale-wide settings ("imt", "f", "g" of "ind") sent to a scale with no
	// capture of its own; a capture supplies its own values. Nil sends none and leaves what the scale
	// stored. A factory reset clears them, and without them a Body+ stops measuring body composition
	// (YOW issue 82).
	SetupSettings *SetupSettings
	// Rechargeable: a built-in battery.
	Rechargeable bool
	// Screens are the screens a person can choose on top of the base list; nil turns the choice off.
	Screens []int
	// CompositionNeedsScreen locks choices to weight when a person is not eligible for composition.
	CompositionNeedsScreen bool
	// TrailingNewline: the compact JSON replies end with a newline (the WBS13 capture tool does, the
	// WS-30 one does not; whether any model needs either is unverified).
	TrailingNewline bool
	// MaxMeasures is the most measures one group of an upload may hold.
	MaxMeasures int
	// SegmentalImpedance: the impedance and phase values come once per body segment, so each is kept
	// under a key that names the segment (models.SegmentMeasureKey).
	SegmentalImpedance bool
	// Queries: the scale asks /v2/measure getlastupdate, /v2/feature getbydevice and /v2/screen
	// getcontentbydeviceid.
	Queries bool
	// ECG: the scale sends the result of an ECG (/measure action=store) and its signal (/v2/signal).
	ECG bool
	// Features: what a person chose is sent to the scale as features (/v2/feature).
	Features bool
}

// defaultMaxMeasures is the measure limit of a model that does not set its own.
const defaultMaxMeasures = 32

// The screens of a Body Scan that make it take a measurement, and the features it is told about. The
// numbers are Withings' own.
const (
	ScreenECG = 20

	FeatureECG           = 4
	FeaturePacemaker     = 50
	FeatureAthlete       = 67
	FeatureNerveResponse = 30
)

// traits is what each profile speaks, by name.
var traits = map[string]Model{
	// Body Smart screens seen in the Withings exchanges and shared names: weight trend, fat, water,
	// bone, muscle, visceral fat, heart rate, BMI. Not confirmed on hardware.
	"WBS13": {CompositionNeedsScreen: true, Screens: []int{6, 1, 14, 15, 16, 22, 3, 2}, Hash: SHA256, HashLength: 64, SendsHashMethod: true, LocalRoster: true, Ind: IndShort, RosterFeatureMask: 3, TrailingNewline: true, Queries: true},
	"WBS05": {Hash: SHA256, HashLength: 64, SendsHashMethod: true, LocalRoster: true, Ind: IndFull, RosterFeatureMask: 3, TrailingNewline: true,
		IndFM: 3, IndTemp: 11, IndWeight: 1, BodyTypes: true, SetupSettings: &defaultSetup, CompositionNeedsScreen: true, Screens: []int{6, 1, 14, 15, 16, 10, 2, 8}},
	"WBS05S": {Hash: SHA256, HashLength: 64, SendsHashMethod: true, LocalRoster: true, Ind: IndFull, RosterFeatureMask: 3, TrailingNewline: true,
		IndFM: 3, IndTemp: 11, IndWeight: 1, BodyTypes: true, SetupSettings: &defaultSetup, CompositionNeedsScreen: true, Screens: []int{6, 1, 14, 15, 16, 10, 2, 8}},
	"WBS04": {Hash: SHA256, HashLength: 64, SendsHashMethod: true, AppendsLocalUsers: true, SendsBirthDate: true, Ind: IndFull,
		RosterFeatureMask: 131, Rechargeable: true, Screens: []int{3, 12, 6, 1, 14, 15, 16, 10, 2, 8, 18}, TrailingNewline: true,
		BodyTypes: true, SetupSettings: &defaultSetup},
	"WBS06": {Hash: SHA256, HashLength: 64, SendsHashMethod: true, AppendsLocalUsers: true, ReplaysFixtures: true, Ind: IndFull,
		RosterFeatureMask: 3, TrailingNewline: true},
	// A full weigh-in of a Body Scan is one group of up to 83 measures. Its screens: 1 fat mass, 14, 15
	// and 16 body composition, 22 visceral fat, 3 heart rate, 12 pulse wave velocity, 18 vascular age,
	// 19 and 23 nerve health, 20 ECG.
	"WBS08": {Hash: SHA256, HashLength: 64, SendsHashMethod: true, LocalRoster: true, Ind: IndShort, RosterFeatureMask: 3, TrailingNewline: true,
		BodyTypes: true, Screens: []int{1, 3, 12, 14, 15, 16, 18, 19, ScreenECG, 22, 23}, Rechargeable: true,
		MaxMeasures: 96, SegmentalImpedance: true, Queries: true, ECG: true, Features: true},
	"WS30": {Hash: MD5, HashLength: 32, ClassicGates: true, Ind: IndNone, RosterFeatureMask: 3},
	"WS50": {Hash: MD5, HashLength: 32, ClassicGates: true, ClassicRoster: true, Ind: IndNone, RosterFeatureMask: 3,
		Screens: []int{6, 1, 10, 3, 4, 5, 8}},
}

// Models returns the supported models, in the order of design section 2. The slices inside are
// copies.
//
// yow:mirror server/ts/models.ts#SCALE_MODELS
func Models() []Model {
	var out []Model
	for _, p := range yowprofile.Profiles() {
		if !p.DetectionOnly {
			out = append(out, withTraits(p))
		}
	}
	return out
}

func withTraits(p yowprofile.Profile) Model {
	m := traits[p.Name]
	m.Profile = p
	if m.MaxMeasures == 0 {
		m.MaxMeasures = defaultMaxMeasures
	}
	m.Screens = append([]int(nil), m.Screens...)
	if m.SetupSettings != nil {
		c := *m.SetupSettings
		m.SetupSettings = &c
	}
	return m
}

// Lookup finds a model by our name or by YOW's key. The protocol is always chosen from the model
// stored for a scale, never from the request.
func Lookup(name string) (Model, bool) {
	p, ok := yowprofile.Lookup(name)
	if !ok || p.DetectionOnly {
		return Model{}, false
	}
	return withTraits(p), true
}

// IsBodyPlus reports whether the model is a WBS05 or its later WBS05S revision: one product with no
// heart-rate sensor.
func IsBodyPlus(name string) bool { return name == "WBS05" || name == "WBS05S" }

// AppendsLocalUsers reports whether local people are laid over the captured roster of the model:
// the WBS06 and the WBS04 (the WS-50 has a roster of its own, see Model.ClassicRoster).
func AppendsLocalUsers(name string) bool {
	m, ok := Lookup(name)
	return ok && m.AppendsLocalUsers
}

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

// SameHex compares two strings in constant time (for equal lengths); strings of different length
// are never equal.
func SameHex(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
