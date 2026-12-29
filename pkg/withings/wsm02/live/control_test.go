package matlive

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
	"time"
)

var controlKey = Key{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}

func fullControl() Control {
	return Control{Op: OpSetCalibration, FPS: 10, Lifetime: 30, Restart: true, Seq: 0x01020304,
		DPEnterMin: 0x1112, PForestEnter: 0x2122, ExitTicks: 8, CalEnabled: true, ReplyPort: 0x3132,
		PartnerRatio: 0x41, PartnerWeight: 0x42}
}

func TestAControlPacketHasTheDocumentedLayout(t *testing.T) {
	p, err := EncodeControl(fullControl(), controlKey)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{'O', 'T', 'L', '1', 4, 10, 30, 1, 4, 3, 2, 1, 0x12, 0x11, 0x22, 0x21, 8, 1, 0x32, 0x31, 0x41, 0x42,
		0, 0, 0, 0, 0, 0}
	if len(p) != ControlSize || !bytes.Equal(p[:28], want) {
		t.Fatalf("fields %x, want %x", p, want)
	}
	if got := binary.LittleEndian.Uint64(p[28:]); got != siphash24(controlKey, want) {
		t.Fatalf("tag %x", got)
	}
	c, err := DecodeControl(p, controlKey)
	if err != nil || c != fullControl() {
		t.Fatalf("decoded %+v, %v", c, err)
	}
}

func TestAPlainStartLeavesTheFlagsZero(t *testing.T) {
	p, err := EncodeControl(Control{Op: OpStart, FPS: 1, Lifetime: 1, Seq: 1}, controlKey)
	if err != nil {
		t.Fatal(err)
	}
	if p[7] != 0 || p[17] != 0 {
		t.Fatalf("flags set: %x", p)
	}
}

func TestControlValuesOutOfRangeAreRefused(t *testing.T) {
	for name, change := range map[string]func(*Control){
		"no operation":      func(c *Control) { c.Op = 0 },
		"unknown operation": func(c *Control) { c.Op = 8 },
		"no frames":         func(c *Control) { c.FPS = 0 },
		"too many frames":   func(c *Control) { c.FPS = 11 },
		"no lifetime":       func(c *Control) { c.Lifetime = 0 },
		"long lifetime":     func(c *Control) { c.Lifetime = 31 },
		"sequence zero":     func(c *Control) { c.Seq = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			c := fullControl()
			change(&c)
			if _, err := EncodeControl(c, controlKey); !errors.Is(err, ErrBadControl) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestOtherBytesAreNotAControlPacket(t *testing.T) {
	p, err := EncodeControl(fullControl(), controlKey)
	if err != nil {
		t.Fatal(err)
	}
	magic := bytes.Clone(p)
	magic[0] = 'X'
	for _, bad := range [][]byte{nil, p[:35], append(bytes.Clone(p), 0), magic} {
		if _, err := DecodeControl(bad, controlKey); !errors.Is(err, ErrBadControlPacket) {
			t.Fatalf("%x: got %v", bad, err)
		}
	}
	if _, err := DecodeControl(p, Key{9}); !errors.Is(err, ErrBadTag) {
		t.Fatalf("another key: %v", err)
	}
}

func TestTheControlSequenceFollowsTheClockAndNeverGoesBack(t *testing.T) {
	now := time.Unix(controlSeqEpoch+100, 0)
	if got := NextControlSeq(0, now); got != 800 {
		t.Fatalf("by time: %d", got)
	}
	if got := NextControlSeq(800, now); got != 801 {
		t.Fatalf("same second: %d", got)
	}
	if got := NextControlSeq(0, time.Unix(0, 0)); got != 1 {
		t.Fatalf("before the epoch: %d", got)
	}
	if got := NextControlSeq(^uint32(0), time.Unix(0, 0)); got != 1 {
		t.Fatalf("wrapped: %d", got)
	}
}
