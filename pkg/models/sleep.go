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

// Limits of the snoring clips of a sleep mat. The parser accepts up to 64 blocks of 4096 samples at
// 1000 Hz; raising 1000 Hz to about 8152 Hz for playback multiplies the samples by 8, and 16-bit
// mono samples are 2 bytes each, so the largest playback WAV is 4,194,348 bytes including its
// 44-byte header. The mat sends at most 6 clips a night and OpenThings keeps at most 60 per mat.
const (
	MaxSleepClipID         = 64
	MaxSleepClipDurationMs = 300_000 // 5 minutes; the parser allows at most 262.144 seconds
	MaxSleepClipAudio      = 4<<20 + 64<<10
	MaxSleepClipsPerDevice = 60
	MinSleepClipRate       = 1000
	MaxSleepClipRate       = 16000
	MaxSleepClipShift      = 24
	// DefaultSleepClipRetentionDays is how many days clips are kept unless the caller says otherwise.
	DefaultSleepClipRetentionDays = 7
)

// SleepClip is a snoring clip of a sleep mat without its audio: what identifies and lists it. The
// audio is a 16-bit mono PCM WAV file for playback, downloaded separately (SleepClipAudio in the
// body store).
type SleepClip struct {
	ID         int64     `json:"id"`
	UserID     int64     `json:"-"`
	ClipID     string    `json:"clip_id"`
	Start      time.Time `json:"start"`
	DurationMs int64     `json:"duration_ms"`
	SampleRate int       `json:"sample_rate"`
	Shift      int       `json:"shift"`
	Aborted    bool      `json:"aborted"`
	Size       int       `json:"size"`
	CreatedAt  time.Time `json:"created_at"`
}

// ValidSleepRecordKind reports whether kind is a kind of SleepRecord.
func ValidSleepRecordKind(kind string) bool {
	return kind == SleepRecordSummary || kind == SleepRecordActivity
}

// SleepMinute is one minute of a sleep mat's data. At is the minute's start in Unix seconds, as the
// mat sent it. Detail marks a minute from the CSV upload, which replaces the live minute. The
// optional values are pointers so that a value that was not sent differs from zero; they are kept
// as sent, negative sentinels included, and never interpreted as a diagnosis.
type SleepMinute struct {
	// DeviceRef is set from the stored source on reads, never from an upload.
	DeviceRef string `json:"device_ref,omitempty"`
	At        int64  `json:"at"`
	Detail    bool   `json:"detail,omitempty"`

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
	DeviceRef  string          `json:"device_ref,omitempty"`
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
