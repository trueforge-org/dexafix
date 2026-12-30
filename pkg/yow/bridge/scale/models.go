package scale

import (
	"regexp"
	"slices"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// model is what a session needs to know of a scale model, by YOW's key.
type model struct {
	key                      string
	classic                  bool
	name                     *regexp.Regexp // the probed name
	bootloader               int64
	hardware                 int64 // required hardware version; 0: not checked (classic)
	requireModern            bool  // BLE: the WBS13 service pair must have answered
	mtu                      int
	exportFormat             string
	ownerFirmware, knownFirm []int64
	hostnameLimit            int
	classicOTA               bool // a BLE model that also updates over classic
}

// models is YOW's registry, in its order. The versions, names and limits are those of
// pkg/yow/profile; only what the session alone needs is added here.
//
// yow:mirror bridge/src/yow_bridge/models/registry.py#MODELS
var models = func() []model {
	var out []model
	for _, key := range []string{"WBS05", "WBS05S", "WBS06", "WBS13", "WBS03", "WBS04", "WBS02", "WBS08", "WBS12"} {
		p, _ := yowprofile.Lookup(key)
		if p.DetectionOnly { // the versions the server enrols say nothing about what the bridge may set up
			p.Bootloader, p.EnrolledFirmware = 0, nil
		}
		m := model{
			key: key, classic: p.Classic(), bootloader: int64(p.Bootloader), mtu: 20, hardware: 0xffffff,
			exportFormat: p.ExportFormat, hostnameLimit: p.HostnameLimit,
			requireModern: key == "WBS13", classicOTA: key == "WBS05" || key == "WBS06",
			ownerFirmware: wide(p.OwnerFirmware), knownFirm: wide(p.EnrolledFirmware),
		}
		pattern := p.NamePattern
		if m.classic {
			m.mtu, m.hardware, pattern = 252, 0, "(?i)"+pattern
		}
		m.name = regexp.MustCompile(pattern)
		// Stock versions that can be updated but not enrolled.
		if pins, ok := yowprofile.FirmwareFor(key); ok {
			m.knownFirm = append(m.knownFirm, int64(pins.Stock.Version))
		}
		m.knownFirm = append(m.knownFirm, wide(p.UpdatableStock)...)
		out = append(out, m)
	}
	return out
}()

// legacyWBS06 is the stock WBS06 firmware that updates over classic Bluetooth only.
const legacyWBS06 = 551

func wide(in []int) []int64 {
	out := make([]int64, len(in))
	for i, v := range in {
		out[i] = int64(v)
	}
	return out
}

func lookup(key string) (model, bool) {
	i := slices.IndexFunc(models, func(m model) bool { return m.key == key })
	if i < 0 {
		return model{}, false
	}
	return models[i], true
}

func mustLookup(key string) model {
	m, _ := lookup(key)
	return m
}

// Models returns the model keys (YOW's) a session can be opened for, in YOW's order.
func Models() []string {
	out := make([]string, len(models))
	for i, m := range models {
		out[i] = m.key
	}
	return out
}

// ClassicModel is the model a classic device name belongs to. It is a hint: the probe decides.
//
// yow:mirror bridge/src/yow_bridge/transports/classic_linux.py#candidate_model
func ClassicModel(name string) (string, bool) {
	for _, m := range models {
		if m.classic && m.name.MatchString(name) {
			return m.key, true
		}
	}
	return "", false
}

// classicModelFor finds the model that connects over classic whose probe identity matches.
//
// yow:mirror bridge/src/yow_bridge/models/registry.py#classic_model_for
func classicModelFor(bootloader int64, name string) (model, bool) {
	for _, m := range models {
		if (m.classic || m.classicOTA) && m.bootloader == bootloader && m.name.MatchString(name) {
			return m, true
		}
	}
	return model{}, false
}
