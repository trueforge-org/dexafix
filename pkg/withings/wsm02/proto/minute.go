package matproto

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

// StageEmpty is the sleep stage of a minute with nobody on the mat.
const StageEmpty = 15

// TrustedFrom is 2000-01-01 UTC, the oldest time a mat's clock is believed for.
const TrustedFrom = 946684800

// TrustedTime reports whether a time lies from 2000-01-01 to one day after now. An untrusted time
// is flagged, not refused: the mat would send the upload again forever.
func TrustedTime(t int64, now time.Time) bool { return t >= TrustedFrom && t <= now.Unix()+86400 }

// Minute is one minute of a night. A field the source does not carry is nil. Values are kept as
// sent, negative ones too.
type Minute struct {
	Time    int64
	Trusted bool
	// Detail is true for a row of the CSV upload, which replaces the live row of its minute.
	Detail bool
	// UserID is the sleeper of a CSV row (the live upload has one for the whole request).
	UserID *int64

	Stage, StageBeforeRewrite, StillAwake *int
	// HR and RR are in tenths (beats and breaths per minute), MCUTemp in tenths of a degree. The
	// temperature is the electronics', not the sleeper's.
	HR, RR, MCUTemp                              *int
	Snoring, Gain, Pressure, MicRMS              *int
	BreathingProbability, AHI, SDNN, RMSSD, AFib *int
	Movement, HRVQuality                         *int
}

// CSVHeader is the first line of the CSV upload.
const CSVHeader = "userid,start_time,sleep_stage,sleep_stage_bef_rewrite,still_awake,hr_median,rr_median,snoring," +
	"hrrr_gain,press_mean,mcu_temp,mic_rms,breathing_event_probability,apnea_hypopnea_index,hrv_sdnn_1,hrv_rmssd," +
	"afib_proba,mvt_score,hrv_quality_score"

const csvColumns = 19

// ParseDetail reads the CSV of /maint type 4. The header and the column count are exact; a bad row
// refuses the whole upload.
func ParseDetail(csv string, now time.Time) ([]Minute, error) {
	if len(csv) > MaxCSVBody {
		return nil, ErrTooLarge
	}
	lines := strings.Split(strings.TrimRight(csv, "\r\n"), "\n")
	if strings.TrimSuffix(lines[0], "\r") != CSVHeader {
		return nil, invalid("CSV header")
	}
	if len(lines)-1 > MaxRows {
		return nil, ErrTooLarge
	}
	out := make([]Minute, 0, len(lines)-1)
	for _, line := range lines[1:] {
		m, ok := csvRow(strings.TrimSuffix(line, "\r"))
		if !ok {
			return nil, invalid("CSV row")
		}
		m.Trusted = TrustedTime(m.Time, now)
		out = append(out, m)
	}
	return out, nil
}

func csvRow(line string) (Minute, bool) {
	c := strings.Split(line, ",")
	if len(c) != csvColumns {
		return Minute{}, false
	}
	user, err1 := strconv.ParseUint(c[0], 10, 32)
	at, err2 := strconv.ParseUint(c[1], 10, 32)
	if err1 != nil || err2 != nil {
		return Minute{}, false
	}
	id := int64(user)
	m := Minute{Time: int64(at), Detail: true, UserID: &id}
	good := true
	whole := func(i int) *int {
		n, err := strconv.ParseInt(c[i], 10, 32)
		good = good && err == nil
		v := int(n)
		return &v
	}
	tenths := func(i int) *int {
		v, ok := parseTenths(c[i])
		good = good && ok
		return &v
	}
	m.Stage, m.StageBeforeRewrite, m.StillAwake = whole(2), whole(3), whole(4)
	m.HR, m.RR = tenths(5), tenths(6)
	m.Snoring, m.Gain, m.Pressure = whole(7), whole(8), whole(9)
	m.MCUTemp, m.MicRMS = tenths(10), whole(11)
	m.BreathingProbability, m.AHI, m.SDNN, m.RMSSD = whole(12), whole(13), whole(14), whole(15)
	m.AFib, m.Movement, m.HRVQuality = whole(16), whole(17), whole(18)
	return m, good
}

