package matlive

import (
	"encoding/binary"
	"errors"
	"testing"
)

// frameInput holds the fields of one telemetry frame as typed values.
type frameInput struct {
	version      uint8
	flags        uint8
	calibRev     uint8
	exitTicks    uint8
	txSeq        uint32
	uptime       uint32
	press        int32
	pdc          int32
	baseP        int32
	deltaP       int32
	bcgAmp       int32
	hr2          int32
	dpNorm       int32
	pForest      int16
	micRMS       uint16
	dpEnterMin   uint16
	pForestEnter uint16
	echoSeq      uint32
}

// buildFrame assembles a 64-byte OTT1 frame from the wire offsets in
// docs/developer/38-wsm02-extras-protocol.md, field by field with encoding/binary. Its tag comes
// from referenceSipHash, the independent SipHash-2-4 in siphash_test.go, not from the package's
// siphash24. The test vectors therefore do not use any production code to make the expected bytes.
func buildFrame(in frameInput, key Key) []byte {
	buf := make([]byte, FrameSize)
	copy(buf[0:4], TelemetryMagic)
	buf[4] = in.version
	buf[5] = in.flags
	buf[6] = in.calibRev
	buf[7] = in.exitTicks
	binary.LittleEndian.PutUint32(buf[8:12], in.txSeq)
	binary.LittleEndian.PutUint32(buf[12:16], in.uptime)
	binary.LittleEndian.PutUint32(buf[16:20], uint32(in.press))
	binary.LittleEndian.PutUint32(buf[20:24], uint32(in.pdc))
	binary.LittleEndian.PutUint32(buf[24:28], uint32(in.baseP))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(in.deltaP))
	binary.LittleEndian.PutUint32(buf[32:36], uint32(in.bcgAmp))
	binary.LittleEndian.PutUint32(buf[36:40], uint32(in.hr2))
	binary.LittleEndian.PutUint32(buf[40:44], uint32(in.dpNorm))
	binary.LittleEndian.PutUint16(buf[44:46], uint16(in.pForest))
	binary.LittleEndian.PutUint16(buf[46:48], in.micRMS)
	binary.LittleEndian.PutUint16(buf[48:50], in.dpEnterMin)
	binary.LittleEndian.PutUint16(buf[50:52], in.pForestEnter)
	binary.LittleEndian.PutUint32(buf[52:56], in.echoSeq)
	binary.LittleEndian.PutUint64(buf[56:64], referenceSipHash([16]byte(key), buf[:56]))
	return buf
}

var testKey = Key{0x10, 0x32, 0x54, 0x76, 0x98, 0xba, 0xdc, 0xfe, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef}

func TestDecodeTelemetryDecodesAVersion1Frame(t *testing.T) {
	in := frameInput{
		version:      Version1,
		flags:        0xff,
		calibRev:     0x12,
		exitTicks:    0x1b,
		txSeq:        0x01020304,
		uptime:       0x11223344,
		press:        4125,
		pdc:          4090,
		baseP:        3400,
		deltaP:       690,
		bcgAmp:       -235,
		hr2:          124,
		dpNorm:       -210,
		pForest:      -123,
		micRMS:       65535,
		dpEnterMin:   3000,
		pForestEnter: 580,
		echoSeq:      0xcafebabe,
	}
	got, err := DecodeTelemetry(buildFrame(in, testKey), testKey)
	if err != nil {
		t.Fatal(err)
	}
	want := Frame{
		Version:        Version1,
		Flags:          FrameFlags{InBed: true, StockInBed: true, BaselineReady: true, CalEnabled: true, NVDirty: true, CalAnchorActive: true, LiveActive: true, BLEWindowQueued: true},
		CalibRev:       0x12,
		ExitEmptyTicks: 0x1b,
		TxSeq:          0x01020304,
		UptimeMS:       0x11223344,
		Press:          4125,
		PDC:            4090,
		BaseP:          3400,
		DeltaP:         690,
		BCGAmp:         -235,
		HR2:            124,
		DPNorm:         -210,
		PForest:        -123,
		MicRMS:         65535,
		DPEnterMin:     3000,
		PForestEnter:   580,
		EchoSeq:        0xcafebabe,
		EmptyLevel:     3400,
		WeightDelta:    690,
	}
	if got != want {
		t.Errorf("DecodeTelemetry:\n got %+v\nwant %+v", got, want)
	}
}

