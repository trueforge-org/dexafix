package scalebackend

import yowcommon "github.com/trueforge-org/dexafix/pkg/yow/common"

// The enrolment record and its parser are pure and shared with the bridge, so they live in
// pkg/yow/common (the scale and bridge trees do not import each other).
type Record = yowcommon.Record

// MaxRecordBytes is the biggest enrolment record accepted.
const MaxRecordBytes = yowcommon.MaxRecordBytes

// ParseRecord is yowcommon.ParseRecord.
var ParseRecord = yowcommon.ParseRecord

// NeedsCapture reports whether the model has to be captured from Withings before its first
// session (a WBS06 replays captured settings).
func NeedsCapture(m yowcommon.Model) bool { return m.ReplaysFixtures || m.Name == "WBS04" }