// parseTenths reads "%d.%d" of a quotient and a remainder: "54.5" is 545.
func parseTenths(s string) (int, bool) {
	whole, frac, ok := strings.Cut(s, ".")
	if !ok || len(frac) != 1 || frac[0] < '0' || frac[0] > '9' {
		return 0, false
	}
	neg := strings.HasPrefix(whole, "-")
	n, err := strconv.ParseUint(strings.TrimPrefix(whole, "-"), 10, 24)
	if err != nil {
		return 0, false
	}
	v := int(n)*10 + int(frac[0]-'0')
	if neg {
		v = -v
	}
	return v, true
}

// The type ids of a storewamhf row.
const (
	typeStage      = 44
	typeHR         = 11
	typeRR         = 57
	typePressure   = 66
	typeSnoring    = 121
	typeBreathing  = 129
	typeAHI        = 132
	typeSDNN       = 153
	typeRMSSD      = 154
	typeMovement   = 206
	typeHRVQuality = 233
)

// MeasureModel and MeasureFormat are what a storewamhf group of a mat says it is.
const (
	MeasureModel  = 63
	MeasureFormat = "byvasistas"
)

// ParseGroups reads "measuregrps" of /v2/measure action=storewamhf. The columns are found by the
// "types" array, not by position; a type this package does not know is skipped.
func ParseGroups(data string, now time.Time) ([]Minute, error) {
	if len(data) > MaxBody {
		return nil, ErrTooLarge
	}
	var groups []struct {
		Model    int         `json:"model"`
		Format   string      `json:"format"`
		Types    []int       `json:"types"`
		Dates    []float64   `json:"dates"`
		Vasistas [][]float64 `json:"vasistas"`
	}
	if err := json.Unmarshal([]byte(data), &groups); err != nil || len(groups) == 0 {
		return nil, invalid("measure groups")
	}
	var out []Minute
	for _, g := range groups {
		if g.Model != MeasureModel || g.Format != MeasureFormat || len(g.Dates) != len(g.Vasistas) {
			return nil, invalid("measure group")
		}
		seen := map[int]bool{}
		for _, t := range g.Types {
			if seen[t] {
				return nil, invalid("repeated type")
			}
			seen[t] = true
		}
		if len(out)+len(g.Dates) > MaxRows {
			return nil, ErrTooLarge
		}
		for i, row := range g.Vasistas {
			at := g.Dates[i]
			if len(row) != len(g.Types) || at != math.Trunc(at) || at < 0 || at > math.MaxUint32 {
				return nil, invalid("measure row")
			}
			m := Minute{Time: int64(at), Trusted: TrustedTime(int64(at), now)}
			for j, v := range row {
				if v != math.Trunc(v) || math.Abs(v) > math.MaxInt32/10 {
					return nil, invalid("measure value")
				}
				m.set(g.Types[j], int(v))
			}
			out = append(out, m)
		}
	}
	return out, nil
}

func (m *Minute) set(typ, v int) {
	switch typ {
	case typeStage:
		m.Stage = &v
	case typeHR:
		m.HR = new(v * 10) // the live row has whole beats
	case typeRR:
		m.RR = new(v * 10)
	case typePressure:
		m.Pressure = &v
	case typeSnoring:
		m.Snoring = &v
	case typeBreathing:
		m.BreathingProbability = &v
	case typeAHI:
		m.AHI = &v
	case typeSDNN:
		m.SDNN = &v
	case typeRMSSD:
		m.RMSSD = &v
	case typeMovement:
		m.Movement = &v
	case typeHRVQuality:
		m.HRVQuality = &v
	}
}
