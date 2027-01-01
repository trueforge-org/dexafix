package bridgeproto

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// The commands for a Withings Sleep mat (WSM02). They are DexaFix's own, beside YOW's: a bridge that
// has them says so in the "sleep" member of its snapshot, and the server must not send one to a
// bridge that does not.
const (
	CmdSleepScanStart     = "sleep.scan.start"
	CmdSleepScanStop      = "sleep.scan.stop"
	CmdSleepConnect       = "sleep.connect"
	CmdSleepDisconnect    = "sleep.disconnect"
	CmdSleepProbe         = "sleep.probe"
	CmdSleepChangeProbe   = "sleep.change.probe"
	CmdSleepSignIn        = "sleep.sign_in"
	CmdSleepArtifactBegin = "sleep.artifact.begin"
	CmdSleepInstall       = "sleep.install"
	CmdSleepWifiScan      = "sleep.wifi.scan"
	CmdSleepWifiJoin      = "sleep.wifi.join"
	CmdSleepSetServer     = "sleep.set_server"
	CmdSleepSetAccount    = "sleep.set_account"
	CmdSleepComplete      = "sleep.complete"
	CmdSleepEnroll        = "sleep.enroll"
)

// SleepVersion is the version of these commands, the "sleep" capability of a snapshot.
const SleepVersion = 1

// SleepModel is the model of the artifact and of the candidates of a sleep scan.
const SleepModel = "WSM02"

// SleepCapability is the "sleep" member of a snapshot.
type SleepCapability struct {
	Version int  `json:"version"`
	Change  bool `json:"change,omitempty"`
}

var sleepCommands = map[string]map[string]param{
	CmdSleepScanStart:   {"durationSeconds": {kind: "integer", min: num(1), max: num(60)}},
	CmdSleepScanStop:    none,
	CmdSleepConnect:     none,
	CmdSleepDisconnect:  none,
	CmdSleepProbe:       none,
	CmdSleepChangeProbe: none,
	CmdSleepSignIn: {"mac": {kind: "string", required: true, pattern: `^[0-9A-F]{12}$`},
		"secret": {kind: "string", required: true, pattern: `^[!-~]{32}$`}},
	CmdSleepArtifactBegin: {"size": {kind: "integer", required: true, min: num(100), max: num(1_024_000)},
		"sha256": {kind: "string", required: true, pattern: digest}, "filename": str},
	CmdSleepInstall:  {"artifactId": str, "sha256": {kind: "string", required: true, pattern: digest}},
	CmdSleepWifiScan: none,
	CmdSleepWifiJoin: {"ssid": str, "password": str, "change": {kind: "true"}},
	CmdSleepSetServer: {"host": {kind: "string", required: true, pattern: `^[A-Za-z0-9.:-]{1,48}$`},
		"transport": {kind: "enum", required: true, enum: []string{"http", "https"}}, "change": {kind: "true"}},
	CmdSleepSetAccount: {"userId": {kind: "integer", required: true, min: num(1), max: num(1<<32 - 1)},
		"secret": {kind: "string", required: true, pattern: `^[!-~]{32}$`}},
	CmdSleepComplete: {"change": {kind: "true"}},
	CmdSleepEnroll:   {"approved": {kind: "true", required: true}, "label": {kind: "string"}, "timeZone": {kind: "string"}},
}

