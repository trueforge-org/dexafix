package models

import "time"

// The kinds of a Series.
const (
	// SeriesECG is the signal of one ECG recording (Withings Heart v2).
	SeriesECG = "ecg"
	// SeriesHRIntraday is the heart rate of one calendar day, a sample every few seconds to minutes.
	SeriesHRIntraday = "hr_intraday"
)

// Limits of a Series, kept by the body service and checked again there.
const (
	MaxECGSamples      = 20000
	MaxIntradayPoints  = 2000
	MaxSeriesChannels  = 4
	maxSeriesSampleAbs = 1e7
)

// SeriesPoint is one sample of an intraday series: Unix time in seconds and the value (bpm).
type SeriesPoint struct {
	T int64   `json:"t"`
	V float64 `json:"v"`
}

// Series is a long run of samples that does not fit a Measurement: the signal of an ECG, or the
// heart rate of one day. Source and ExternalID make imports idempotent, like a Measurement's. An ECG
// has a Measurement of its own (the classification, the heart rate and the intervals), with the
// external id "ecg:<id>"; its Series has the same id after the colon.
type Series struct {
	ID         int64     `json:"id"`
	UserID     int64     `json:"user_id"`
	Source     string    `json:"source"`
	Kind       string    `json:"kind"`
	ExternalID string    `json:"external_id"`
	MeasuredAt time.Time `json:"measured_at"`
	// N is the number of samples. A list leaves out the samples themselves and keeps N.
	N int `json:"n"`
	// SamplingHz is the sampling frequency of an ECG, WearPosition where the watch was worn
	// (Withings' code) when it is known.
	SamplingHz   float64 `json:"sampling_hz,omitempty"`
	WearPosition *int    `json:"wear_position,omitempty"`
	// Channel numbers the signals of one recording from 1, when a device records several at once (a
	// Body Scan: four). Which lead a channel is has not been confirmed. 0: the only signal.
	Channel int `json:"channel,omitempty"`
	// Device is the device that recorded it, when the source is a device of ours.
	Device *DeviceRef `json:"device,omitempty"`
	// Values are what the source says about the whole recording (an ECG: the classification and the
	// heart rate, under the keys ecg_afib_class and ecg_heart_rate_bpm), so that a recording can be
	// shown without its measurement.
	Values map[string]float64 `json:"values,omitempty"`
	// Samples are the values of an ECG, in the unit the source sends (millivolts times a factor).
	Samples []float64 `json:"samples,omitempty"`
	// Points are the samples of an intraday series.
	Points    []SeriesPoint `json:"points,omitempty"`
	CreatedAt time.Time     `json:"created_at"`
}

// ValidSeriesKind reports whether kind is a kind of Series.
func ValidSeriesKind(kind string) bool { return kind == SeriesECG || kind == SeriesHRIntraday }

// SeriesSamples is the number of samples a series holds.
func (s Series) SeriesSamples() int {
	if s.Kind == SeriesECG {
		return len(s.Samples)
	}
	return len(s.Points)
}

// SeriesSampleOK reports whether v is a sane sample value: finite and not absurdly large.
func SeriesSampleOK(v float64) bool {
	return v == v && v >= -maxSeriesSampleAbs && v <= maxSeriesSampleAbs
}
