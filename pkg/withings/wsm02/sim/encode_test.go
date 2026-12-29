package matsim

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func TestFormEncodingAndLoginHash(t *testing.T) {
	if got := escape("a b+c/d~._-é"); got != "a+b%2Bc%2Fd~._-%C3%A9" {
		t.Fatalf("escape: %q", got)
	}
	if got := formEncode([]pair{{"a", "1 2"}, {"b", "&="}}); got != "a=1+2&b=%26%3D" {
		t.Fatalf("formEncode: %q", got)
	}
	if got := formEncode(nil); got != "" {
		t.Fatalf("empty form: %q", got)
	}
	sum := sha256.Sum256([]byte("00:24:e4:aa:00:01:secret:once"))
	if got := loginHash("00:24:e4:aa:00:01", "secret", "once"); got != hex.EncodeToString(sum[:]) {
		t.Fatalf("loginHash: %s", got)
	}
	if loginHash("0024e4aa0001", "secret", "once") == loginHash("00:24:e4:aa:00:01", "secret", "once") {
		t.Fatal("the auth must be hashed as sent")
	}
}

func TestTenthsAndCSVEncoding(t *testing.T) {
	for v, want := range map[int]string{0: "0.0", 545: "54.5", 140: "14.0", -125: "-12.5", -5: "-0.5", -1: "-0.1", 9: "0.9"} {
		if got := tenths(v); got != want {
			t.Errorf("tenths(%d) = %q, want %q", v, got, want)
		}
	}
	if got := encodeCSV(nil); got != csvHeader+"\n" {
		t.Fatalf("header only: %q", got)
	}
	row := DetailRow{
		UserID: 42, StartTime: 1766000000, Stage: 2, StageBeforeRewrite: 1, StillAwake: 0,
		HRTenths: -125, RRTenths: 140, Snoring: 0, Gain: 255, Pressure: 4080, MCUTenths: 291,
		MicRMS: 710, Breathing: -1, AHI: -2, SDNN: 52, RMSSD: 41, AFib: -3, Movement: 6, HRVQuality: 90,
	}
	want := csvHeader + "\n" +
		"42,1766000000,2,1,0,-12.5,14.0,0,255,4080,29.1,710,-1,-2,52,41,-3,6,90\n"
	if got := encodeCSV([]DetailRow{row}); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	lines := strings.Split(strings.TrimSuffix(encodeCSV([]DetailRow{row}), "\n"), "\n")
	if len(lines) != 2 || len(strings.Split(lines[0], ",")) != 19 || len(strings.Split(lines[1], ",")) != 19 {
		t.Fatalf("columns: %q", lines)
	}
}

func TestLiveSummaryAndActivityEncoding(t *testing.T) {
	got := encodeLive([]LiveSample{{Time: 1766000000, Stage: 2, HR: 54, RR: 14, Pressure: 4080, Snoring: 100,
		Breathing: -1, AHI: -2, SDNN: 52, RMSSD: 41, Movement: 6, HRVQuality: 90}})
	var doc []struct {
		Model    int     `json:"model"`
		Format   string  `json:"format"`
		Types    []int   `json:"types"`
		Dates    []int64 `json:"dates"`
		Vasistas [][]int `json:"vasistas"`
	}
	if err := json.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc) != 1 || doc[0].Model != 63 || doc[0].Format != "byvasistas" ||
		strings.Join(ints(doc[0].Types), ",") != "44,11,57,66,121,129,132,153,154,206,233" ||
		len(doc[0].Dates) != 1 || doc[0].Dates[0] != 1766000000 ||
		strings.Join(ints(doc[0].Vasistas[0]), ",") != "2,54,14,4080,100,-1,-2,52,41,6,90" {
		t.Fatalf("live: %s", got)
	}
	if got := encodeLive(nil); !strings.Contains(got, `"dates":[]`) || !strings.Contains(got, `"vasistas":[]`) {
		t.Fatalf("empty live: %s", got)
	}
	s := &SummaryData{StartDate: 1, EndDate: 2, ApneaMedicalResult: -1.5, AHIAsleepSum: 3}
	encoded := encodeSummary(s)
	var back SummaryData
	if err := json.Unmarshal([]byte(encoded), &back); err != nil || back != *s || !strings.Contains(encoded, `"apnea_medical_result":-1.5`) {
		t.Fatalf("summary: %s %+v %v", encoded, back, err)
	}
	a := &ActivityData{WakeupDuration: 900, HRAverage: 58.5, ApneaActivated: true, RMSSDEndAvg: 46}
	encoded = encodeActivityData(a)
	var aback ActivityData
	if err := json.Unmarshal([]byte(encoded), &aback); err != nil || aback != *a || !strings.Contains(encoded, `"apnea_activated":true`) {
		t.Fatalf("activity: %s %+v %v", encoded, aback, err)
	}
	if !jsonValid(`{"a":1}`) || jsonValid(`{`) || itoa(-42) != "-42" {
		t.Fatal("jsonValid or itoa")
	}
}

func ints(v []int) []string {
	out := make([]string, len(v))
	for i, n := range v {
		out[i] = itoa(int64(n))
	}
	return out
}
