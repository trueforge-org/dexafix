package scalebackend

import (
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// The enrolment record and its parser are pure and shared with the bridge, so they live in
// pkg/yow/profile (the bridge does not import pkg/withings).
type Record = yowprofile.Record

// MaxRecordBytes is the biggest enrolment record accepted.
const MaxRecordBytes = yowprofile.MaxRecordBytes

// ParseRecord is yowprofile.ParseRecord.
var ParseRecord = yowprofile.ParseRecord

// NeedsCapture reports whether the model has to be captured from Withings before its first
// session (a WBS06 replays captured settings).
func NeedsCapture(m devicemodel.Model) bool { return m.ReplaysFixtures || m.Name == "WBS04" }
