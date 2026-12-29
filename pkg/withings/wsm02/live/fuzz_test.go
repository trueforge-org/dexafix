package matlive

import "testing"

func FuzzDecodeTelemetry(f *testing.F) {
	valid := buildFrame(frameInput{
		version: Version1, flags: 0x45, calibRev: 1, exitTicks: 15,
		txSeq: 9, uptime: 1234, press: 4125, pdc: 4090, baseP: 3400, deltaP: 690,
		bcgAmp: 235, hr2: 124, dpNorm: 210, pForest: 890, micRMS: 380,
		dpEnterMin: 250, pForestEnter: 580, echoSeq: 77,
	}, testKey)
	rawV2 := uint32(3400) | uint32(16)<<16 | uint32(200)<<24
	validV2 := buildFrame(frameInput{
		version: Version2, flags: 0x40, txSeq: 10, uptime: 2000, press: 4600,
		pdc: 4600, baseP: int32(rawV2),
		deltaP: 777, micRMS: 3000,
	}, testKey)
	f.Add(valid)
	f.Add(validV2)
	f.Add(valid[:FrameSize-1])
	f.Add(append(append([]byte(nil), valid...), 0, 1, 2))
	f.Add([]byte{})
	f.Add(make([]byte, MaxFrameSize+1))
	f.Add([]byte("OTT1"))
	f.Fuzz(func(t *testing.T, data []byte) {
		frame, err := DecodeTelemetry(data, testKey)
		if err != nil {
			return
		}
		if len(data) < FrameSize || len(data) > MaxFrameSize {
			t.Fatalf("accepted length %d", len(data))
		}
		if frame.Version != Version1 && frame.Version != Version2 {
			t.Fatalf("accepted version %d", frame.Version)
		}
		if frame.Version == Version1 {
			if frame.EmptyLevel != frame.BaseP || frame.WeightDelta != frame.DeltaP ||
				frame.PartnerRatio != 0 || frame.PartnerWeight != 0 {
				t.Fatalf("version 1 fields: %+v", frame)
			}
		} else {
			if frame.EmptyLevel != int32(uint32(frame.BaseP)&0xffff) {
				t.Fatalf("version 2 empty level: %+v", frame)
			}
			if frame.EmptyLevel <= 0 && frame.WeightDelta != 0 {
				t.Fatalf("version 2 zero empty level: %+v", frame)
			}
		}
	})
}

func FuzzLiveKey(f *testing.F) {
	f.Add("aa:bb:cc:dd:ee:01", "secret")
	f.Add("", "")
	f.Add("  AA-BB-CC-DD-EE-01\n", "  secret\t")
	f.Fuzz(func(t *testing.T, mac, secret string) {
		a, errA := LiveKey(mac, secret)
		b, errB := LiveKey(mac, secret)
		if (errA == nil) != (errB == nil) || a != b {
			t.Fatalf("LiveKey is not deterministic: %v/%v %v/%v", a, b, errA, errB)
		}
		if errA != nil {
			return
		}
		if len(a.Hex()) != 2*KeySize {
			t.Fatalf("hex length %d", len(a.Hex()))
		}
	})
}
