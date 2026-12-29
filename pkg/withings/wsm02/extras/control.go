package matextras

import (
	"encoding/binary"
	"errors"
	"math"

	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

const (
	// ControlSize is the size of an OTL1 control packet.
	ControlSize = 36
	// ControlPort is the UDP port a mat listens on while it has Wi-Fi.
	ControlPort = 8446

	controlMagic  = "OTL1"
	controlSigned = 28
	seqEpoch      = 1700000000
	defaultRate   = 5
	maxRate       = 10
	defaultTTL    = 12
	maxTTL        = 30
)

// Op is the operation of a control packet.
type Op uint8

// The operations of a control packet.
const (
	OpStart            Op = 1
	OpStop             Op = 2
	OpCaptureBaseline  Op = 3
	OpSetCalibration   Op = 4
	OpResetCalibration Op = 5
	OpBluetoothWake    Op = 6 // build 112; refused in bed
	OpCheckIn          Op = 7 // build 116; refused in bed, no frame comes back
)

var (
	// ErrControl is returned for an operation that does not exist or a zero sequence number.
	ErrControl = errors.New("matextras: not a control packet the mat takes")
	// ErrSequence is returned when no newer sequence number can be made.
	ErrSequence = errors.New("matextras: no newer sequence number")
)

// Control is one OTL1 packet, server to mat.
type Control struct {
	Op Op
	// Rate is frames a second (1 to 10, 0 means 5) and TTL the lifetime of the stream in seconds
	// (1 to 30, 0 means 12).
	Rate, TTL uint8
	// Restart starts the 15 minutes of a stream again.
	Restart bool
	// Seq must be newer than the last one the mat took since it booted: see NextSequence.
	Seq uint32
	// Limits and Enabled are read by OpSetCalibration only.
	Limits  Limits
	Enabled bool
	// ReplyPort is where the mat sends its frame, 0 for the source port.
	ReplyPort uint16
}

// NextSequence returns the sequence number of a new packet at now (Unix seconds): eight for every
// second since 1700000000, or one more than last when that is not newer. The server stores it with
// the mat.
func NextSequence(now int64, last uint32) (uint32, error) {
	if now <= seqEpoch || now-seqEpoch > math.MaxUint32/8 || last == math.MaxUint32 {
		return 0, ErrSequence
	}
	return max(uint32(now-seqEpoch)*8, last+1), nil
}

// Encode returns the 36 bytes of the packet, signed with the mat's live key.
func (c Control) Encode(liveKey matlive.Key) ([]byte, error) {
	if liveKey.IsZero() {
		return nil, ErrNoKey
	}
	if c.Op < OpStart || c.Op > OpCheckIn || c.Seq == 0 {
		return nil, ErrControl
	}
	p := make([]byte, controlSigned, ControlSize)
	copy(p, controlMagic)
	p[4] = byte(c.Op)
	p[5] = bounded(c.Rate, defaultRate, maxRate)
	p[6] = bounded(c.TTL, defaultTTL, maxTTL)
	if c.Restart {
		p[7] = 1
	}
	binary.LittleEndian.PutUint32(p[8:], c.Seq)
	binary.LittleEndian.PutUint16(p[12:], c.Limits.Entry)
	binary.LittleEndian.PutUint16(p[14:], c.Limits.Score)
	p[16] = c.Limits.ExitTicks
	if c.Enabled {
		p[17] = 1
	}
	binary.LittleEndian.PutUint16(p[18:], c.ReplyPort)
	p[20], p[21] = c.Limits.PartnerRatio, c.Limits.PartnerWeight
	return binary.LittleEndian.AppendUint64(p, matlive.Tag(liveKey, p)), nil
}

func bounded(v, def, top uint8) uint8 {
	if v == 0 {
		return def
	}
	return min(v, top)
}
