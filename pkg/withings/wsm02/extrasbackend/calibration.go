package extrasbackend

import (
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
