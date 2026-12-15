package models

import (
	"strconv"
	"time"
)

// DeviceName is how a device is shown: its model and, in brackets, the model number the source gave
// it ("Body+ (13)"). Withings' own list of numbers is not reliable (it gives the Body+ another
// one), so the number is shown beside the name and never instead of it. An unknown model is
// "unknown device".
func DeviceName(model string, modelID *int) string {
	switch {
	case model == "" && modelID == nil:
		return "unknown device"
	case modelID == nil:
		return model
	case model == "":
		return "model " + strconv.Itoa(*modelID)
	}
	return model + " (" + strconv.Itoa(*modelID) + ")"
}

// Name is the device as DeviceName shows it.
func (d DeviceRef) Name() string { return DeviceName(d.Model, d.ModelID) }

// Algorithm families: the values of a measurement that one algorithm of the device calculates. The
// version in a value's metadata (ValueMeta.AlgoVersion) is the version of that algorithm.
const (
	FamilyBodyComposition = "Body composition"
	FamilyHeartRate       = "Heart rate"
	FamilyVO2Max          = "VO2 max"
)

// algoFamilies lists the keys whose algorithm version is followed, in the order they are tried: the
// fat-free mass first (it is what the Withings model is about), then the weight (a Body+ derives its
// composition on the server, so only its weight carries a version).
var algoFamilies = []struct{ key, family string }{
	{"fat_free_mass_kg", FamilyBodyComposition},
	{"weight_kg", FamilyBodyComposition},
	{"heart_pulse_bpm", FamilyHeartRate},
	{"afib_result", FamilyHeartRate},
	{"vo2_max_ml_min_kg", FamilyVO2Max},
}

// AlgoVersions is the version of each algorithm family a measurement carries (family to dotted
// version). It is empty when the measurement has no version for any family.
func AlgoVersions(m Measurement) map[string]string {
	var out map[string]string
	for _, f := range algoFamilies {
		meta, ok := m.Meta[f.key]
		v := meta.AlgoVersion()
		if !ok || v == "" {
			continue
		}
		if _, done := out[f.family]; done {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[f.family] = v
	}
	return out
}

// AlgoSpan is one version of one algorithm family on a device (or a model of device): when it was
// first and last seen and in how many measurements. Users counts the people it was seen for and is
// only set in the administrator's summary over all users.
type AlgoSpan struct {
	Family   string    `json:"family"`
	Version  string    `json:"version"`
	First    time.Time `json:"first"`
	Last     time.Time `json:"last"`
	Readings int       `json:"readings"`
	Users    int       `json:"users,omitempty"`
}

// FirmwareGuess is a stretch of time in which every algorithm of a device kept the same version. A
// firmware update changes several at once, so such a stretch is the best guess at "one firmware":
// Withings does not tell the firmware to an ordinary application. Users is set like AlgoSpan's.
type FirmwareGuess struct {
	From     time.Time         `json:"from"`
	To       time.Time         `json:"to"`
	Versions map[string]string `json:"versions"`
	Readings int               `json:"readings"`
	Users    int               `json:"users,omitempty"`
}

// DeviceVersions is what the versions in the measurements say about one device (one hashed id, for
// one user) or about one model of device (the administrator's summary).
type DeviceVersions struct {
	Model       string          `json:"model,omitempty"`
	ModelID     *int            `json:"model_id,omitempty"`
	Users       int             `json:"users,omitempty"`
	Spans       []AlgoSpan      `json:"spans"`
	Generations []FirmwareGuess `json:"generations"`
}

// Name is the device as DeviceName shows it.
func (d DeviceVersions) Name() string { return DeviceName(d.Model, d.ModelID) }
