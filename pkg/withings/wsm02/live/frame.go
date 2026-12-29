package matlive

import (
	"crypto/subtle"
	"encoding/binary"
	"errors"
)

const (
	// TelemetryMagic is the first four bytes of a telemetry frame (OTT1, little-endian word
	// 0x3154544F in v104_live.h).
	TelemetryMagic = "OTT1"
	// FrameSize is the exact size of a telemetry frame: 56 bytes of fields and an 8-byte tag.
	FrameSize = 64
	// MaxFrameSize bounds the datagram accepted by DecodeTelemetry. The mat sends FrameSize
	// bytes; the reference hub ignores any bytes after the first 64. Packets beyond this bound
	// are refused rather than read.
	MaxFrameSize = 1500
	// TagSize is the SipHash-2-4 tag at the end of the frame.
	TagSize = 8

	// Version1 is emitted by builds 104 to 124.
	Version1 uint8 = 1
	// Version2 is emitted from build 125: movement and heartbeat peak replace the weight delta
	// and microphone level, and the empty level shares its field with the partner limits.
	Version2 uint8 = 2
)

var (
	// ErrFrameTooShort is returned for a packet shorter than 64 bytes.
	ErrFrameTooShort = errors.New("matlive: live frame shorter than 64 bytes")
	// ErrFrameTooLong is returned for a packet longer than MaxFrameSize.
	ErrFrameTooLong = errors.New("matlive: live frame longer than 1500 bytes")
	// ErrBadMagic is returned when the first four bytes are not OTT1.
	ErrBadMagic = errors.New("matlive: live frame magic is not OTT1")
	// ErrBadTag is returned when the SipHash-2-4 tag does not verify under the live key.
	ErrBadTag = errors.New("matlive: live frame tag does not verify")
	// ErrUnsupportedVersion is returned for an authenticated frame whose version is not 1 or 2.
	ErrUnsupportedVersion = errors.New("matlive: unsupported live frame version")
)

// FrameFlags are the eight flag bits of byte 5 (v104_live.h v104_send_one_telemetry and
// _read_snap; bit 7 from admin_v112.h).
type FrameFlags struct {
	// InBed is the patched fast presence (bit 0).
	InBed bool
	// StockInBed is the stock presence (bit 1).
	StockInBed bool
	// BaselineReady is the stock baseline-ready flag (bit 2).
	BaselineReady bool
	// CalEnabled is the mat's calibration switch (bit 3).
	CalEnabled bool
	// NVDirty means the calibration NVRAM record has not been written yet (bit 4).
	NVDirty bool
	// CalAnchorActive is the captured empty-bed baseline (bit 5).
	CalAnchorActive bool
	// LiveActive is the live timer (bit 6).
	LiveActive bool
	// BLEWindowQueued answers op 6 on build 112+: a Bluetooth window is queued (bit 7).
	BLEWindowQueued bool
}

// Frame is one authenticated OTT1 telemetry frame from the mat, 64 bytes on the wire. The field
// names follow the firmware's C identifiers; all pressures are in hundredths of a mmHg.
type Frame struct {
	Version        uint8
	Flags          FrameFlags
	CalibRev       uint8
	ExitEmptyTicks uint8
	TxSeq          uint32
	UptimeMS       uint32
	Press          int32
	PDC            int32
	// BaseP holds the empty-bed level. In version 2 its low 16 bits are the level and its high
	// 16 bits are the partner limits (ratio in the next byte, weight in the top byte). It is a
	// packed field; use EmptyLevel, PartnerRatio and PartnerWeight.
	BaseP int32
	// DeltaP is the pressure difference p_dc-base_p in version 1 and the movement signal
	// (pft_mvt_dsp) in version 2.
	DeltaP  int32
	BCGAmp  int32
	HR2     int32
	DPNorm  int32
	PForest int16
	// MicRMS is the microphone block level in version 1 and the heartbeat peak (16 bits, capped
	// at 65535) in version 2.
	MicRMS       uint16
	DPEnterMin   uint16
	PForestEnter uint16
	EchoSeq      uint32

	// EmptyLevel is BaseP in version 1 and BaseP & 0xFFFF in version 2.
	EmptyLevel int32
	// PartnerRatio and PartnerWeight are the partner-rule limits echoed by build 125+ in the
	// high half of BaseP, 0 in version 1. Weight is in units of 0.25 mmHg.
	PartnerRatio  uint8
	PartnerWeight uint8
	// WeightDelta is DeltaP in version 1 and, in version 2, PDC-EmptyLevel when EmptyLevel is
	// positive, else 0 (the reference hub's adjustment).
	WeightDelta int32
}

