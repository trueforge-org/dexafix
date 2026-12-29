package matsim

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
)

func jsonValid(s string) bool { return json.Valid([]byte(s)) }

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// pair is one form field; the order is kept.
type pair struct{ k, v string }

// escape percent-encodes a form component (unreserved characters stay, a space is "+").
func escape(s string) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('+')
		default:
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&15])
		}
	}
	return b.String()
}

func formEncode(pairs []pair) string {
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = escape(p.k) + "=" + escape(p.v)
	}
	return strings.Join(parts, "&")
}

// loginHash is the SHA-256, in lower-case hex, of "<auth as sent>:<secret>:<once>".
func loginHash(auth, secret, once string) string {
	sum := sha256.Sum256([]byte(auth + ":" + secret + ":" + once))
	return hex.EncodeToString(sum[:])
}

// The 19-column header of the CSV upload.
const csvHeader = "userid,start_time,sleep_stage,sleep_stage_bef_rewrite,still_awake,hr_median,rr_median,snoring," +
	"hrrr_gain,press_mean,mcu_temp,mic_rms,breathing_event_probability,apnea_hypopnea_index,hrv_sdnn_1,hrv_rmssd," +
	"afib_proba,mvt_score,hrv_quality_score"

// tenths writes a number of tenths as the firmware does ("54.5", "-1.5").
func tenths(v int) string {
	if v < 0 {
		return "-" + tenths(-v)
	}
	return strconv.Itoa(v/10) + "." + strconv.Itoa(v%10)
}

func encodeCSV(rows []DetailRow) string {
	var b strings.Builder
	b.WriteString(csvHeader)
	b.WriteByte('\n')
	for _, r := range rows {
		b.WriteString(strconv.FormatInt(r.UserID, 10) + "," + strconv.FormatInt(r.StartTime, 10) + ",")
		b.WriteString(strconv.Itoa(r.Stage) + "," + strconv.Itoa(r.StageBeforeRewrite) + "," + strconv.Itoa(r.StillAwake) + ",")
		b.WriteString(tenths(r.HRTenths) + "," + tenths(r.RRTenths) + ",")
		b.WriteString(strconv.Itoa(r.Snoring) + "," + strconv.Itoa(r.Gain) + "," + strconv.Itoa(r.Pressure) + ",")
		b.WriteString(tenths(r.MCUTenths) + "," + strconv.Itoa(r.MicRMS) + ",")
		b.WriteString(strconv.Itoa(r.Breathing) + "," + strconv.Itoa(r.AHI) + "," + strconv.Itoa(r.SDNN) + ",")
		b.WriteString(strconv.Itoa(r.RMSSD) + "," + strconv.Itoa(r.AFib) + ",")
		b.WriteString(strconv.Itoa(r.Movement) + "," + strconv.Itoa(r.HRVQuality) + "\n")
	}
	return b.String()
}

const (
	modelWSM02 = 63
	formatWAM  = "byvasistas"
)

var liveTypes = []int{44, 11, 57, 66, 121, 129, 132, 153, 154, 206, 233}

type liveGroup struct {
	Model    int     `json:"model"`
	Format   string  `json:"format"`
	Types    []int   `json:"types"`
	Dates    []int64 `json:"dates"`
	Vasistas [][]int `json:"vasistas"`
}

func encodeLive(samples []LiveSample) string {
	dates := make([]int64, 0, len(samples))
	rows := make([][]int, 0, len(samples))
	for _, s := range samples {
		dates = append(dates, s.Time)
		rows = append(rows, []int{s.Stage, s.HR, s.RR, s.Pressure, s.Snoring, s.Breathing, s.AHI, s.SDNN, s.RMSSD, s.Movement, s.HRVQuality})
	}
	b, _ := json.Marshal([]liveGroup{{Model: modelWSM02, Format: formatWAM, Types: liveTypes, Dates: dates, Vasistas: rows}})
	return string(b)
}

func encodeSummary(s *SummaryData) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func encodeActivityData(d *ActivityData) string {
	b, _ := json.Marshal(d)
	return string(b)
}
