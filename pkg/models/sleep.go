package models

import (
	"encoding/json"
	"time"
)

// SourceWSM02 is the source of sleep data a WSM02 Withings Sleep mat sends. It is not part of the
// Withings scale family: sleep data never feeds the estimates or the Withings model.
const SourceWSM02 = "wsm02"

// Limits of sleep data, kept by the body service and checked again there.
const (
	// MaxSleepMinutes is the most minutes one upload may carry.
	MaxSleepMinutes = 10000
	// MaxSleepRecords is the most summary or activity records one upload may carry.
	MaxSleepRecords = 200
	// MaxSleepRecordRaw is the largest raw document of one record (64 KiB).
	MaxSleepRecordRaw = 64 << 10
	// MaxSleepWindowDays is the longest window one listing, claim or delete may cover.
	MaxSleepWindowDays = 31
)

// The kinds of a SleepRecord.
const (
	SleepRecordSummary  = "summary"
	SleepRecordActivity = "activity"
)

// ValidSleepRecordKind reports whether kind is a kind of SleepRecord.
func ValidSleepRecordKind(kind string) bool {
	return kind == SleepRecordSummary || kind == SleepRecordActivity
}

// SleepMinute is one minute of a sleep mat's data. At is the minute's start in Unix seconds, as the
// mat sent it. Detail marks a minute from the CSV upload, which replaces the live minute. The
// optional values are pointers so that a value that was not sent differs from zero; they are kept
// as sent, negative sentinels included, and never interpreted as a diagnosis.
type SleepMinute struct {
	At     int64 `json:"at"`
	Detail bool  `json:"detail,omitempty"`

	Stage         *int `json:"st,omitempty"`
	StageBefore   *int `json:"sb,omitempty"`
	StillAwake    *int `json:"sa,omitempty"`
	HRTenths      *int `json:"hr,omitempty"`
	RRTenths      *int `json:"rr,omitempty"`
	Snoring       *int `json:"sn,omitempty"`
	Gain          *int `json:"gn,omitempty"`
	Pressure      *int `json:"pr,omitempty"`
	MCUTempTenths *int `json:"mt,omitempty"`
	MicRMS        *int `json:"mr,omitempty"`
	BreathingProb *int `json:"bp,omitempty"`
	AHI           *int `json:"ahi,omitempty"`
	SDNN          *int `json:"sd,omitempty"`
	RMSSD         *int `json:"rm,omitempty"`
	AFib          *int `json:"af,omitempty"`
	Movement      *int `json:"mv,omitempty"`
	HRVQuality    *int `json:"hq,omitempty"`
}

// SleepRecord is a summary or activity of a night, as the mat sent it. Kind and ExternalID identify
// it within a device; Raw is the source's JSON document, at most MaxSleepRecordRaw bytes.
type SleepRecord struct {
	Kind       string          `json:"kind"`
	ExternalID string          `json:"external_id"`
	Start      time.Time       `json:"start"`
	End        time.Time       `json:"end"`
	Raw        json.RawMessage `json:"raw,omitempty"`
}

// SleepSpan says where unassigned sleep minutes of a device lie: the hour chunk, how many minutes
// of the window it holds, and the first and last of them. It carries no health values.
type SleepSpan struct {
	HourStart time.Time `json:"hour_start"`
	Count     int       `json:"count"`
	First     time.Time `json:"first"`
	Last      time.Time `json:"last"`
}