// SleepCommands lists the names of the sleep commands, sorted.
func SleepCommands() []string {
	out := make([]string, 0, len(sleepCommands))
	for name := range sleepCommands {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// IsSleepCommand reports whether name is a command for a Sleep mat.
func IsSleepCommand(name string) bool { _, ok := sleepCommands[name]; return ok }

// ServerOnly reports whether only the server may send the command, never a browser: it carries the
// account secret the server made, or starts the upload of an image.
func ServerOnly(name string) bool {
	return name == CmdSleepSetAccount || name == CmdSleepArtifactBegin || name == CmdSleepSignIn
}

// SleepChangeWrite names the setup commands reused for an authenticated change.
func SleepChangeWrite(name string) bool {
	return name == CmdSleepSetServer || name == CmdSleepWifiJoin || name == CmdSleepComplete
}

// IsSleepChangeWrite reports whether the server marked a write for an associated mat.
func (c Command) IsSleepChangeWrite() bool {
	if !SleepChangeWrite(c.Name) {
		return false
	}
	var p struct{ Change bool }
	_ = json.Unmarshal(c.Parameters, &p)
	return p.Change
}

// SleepRecordFormat is the format of a Sleep mat's enrolment record.
const SleepRecordFormat = "DEXAFIX-WSM02-device-v1"

// The GATT layouts of a mat.
const (
	LayoutShared  = "shared"  // the service pair it shares with the WBS12
	LayoutModel63 = "model63" // its own service pair
)

// SleepRecord is the enrolment record of a Sleep mat. SessionSecret is the factory secret: the
// record goes only where a scale's secret goes.
type SleepRecord struct {
	Format            string `json:"format"`
	Model             string `json:"model"`
	Name              string `json:"name"`
	MAC               string `json:"mac"` // 12 upper-case hex digits
	HardwareVersion   uint32 `json:"hardware_version"`
	BootloaderVersion uint32 `json:"bootloader_version"`
	FirmwareVersion   uint32 `json:"firmware_version"`
	RescueVersion     uint32 `json:"rescue_version"`
	GATTLayout        string `json:"gatt_layout"`
	SessionSecret     string `json:"session_secret"`
	CapturedAt        int64  `json:"captured_at"` // Unix seconds
}

// SleepEnrolment is what sleep.enroll answers with. It is never sent to a browser.
type SleepEnrolment struct {
	Record   SleepRecord
	TimeZone string
}

var sleepNameRE = regexp.MustCompile(`(?i)^(?:withings )?(?:sleep(?:[ _-]|$)|wsm02)`)
var sleepMACRE = regexp.MustCompile(`^[0-9A-F]{12}$`)

// SleepEnrolment returns the enrolment of a sleep.enroll result. ok is false for any other event;
// err is set when the record is not one of a Sleep mat.
func (e Event) SleepEnrolment(now time.Time) (SleepEnrolment, bool, error) {
	name, result := e.reply()
	if name != CmdSleepEnroll {
		return SleepEnrolment{}, false, nil
	}
	var in struct {
		Device   json.RawMessage `json:"device"`
		TimeZone *string         `json:"timeZone"`
	}
	if json.Unmarshal(result, &in) != nil {
		return SleepEnrolment{}, true, errors.New("The bridge sent no device record")
	}
	record, err := ParseSleepRecord(in.Device, now)
	if err != nil {
		return SleepEnrolment{}, true, err
	}
	out := SleepEnrolment{Record: record}
	if in.TimeZone != nil {
		out.TimeZone = *in.TimeZone
	}
	return out, true, nil
}

// ParseSleepRecord reads and checks a Sleep mat's enrolment record, which is untrusted.
func ParseSleepRecord(raw []byte, now time.Time) (SleepRecord, error) {
	var r SleepRecord
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	pin, _ := yowprofile.SleepFirmwareFor(SleepModel)
	profile, _ := yowprofile.SleepLookup(SleepModel)
	switch {
	case len(raw) > 4096 || !json.Valid(raw) || d.Decode(&r) != nil:
		return SleepRecord{}, errors.New("Sleep mat record is not valid")
	case r.Format != SleepRecordFormat || r.Model != SleepModel || !sleepNameRE.MatchString(strings.TrimSpace(r.Name)) || len(r.Name) > 64 ||
		strings.ContainsFunc(r.Name, func(c rune) bool { return c < ' ' || c == 0x7f }):
		return SleepRecord{}, errors.New("Unsupported Sleep mat record")
	case !sleepMACRE.MatchString(r.MAC):
		return SleepRecord{}, errors.New("Invalid MAC address")
	case !secretRE.MatchString(r.SessionSecret):
		return SleepRecord{}, errors.New("Invalid device secret")
	case r.GATTLayout != LayoutShared && r.GATTLayout != LayoutModel63:
		return SleepRecord{}, errors.New("Unknown GATT layout")
	case r.BootloaderVersion != uint32(profile.Bootloader) || r.HardwareVersion != 0xffffff ||
		r.FirmwareVersion != uint32(pin.Stock.Version) && !slices.ContainsFunc(pin.Builds, func(b yowprofile.SleepBuild) bool { return r.FirmwareVersion == uint32(b.Version) }):
		return SleepRecord{}, errors.New("Unsupported Sleep mat hardware, firmware or bootloader version")
	case r.CapturedAt < 1 || r.CapturedAt > now.Unix()+300:
		return SleepRecord{}, errors.New("Invalid device capture time")
	}
	return r, nil
}
