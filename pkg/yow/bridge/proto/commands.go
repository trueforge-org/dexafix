package bridgeproto

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
)

// The command names.
const (
	CmdDescribe          = "bridge.describe"
	CmdScanStart         = "device.scan.start"
	CmdScanStop          = "device.scan.stop"
	CmdConnect           = "device.connect"
	CmdDisconnect        = "device.disconnect"
	CmdProbe             = "device.probe"
	CmdCompleteSetup     = "device.complete_setup"
	CmdRevealSecret      = "device.reveal_secret"
	CmdEnroll            = "device.enroll"
	CmdReadConfiguration = "device.read_configuration"
	CmdSetServer         = "device.set_server"
	CmdConnectWifi       = "device.connect_wifi"
	CmdSetTime           = "device.set_time"
	CmdFirmwareGenerate  = "firmware.generate"
	CmdFirmwareInspect   = "firmware.inspect"
	CmdFirmwareInstall   = "firmware.install"
	CmdArtifactBegin     = "artifact.begin"
	CmdArtifactChunk     = "artifact.chunk"
	CmdArtifactFinish    = "artifact.finish"
	CmdArtifactDiscard   = "artifact.discard"
	CmdArtifactRead      = "artifact.read"
	CmdOperationGet      = "operation.get"
	CmdOperationCancel   = "operation.cancel"
)

// The confirmations of firmware.install: FlashUnknown for an image the bridge does not know.
const (
	Flash        = "FLASH"
	FlashUnknown = "FLASH UNKNOWN"
)

// param is the rule of one parameter, the subset of JSON Schema that YOW's contract uses.
type param struct {
	kind     string // "string", "integer", "enum" or "true"
	required bool
	min, max *int64
	pattern  string
	enum     []string
}

func num(n int64) *int64 { return &n }

var (
	wireModels = []string{"WBS06", "WBS03", "WBS13", "WBS04", "WBS02", "WBS05", "WBS05S"}
	digest     = `^[a-f0-9]{64}$`
	none       = map[string]param{}
	str        = param{kind: "string", required: true}
	offset     = param{kind: "integer", min: num(0)}
)

// commands holds the parameters of every command; a test keeps it equal to YOW's commands.json.
//
// yow:mirror contracts/bridge/v1/commands.json#commands
var commands = map[string]map[string]param{
	CmdDescribe: none,
	CmdScanStart: {"model": {kind: "enum", required: true, enum: wireModels},
		"durationSeconds": {kind: "integer", min: num(1), max: num(60)}},
	CmdScanStop:          none,
	CmdConnect:           none,
	CmdDisconnect:        none,
	CmdProbe:             none,
	CmdCompleteSetup:     none,
	CmdRevealSecret:      none,
	CmdEnroll:            {"approved": {kind: "true", required: true}, "label": {kind: "string"}, "timeZone": {kind: "string"}},
	CmdReadConfiguration: none,
	CmdSetServer:         {"host": str, "transport": {kind: "enum", required: true, enum: []string{"http", "https"}}},
	CmdConnectWifi:       {"ssid": str, "password": str},
	CmdSetTime: {"utcSeconds": {kind: "integer", required: true}, "goff": {kind: "integer", required: true},
		"dst": {kind: "integer", required: true}, "ngoff": {kind: "integer", required: true}},
	CmdFirmwareGenerate: {"model": {kind: "enum", required: true, enum: wireModels}},
	CmdFirmwareInspect:  {"artifactId": str},
	CmdFirmwareInstall: {"artifactId": str, "sha256": {kind: "string", required: true, pattern: digest},
		"confirmation": {kind: "enum", required: true, enum: []string{Flash, FlashUnknown}}},
	CmdArtifactBegin: {"model": {kind: "enum", required: true, enum: wireModels},
		"size":   {kind: "integer", required: true, min: num(100), max: num(2097152)},
		"sha256": {kind: "string", required: true, pattern: digest}, "filename": str},
	CmdArtifactChunk:   {"transferId": str, "offset": {kind: "integer", required: true, min: num(0)}, "dataBase64": str},
	CmdArtifactFinish:  {"transferId": str},
	CmdArtifactDiscard: {"artifactId": {kind: "string"}},
	CmdArtifactRead:    {"artifactId": str, "offset": offset},
	CmdOperationGet:    {"operationId": str},
	CmdOperationCancel: {"operationId": str},
}

