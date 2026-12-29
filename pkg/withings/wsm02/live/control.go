package matlive

import (
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"time"
)

// The UDP control packet, server to mat (docs/developer/38-wsm02-extras-protocol.md, "Control
// packet").
const (
	// ControlMagic is the first four bytes of a control packet.
	ControlMagic = "OTL1"
	// ControlSize is the exact size of a control packet: 28 bytes of fields and an 8-byte tag.
	ControlSize = 36

	// MinFPS and MaxFPS bound the frames a second the mat is asked for.
	MinFPS uint8 = 1
	MaxFPS uint8 = 10
	// MinLifetime and MaxLifetime bound the lifetime of a START in seconds.
	MinLifetime uint8 = 1
	MaxLifetime uint8 = 30

	// controlSeqEpoch and controlSeqPerSecond give the reference hub's starting sequence number:
	// (unix time - 1700000000) * 8.
	controlSeqEpoch     = 1700000000
	controlSeqPerSecond = 8
)

// Op is the operation of a control packet.
type Op uint8

// The control operations. START and STOP keep the stream going and end it.
const (
	OpStart            Op = 1
	OpStop             Op = 2
	OpCaptureBaseline  Op = 3
	OpSetCalibration   Op = 4
	OpResetCalibration Op = 5
	OpBLEWake          Op = 6 // build 112+
	OpCheckIn          Op = 7 // build 116+
)

var (
	// ErrBadControl is returned for a control packet with a value outside the documented range.
	ErrBadControl = errors.New("matlive: control value out of range")
	// ErrBadControlPacket is returned for bytes that are not a control packet.
	ErrBadControlPacket = errors.New("matlive: not a control packet")
)

// Control is the content of one control packet.
type Control struct {
	Op Op
	// FPS is the frames a second, 1 to 10.
	FPS uint8
	// Lifetime is how many seconds the stream goes on without another START, 1 to 30.
	Lifetime uint8
	// Restart (flag bit 0) restarts the 15 minutes after which a stream always ends.
	Restart bool
	// Seq must not be 0 and must be newer than the last one the mat took since it booted; see
	// NextControlSeq.
	Seq uint32
	// The calibration limits of OpSetCalibration; 0 means the mat's own default.
	DPEnterMin    uint16
	PForestEnter  uint16
	ExitTicks     uint8
	CalEnabled    bool
	ReplyPort     uint16 // 0 means the source port of the packet
	PartnerRatio  uint8  // build 125+
	PartnerWeight uint8  // build 125+
}

// EncodeControl builds the 36 bytes of c, tagged with the mat's live key.
func EncodeControl(c Control, key Key) ([]byte, error) {
	if c.Op < OpStart || c.Op > OpCheckIn || c.FPS < MinFPS || c.FPS > MaxFPS ||
		c.Lifetime < MinLifetime || c.Lifetime > MaxLifetime || c.Seq == 0 {
		return nil, ErrBadControl
	}
	p := make([]byte, ControlSize)
	copy(p, ControlMagic)
	p[4] = uint8(c.Op)
	p[5] = c.FPS
	p[6] = c.Lifetime
	if c.Restart {
		p[7] = 1
	}
	binary.LittleEndian.PutUint32(p[8:12], c.Seq)
	binary.LittleEndian.PutUint16(p[12:14], c.DPEnterMin)
	binary.LittleEndian.PutUint16(p[14:16], c.PForestEnter)
	p[16] = c.ExitTicks
	if c.CalEnabled {
		p[17] = 1
	}
	binary.LittleEndian.PutUint16(p[18:20], c.ReplyPort)
	p[20] = c.PartnerRatio
	p[21] = c.PartnerWeight
	binary.LittleEndian.PutUint64(p[ControlSize-TagSize:], siphash24(key, p[:ControlSize-TagSize]))
	return p, nil
}

// DecodeControl verifies the length, magic and tag of a control packet and returns its content,
// as the mat (or a simulator of it) reads it. It does not check the value ranges, which the mat
// clamps.
func DecodeControl(packet []byte, key Key) (Control, error) {
	if len(packet) != ControlSize || string(packet[:4]) != ControlMagic {
		return Control{}, ErrBadControlPacket
	}
	var want [TagSize]byte
	binary.LittleEndian.PutUint64(want[:], siphash24(key, packet[:ControlSize-TagSize]))
	if subtle.ConstantTimeCompare(want[:], packet[ControlSize-TagSize:]) != 1 {
		return Control{}, ErrBadTag
	}
	return Control{
		Op:            Op(packet[4]),
		FPS:           packet[5],
		Lifetime:      packet[6],
		Restart:       packet[7]&1 != 0,
		Seq:           binary.LittleEndian.Uint32(packet[8:12]),
		DPEnterMin:    binary.LittleEndian.Uint16(packet[12:14]),
		PForestEnter:  binary.LittleEndian.Uint16(packet[14:16]),
		ExitTicks:     packet[16],
		CalEnabled:    packet[17]&1 != 0,
		ReplyPort:     binary.LittleEndian.Uint16(packet[18:20]),
		PartnerRatio:  packet[20],
		PartnerWeight: packet[21],
	}, nil
}

// NextControlSeq returns the sequence number to send after prev (0 for none): the reference hub's
// time-based number, or prev+1 when that is not newer. Being time based, it stays newer than what
// a mat took before the server restarted. It never returns 0.
func NextControlSeq(prev uint32, now time.Time) uint32 {
	var byTime uint32
	if s := now.Unix() - controlSeqEpoch; s > 0 {
		byTime = uint32(s * controlSeqPerSecond)
	}
	return max(byTime, prev+1, 1)
}
