package livehub

import (
	"encoding/binary"
	"testing"
	"time"

	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

func TestCalibrationIsRepeatedUntilTheMatEchoesIt(t *testing.T) {
	r := newRig(t, Options{})
	cal := matlive.Control{Op: matlive.OpSetCalibration, DPEnterMin: 310, PForestEnter: 450, ExitTicks: 15, CalEnabled: true}
	if r.h.SetCalibration("a", cal) {
		t.Fatal("an unarmed mat took a calibration")
	}
	r.arm("a", keyA, time.Hour)
	if r.h.SetCalibration("a", matlive.Control{Op: matlive.OpStop}) {
		t.Fatal("another operation was taken")
	}
	if !r.h.SetCalibration("a", cal) || len(r.take()) != 0 {
		t.Fatal("nothing can be sent before the address is known")
	}
	count := func() (n int) {
		for _, s := range r.take() {
			if s.c.Op == matlive.OpSetCalibration && s.c.DPEnterMin == 310 && s.c.CalEnabled {
				n++
			}
		}
		return n
	}
	r.h.Datagram(addrA, frame(keyA, 1, 1000))
	if count() != 1 {
		t.Fatal("not sent with the first START")
	}
	r.now = r.now.Add(DefaultInterval)
	r.h.Tick()
	if count() != 1 {
		t.Fatal("not repeated")
	}
	echo := frame(keyA, 2, 6000)
	echo[5] = 0x08 // calibration on, saved
	echo[7] = 15
	binary.LittleEndian.PutUint16(echo[48:], 310)
	binary.LittleEndian.PutUint16(echo[50:], 450)
	binary.LittleEndian.PutUint64(echo[56:], sipTag(keyA, echo[:56]))
	r.h.Datagram(addrA, echo)
	r.take()
	r.now = r.now.Add(DefaultInterval)
	r.h.Tick()
	if count() != 0 {
		t.Fatal("repeated after the echo")
	}
	if !r.h.SetCalibration("a", cal) || count() != 1 {
		t.Fatal("a known address is written at once")
	}
	r.arm("a", keyA, time.Hour)
	r.take()
	r.now = r.now.Add(DefaultInterval)
	r.h.Tick()
	if count() != 0 {
		t.Fatal("arming again did not drop the calibration")
	}
}