// dexafixParams are the parameters DexaFix adds to YOW's commands. They are kept apart from commands,
// which a test holds equal to YOW's commands.json. The server answers firmware.generate itself, so
// it may name the sleep mat and the WBS08, which YOW's schema does not list; the WBS08 is also
// accepted by artifact.begin for an image uploaded from the browser. Neither changes the wire
// model list YOW's contract knows.
var dexafixParams = map[string]map[string]param{
	CmdFirmwareGenerate: {"model": {kind: "enum", required: true, enum: append(slices.Clone(wireModels), SleepModel, "WBS08")},
		"recipe": {kind: "string", pattern: `^[1-9][0-9]*/(?:yow[0-9]+|[a-z0-9][a-z0-9-]{0,63})$`}},
	CmdArtifactBegin: {"model": {kind: "enum", required: true, enum: append(slices.Clone(wireModels), "WBS08")}},
}

// rulesOf are the parameters of a command: one of YOW's, of the sleep mat's, or one DexaFix adds.
func rulesOf(name string) (map[string]param, bool) {
	base, ok := commands[name]
	if !ok {
		base, ok = sleepCommands[name]
	}
	if !ok {
		return nil, false
	}
	extra := dexafixParams[name]
	if len(extra) == 0 {
		return base, true
	}
	out := make(map[string]param, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out, true
}

// rulesFor is rulesOf for a command that ValidateParameters already found.
func rulesFor(name string) map[string]param {
	rules, _ := rulesOf(name)
	return rules
}

// Commands lists the command names, sorted.
func Commands() []string {
	out := make([]string, 0, len(commands))
	for name := range commands {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// IsCommand reports whether name is a command of the contract or a sleep command.
func IsCommand(name string) bool { _, ok := rulesOf(name); return ok }

// Private reports whether the reply to the command is for the browser tab that asked only and is
// never kept: it carries the scale's secret or firmware bytes.
//
// yow:mirror server/ts/bridge.ts#privateResults
func Private(name string) bool {
	switch name {
	case CmdRevealSecret, CmdEnroll, CmdSleepEnroll, CmdArtifactRead, CmdArtifactChunk:
		return true
	}
	return false
}

// ValidateParameters checks the parameters object of a command against YOW's schema: no unknown
// member, every required one, and each of the right type and range.
func ValidateParameters(name string, raw json.RawMessage) error {
	rules := rulesFor(name)
	if rules == nil {
		return fmt.Errorf("%w: unknown command", ErrInvalid)
	}
	m, err := decodeObject(raw)
	if err != nil {
		return fmt.Errorf("%w: parameters must be an object", ErrInvalid)
	}
	for k := range m {
		if _, ok := rules[k]; !ok {
			return fmt.Errorf("%w: unknown parameter of %s", ErrInvalid, name)
		}
	}
	for k, rule := range rules {
		v, ok := m[k]
		if !ok {
			if rule.required {
				return fmt.Errorf("%w: %s needs %s", ErrInvalid, name, k)
			}
			continue
		}
		if !rule.allows(v) {
			return fmt.Errorf("%w: invalid %s of %s", ErrInvalid, k, name)
		}
	}
	return nil
}

func (p param) allows(raw json.RawMessage) bool {
	switch p.kind {
	case "true":
		return string(raw) == "true"
	case "integer":
		n, ok := jsonInt(raw)
		return ok && (p.min == nil || n >= *p.min) && (p.max == nil || n <= *p.max)
	}
	s, ok := jsonString(raw)
	if p.kind == "enum" {
		return ok && slices.Contains(p.enum, s)
	}
	return ok && (p.pattern == "" || regexp.MustCompile(p.pattern).MatchString(s))
}

// Command is a command envelope. Parameters holds the object in canonical form (sorted members).
type Command struct {
	ID, OperationID, Name string
	Parameters            json.RawMessage
	DeviceID              *string // nil: left out
	ConnectionGeneration  *int64  // nil: left out
	ReplyTo               string  // the UI connection the reply goes to; set by the broker
}

type commandWire struct {
	Protocol             string          `json:"protocol"`
	Version              int             `json:"version"`
	Kind                 string          `json:"kind"`
	ID                   string          `json:"id"`
	OperationID          string          `json:"operationId"`
	Name                 string          `json:"name"`
	Parameters           json.RawMessage `json:"parameters"`
	DeviceID             *string         `json:"deviceId,omitempty"`
	ConnectionGeneration *int64          `json:"connectionGeneration,omitempty"`
	ReplyTo              string          `json:"replyTo,omitempty"`
}

// Encode returns the envelope as sent to the bridge.
func (c Command) Encode() []byte {
	return marshal(commandWire{Protocol, Version, KindCommand, c.ID, c.OperationID, c.Name, c.Parameters, c.DeviceID, c.ConnectionGeneration, c.ReplyTo})
}

// Fingerprint identifies the whole command: the same ID with another fingerprint is a reuse.
func (c Command) Fingerprint() string {
	sum := sha256.Sum256(c.Encode())
	return hex.EncodeToString(sum[:])
}

// ParseCommand reads a full command envelope and validates it against YOW's command.schema.json.
func ParseCommand(raw []byte) (Command, error) {
	m, err := decodeObject(raw)
	if err != nil {
		return Command{}, err
	}
	protocol, _ := jsonString(m["protocol"])
	version, _ := jsonInt(m["version"])
	if protocol != Protocol || version != Version {
		return Command{}, ErrProtocol
	}
	if kind, _ := jsonString(m["kind"]); kind != KindCommand {
		return Command{}, ErrUnknownKind
	}
	return commandFrom(m)
}

// ParseBrowserCommand reads what the browser posts: a command without protocol and version (and
// optionally without kind), which the server adds. ReplyTo is to be set by the broker. A command
// that only the server may send (ServerOnly) is refused.
func ParseBrowserCommand(raw []byte) (Command, error) {
	m, err := decodeObject(raw)
	if err != nil {
		return Command{}, err
	}
	if _, ok := m["protocol"]; ok {
		return Command{}, fmt.Errorf("%w: protocol is set by the server", ErrInvalid)
	}
	if _, ok := m["version"]; ok {
		return Command{}, fmt.Errorf("%w: version is set by the server", ErrInvalid)
	}
	if v, ok := m["kind"]; ok {
		if kind, _ := jsonString(v); kind != KindCommand {
			return Command{}, ErrUnknownKind
		}
	}
	c, err := commandFrom(m)
	if err == nil && (ServerOnly(c.Name) || c.IsSleepChangeWrite()) {
		return Command{}, fmt.Errorf("%w: only the server sends %s", ErrInvalid, c.Name)
	}
	return c, err
}

func commandFrom(m map[string]json.RawMessage) (Command, error) {
	var c Command
	bad := func(what string) (Command, error) { return Command{}, fmt.Errorf("%w: %s", ErrInvalid, what) }
	for k, v := range m {
		ok := true
		switch k {
		case "protocol", "version", "kind", "parameters":
		case "id":
			c.ID, ok = jsonString(v)
		case "operationId":
			c.OperationID, ok = jsonString(v)
		case "name":
			c.Name, ok = jsonString(v)
		case "replyTo":
			c.ReplyTo, ok = jsonString(v)
		case "deviceId":
			if s, is := jsonString(v); is {
				c.DeviceID = &s
			} else {
				ok = string(v) == "null"
			}
		case "connectionGeneration":
			if n, is := jsonInt(v); is {
				c.ConnectionGeneration = &n
			} else {
				ok = string(v) == "null"
			}
		default:
			return bad("unknown member")
		}
		if !ok {
			return bad("invalid " + k)
		}
	}
	if !ValidID(c.ID) || !ValidID(c.OperationID) {
		return bad("invalid id or operationId")
	}
	if err := ValidateParameters(c.Name, m["parameters"]); err != nil {
		return Command{}, err
	}
	params, _ := decodeObject(m["parameters"]) // validated above
	c.Parameters = marshal(params)
	return c, nil
}