func TestDecodeTelemetrySplitsTheVersion2Fields(t *testing.T) {
	// Version 2 packs the limits into the high half of base_p: ratio << 16 | weight << 24, with
	// the empty level in the low 16 bits. Weight 200 sets the top bit of the signed int32.
	rawBaseBits := uint32(3400) | uint32(16)<<16 | uint32(200)<<24
	rawBase := int32(rawBaseBits)
	in := frameInput{
		version:      Version2,
		flags:        0x45,
		txSeq:        7,
		uptime:       9000,
		press:        4600,
		pdc:          4600,
		baseP:        rawBase,
		deltaP:       777,
		micRMS:       3000,
		dpEnterMin:   2000,
		pForestEnter: 580,
	}
	got, err := DecodeTelemetry(buildFrame(in, testKey), testKey)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != Version2 {
		t.Errorf("version = %d", got.Version)
	}
	if got.BaseP != rawBase || got.EmptyLevel != 3400 || got.PartnerRatio != 16 || got.PartnerWeight != 200 {
		t.Errorf("base fields: BaseP %d EmptyLevel %d ratio %d weight %d", got.BaseP, got.EmptyLevel, got.PartnerRatio, got.PartnerWeight)
	}
	if got.WeightDelta != 1200 {
		t.Errorf("WeightDelta = %d, want p_dc-empty_level = 1200", got.WeightDelta)
	}
	if got.DeltaP != 777 || got.MicRMS != 3000 {
		t.Errorf("version 2 raw delta/mic = %d/%d, want movement 777 and peak 3000", got.DeltaP, got.MicRMS)
	}
	if !got.Flags.InBed || !got.Flags.BaselineReady || !got.Flags.LiveActive || got.Flags.BLEWindowQueued {
		t.Errorf("flags = %+v", got.Flags)
	}

	// An empty level of 0 (not captured) gives a weight delta of 0, like the reference hub.
	noBase := in
	noBase.baseP = int32(uint32(9) << 24) // weight 9, ratio 0, empty level 0
	noBase.pdc = 4000
	got, err = DecodeTelemetry(buildFrame(noBase, testKey), testKey)
	if err != nil {
		t.Fatal(err)
	}
	if got.EmptyLevel != 0 || got.PartnerRatio != 0 || got.PartnerWeight != 9 || got.WeightDelta != 0 {
		t.Errorf("zero empty level: %+v", got)
	}
}

func TestDecodeTelemetryAcceptsTrailingBytesUpToTheBound(t *testing.T) {
	packet := buildFrame(frameInput{version: Version1, txSeq: 1}, testKey)
	for _, extra := range []int{1, MaxFrameSize - FrameSize} {
		long := make([]byte, FrameSize+extra)
		copy(long, packet)
		if _, err := DecodeTelemetry(long, testKey); err != nil {
			t.Errorf("with %d extra bytes: %v", extra, err)
		}
	}
	over := make([]byte, MaxFrameSize+1)
	copy(over, packet)
	if _, err := DecodeTelemetry(over, testKey); !errors.Is(err, ErrFrameTooLong) {
		t.Errorf("over the bound: %v", err)
	}
}

func TestDecodeTelemetryRejectsShortWrongMagicAndBadTags(t *testing.T) {
	packet := buildFrame(frameInput{version: Version1, txSeq: 1}, testKey)
	for _, n := range []int{0, 1, 4, FrameSize - 1} {
		if _, err := DecodeTelemetry(packet[:n], testKey); !errors.Is(err, ErrFrameTooShort) {
			t.Errorf("length %d: %v, want ErrFrameTooShort", n, err)
		}
	}

	badMagic := append([]byte(nil), packet...)
	badMagic[0] = 'X'
	if _, err := DecodeTelemetry(badMagic, testKey); !errors.Is(err, ErrBadMagic) {
		t.Errorf("bad magic: %v", err)
	}

	for i := 0; i < TagSize; i++ {
		forged := append([]byte(nil), packet...)
		forged[FrameSize-TagSize+i] ^= 0x80
		if _, err := DecodeTelemetry(forged, testKey); !errors.Is(err, ErrBadTag) {
			t.Errorf("tag byte %d changed: %v", i, err)
		}
	}
	otherKey := testKey
	otherKey[0] ^= 1
	if _, err := DecodeTelemetry(packet, otherKey); !errors.Is(err, ErrBadTag) {
		t.Errorf("wrong key: %v", err)
	}
	tampered := append([]byte(nil), packet...)
	tampered[16] ^= 1
	if _, err := DecodeTelemetry(tampered, testKey); !errors.Is(err, ErrBadTag) {
		t.Errorf("tampered field: %v", err)
	}
	// Authentication is checked before the version: a changed version byte without a new tag
	// is an authentication failure, not an unsupported-version one.
	versionChanged := append([]byte(nil), packet...)
	versionChanged[4] = 3
	if _, err := DecodeTelemetry(versionChanged, testKey); !errors.Is(err, ErrBadTag) {
		t.Errorf("unauthenticated version: %v", err)
	}
}

func TestDecodeTelemetryRejectsAnAuthenticatedUnknownVersion(t *testing.T) {
	for _, version := range []uint8{0, 3, 255} {
		packet := buildFrame(frameInput{version: version}, testKey)
		if _, err := DecodeTelemetry(packet, testKey); !errors.Is(err, ErrUnsupportedVersion) {
			t.Errorf("version %d: %v", version, err)
		}
	}
}

func TestFrameFlagsMapEachBit(t *testing.T) {
	if all := decodeFlags(0); all != (FrameFlags{}) {
		t.Errorf("zero flags: %+v", all)
	}
	if all := decodeFlags(0xff); all != (FrameFlags{
		InBed: true, StockInBed: true, BaselineReady: true, CalEnabled: true,
		NVDirty: true, CalAnchorActive: true, LiveActive: true, BLEWindowQueued: true,
	}) {
		t.Errorf("all flags: %+v", all)
	}
	for _, c := range []struct {
		bit  uint8
		want FrameFlags
	}{
		{0x01, FrameFlags{InBed: true}},
		{0x02, FrameFlags{StockInBed: true}},
		{0x04, FrameFlags{BaselineReady: true}},
		{0x08, FrameFlags{CalEnabled: true}},
		{0x10, FrameFlags{NVDirty: true}},
		{0x20, FrameFlags{CalAnchorActive: true}},
		{0x40, FrameFlags{LiveActive: true}},
		{0x80, FrameFlags{BLEWindowQueued: true}},
	} {
		if got := decodeFlags(c.bit); got != c.want {
			t.Errorf("bit %#02x: %+v, want %+v", c.bit, got, c.want)
		}
	}
}
