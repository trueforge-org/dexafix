package matextras

import matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"

// The ranges of the calibration limits.
const (
	EntryMin        = 120  // 0.01 mmHg
	EntryMax        = 800  // the most a build below 125 takes
	EntryMaxPartner = 3000 // from 125; above 800 only the partner rule uses it
	ScoreMin        = 450
	ScoreMax        = 800
	ExitTicksMin    = 8 // one tick is a second
	ExitTicksMax    = 30
)

// Limits are the calibration limits of a mat. 0 means the mat's own default.
type Limits struct {
	Entry     uint16 // entry limit, 0.01 mmHg
	Score     uint16 // presence score limit
	ExitTicks uint8
	// PartnerRatio (1/16) and PartnerWeight (0.25 mmHg) are of build 125; 0 is off.
	PartnerRatio, PartnerWeight uint8
}

// Clamp returns the limits as a mat of this build takes them.
func (l Limits) Clamp(build int) Limits {
	partner := AtLeast(build, BuildPartnerLimits)
	top := uint16(EntryMax)
	if partner {
		top = EntryMaxPartner
	} else {
		l.PartnerRatio, l.PartnerWeight = 0, 0
	}
	if l.Entry != 0 {
		l.Entry = min(max(l.Entry, EntryMin), top)
	}
	if l.Score != 0 {
		l.Score = min(max(l.Score, ScoreMin), ScoreMax)
	}
	if l.ExitTicks != 0 {
		l.ExitTicks = min(max(l.ExitTicks, ExitTicksMin), ExitTicksMax)
	}
	return l
}

// Echoed reports whether a frame of the mat shows these limits (as returned by Clamp) and the
// switch, and that they are saved to flash. Until then the packet is sent again.
func (l Limits) Echoed(f matlive.Frame, enabled bool) bool {
	echo := Limits{f.DPEnterMin, f.PForestEnter, f.ExitEmptyTicks, f.PartnerRatio, f.PartnerWeight}
	return echo == l && f.Flags.CalEnabled == enabled && !f.Flags.NVDirty
}

// ResetBeforeInstall reports whether the limits must be reset before a build is installed: a build
// below 125 reads an entry limit above 800 as 800.
func (l Limits) ResetBeforeInstall(build int) bool {
	return l.Entry > EntryMax && !AtLeast(build, BuildPartnerLimits)
}