// DecodeTelemetry verifies and decodes one OTT1 telemetry frame under key. It checks the length
// bounds, the magic, the SipHash-2-4 tag over the first 56 bytes in constant time, and the
// version. Bytes after the first 64 are ignored, as the reference hub does. It never panics.
func DecodeTelemetry(packet []byte, key Key) (Frame, error) {
	if len(packet) < FrameSize {
		return Frame{}, ErrFrameTooShort
	}
	if len(packet) > MaxFrameSize {
		return Frame{}, ErrFrameTooLong
	}
	if string(packet[:4]) != TelemetryMagic {
		return Frame{}, ErrBadMagic
	}
	tag := siphash24(key, packet[:FrameSize-TagSize])
	var want [TagSize]byte
	binary.LittleEndian.PutUint64(want[:], tag)
	if subtle.ConstantTimeCompare(want[:], packet[FrameSize-TagSize:FrameSize]) != 1 {
		return Frame{}, ErrBadTag
	}
	version := packet[4]
	if version != Version1 && version != Version2 {
		return Frame{}, ErrUnsupportedVersion
	}
	f := Frame{
		Version:        version,
		Flags:          decodeFlags(packet[5]),
		CalibRev:       packet[6],
		ExitEmptyTicks: packet[7],
		TxSeq:          binary.LittleEndian.Uint32(packet[8:12]),
		UptimeMS:       binary.LittleEndian.Uint32(packet[12:16]),
		Press:          int32(binary.LittleEndian.Uint32(packet[16:20])),
		PDC:            int32(binary.LittleEndian.Uint32(packet[20:24])),
		BaseP:          int32(binary.LittleEndian.Uint32(packet[24:28])),
		DeltaP:         int32(binary.LittleEndian.Uint32(packet[28:32])),
		BCGAmp:         int32(binary.LittleEndian.Uint32(packet[32:36])),
		HR2:            int32(binary.LittleEndian.Uint32(packet[36:40])),
		DPNorm:         int32(binary.LittleEndian.Uint32(packet[40:44])),
		PForest:        int16(binary.LittleEndian.Uint16(packet[44:46])),
		MicRMS:         binary.LittleEndian.Uint16(packet[46:48]),
		DPEnterMin:     binary.LittleEndian.Uint16(packet[48:50]),
		PForestEnter:   binary.LittleEndian.Uint16(packet[50:52]),
		EchoSeq:        binary.LittleEndian.Uint32(packet[52:56]),
	}
	f.EmptyLevel = f.BaseP
	f.WeightDelta = f.DeltaP
	if version == Version2 {
		rawBase := uint32(f.BaseP)
		f.EmptyLevel = int32(rawBase & 0xFFFF)
		f.PartnerRatio = uint8((rawBase >> 16) & 0xFF)
		f.PartnerWeight = uint8((rawBase >> 24) & 0xFF)
		if f.EmptyLevel > 0 {
			f.WeightDelta = f.PDC - f.EmptyLevel
		} else {
			f.WeightDelta = 0
		}
	}
	return f, nil
}

func decodeFlags(b uint8) FrameFlags {
	return FrameFlags{
		InBed:           b&0x01 != 0,
		StockInBed:      b&0x02 != 0,
		BaselineReady:   b&0x04 != 0,
		CalEnabled:      b&0x08 != 0,
		NVDirty:         b&0x10 != 0,
		CalAnchorActive: b&0x20 != 0,
		LiveActive:      b&0x40 != 0,
		BLEWindowQueued: b&0x80 != 0,
	}
}
