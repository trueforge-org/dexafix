package matproto

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

var testNow = time.Unix(1766000000, 0)

var baseRow = []string{"42", "1766000000", "2", "2", "0", "54.5", "14.0", "0", "255", "4080", "29.1", "710", "0", "0", "52", "41", "0", "6", "90"}

func rowWith(i int, v string) string {
	c := append([]string(nil), baseRow...)
	c[i] = v
	return strings.Join(c, ",")
}

func TestParseDetailReadsTheExactCSV(t *testing.T) {
	csv := CSVHeader + "\n" + strings.Join(baseRow, ",")
	ms, err := ParseDetail(csv, testNow)
	if err != nil || len(ms) != 1 {
		t.Fatalf("%v %v", ms, err)
	}
	m := ms[0]
	want := []*int{new(2), new(2), new(0), new(545), new(140), new(0), new(255), new(4080), new(291), new(710), new(0), new(0), new(52), new(41), new(0), new(6), new(90)}
	got := []*int{m.Stage, m.StageBeforeRewrite, m.StillAwake, m.HR, m.RR, m.Snoring, m.Gain, m.Pressure, m.MCUTemp, m.MicRMS,
		m.BreathingProbability, m.AHI, m.SDNN, m.RMSSD, m.AFib, m.Movement, m.HRVQuality}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", deref(got), deref(want))
	}
	if m.Time != 1766000000 || !m.Trusted || !m.Detail || m.UserID == nil || *m.UserID != 42 {
		t.Fatalf("minute %+v", m)
	}
	// CRLF and trailing newlines, negative sentinels and tenths are kept as sent
	neg := rowWith(5, "-12.5")
	neg = strings.Replace(neg, ",0,0,52,41,0,6,90", ",-1,-2,52,41,-3,6,90", 1)
	neg = strings.Replace(neg, "42,1766000000,2,2,0,-12.5,14.0,0,255,4080,29.1,710,", "7,1766000000,-1,-1,1,-12.5,-0.5,-7,-1,-9,-1.2,-8,", 1)
	ms, err = ParseDetail(CSVHeader+"\r\n"+neg+"\r\n\r\n", testNow)
	if err != nil || len(ms) != 1 {
		t.Fatalf("%v %v", ms, err)
	}
	m = ms[0]
	if *m.HR != -125 || *m.RR != -5 || *m.MCUTemp != -12 || *m.Snoring != -7 || *m.Gain != -1 || *m.Pressure != -9 || *m.MicRMS != -8 ||
		*m.BreathingProbability != -1 || *m.AHI != -2 || *m.AFib != -3 || *m.Stage != -1 || *m.StillAwake != 1 {
		t.Fatalf("negative row %+v", m)
	}
	// a header alone is an upload with no rows
	ms, err = ParseDetail(CSVHeader, testNow)
	if err != nil || len(ms) != 0 {
		t.Fatalf("%v %v", ms, err)
	}
	// times out of range are flagged, not refused
	for _, c := range []struct {
		at      int64
		trusted bool
	}{
		{TrustedFrom - 1, false}, {TrustedFrom, true}, {testNow.Unix(), true},
		{testNow.Unix() + 86400, true}, {testNow.Unix() + 86401, false}, {0, false},
	} {
		if TrustedTime(c.at, testNow) != c.trusted {
			t.Errorf("TrustedTime(%d) != %v", c.at, c.trusted)
		}
		row := rowWith(1, strconv.FormatInt(c.at, 10))
		ms, err := ParseDetail(CSVHeader+"\n"+row, testNow)
		if err != nil || ms[0].Trusted != c.trusted {
			t.Errorf("time %d: %v %v", c.at, ms, err)
		}
		gs := fmt.Sprintf(`[{"model":63,"format":"byvasistas","types":[44],"dates":[%d],"vasistas":[[2]]}]`, c.at)
		g, err := ParseGroups(gs, testNow)
		if err != nil || g[0].Trusted != c.trusted {
			t.Errorf("group time %d: %v %v", c.at, g, err)
		}
	}
}

func deref(ps []*int) []int {
	out := make([]int, len(ps))
	for i, p := range ps {
		out[i] = *p
	}
	return out
}

