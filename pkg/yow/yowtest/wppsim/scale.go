// Package wppsim is a simulated Bluetooth LE scale that speaks the WPP byte protocol over TCP, for
// running a bridge program without Bluetooth (tools/yowsim wpp, tools/yowcheck). It is test support
// and is written from how YOW's bridge behaves, not from our bridge code: it imports nothing of this
// module (pkg/yow/boundary_test.go). No real scale was used to write it, so a bridge that works
// against it is not proven to work against a scale.
//
// Every message between a bridge and the simulator is one type byte, a big-endian uint32 length and
// the payload. 'S' (empty) asks for a scan: the simulator answers one 'H' and closes. 'C' (empty)
// connects: the simulator answers 'H' and the connection stays open as the Bluetooth link, on which
// each 'W' is one ATT write of the bridge and each 'N' one notification of the scale. Closing the
// TCP connection is the disconnect. The payload of 'H' is the Hello as JSON.
package wppsim

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
)

// Models are the simulated models: those a bridge reaches over Bluetooth LE.
var Models = []string{"WBS13", "WBS05", "WBS05S", "WBS04", "WBS06"}

// profile is what tells one model from another.
type profile struct {
	name                     string // advertised and probed name
	bootloader, stock, yow   int    // yow is the version of YOW's firmware
	service                  string // the model its GATT service pair stands for
	identityOnly             bool   // the pair is not the common (Body) one
	window                   int    // chunks between two acknowledgments of an update
	ownerVersions, httpsFrom int    // lowest owner version and the lowest one that takes https
}

var profiles = map[string]profile{
	"WBS13":  {"Body Smart", 2, 1311, 103, "WBS13", true, 15, 100, 100},
	"WBS05":  {"Body+", 6, 1651, 100, "WBS05", true, 8, 100, 100},
	"WBS05S": {"Body+", 8, 171, 100, "WBS05S", true, 8, 100, 100},
	"WBS04":  {"Body Cardio", 12, 2231, 101, "WBS04", true, 8, 100, 101},
	"WBS06":  {"Body", 4, 1181, 127, "WBS06", false, 8, 123, 124},
}

const (
	defaultMAC    = "24:E4:2F:5A:00:01"
	defaultSecret = "00112233445566aa"
	defaultMTU    = 247 // ATT MTU
	hostLimit     = 48
)

// Faults are what goes wrong on purpose.
type Faults struct {
	ErrorCommand      uint16 // answer this command with an error frame
	WrongReplyCommand uint16 // answer this command with another command number
	DisconnectAfter   int    // drop the link once this many bytes of an update arrived
	DropAck           int    // leave out this acknowledgment of an update (the first is 1)
	Unsupported       bool   // probe an identity no bridge supports
	Fragment          int    // send notifications in pieces of this many bytes
}

// Options make a Scale. Only Model is required.
type Options struct {
	Model            string
	MAC, Secret      string
	Firmware, Target int // the running version, and the one after an update
	MTU              int // ATT MTU
	Faults           Faults
	Record           io.Writer // one JSON object per line: what the scale received and did
}

// State is what the scale keeps when the link closes.
type State struct {
	Model         string `json:"model"`
	MAC           string `json:"mac"`
	Firmware      int    `json:"firmware"`
	ServerHost    string `json:"serverHost"`
	ServerScheme  string `json:"serverTransport"`
	SSID          string `json:"ssid"`
	Password      string `json:"password"`
	UTC           uint32 `json:"utc"`
	SetupComplete bool   `json:"setupComplete"`
	ImageSize     int    `json:"imageSize"`
	ImageSHA256   string `json:"imageSha256"`
}

// Hello is how the scale looks to a bridge before and after it connects.
type Hello struct {
	DeviceID       string `json:"deviceId"`
	Name           string `json:"name"`
	RSSI           int    `json:"rssi"`
	ModelCandidate string `json:"modelCandidate"`
	WPPProfile     string `json:"wppProfile"`
	IdentityOnly   bool   `json:"identityOnly"`
	MaxWrite       int    `json:"maxWrite"`
}

// Scale is one simulated scale. It may be connected to more than once, and keeps its state.
type Scale struct {
	profile profile
	target  int
	mtu     int
	secret  string
	faults  Faults

	mu     sync.Mutex // guards state and record
	state  State
	record io.Writer
}

var (
	macPattern    = regexp.MustCompile(`^(?:[0-9A-F]{2}:){5}[0-9A-F]{2}$`)
	secretPattern = regexp.MustCompile(`^[0-9a-fA-F]{16}$`)
)

// New makes a scale that runs its stock firmware.
func New(o Options) (*Scale, error) {
	model := strings.ToUpper(o.Model)
	p, ok := profiles[model]
	if !ok {
		return nil, fmt.Errorf("model %q is not one of %s", o.Model, strings.Join(Models, ", "))
	}
	s := &Scale{profile: p, target: p.yow, mtu: defaultMTU, secret: defaultSecret, faults: o.Faults, record: o.Record,
		state: State{Model: model, MAC: defaultMAC, Firmware: p.stock}}
	if o.MAC != "" {
		s.state.MAC = strings.ToUpper(o.MAC)
	}
	if !macPattern.MatchString(s.state.MAC) {
		return nil, fmt.Errorf("%q is not a MAC address like %s", o.MAC, defaultMAC)
	}
	if o.Secret != "" {
		s.secret = o.Secret
	}
	if !secretPattern.MatchString(s.secret) {
		return nil, fmt.Errorf("the secret must be 16 hex digits")
	}
	if o.Firmware != 0 {
		s.state.Firmware = o.Firmware
	}
	if o.Target != 0 {
		s.target = o.Target
	}
	if o.MTU != 0 {
		s.mtu = o.MTU
	}
	if s.mtu < 23 || s.mtu > 515 {
		return nil, fmt.Errorf("an ATT MTU of %d is out of range", s.mtu)
	}
	return s, nil
}

// State is what the scale holds now.
func (s *Scale) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Hello is what a scan and a connection tell the bridge.
func (s *Scale) Hello() Hello {
	st := s.State()
	return Hello{DeviceID: st.MAC, Name: s.profile.name, RSSI: -52, ModelCandidate: "WBS06",
		WPPProfile: s.profile.service, IdentityOnly: s.profile.identityOnly, MaxWrite: s.maxWrite()}
}

// maxWrite is the payload of one ATT write, which is also that of one notification.
func (s *Scale) maxWrite() int { return min(512, max(20, s.mtu-3)) }

// owner reports whether the running firmware is YOW's, which has the server command.
func (s *Scale) owner() bool {
	v := s.State().Firmware
	return v >= s.profile.ownerVersions && v < 150 // stock versions are higher
}

// event writes one line of the record. keys alternate with their values.
func (s *Scale) event(name string, keys ...any) {
	m := map[string]any{"event": name}
	for i := 0; i+1 < len(keys); i += 2 {
		m[keys[i].(string)] = keys[i+1]
	}
	line, _ := json.Marshal(m)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.record != nil {
		_, _ = s.record.Write(append(line, '\n'))
	}
}

func (s *Scale) update(change func(*State)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(&s.state)
}
