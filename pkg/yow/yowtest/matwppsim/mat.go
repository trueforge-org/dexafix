// Package matwppsim is a simulated Withings Sleep mat (WSM02) that speaks the WPP byte protocol
// over TCP, for tests and developer tools. It is test support and imports nothing of this module
// (pkg/yow/boundary_test.go). Its encoder and decoder are its own, not package sleep.
//
// Every message between a client and the simulator is one type byte, a big-endian uint32 length
// and the payload. 'S' (empty) asks for a scan: the simulator answers one 'H' and closes. 'C'
// (empty) connects: the simulator answers 'H' and the connection stays open as the Bluetooth link,
// on which each 'W' is one ATT write of the client and each 'N' one notification of the mat.
// Closing the TCP connection is the host disconnecting early. The payload of 'H' is the Hello as
// JSON.
package matwppsim

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// The two GATT layouts the WSM02 firmware registers.
const (
	LayoutShared  = "shared"
	LayoutModel63 = "model63"
)

// Layout is one GATT layout the mat can expose.
type Layout struct {
	Name                   string `json:"name"`
	WPPProfile             string `json:"wppProfile"`
	ServiceUUID            string `json:"serviceUuid"`
	CharacteristicUUID     string `json:"characteristicUuid"`
	WPPSCharacteristicUUID string `json:"wppsCharacteristicUuid,omitempty"`
	IdentityOnly           bool   `json:"identityOnly"`
}

var layouts = []Layout{
	{
		Name: LayoutShared, WPPProfile: "shared WBS12/WSM02",
		ServiceUUID:            "00000000-0000-5749-5448-494e47530000",
		CharacteristicUUID:     "00000004-0000-5749-5448-494e47530000",
		WPPSCharacteristicUUID: "00000005-0000-5749-5448-494e47530000",
	},
	{
		Name: LayoutModel63, WPPProfile: "WSM02",
		ServiceUUID:        "00000020-5749-5448-003f-000000000000",
		CharacteristicUUID: "00000024-5749-5448-003f-000000000000",
	},
}

// GATTLayouts returns both layouts, in firmware registration order.
func GATTLayouts() []Layout { return slices.Clone(layouts) }

// WifiNetwork is an access point the simulated mat can see and join.
type WifiNetwork struct {
	SSID      string
	RSSI      int
	AuthFlags uint16
	Password  string
}

// Faults are what goes wrong on purpose.
type Faults struct {
	ErrorCommand      uint16 // answer this command with an error frame
	WrongReplyCommand uint16 // answer this command with another command number
	DropCommand       uint16 // leave this command unanswered (the action is still applied)
	DisconnectAfter   int    // drop the link once this many bytes of an update arrived
	DropAck           int    // leave out this acknowledgment of an update (the first is 1)
	Fragment          int    // send notifications in pieces of this many bytes
	NoSelfDisconnect  bool   // keep the link open after 0x0403 instead of rebooting
	BadProof          bool   // answer a sign-in with a wrong proof of its own
	ForgetSettings    bool   // lose account, server and Wi-Fi when a set-up link ends
	OtherKey          bool   // keep another account key than the one that was sent
}

// Options make a Mat. Only the zero value is needed for the default factory-reset mat.
type Options struct {
	Layout                                   string // LayoutShared or LayoutModel63; "": shared
	MAC, Secret                              string
	Firmware, Target                         int    // running and next firmware; defaults 6201 stock and 129 patched
	Bootloader                               int    // default 6
	MTU                                      int    // ATT MTU, default 247
	Window                                   int    // OTA chunks between acknowledgments, default 15
	Linked                                   bool   // start linked (0x0101 answers 0x0128 challenge)
	AccountSecret                            string // the account key of a linked mat; "": no sign-in succeeds
	UserID                                   uint32
	ServerHost, ServerScheme, SSID, Password string // settings of an already configured mat
	Networks                                 []WifiNetwork

	// Wi-Fi join test outcomes for 0x0103.
	DHCPFails         bool
	DNSFails          bool
	ServerUnreachable bool
	ServerRefuses     bool
	WifiSaveCode      int    // byte 5+n of 0x0106; 3 is save not verified
	TrialStamp        uint32 // last four bytes of 0x0106; 0 is 0xffffffff

	// PostFlashDelay is the mat's own delay before it drops the link after 0x0403.
	// Zero uses the stock 501 ms.
	PostFlashDelay time.Duration
	Faults         Faults
	Record         io.Writer // one JSON object per line: what the mat received and did, without secrets
}