func TestParseDetailRefusesBadHeadersRowsAndLimits(t *testing.T) {
	cases := map[string]string{
		"empty":          "",
		"bad header":     "userid,start_time",
		"header case":    strings.ToUpper(CSVHeader) + "\n" + strings.Join(baseRow, ","),
		"header spaces":  CSVHeader + " \n" + strings.Join(baseRow, ","),
		"18 columns":     CSVHeader + "\n" + strings.Join(baseRow[:18], ","),
		"20 columns":     CSVHeader + "\n" + strings.Join(baseRow, ",") + ",x",
		"blank row":      CSVHeader + "\n\n" + strings.Join(baseRow, ","),
		"bad userid":     CSVHeader + "\n" + rowWith(0, "-1"),
		"userid too big": CSVHeader + "\n" + rowWith(0, "4294967296"),
		"bad time":       CSVHeader + "\n" + rowWith(1, "abc"),
		"time too big":   CSVHeader + "\n" + rowWith(1, "4294967296"),
		"stage text":     CSVHeader + "\n" + rowWith(2, "x"),
		"stage fraction": CSVHeader + "\n" + rowWith(2, "1.0"),
		"gain overflow":  CSVHeader + "\n" + rowWith(8, "2147483648"),
		"hr no point":    CSVHeader + "\n" + rowWith(5, "54"),
		"hr empty frac":  CSVHeader + "\n" + rowWith(5, "54."),
		"hr two frac":    CSVHeader + "\n" + rowWith(5, "54.50"),
		"hr letter":      CSVHeader + "\n" + rowWith(5, "54.x"),
		"hr no whole":    CSVHeader + "\n" + rowWith(5, "-.5"),
		"hr sign only":   CSVHeader + "\n" + rowWith(5, "-.5"),
		"hr overflow":    CSVHeader + "\n" + rowWith(5, "99999999.9"),
		"rr bad":         CSVHeader + "\n" + rowWith(6, "14.-0"),
		"temp bad":       CSVHeader + "\n" + rowWith(10, "x"),
		"ahi text":       CSVHeader + "\n" + rowWith(13, "a"),
	}
	for name, csv := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseDetail(csv, testNow); !errors.Is(err, ErrInvalid) {
				t.Fatalf("%v", err)
			}
		})
	}
	huge := CSVHeader + "\n" + strings.Repeat("0", MaxCSVBody)
	if _, err := ParseDetail(huge, testNow); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("%v", err)
	}
	short := "0,0,0,0,0,0.0,0.0,0,0,0,0.0,0,0,0,0,0,0,0,0"
	csv := CSVHeader + "\n" + strings.Repeat(short+"\n", MaxRows)
	if len(csv) > MaxCSVBody {
		t.Fatalf("test CSV is too long: %d", len(csv))
	}
	ms, err := ParseDetail(csv, testNow)
	if err != nil || len(ms) != MaxRows {
		t.Fatalf("%d %v", len(ms), err)
	}
	if _, err := ParseDetail(csv+short+"\n", testNow); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("%v", err)
	}
}

func TestParseGroupsMapsTypesAndKeepsValues(t *testing.T) {
	types := `[233,11,44,999,57,66,121,129,132,153,154,206]`
	rows := `[90,54,2,123,14,4080,100,-1,-2,52,41,6]`
	g := fmt.Sprintf(`[{"model":63,"format":"byvasistas","types":%s,"dates":[1766000000],"vasistas":[%s]}]`, types, rows)
	ms, err := ParseGroups(g, testNow)
	if err != nil || len(ms) != 1 {
		t.Fatalf("%v %v", ms, err)
	}
	m := ms[0]
	if *m.HRVQuality != 90 || *m.HR != 540 || *m.Stage != 2 || *m.RR != 140 || *m.Pressure != 4080 ||
		*m.Snoring != 100 || *m.BreathingProbability != -1 || *m.AHI != -2 || *m.SDNN != 52 || *m.RMSSD != 41 || *m.Movement != 6 {
		t.Fatalf("minute %+v", m)
	}
	if m.StageBeforeRewrite != nil || m.StillAwake != nil || m.Gain != nil || m.MCUTemp != nil || m.MicRMS != nil || m.AFib != nil ||
		m.Detail || m.UserID != nil || m.Time != 1766000000 || !m.Trusted {
		t.Fatalf("minute %+v", m)
	}
	// several groups and rows add up; unknown types are skipped and empty rows are allowed
	g = `[{"model":63,"format":"byvasistas","types":[44,999],"dates":[1766000000,1766000060],"vasistas":[[1,7],[2,8]]},
	      {"model":63,"format":"byvasistas","types":[11],"dates":[1766000120],"vasistas":[[-2]]}]`
	ms, err = ParseGroups(g, testNow)
	if err != nil || len(ms) != 3 || *ms[0].Stage != 1 || *ms[1].Stage != 2 || *ms[2].HR != -20 {
		t.Fatalf("%v %v", ms, err)
	}
	// MaxRows rows with no types fit under the body limit
	dates := make([]string, MaxRows)
	rowList := make([]string, MaxRows)
	for i := range dates {
		dates[i], rowList[i] = "0", "[]"
	}
	g = `[{"model":63,"format":"byvasistas","types":[],"dates":[` + strings.Join(dates, ",") + `],"vasistas":[` + strings.Join(rowList, ",") + `]}]`
	ms, err = ParseGroups(g, testNow)
	if err != nil || len(ms) != MaxRows {
		t.Fatalf("%d %v", len(ms), err)
	}
	g = `[{"model":63,"format":"byvasistas","types":[],"dates":[` + strings.Join(append(dates, "0"), ",") + `],"vasistas":[` + strings.Join(append(rowList, "[]"), ",") + `]}]`
	if _, err := ParseGroups(g, testNow); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("%v", err)
	}
}

