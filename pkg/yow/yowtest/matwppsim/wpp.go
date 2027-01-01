package matwppsim

import (
	"encoding/binary"
	"slices"
)

// The WPP commands the mat answers and the TLV types of their values.
const (
	cmdError         = 0x100
	cmdProbe         = 0x101
	cmdWifiScan      = 0x102
	cmdWifiJoin      = 0x103
	cmdWifiSaved     = 0x104
	cmdDisconnect    = 0x110
	cmdComplete      = 0x113
	cmdChallenge     = 0x128
	cmdAccountSecret = 0x134
	cmdReboot        = 0x151
	cmdMTU           = 0x155
	cmdOwner         = 0x170
	cmdOTAStart      = 0x401
	cmdOTAAck        = 0x402
	cmdOTADone       = 0x403

	tlvMaxPacket     = 0x990
	tlvProbeReply    = 0x101
	tlvScanRequest   = 0x102
	tlvWifiScanEntry = 0x103
	tlvWifi          = 0x104
	tlvWifiResult    = 0x106
	tlvBSSID         = 0x10a
	tlvChallenge     = 0x122
	tlvProof         = 0x123
	tlvFactoryState  = 0x12c
	tlvAccountUser   = 0x135
	tlvAccountKey    = 0x136
	tlvOwner         = 0x170
	tlvError         = 0x110
	tlvRebootDelay   = 0x98a
	tlvOTAStart      = 0x401

	errUnknownCommand = -3
	errRejected       = -1
	errSignIn         = -6

	maxPayload = 8192
)

// frame is version 1, the command and the length of the payload, then the payload.
func frame(command uint16, payload []byte) []byte {
	out := binary.BigEndian.AppendUint16([]byte{1}, command)
	out = binary.BigEndian.AppendUint16(out, uint16(len(payload)))
	return append(out, payload...)
}

func tlv(kind uint16, value []byte) []byte {
	out := binary.BigEndian.AppendUint16(nil, kind)
	out = binary.BigEndian.AppendUint16(out, uint16(len(value)))
	return append(out, value...)
}

// value is the value of the first TLV of a type in a payload.
func value(payload []byte, kind uint16) ([]byte, bool) {
	for len(payload) >= 4 {
		k, n := binary.BigEndian.Uint16(payload), int(binary.BigEndian.Uint16(payload[2:]))
		if len(payload) < 4+n {
			break
		}
		if k == kind {
			return slices.Clone(payload[4 : 4+n]), true
		}
		payload = payload[4+n:]
	}
	return nil, false
}

func u16(v int) []byte { return binary.BigEndian.AppendUint16(nil, uint16(v)) }

// text is a length byte and the bytes.
func text(s string) []byte { return append([]byte{byte(len(s))}, s...) }

// lengthPrefixed reads a length byte and that many bytes.
func lengthPrefixed(data []byte) (string, []byte, bool) {
	if len(data) < 1 || len(data) < 1+int(data[0]) {
		return "", nil, false
	}
	n := 1 + int(data[0])
	return string(data[1:n]), data[n:], true
}