// State is what the mat keeps when the link closes.
type State struct {
	Layout        string `json:"layout"`
	MAC           string `json:"mac"`
	Secret        string `json:"secret"`
	Firmware      int    `json:"firmware"`
	Bootloader    int    `json:"bootloader"`
	Linked        bool   `json:"linked"`
	SetupComplete bool   `json:"setupComplete"`
	UserID        uint32 `json:"userId,omitempty"`
	AccountSecret string `json:"accountSecret,omitempty"`
	ServerHost    string `json:"serverHost,omitempty"`
	ServerScheme  string `json:"serverScheme,omitempty"`
	SSID          string `json:"ssid,omitempty"`
	Password      string `json:"password,omitempty"`
	ImageSize     int    `json:"imageSize,omitempty"`
	ImageSHA256   string `json:"imageSha256,omitempty"`
	Reboots       int    `json:"reboots,omitempty"`
}

// Hello is how the mat looks to a client before and after it connects.
type Hello struct {
	DeviceID               string `json:"deviceId"`
	Name                   string `json:"name"`
	RSSI                   int    `json:"rssi"`
	ModelCandidate         string `json:"modelCandidate"`
	WPPProfile             string `json:"wppProfile"`
	IdentityOnly           bool   `json:"identityOnly"`
	MaxWrite               int    `json:"maxWrite"`
	Layout                 string `json:"layout"`
	ServiceUUID            string `json:"serviceUuid"`
	CharacteristicUUID     string `json:"characteristicUuid"`
	WPPSCharacteristicUUID string `json:"wppsCharacteristicUuid,omitempty"`
}

// Mat is one simulated Sleep mat. It may be connected to more than once and keeps its state.
type Mat struct {
	layout         Layout
	target         int
	bootloader     int
	mtu            int
	window         int
	secret         string
	networks       []WifiNetwork
	dhcpFails      bool
	dnsFails       bool
	serverUnreach  bool
	serverRefuses  bool
	wifiSaveCode   int
	trialStamp     uint32
	postFlashDelay time.Duration
	faults         Faults

	mu     sync.Mutex // guards state and record
	state  State
	record io.Writer
}

var (
	macPattern    = regexp.MustCompile(`^(?:[0-9A-F]{2}:){5}[0-9A-F]{2}$`)
	secretPattern = regexp.MustCompile(`^[0-9a-fA-F]{16}$`)
)

const (
	defaultMAC       = "24:E4:2F:5A:00:01"
	defaultSecret    = "0123456789abcdef"
	defaultMTU       = 247
	defaultWindow    = 15
	defaultStock     = 6201
	defaultTarget    = 129
	defaultBoot      = 6
	defaultFlashWait = 501 * time.Millisecond
	maxImage         = 0xFA000
)

var defaultNetworks = []WifiNetwork{
	{SSID: "HomeNet", RSSI: -48, AuthFlags: 0x0008, Password: "password123"},
}

