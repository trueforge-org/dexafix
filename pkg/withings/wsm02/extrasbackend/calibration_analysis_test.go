package extrasbackend

import (
	"errors"
	"testing"

	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

func fill(t *testing.T, c *CalibrationCollector, phase CalibrationPhase, weight int32, score int16) {
	t.Helper()
	for i := range CalibrationMinFrames {
		f := matlive.Frame{Version: matlive.Version1, WeightDelta: weight, PForest: score}
		if err := c.Add(phase, f, 1000+int64(i)*250); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCalibrationLimitsLieBetweenTheTwoPhases(t *testing.T) {
	var c CalibrationCollector
	if _, err := c.Limits(129); !errors.Is(err, ErrCalibrationIncomplete) {
		t.Fatalf("empty collector: %v", err)
	}
	fill(t, &c, CalibrationPhaseEmpty, 20, 200)
	// A complete window ignores later frames, such as those of somebody getting in.
	if err := c.Add(CalibrationPhaseEmpty, matlive.Frame{Version: 1, WeightDelta: 900, PForest: 900}, 99000); err != nil || c.Empty.MaxWeight != 20 {
		t.Fatalf("a complete window changed: %+v %v", c.Empty, err)
	}
	fill(t, &c, CalibrationPhaseOccupied, 600, 700)
	got, err := c.Limits(129)
	if err != nil || !got.Enabled || got.Limits.Entry != 310 || got.Limits.Score != 450 ||
		got.Limits.ExitTicks != CalibrationDefaultExitTicks || got.Limits.PartnerRatio != 0 || got.Limits.PartnerWeight != 0 {
		t.Fatalf("limits: %+v %v", got, err)
	}
	if _, err := c.Limits(103); !errors.Is(err, ErrUnsupportedBuild) {
		t.Fatalf("old build: %v", err)
	}
}

func TestCalibrationRefusesWhatDoesNotSeparate(t *testing.T) {
	for name, occupied := range map[string]struct {
		weight int32
		score  int16
	}{
		"same weight": {20, 700},
		"same score":  {600, 200},
		// Both ranges are below the protocol's lowest limit, so clamping would not separate them.
		"clamped out": {100, 700},
	} {
		t.Run(name, func(t *testing.T) {
			var c CalibrationCollector
			fill(t, &c, CalibrationPhaseEmpty, 20, 200)
			fill(t, &c, CalibrationPhaseOccupied, occupied.weight, occupied.score)
			if _, err := c.Limits(129); !errors.Is(err, ErrCalibrationUncertain) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestCalibrationRefusesBadFrames(t *testing.T) {
	var c CalibrationCollector
	for name, f := range map[string]matlive.Frame{
		"version": {Version: 3},
		"score":   {Version: 1, PForest: 1025},
		"weight":  {Version: 1, WeightDelta: 100001},
	} {
		if err := c.Add(CalibrationPhaseEmpty, f, 1000); !errors.Is(err, ErrCalibrationFrame) {
			t.Errorf("%s: %v", name, err)
		}
	}
	good := matlive.Frame{Version: 1}
	if err := c.Add("other", good, 1000); !errors.Is(err, ErrCalibrationPhase) || c.Ready("other") {
		t.Errorf("phase: %v", err)
	}
	if err := c.Add(CalibrationPhaseEmpty, good, 0); !errors.Is(err, ErrCalibrationFrame) {
		t.Errorf("time: %v", err)
	}
	if err := c.Add(CalibrationPhaseEmpty, good, 2000); err != nil {
		t.Fatal(err)
	}
	if err := c.Add(CalibrationPhaseEmpty, good, 1000); !errors.Is(err, ErrCalibrationFrame) {
		t.Errorf("out of order: %v", err)
	}
}

func TestSaveCalibrationStoresTheClampedLimits(t *testing.T) {
	repo := newFakeRepo()
	s := New(Options{Repo: repo})
	saved, err := s.SaveCalibration(t.Context(), 1, 105, Calibration{Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok, err := s.Calibration(t.Context(), 1); err != nil || !ok || got != saved {
		t.Fatalf("stored: %+v %v %v", got, ok, err)
	}
	if _, err := s.SaveCalibration(t.Context(), 1, 103, saved); !errors.Is(err, ErrUnsupportedBuild) {
		t.Fatalf("old build: %v", err)
	}
	repo.fail("setCalibration", errBoom)
	if _, err := s.SaveCalibration(t.Context(), 1, 105, saved); !errors.Is(err, errBoom) {
		t.Fatalf("store failure: %v", err)
	}
}
