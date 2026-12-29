package extrasbackend

import (
	"context"
	"errors"
	"math"
	"time"

	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

// Calibration is the calibration switch and limits a mat is sent with control operation 4. A
// zero limit means the mat's default.
type Calibration struct {
	Enabled bool
	Limits  matextras.Limits
}

// Clamp returns the calibration as the build takes it: the limits are clamped to the protocol
// ranges and the partner fields of build 125 and newer are cleared for older builds, whose entry
// limit is limited to 800. Build 104 first has calibration limits.
func (c Calibration) Clamp(build int) (Calibration, error) {
	if !matextras.AtLeast(build, matextras.BuildLive) {
		return Calibration{}, ErrUnsupportedBuild
	}
	c.Limits = c.Limits.Clamp(build)
	return c, nil
}

// Echoed reports whether a live frame of the mat shows the clamped limits, the switch and that
// they are saved to flash. Until it does the calibration packet is sent again.
func (c Calibration) Echoed(build int, frame matlive.Frame) bool {
	clamped, err := c.Clamp(build)
	if err != nil {
		return false
	}
	return clamped.Limits.Echoed(frame, clamped.Enabled)
}

// ResetBeforeInstall reports whether the limits have to be reset before installing a build below
// 125, which reads an entry limit above 800 as 800.
func (c Calibration) ResetBeforeInstall(build int) bool {
	return c.Limits.ResetBeforeInstall(build)
}

// CalibrationRepository stores the calibration switch and limits of a mat.
type CalibrationRepository interface {
	Calibration(ctx context.Context, deviceID int64) (Calibration, bool, error)
	SetCalibration(ctx context.Context, deviceID int64, calibration Calibration) error
}

// Calibration reads the stored calibration of a mat.
func (s *Service) Calibration(ctx context.Context, deviceID int64) (Calibration, bool, error) {
	return s.o.Repo.Calibration(ctx, deviceID)
}

// SaveCalibration validates the limits for the build with Calibration.Clamp and stores the clamped
// result. It does not talk to the mat: the caller queues and delivers the calibration command.
func (s *Service) SaveCalibration(ctx context.Context, deviceID int64, build int, c Calibration) (Calibration, error) {
	clamped, err := c.Clamp(build)
	if err != nil {
		return Calibration{}, err
	}
	if err := s.o.Repo.SetCalibration(ctx, deviceID, clamped); err != nil {
		return Calibration{}, err
	}
	return clamped, nil
}

// The bounds and required measurements of the two-phase calibration analysis. The analysis is a
// deliberately small model, not a claim about Withings' or OpenThings' presence algorithm: with the
// bed empty the mat must see a low pressure difference and a low presence score, with one person
// on it a clearly higher pair. The entry and presence-score thresholds are put between the two
// observed ranges, and exit ticks is kept at a documented middle value because static phases
// cannot observe how long it takes a person to leave. Partner fields stay off (0).
const (
	CalibrationMinFrames        = 50
	CalibrationMinSpan          = 10 * time.Second
	CalibrationDefaultExitTicks = uint8(15)
	calibrationWeightFloor      = int32(-100000)
	calibrationWeightCeiling    = int32(100000)
	calibrationScoreFloor       = int16(0)
	calibrationScoreCeiling     = int16(1024)
)

// CalibrationPhase is the guided phase a live frame was collected in.
type CalibrationPhase string

// The two calibration phases.
const (
	CalibrationPhaseEmpty    CalibrationPhase = "empty"
	CalibrationPhaseOccupied CalibrationPhase = "occupied"
)

// Calibration analysis errors.
var (
	ErrCalibrationFrame      = errors.New("extrasbackend: a calibration frame is not plausible")
	ErrCalibrationPhase      = errors.New("extrasbackend: unknown calibration phase")
	ErrCalibrationIncomplete = errors.New("extrasbackend: calibration measurements are incomplete")
	ErrCalibrationUncertain  = errors.New("extrasbackend: calibration measurements do not separate the empty and occupied bed")
)

// CalibrationWindow summarises the accepted live frames of one phase. It stores ranges only, no
// frame history and no personal data.
type CalibrationWindow struct {
	Frames    int
	FirstAt   int64 // Unix milliseconds
	LastAt    int64 // Unix milliseconds
	MinWeight int32
	MaxWeight int32
	MinScore  int16
	MaxScore  int16
}

// Add accepts one live frame of the phase. Malformed or out-of-order frames are refused without
// changing the summary. A window that is Ready is complete and ignores later frames, so that
// getting into bed after the empty-bed phase cannot change it.
func (w *CalibrationWindow) Add(frame matlive.Frame, at int64) error {
	if frame.Version != matlive.Version1 && frame.Version != matlive.Version2 {
		return ErrCalibrationFrame
	}
	if frame.PForest < calibrationScoreFloor || frame.PForest > calibrationScoreCeiling {
		return ErrCalibrationFrame
	}
	if frame.WeightDelta < calibrationWeightFloor || frame.WeightDelta > calibrationWeightCeiling || at <= 0 {
		return ErrCalibrationFrame
	}
	if w.Frames > 0 && at < w.LastAt {
		return ErrCalibrationFrame
	}
	if w.Ready() {
		return nil
	}
	if w.Frames == 0 {
		w.FirstAt, w.LastAt = at, at
		w.MinWeight, w.MaxWeight = frame.WeightDelta, frame.WeightDelta
		w.MinScore, w.MaxScore = frame.PForest, frame.PForest
	} else {
		if at > w.LastAt {
			w.LastAt = at
		}
		if frame.WeightDelta < w.MinWeight {
			w.MinWeight = frame.WeightDelta
		}
		if frame.WeightDelta > w.MaxWeight {
			w.MaxWeight = frame.WeightDelta
		}
		if frame.PForest < w.MinScore {
			w.MinScore = frame.PForest
		}
		if frame.PForest > w.MaxScore {
			w.MaxScore = frame.PForest
		}
	}
	w.Frames++
	return nil
}

// Ready reports whether the phase has enough frames over enough time.
func (w CalibrationWindow) Ready() bool {
	return w.Frames >= CalibrationMinFrames && w.LastAt-w.FirstAt >= CalibrationMinSpan.Milliseconds()
}

// CalibrationCollector gathers the two guided phases of one calibration session.
type CalibrationCollector struct {
	Empty    CalibrationWindow
	Occupied CalibrationWindow
}

func (c *CalibrationCollector) window(phase CalibrationPhase) (*CalibrationWindow, error) {
	switch phase {
	case CalibrationPhaseEmpty:
		return &c.Empty, nil
	case CalibrationPhaseOccupied:
		return &c.Occupied, nil
	}
	return nil, ErrCalibrationPhase
}

// Add records a frame in phase.
func (c *CalibrationCollector) Add(phase CalibrationPhase, frame matlive.Frame, at int64) error {
	w, err := c.window(phase)
	if err != nil {
		return err
	}
	return w.Add(frame, at)
}

// Ready reports whether phase has the measurements its calibration needs.
func (c *CalibrationCollector) Ready(phase CalibrationPhase) bool {
	w, err := c.window(phase)
	return err == nil && w.Ready()
}

// Limits computes the calibration limits from the collected phases. The consumer threshold is
// placed between the largest empty-bed value and the smallest occupied-bed value of each signal,
// then clamped for build. It fails with ErrCalibrationIncomplete when a phase lacks frames or
// time, and ErrCalibrationUncertain when the observed ranges overlap or the clamped limit no
// longer separates them. Exit ticks is CalibrationDefaultExitTicks and the partner fields are 0
// (off) in this two-phase model.
func (c CalibrationCollector) Limits(build int) (Calibration, error) {
	if !c.Empty.Ready() || !c.Occupied.Ready() {
		return Calibration{}, ErrCalibrationIncomplete
	}
	emptyWeight := max(int64(0), int64(c.Empty.MaxWeight))
	occupiedWeight := int64(c.Occupied.MinWeight)
	if occupiedWeight <= emptyWeight {
		return Calibration{}, ErrCalibrationUncertain
	}
	emptyScore := int64(c.Empty.MaxScore)
	occupiedScore := int64(c.Occupied.MinScore)
	if occupiedScore <= emptyScore {
		return Calibration{}, ErrCalibrationUncertain
	}
	entryMid := (emptyWeight + occupiedWeight + 1) / 2
	entryMid = min(entryMid, int64(math.MaxUint16))
	scoreMid := (emptyScore + occupiedScore + 1) / 2
	scoreMid = min(scoreMid, int64(math.MaxUint16))
	raw := Calibration{
		Enabled: true,
		Limits: matextras.Limits{
			Entry:     uint16(entryMid),
			Score:     uint16(scoreMid),
			ExitTicks: CalibrationDefaultExitTicks,
		},
	}
	clamped, err := raw.Clamp(build)
	if err != nil {
		return Calibration{}, err
	}
	if int64(clamped.Limits.Entry) <= emptyWeight || int64(clamped.Limits.Entry) >= occupiedWeight ||
		int64(clamped.Limits.Score) <= emptyScore || int64(clamped.Limits.Score) >= occupiedScore {
		return Calibration{}, ErrCalibrationUncertain
	}
	return clamped, nil
}
