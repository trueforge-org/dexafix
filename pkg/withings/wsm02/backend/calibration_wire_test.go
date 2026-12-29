package matbackend

import (
	"context"
	"errors"
	"testing"

	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	"github.com/trueforge-org/dexafix/pkg/withings/wsm02/extrasbackend"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

func TestExtrasCalibrationAndCommandsNeedTheExtrasStore(t *testing.T) {
	ctx := context.Background()
	var bare Service
	if err := bare.QueueExtrasCommand(ctx, 1, matlive.CommandLive); !errors.Is(err, extrasbackend.ErrExtrasMissing) {
		t.Fatalf("queue: %v", err)
	}
	if _, _, err := bare.ExtrasCalibration(ctx, 1); !errors.Is(err, extrasbackend.ErrExtrasMissing) {
		t.Fatalf("read: %v", err)
	}
	if _, err := bare.SaveExtrasCalibration(ctx, 1, 129, extrasbackend.Calibration{}); !errors.Is(err, extrasbackend.ErrExtrasMissing) {
		t.Fatalf("save: %v", err)
	}
	s, y, _, mat, _ := extrasTestBackend(t)
	s.ConfigureExtras(y, nil)
	if err := s.QueueExtrasCommand(ctx, mat.DeviceID, matlive.CommandLive); err != nil {
		t.Fatal(err)
	}
	if cmds, err := y.Commands(ctx, mat.DeviceID); err != nil || len(cmds) != 1 || cmds[0].Kind != matlive.CommandLive {
		t.Fatalf("commands: %+v %v", cmds, err)
	}
	cal, err := s.SaveExtrasCalibration(ctx, mat.DeviceID, 129, extrasbackend.Calibration{Enabled: true, Limits: matextras.Limits{Entry: 500, Score: 600, ExitTicks: 12}})
	if err != nil || cal.Limits.Entry != 500 {
		t.Fatalf("save: %+v %v", cal, err)
	}
	got, ok, err := s.ExtrasCalibration(ctx, mat.DeviceID)
	if err != nil || !ok || got != cal {
		t.Fatalf("read: %+v %v %v", got, ok, err)
	}
	if _, err := s.SaveExtrasCalibration(ctx, mat.DeviceID, 103, cal); !errors.Is(err, extrasbackend.ErrUnsupportedBuild) {
		t.Fatalf("old build: %v", err)
	}
	if err := y.SetCalibration(ctx, mat.DeviceID, matstore.Calibration{Enabled: true}); err != nil {
		t.Fatal(err)
	}
}

func TestWithControlsOnlyAddsToSuccessfulTlsReplies(t *testing.T) {
	called := 0
	s := &Service{Calibration: func(context.Context, int64, int) ([]matapi.Control, int) {
		called++
		return []matapi.Control{{Mat: "001122AABBCC", Op: matapi.ControlOpSetCalibration, Entry: 310}}, 600
	}}
	mat := matstore.Device{DeviceID: 7, Firmware: 129}
	for name, in := range map[string]struct {
		tls  bool
		resp matapi.Response
		want bool
	}{
		"tls ok":  {true, matapi.Response{Status: 200}, true},
		"plain":   {false, matapi.Response{Status: 200}, false},
		"refused": {true, matapi.Response{Status: 400}, false},
	} {
		got := s.withControls(context.Background(), mat, in.tls, in.resp)
		if (len(got.Controls) == 1 && got.LiveSeconds == 600) != in.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if called != 1 {
		t.Fatalf("the hook ran %d times", called)
	}
}
