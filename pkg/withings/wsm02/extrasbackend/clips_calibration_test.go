package extrasbackend

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
	"testing"
	"time"

	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

func clipBody(rate, perBlock uint16, start uint32, samples ...byte) []byte {
	b := []byte{'Y', 'S', 'N', 'C', 1, 1, 8, 0}
	b = binary.LittleEndian.AppendUint16(b, rate)
	b = binary.LittleEndian.AppendUint16(b, perBlock)
	b = binary.LittleEndian.AppendUint32(b, start)
	block := binary.LittleEndian.AppendUint16(nil, 0)
	block = append(block, 0, 0)
	block = append(block, samples...)
	return append(b, block...)
}

func TestValidateClipDecodesAndConvertsWAV(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).Unix()
	nowTime := time.Unix(now, 0).In(time.FixedZone("x", 3600))
	body := clipBody(4076, 2, uint32(now-120), 0x21)
	u, err := ValidateClip(body, nowTime)
	if err != nil {
		t.Fatal(err)
	}
	if u.Clip.SampleRate != 4076 || u.Clip.Shift != 8 || len(u.Clip.Samples) != 2 ||
		!u.Start.Equal(time.Unix(now-120, 0).UTC()) || !u.ReceivedAt.Equal(time.Unix(now, 0)) ||
		!u.ExpiresAt.Equal(time.Unix(now, 0).Add(matextras.ClipRetention)) {
		t.Fatalf("upload: %+v", u)
	}
	if u.Duration() != 2*time.Second/4076 {
		t.Fatalf("duration: %s", u.Duration())
	}
	if wav := u.WAV(); len(wav) != 44+4 || !bytes.HasPrefix(wav, []byte("RIFF")) {
		t.Fatalf("wav: %d", len(wav))
	}
	if play := u.PlaybackWAV(); len(play) <= len(u.WAV()) || !bytes.HasPrefix(play, []byte("RIFF")) {
		t.Fatalf("playback: %d vs %d", len(play), len(u.WAV()))
	}
	fast, err := ValidateClip(clipBody(8000, 2, uint32(now-120), 0x01), time.Unix(now, 0))
	if err != nil || !bytes.Equal(fast.PlaybackWAV(), fast.WAV()) {
		t.Fatalf("fast rate: %v", err)
	}
	if got := fast.Clip.Samples; !slices.Equal(got, []int16{1, 1}) {
		t.Fatalf("samples: %v", got)
	}
}

func TestValidateClipRejectsBadBodyAndStart(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	if _, err := ValidateClip([]byte("short"), now); !errors.Is(err, matextras.ErrClipSize) {
		t.Fatalf("size: %v", err)
	}
	if _, err := ValidateClip(clipBody(4076, 2, 5, 0), now); !errors.Is(err, ErrClipStart) {
		t.Fatalf("start: %v", err)
	}
}

func TestCalibrationClampAndEcho(t *testing.T) {
	c := Calibration{Enabled: true, Limits: matextras.Limits{Entry: 1, Score: 1, ExitTicks: 1, PartnerRatio: 9, PartnerWeight: 9}}
	if _, err := c.Clamp(103); !errors.Is(err, ErrUnsupportedBuild) {
		t.Fatalf("old build: %v", err)
	}
	got, err := c.Clamp(105)
	if err != nil || !got.Enabled || got.Limits != (matextras.Limits{Entry: 120, Score: 450, ExitTicks: 8}) {
		t.Fatalf("105: %+v %v", got, err)
	}
	got, err = (Calibration{Limits: matextras.Limits{Entry: 9999, Score: 9999, ExitTicks: 99, PartnerRatio: 9, PartnerWeight: 9}}).Clamp(125)
	if err != nil || got.Limits != (matextras.Limits{Entry: 3000, Score: 800, ExitTicks: 30, PartnerRatio: 9, PartnerWeight: 9}) {
		t.Fatalf("125: %+v %v", got, err)
	}

	frame := matlive.Frame{DPEnterMin: 500, PForestEnter: 600, ExitEmptyTicks: 10, PartnerRatio: 3, PartnerWeight: 4}
	frame.Flags.CalEnabled = true
	want := Calibration{Enabled: true, Limits: matextras.Limits{Entry: 500, Score: 600, ExitTicks: 10, PartnerRatio: 3, PartnerWeight: 4}}
	if !want.Echoed(129, frame) || want.Echoed(103, frame) {
		t.Fatal("echo")
	}
	frame.Flags.NVDirty = true
	if want.Echoed(129, frame) {
		t.Fatal("dirty echo")
	}
	frame.Flags.NVDirty = false
	frame.DPEnterMin = 501
	if want.Echoed(129, frame) {
		t.Fatal("mismatched echo")
	}

	if !(Calibration{Limits: matextras.Limits{Entry: 900}}).ResetBeforeInstall(105) ||
		(Calibration{Limits: matextras.Limits{Entry: 900}}).ResetBeforeInstall(129) ||
		(Calibration{Limits: matextras.Limits{Entry: 800}}).ResetBeforeInstall(105) {
		t.Fatal("reset before install")
	}
}
