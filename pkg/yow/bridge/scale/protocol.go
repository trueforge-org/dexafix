// Package scale is the Go translation of the Bluetooth core of YourOwnWeigh's bridge: the WPP
// framing, the models and the commands of one connected scale, up to the firmware transfer. It does
// no I/O of its own: bytes go through a Transport and a Backend that the caller provides, so the
// same code serves a desktop program and, later, a browser bridge. It imports the standard library
// and pkg/yow/profile only.
package scale

import (
	"encoding/binary"
	"fmt"
	"unicode/utf8"
)

// maxFrame is the biggest WPP payload, and the biggest packet of the classic serial stream.
const maxFrame = 8192

// Frame is one WPP message.
//
// yow:mirror bridge/src/yow_bridge/models/protocol.py#Frame
type Frame struct {
	Command uint16
	Payload []byte
}

// TLV is one value of a frame's payload.
type TLV struct {
	Kind  uint16
	Value []byte
}

// TLVs splits the payload into its values; the whole payload must be well formed.
//
// yow:mirror bridge/src/yow_bridge/models/protocol.py#Frame.tlvs
func (f Frame) TLVs() ([]TLV, error) {
	var out []TLV
	for rest := f.Payload; len(rest) > 0; {
		if len(rest) < 4 {
			return nil, protocolError("Truncated WPP TLV header")
		}
		kind, length := binary.BigEndian.Uint16(rest), int(binary.BigEndian.Uint16(rest[2:]))
		rest = rest[4:]
		if length > len(rest) {
			return nil, protocolError("Truncated WPP TLV value")
		}
		out = append(out, TLV{kind, rest[:length]})
		rest = rest[length:]
	}
	return out, nil
}

// Value returns the one value of this kind; none or several is an error.
//
// yow:mirror bridge/src/yow_bridge/models/protocol.py#Frame.value
func (f Frame) Value(kind uint16) ([]byte, error) {
	all, err := f.TLVs()
	if err != nil {
		return nil, err
	}
	var found []byte
	n := 0
	for _, t := range all {
		if t.Kind == kind {
			found = t.Value
			n++
		}
	}
	if n != 1 {
		return nil, protocolError(fmt.Sprintf("Expected one WPP value %#x", kind))
	}
	return found, nil
}

// EncodeTLV encodes one value. Values are the short ones of the commands here.
//
// yow:mirror bridge/src/yow_bridge/models/protocol.py#tlv
func EncodeTLV(kind uint16, value []byte) []byte {
	b := binary.BigEndian.AppendUint16(nil, kind)
	b = binary.BigEndian.AppendUint16(b, uint16(len(value)))
	return append(b, value...)
}

// Encode returns the frame of a command.
//
// yow:mirror bridge/src/yow_bridge/models/protocol.py#encode
func Encode(command uint16, payload []byte) ([]byte, error) {
	if len(payload) > maxFrame {
		return nil, protocolError("WPP frame too large")
	}
	b := binary.BigEndian.AppendUint16([]byte{1}, command)
	b = binary.BigEndian.AppendUint16(b, uint16(len(payload)))
	return append(b, payload...), nil
}

// Decoder reassembles frames from fragments.
//
// yow:mirror bridge/src/yow_bridge/models/protocol.py#Decoder
type Decoder struct{ buffer []byte }

// Feed adds bytes and returns the frames they complete. A bad header drops what is buffered.
//
// yow:mirror bridge/src/yow_bridge/models/protocol.py#Decoder.feed
func (d *Decoder) Feed(data []byte) ([]Frame, error) {
	d.buffer = append(d.buffer, data...)
	var frames []Frame
	for len(d.buffer) >= 5 {
		length := int(binary.BigEndian.Uint16(d.buffer[3:]))
		if d.buffer[0] != 1 || length > maxFrame {
			d.buffer = nil
			return nil, protocolError("Invalid WPP frame header")
		}
		if len(d.buffer) < 5+length {
			break
		}
		frames = append(frames, Frame{binary.BigEndian.Uint16(d.buffer[1:]), append([]byte{}, d.buffer[5:5+length]...)})
		d.buffer = d.buffer[5+length:]
	}
	return frames, nil
}

// SerialDecoder reads the reset and data packets of the classic (SPP) stream, whose data packets may
// split WPP frames.
//
// yow:mirror bridge/src/yow_bridge/models/protocol.py#SerialDecoder
type SerialDecoder struct {
	OnReset func() // may be nil
	buffer  []byte
	wpp     Decoder
}

// Feed adds bytes and returns the frames they complete.
//
// yow:mirror bridge/src/yow_bridge/models/protocol.py#SerialDecoder.feed
func (d *SerialDecoder) Feed(data []byte) ([]Frame, error) {
	d.buffer = append(d.buffer, data...)
	var frames []Frame
	for len(d.buffer) >= 2 {
		if d.buffer[0] != 1 || d.buffer[1] > 1 {
			return nil, protocolError("Invalid SPP frame")
		}
		if d.buffer[1] == 0 {
			d.buffer = d.buffer[2:]
			d.wpp.buffer = nil
			if d.OnReset != nil {
				d.OnReset()
			}
			continue
		}
		if len(d.buffer) < 4 {
			break
		}
		length := int(binary.BigEndian.Uint16(d.buffer[2:]))
		if length < 1 || length > maxFrame {
			return nil, protocolError("Invalid SPP length")
		}
		if len(d.buffer) < 4+length {
			break
		}
		got, err := d.wpp.Feed(d.buffer[4 : 4+length])
		if err != nil {
			return nil, err
		}
		frames = append(frames, got...)
		d.buffer = d.buffer[4+length:]
	}
	return frames, nil
}

// SerialPacket wraps bytes in a data packet of the classic serial stream.
//
// yow:mirror bridge/src/yow_bridge/models/protocol.py#serial_packet
func SerialPacket(data []byte) ([]byte, error) {
	if len(data) < 1 || len(data) > maxFrame {
		return nil, protocolError("Invalid serial packet size")
	}
	b := binary.BigEndian.AppendUint16([]byte{1, 1}, uint16(len(data)))
	return append(b, data...), nil
}

// probeData is the identity a scale answers the probe with.
type probeData struct {
	name, mac, secret, identifier                                      string
	hardwareVersion, bootloaderVersion, firmwareVersion, rescueVersion int64
}

// decodeProbe reads the identity reply.
//
// yow:mirror bridge/src/yow_bridge/models/protocol.py#decode_probe
func decodeProbe(f Frame) (probeData, error) {
	var p probeData
	data, err := f.Value(0x101)
	if err != nil {
		return p, err
	}
	offset := 4
	text := func(into *string) {
		if err != nil {
			return
		}
		if offset >= len(data) || offset+1+int(data[offset]) > len(data) {
			err = protocolError("Truncated probe string")
			return
		}
		value := data[offset+1 : offset+1+int(data[offset])]
		offset += 1 + len(value)
		if !utf8.Valid(value) {
			err = decodeError("utf-8", value)
			return
		}
		*into = string(value)
	}
	number := func(into *int64) {
		if err != nil {
			return
		}
		if offset+4 > len(data) {
			err = protocolError("Truncated probe number")
			return
		}
		*into = int64(binary.BigEndian.Uint32(data[offset:]))
		offset += 4
	}
	text(&p.name)
	text(&p.mac)
	text(&p.secret)
	number(&p.hardwareVersion)
	text(&p.identifier)
	number(&p.bootloaderVersion)
	number(&p.firmwareVersion)
	number(&p.rescueVersion)
	if err == nil && offset != len(data) {
		err = protocolError("Unexpected probe trailing data")
	}
	return p, err
}