func TestParseGroupsRefusesBadGroups(t *testing.T) {
	cases := map[string]string{
		"empty":            "",
		"not JSON":         `[`,
		"null":             `null`,
		"object":           `{}`,
		"no groups":        `[]`,
		"not a number":     `[{"model":63,"format":"byvasistas","types":["44"],"dates":[1],"vasistas":[[1]]}]`,
		"wrong model":      `[{"model":64,"format":"byvasistas","types":[44],"dates":[1],"vasistas":[[1]]}]`,
		"wrong format":     `[{"model":63,"format":"other","types":[44],"dates":[1],"vasistas":[[1]]}]`,
		"no format":        `[{"model":63,"types":[44],"dates":[1],"vasistas":[[1]]}]`,
		"dates length":     `[{"model":63,"format":"byvasistas","types":[44],"dates":[1,2],"vasistas":[[1]]}]`,
		"row length":       `[{"model":63,"format":"byvasistas","types":[44],"dates":[1],"vasistas":[[1,2]]}]`,
		"repeated type":    `[{"model":63,"format":"byvasistas","types":[44,44],"dates":[1],"vasistas":[[1,2]]}]`,
		"repeated unknown": `[{"model":63,"format":"byvasistas","types":[7,7],"dates":[1],"vasistas":[[1,2]]}]`,
		"fraction time":    `[{"model":63,"format":"byvasistas","types":[44],"dates":[1.5],"vasistas":[[1]]}]`,
		"negative time":    `[{"model":63,"format":"byvasistas","types":[44],"dates":[-1],"vasistas":[[1]]}]`,
		"huge time":        `[{"model":63,"format":"byvasistas","types":[44],"dates":[4294967296],"vasistas":[[1]]}]`,
		"fraction value":   `[{"model":63,"format":"byvasistas","types":[44],"dates":[1],"vasistas":[[1.5]]}]`,
		"huge value":       `[{"model":63,"format":"byvasistas","types":[44],"dates":[1],"vasistas":[[214748365]]}]`,
		"huge negative":    `[{"model":63,"format":"byvasistas","types":[44],"dates":[1],"vasistas":[[-214748365]]}]`,
	}
	for name, g := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseGroups(g, testNow); !errors.Is(err, ErrInvalid) {
				t.Fatalf("%v", err)
			}
		})
	}
	if _, err := ParseGroups(strings.Repeat(" ", MaxBody+1), testNow); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("%v", err)
	}
}

func FuzzParseDetail(f *testing.F) {
	f.Add(CSVHeader + "\n" + strings.Join(baseRow, ","))
	f.Add(CSVHeader + "\r\n42,1766000000,-1,-1,0,-12.5,-0.5,-1,-1,-1,-1.2,-1,-1,-2,-3,-4,-5,-6,-7\r\n")
	f.Add("")
	f.Add(CSVHeader)
	f.Fuzz(func(t *testing.T, csv string) {
		ms, err := ParseDetail(csv, testNow)
		if err != nil {
			if ms != nil {
				t.Fatalf("minutes beside an error: %v", ms)
			}
			return
		}
		if len(ms) > MaxRows {
			t.Fatalf("%d rows", len(ms))
		}
		for _, m := range ms {
			if !m.Detail || m.UserID == nil || m.Stage == nil {
				t.Fatalf("minute %+v", m)
			}
		}
	})
}

func FuzzParseGroups(f *testing.F) {
	f.Add(`[{"model":63,"format":"byvasistas","types":[44,11,57],"dates":[1766000000],"vasistas":[[2,54,14]]}]`)
	f.Add(`[{"model":63,"format":"byvasistas","types":[],"dates":[],"vasistas":[]}]`)
	f.Add(`[]`)
	f.Add(`[`)
	f.Fuzz(func(t *testing.T, data string) {
		ms, err := ParseGroups(data, testNow)
		if err != nil {
			if ms != nil {
				t.Fatalf("minutes beside an error: %v", ms)
			}
			return
		}
		if len(ms) > MaxRows {
			t.Fatalf("%d rows", len(ms))
		}
	})
}