// New makes a mat in factory mode running stock 6201 unless Options say otherwise.
func New(o Options) (*Mat, error) {
	layoutName := o.Layout
	if layoutName == "" {
		layoutName = LayoutShared
	}
	layoutIndex := slices.IndexFunc(layouts, func(l Layout) bool { return l.Name == layoutName })
	if layoutIndex < 0 {
		return nil, fmt.Errorf("layout %q is not %s or %s", o.Layout, LayoutShared, LayoutModel63)
	}
	m := &Mat{
		layout: layouts[layoutIndex], bootloader: defaultBoot, mtu: defaultMTU, window: defaultWindow,
		secret: defaultSecret, networks: slices.Clone(defaultNetworks),
		dhcpFails: o.DHCPFails, dnsFails: o.DNSFails, serverUnreach: o.ServerUnreachable,
		serverRefuses: o.ServerRefuses, wifiSaveCode: o.WifiSaveCode, trialStamp: o.TrialStamp,
		postFlashDelay: o.PostFlashDelay, faults: o.Faults, record: o.Record,
	}
	if m.postFlashDelay == 0 {
		m.postFlashDelay = defaultFlashWait
	}
	state := State{Layout: m.layout.Name, MAC: defaultMAC, Secret: defaultSecret, Firmware: defaultStock,
		Bootloader: defaultBoot, Linked: o.Linked, SetupComplete: o.Linked, AccountSecret: o.AccountSecret, UserID: o.UserID,
		ServerHost: o.ServerHost, ServerScheme: o.ServerScheme, SSID: o.SSID, Password: o.Password}
	if o.MAC != "" {
		state.MAC = strings.ToUpper(o.MAC)
	}
	if !macPattern.MatchString(state.MAC) {
		return nil, fmt.Errorf("%q is not a MAC address like %s", o.MAC, defaultMAC)
	}
	if o.Secret != "" {
		m.secret = o.Secret
	}
	if !secretPattern.MatchString(m.secret) {
		return nil, fmt.Errorf("the secret must be 16 hex digits")
	}
	state.Secret = m.secret
	if o.Firmware != 0 {
		state.Firmware = o.Firmware
	}
	m.target = defaultTarget
	if state.Firmware != defaultStock {
		m.target = state.Firmware
	}
	if o.Target != 0 {
		m.target = o.Target
	}
	if o.Bootloader != 0 {
		m.bootloader = o.Bootloader
		state.Bootloader = o.Bootloader
	}
	if o.MTU != 0 {
		m.mtu = o.MTU
	}
	if m.mtu < 23 || m.mtu > 515 {
		return nil, fmt.Errorf("an ATT MTU of %d is out of range", m.mtu)
	}
	if o.Window != 0 {
		if o.Window < 1 || o.Window > 32 {
			return nil, fmt.Errorf("an OTA window of %d is out of range (1 to 32)", o.Window)
		}
		m.window = o.Window
	}
	if o.Networks != nil {
		m.networks = slices.Clone(o.Networks)
	}
	m.state = state
	return m, nil
}

// State is what the mat holds now.
func (m *Mat) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// Hello is what a scan and a connection tell a client.
func (m *Mat) Hello() Hello {
	st := m.State()
	return Hello{
		DeviceID: st.MAC, Name: "Sleep", RSSI: -52, ModelCandidate: "WSM02",
		WPPProfile: m.layout.WPPProfile, IdentityOnly: m.layout.IdentityOnly, MaxWrite: m.maxWrite(),
		Layout: m.layout.Name, ServiceUUID: m.layout.ServiceUUID,
		CharacteristicUUID: m.layout.CharacteristicUUID, WPPSCharacteristicUUID: m.layout.WPPSCharacteristicUUID,
	}
}

func (m *Mat) maxWrite() int { return min(512, max(20, m.mtu-3)) }

// patched reports whether the running firmware has the 0x0170 owner target command.
func (m *Mat) patched() bool { return m.State().Firmware != defaultStock }

// ownerLookup reports whether the Wi-Fi join tests the configured owner target (build 116 and
// later) instead of the factory name.
func (m *Mat) ownerLookup() bool { return m.patched() && m.State().Firmware >= 116 }

func (m *Mat) event(name string, keys ...any) {
	row := map[string]any{"event": name}
	for i := 0; i+1 < len(keys); i += 2 {
		row[keys[i].(string)] = keys[i+1]
	}
	line, _ := json.Marshal(row)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.record != nil {
		_, _ = m.record.Write(append(line, '\n'))
	}
}

func (m *Mat) update(change func(*State)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change(&m.state)
}
