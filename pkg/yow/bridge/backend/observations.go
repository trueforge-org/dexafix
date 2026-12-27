package bridgebackend

import (
	"encoding/hex"
	"encoding/json"
	"net"
	"strings"
	"unicode"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

// Observation is the small projection of a terminal bridge reply. It carries the identity of a
// successfully probed scale, including its secret, which the admin list records.
type Observation struct {
	Model      string  `json:"model"`
	Name       string  `json:"name"`
	MAC        string  `json:"mac"`
	Secret     string  `json:"secret"`
	Firmware   *uint32 `json:"firmwareVersion"`
	Hardware   *uint32 `json:"hardwareVersion"`
	Bootloader *uint32 `json:"bootloaderVersion"`
	Rescue     *uint32 `json:"rescueVersion"`
	Transport  string  `json:"transport"`
	Supported  *bool   `json:"supported"`
}

// observationReply matches the final event to a command queued on this very socket. A recovered
// reply can count only while its original command is still pending. The caller holds b.mu.
func observationReply(h *helperConn, reply bridgeproto.BrowserEvent, route pending) (Observation, bool) {
	if route.conn != h || route.name != reply.Name || route.operation != reply.OperationID {
		return Observation{}, false
	}
	if route.name == bridgeproto.CmdOperationGet && reply.Kind == bridgeproto.KindResult {
		var inner bridgeproto.BrowserEvent
		if json.Unmarshal(reply.Result, &inner) != nil || inner.OperationID != route.target {
			return Observation{}, false
		}
		original := h.line.pending[inner.ID]
		if original.conn != h || original.name != inner.Name || original.operation != inner.OperationID {
			return Observation{}, false
		}
		reply = inner
	}
	if reply.Kind != bridgeproto.KindResult || reply.Name != bridgeproto.CmdProbe {
		return Observation{}, false
	}
	var o Observation
	if json.Unmarshal(reply.Result, &o) != nil {
		return Observation{}, false
	}
	o.MAC = observationMAC(o.MAC)
	o.Model = observationText(o.Model, 32)
	o.Name = observationText(o.Name, 128)
	o.Secret = observationSecret(o.Secret)
	if o.Model == "" && o.MAC == "" {
		return Observation{}, false
	}
	if o.Transport != "ble" && o.Transport != "classic" {
		o.Transport = ""
	}
	return o, true
}

// observationSecret keeps the secret as the scale reported it. It is never validated beyond what the
// probe already checked: an empty secret means the scale gave none.
func observationSecret(s string) string {
	return strings.TrimSpace(s)
}

func observationMAC(s string) string {
	// The raw compact form is already used by the probe. Never fall back to a Bluetooth platform ID.
	if len(s) == 12 {
		if _, err := hex.DecodeString(s); err == nil {
			return strings.ToUpper(s)
		}
	}
	if mac, err := net.ParseMAC(s); err == nil && len(mac) == 6 {
		return strings.ToUpper(hex.EncodeToString(mac))
	}
	return ""
}

func observationText(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) > max || strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return ""
	}
	return s
}
