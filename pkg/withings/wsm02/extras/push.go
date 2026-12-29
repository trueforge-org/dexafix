package matextras

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

// The event types of the sleep-state push.
const (
	EventAsleep = 76
	EventAwake  = 77
)

// SettleAfterGettingIn is how long after getting in an asleep push is ignored.
const SettleAfterGettingIn = 120 * time.Second

const maxEvidence = 1024

// Evidence is the "data" of a sleep-state push of build 106 and newer. A nil field was not sent, or
// not measured yet.
type Evidence struct {
	// StillAwake and WokeUp are probabilities from 0 to 1024: see Percent.
	StillAwake, WokeUp *int32
	// HeapFree and HeapMinFree are the mat's free memory now and at its lowest.
	HeapFree, HeapMinFree *int32
	// MicPeak is the microphone peak.
	MicPeak *int32
	// HeapIdleFree (108), HeapIdleMin (108 only) and SyncCost (109) are measured with Wi-Fi off.
	HeapIdleFree, HeapIdleMin, SyncCost *int32
}

// ParseEvidence reads the data of an event. It is diagnostics only, so it never fails: data that is
// not a JSON object (build 105 sends nothing useful) or too long gives an empty Evidence, and a
// value that is not a whole number from 0 is left out.
func ParseEvidence(data string) Evidence {
	var e Evidence
	var body map[string]any
	if len(data) > maxEvidence || json.Unmarshal([]byte(data), &body) != nil {
		return e
	}
	for _, f := range []struct {
		key   string
		dst   **int32
		unset bool // 0 means not measured yet
	}{
		{"a", &e.StillAwake, false},
		{"w", &e.WokeUp, false},
		{"hf", &e.HeapFree, false},
		{"hm", &e.HeapMinFree, false},
		{"mp", &e.MicPeak, false},
		{"fi", &e.HeapIdleFree, true},
		{"mi", &e.HeapIdleMin, true},
		{"sc", &e.SyncCost, true},
	} {
		if v, ok := whole(body[f.key]); ok && (v != 0 || !f.unset) {
			*f.dst = &v
		}
	}
	return e
}

// whole takes a number, or a number written as text, cut to a whole one.
func whole(v any) (int32, bool) {
	var f float64
	switch x := v.(type) {
	case float64:
		f = x
	case string:
		var err error
		if f, err = strconv.ParseFloat(strings.TrimSpace(x), 64); err != nil {
			return 0, false
		}
	default:
		return 0, false
	}
	f = math.Trunc(f)
	if !(f >= 0 && f <= math.MaxInt32) {
		return 0, false
	}
	return int32(f), true
}

// Percent turns a probability of 0 to 1024 into percent.
func Percent(p int32) float64 { return float64(p) * 100 / 1024 }
