package frontend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

func intp(v int) *int { return &v }

func TestSleepChartsBreakAtGapsAndLeaveOutUnusableValues(t *testing.T) {
	start := time.Date(2026, 3, 1, 23, 0, 0, 0, time.UTC)
	end := start.Add(30 * time.Minute)
	ms := []models.SleepMinute{
		{At: start.Unix(), Stage: intp(1), HRTenths: intp(600)},
		{At: start.Add(time.Minute).Unix(), Stage: intp(1), HRTenths: intp(610)},
		{At: start.Add(4 * time.Minute).Unix(), Stage: intp(2), HRTenths: intp(620)},
		{At: start.Add(5 * time.Minute).Unix(), Stage: intp(2), HRTenths: intp(630)},
		{At: start.Add(8 * time.Minute).Unix(), Stage: intp(9), HRTenths: intp(-1)},
	}
	cards := buildSleepCharts(ms, start, end, time.UTC)
	var heart *chartCard
	for i := range cards {
		if cards[i].Title == "Heart rate" {
			heart = &cards[i]
		}
	}
	if heart == nil || len(heart.Chart.Series) != 1 {
		t.Fatalf("no heart rate chart: %+v", cards)
	}
	// Two runs of consecutive minutes, separated by a three-minute gap: two path starts.
	if n := strings.Count(heart.Chart.Series[0].Solid, "M"); n != 2 {
		t.Errorf("heart rate line has %d segments, want 2 (a gap must break the line): %q", n, heart.Chart.Series[0].Solid)
	}
	// The raw sentinel (-1) is not drawn: the point is left out of the series.
	if strings.Count(heart.Chart.Series[0].Solid, "L") != 2 {
		t.Errorf("sentinel value was drawn: %q", heart.Chart.Series[0].Solid)
	}
	if issues := sleepMinuteIssues(ms[4]); len(issues) < 2 || !strings.Contains(strings.Join(issues, ","), "Heart rate raw -1") || !strings.Contains(strings.Join(issues, ","), "stage 9") {
		t.Errorf("sentinel issues: %v", issues)
	}

	hyp := buildSleepHypnogram(ms, start, end, time.UTC)
	if hyp == nil || len(hyp.Series) != 4 {
		t.Fatalf("hypnogram: %+v", hyp)
	}
	// Light has its two minutes, Deep has its two minutes, REM and Awake none, and the missing
	// minutes and the unknown stage code are not drawn as a stage.
	dots := 0
	for _, s := range hyp.Series {
		dots += len(s.Dots)
	}
	if dots != 4 {
		t.Errorf("hypnogram drew %d stage points, want 4", dots)
	}
	for title, pts := range map[string]int{
		"Heart rate valid": len(sleepPoints(ms, start, end, sleepHR)),
		"AFib valid":       len(sleepPoints(ms, start, end, sleepAFib)),
	} {
		if title == "Heart rate valid" && pts != 4 {
			t.Errorf("usable heart rates: %d, want 4", pts)
		}
		if title == "AFib valid" && pts != 0 {
			t.Errorf("usable AFib values: %d, want 0", pts)
		}
	}
}

func TestTheSleepPagesShowNightsDetailAndDisclaimers(t *testing.T) {
	fs := newFaultStack(t)
	overview := `{"days":30,"nights":[{"start":"2026-03-01T23:00:00Z","end":"2026-03-02T07:00:00Z","kind":"night",` +
		`"source":"Sleep mat (Bed)","in_bed_minutes":480,"asleep_minutes":420,"awake_minutes":30,"out_of_bed_minutes":10,"unknown_minutes":20,` +
		`"light_minutes":240,"deep_minutes":90,"rem_minutes":90,"sleep_score":{"value":78},"recovery_score":{"value":65}}]}`
	fs.fail(answering(200, overview), "GET", "/users/1/sleep")
	res := fs.get("/u/1/sleep")
	if res.code != http.StatusOK {
		t.Fatalf("sleep page: %d %s", res.code, res.body)
	}
	contains(t, res.body, "Sleep mat nights", "Sleep mat (Bed)", "not a medical diagnosis", "DEXA calibration and the Withings model",
		`href="/u/1/sleep/night/1772406000"`, "Night", "7h 00m", "78", "65", "7d", "30d")

	fs.fail(answering(400, `{"code":"invalid","message":"The sleep history can cover 1 to 30 days."}`), "GET", "/users/1/sleep")
	res = fs.get("/u/1/sleep?days=31")
	if res.code != http.StatusBadRequest || !strings.Contains(res.body, "1 to 30 days") {
		t.Errorf("invalid days: %d %s", res.code, res.body)
	}

	start := time.Date(2026, 3, 1, 23, 0, 0, 0, time.UTC)
	detail := apiclient.SleepNightDetail{
		SleepNightSummary: apiclient.SleepNightSummary{
			Start: start, End: start.Add(8 * time.Minute), Kind: "night", Source: "Sleep mat (Bed)",
			InBedMinutes: 8, AsleepMinutes: 6, AwakeMinutes: 2, UnknownMinutes: 2,
			LightMinutes: 4, DeepMinutes: 2, SleepScore: apiclient.SleepScore{Value: intp(78),
				Components: []apiclient.SleepScorePart{{Name: "duration", Value: 80, Weight: 40}}},
		},
		Minutes: []models.SleepMinute{
			{At: start.Unix(), Stage: intp(1), HRTenths: intp(600)},
			{At: start.Add(time.Minute).Unix(), Stage: intp(1), HRTenths: intp(610)},
			{At: start.Add(4 * time.Minute).Unix(), Stage: intp(2), HRTenths: intp(620)},
			{At: start.Add(5 * time.Minute).Unix(), Stage: intp(9), HRTenths: intp(-1)},
		},
	}
	raw, _ := json.Marshal(detail)
	fs.fail(answering(200, string(raw)), "GET", fmt.Sprintf("/users/1/sleep/nights/%d", start.Unix()))
	res = fs.get(fmt.Sprintf("/u/1/sleep/night/%d", start.Unix()))
	if res.code != http.StatusOK {
		t.Fatalf("night page: %d %s", res.code, res.body)
	}
	contains(t, res.body, "Sleep night", "device data, not a medical diagnosis", "DexaFix's own simple summaries",
		"No data", "Type", "Unknown stage (9)", "Heart rate raw -1", "stage 9",
		"Sleep score", "Duration: 80 (weight 40)", `class="chart"`, "Hypnogram", "Heart rate")

	fs.fail(answering(400, `{"code":"invalid","message":"The night time is not valid."}`), "GET", "/users/1/sleep/nights/123")
	if res = fs.get("/u/1/sleep/night/123"); res.code != http.StatusBadRequest || !strings.Contains(res.body, "The night time is not valid.") {
		t.Errorf("invalid night: %d %s", res.code, res.body)
	}
	if res = fs.get("/u/1/sleep/night/x"); res.code != http.StatusBadRequest || !strings.Contains(res.body, "The night time is not valid.") {
		t.Errorf("bad night path: %d %s", res.code, res.body)
	}
}

func TestTheSleepDevicePagesManageMatsSleepersAndUnassignedNights(t *testing.T) {
	fs := newFaultStack(t)
	page := `{"from":"2026-02-01T00:00:00Z","to":"2026-03-01T00:00:00Z","devices":[{"device_id":5,"mac":"001122AABBCC",` +
		`"label":"Bed","time_zone":"UTC","enabled":true,"firmware":129,"bootloader":6,"state":"active","last_secure":true,` +
		`"last_seen":"2026-03-01T06:00:00Z","last_upload":"2026-03-01T06:00:00Z","household_id":7,"household":"Home",` +
		`"members":[{"user_id":1,"name":"root","owner":true}],` +
		`"sleepers":[{"wire_id":1,"user_id":1,"name":"root","valid_from":"2026-02-01T00:00:00Z"}],` +
		`"unassigned":[{"from":"2026-02-28T22:00:00Z","to":"2026-03-01T05:00:00Z","minutes":420}]}]}`
	fs.fail(answering(200, page), "GET", "/admin/sleep")
	if res := fs.get("/admin/sleep?msg=Saved."); res.code != http.StatusSeeOther || res.header.Get("Location") != "/admin/scales?msg=Saved." {
		t.Fatalf("the old address: %d %q", res.code, res.header.Get("Location"))
	}
	contains(t, fs.get("/admin/scales").body, `href="/admin/sleep/5">`, "Bed", "Enrolled Sleep mats", "129 / bootloader 6", "Active", "TLS")
	for _, p := range []string{"/admin/sleep/6", "/admin/sleep/x"} {
		if res := fs.get(p); res.code != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.code)
		}
	}
	// A household lists its mats among its scales: their number leads on to the mat.
	if res := fs.get("/admin/scales/5"); res.code != http.StatusSeeOther || res.header.Get("Location") != "/admin/sleep/5" {
		t.Errorf("a mat by its scale address: %d %q", res.code, res.header.Get("Location"))
	}
	res := fs.get("/admin/sleep/5")
	if res.code != http.StatusOK {
		t.Fatalf("admin sleep: %d %s", res.code, res.body)
	}
	contains(t, res.body, "Sleep devices", `href="/admin/scales"`, "Bed", "129 / bootloader 6", "Active", "TLS",
		"Sleeper mapping", `action="/admin/sleep/5/sleeper"`, "Unassigned nights", `action="/admin/sleep/5/unassigned/claim"`,
		`action="/admin/sleep/5/unassigned/delete"`, `action="/admin/sleep/5/delete"`)
	fs.fail(answering(404, `{"code":"not_found","message":"not found"}`), "GET", "/admin/sleep")
	contains(t, fs.get("/admin/scales").body, "without support for Withings Sleep mats")
	if res := fs.get("/admin/sleep/5"); res.code != http.StatusNotFound {
		t.Errorf("a mat without mats: %d", res.code)
	}

	fs.fail(answering(200, ownedHouseholdJSON), "GET", "/users/1/households/7")
	fs.fail(answering(200, `{"weigh_ins":[]}`), "GET", "/users/1/households/7/unassigned")
	fs.fail(answering(200, page), "GET", "/users/1/households/7/sleep")
	contains(t, fs.get("/u/1/households/7").body, "Bed", "Has unassigned nights", `href="/u/1/households/7/sleep/5"`)
	contains(t, fs.get("/u/1/households/7/devices").body, "Sleep mat", "Bed", `href="/u/1/households/7/sleep/5"`)
	res = fs.get("/u/1/households/7/sleep/5")
	if res.code != http.StatusOK {
		t.Fatalf("mat page: %d %s", res.code, res.body)
	}
	contains(t, res.body, "Sleep data is sensitive health data", "Bed", "Sleeper mapping", `action="/u/1/households/7/sleep/5/sleeper"`,
		"Unassigned nights", `action="/u/1/households/7/sleep/5/unassigned/claim"`,
		`action="/u/1/households/7/sleep/5/unassigned/delete"`, `action="/u/1/households/7/sleep/5"`, `name="sleep_from"`, `name="sleep_to"`)
	// A refused range is said on the mat's page, which stays.
	res = fs.get("/u/1/households/7/sleep/5?sleep_from=2026-03-02&sleep_to=2026-01-01")
	contains(t, res.body, "The start date must be before or on the end date.", "Sleeper mapping")
	res = fs.get("/u/1/households/7/sleep/5?sleep_from=2026-01-01&sleep_to=2026-03-01")
	contains(t, res.body, "The range can cover at most 31 days.", "Sleeper mapping")
	for _, p := range []string{"/u/1/households/7/sleep/6", "/u/1/households/7/sleep/0", "/u/1/households/7/sleep/-1", "/u/1/households/7/sleep/x", "/u/2/households/7/sleep/5"} {
		if res := fs.get(p); res.code != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.code)
		}
	}
	// A mistake in the settings stays on the mat's page, and so does every other change but removal.
	const mat = "/u/1/households/7/sleep/5"
	if res = fs.post(mat+"/settings", v("mm", "maybe")); !strings.HasPrefix(res.header.Get("Location"), mat+"?msg=") {
		t.Errorf("settings mistake: %d %q", res.code, res.header.Get("Location"))
	}
	fs.fail(answering(200, `{"message":"Done it."}`), "DELETE", "/users/1/households/7/sleep/5")
	if res = fs.post(mat+"/delete", nil); !flashed(res, "/u/1/households/7/devices", "Done+it.") {
		t.Errorf("removed mat: %d %q", res.code, res.header.Get("Location"))
	}
	fs.fail(answering(200, `{"refused":true,"message":"Not so."}`), "DELETE", "/users/1/households/7/sleep/5")
	if res = fs.post(mat+"/delete", nil); !flashed(res, mat, "Not+so.") {
		t.Errorf("refused removal: %d %q", res.code, res.header.Get("Location"))
	}
	fs.fail(answering(403, `{"code":"step_up_required","error":"enter a verification code first"}`), "DELETE", "/users/1/households/7/sleep/5")
	if res = fs.post(mat+"/delete", nil); res.header.Get("Location") != "/u/1/households/7/verify?back=sleep&device=5" {
		t.Errorf("step-up: %d %q", res.code, res.header.Get("Location"))
	}
	fs.fail(serverError, "GET", "/users/1/households/7/sleep")
	for _, p := range []string{mat, "/u/1/households/7", "/u/1/households/7/devices"} {
		if res := fs.get(p); res.code != http.StatusServiceUnavailable {
			t.Errorf("%s: %d", p, res.code)
		}
	}
	fs.fail(answering(400, `{"code":"invalid","error":"Sleep is off."}`), "GET", "/users/1/households/7/sleep")
	contains(t, fs.get(mat).body, "Sleep is off.")
}

func TestTheSleepPagesPlayTheSnoringClips(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, `{"days":30,"state":"asleep","state_since":"2026-03-01T22:00:00Z","nights":[]}`), "GET", "/users/1/sleep")
	fs.fail(answering(200, `{"items":[{"id":4,"clip_id":"c","start":"2026-03-01T23:00:00Z","duration_ms":4000,"size":65580,"aborted":true},`+
		`{"id":5,"clip_id":"d","start":"2026-03-01T23:30:00Z","duration_ms":500,"size":44}]}`), "GET", "/users/1/sleep/clips")
	res := fs.get("/u/1/sleep")
	contains(t, res.body, "Snoring clips", `<audio controls preload="none" src="/u/1/sleep/clips/4"></audio>`,
		`href="/u/1/sleep/clips/4?download=1"`, "64.0 KiB", "4.0 s", "500 ms", "44 B", "cut short", "Asleep")
	if csp := res.header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("policy: %q", csp)
	}

	fs.fail(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("Accept-Ranges", "bytes")
		if r.Header.Get("Range") == "bytes=0-3" {
			w.Header().Set("Content-Range", "bytes 0-3/8")
			w.WriteHeader(http.StatusPartialContent)
			w.Write([]byte("RIFF"))
			return
		}
		w.Write([]byte("RIFFdata"))
	}, "GET", "/users/1/sleep/clips/4")
	res = fs.get("/u/1/sleep/clips/4")
	if res.code != 200 || res.body != "RIFFdata" || res.header.Get("Content-Type") != "audio/wav" ||
		res.header.Get("Cache-Control") != "no-store" || res.header.Get("Content-Disposition") != "" {
		t.Errorf("audio: %d %v", res.code, res.header)
	}
	res = fs.get("/u/1/sleep/clips/4?download=1")
	if res.header.Get("Content-Disposition") != "attachment; filename=sleep-clip-4.wav" {
		t.Errorf("download: %v", res.header)
	}
	req, _ := http.NewRequest("GET", fs.web.URL+"/u/1/sleep/clips/4", nil)
	req.Header.Set("Range", "bytes=0-3")
	res = fs.do(req)
	if res.code != http.StatusPartialContent || res.body != "RIFF" || res.header.Get("Content-Range") != "bytes 0-3/8" {
		t.Errorf("range: %d %v", res.code, res.header)
	}

	for name, tc := range map[string]struct {
		backend faultFn
		want    int
	}{
		"not mine":     {answering(404, `{"code":"not_found","message":"not found"}`), 404},
		"signed out":   {answering(401, `{"code":"unauthorized","message":"sign in first"}`), 401},
		"unreadable":   {answering(403, `not json`), 403},
		"backend down": {serverError, 503},
		"cut off":      {cutOff, 503},
		"no type": {func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte("RIFFdata"))
		}, 200},
		"short body": {func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "audio/wav")
			w.Header().Set("Content-Length", "10")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("RIFF"))
		}, 200},
		"bad range": {func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Content-Range", "bytes */8")
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			w.Write([]byte("invalid range"))
		}, 416},
	} {
		fs.fail(tc.backend, "GET", "/users/1/sleep/clips/4")
		if res := fs.get("/u/1/sleep/clips/4"); res.code != tc.want {
			t.Errorf("%s: %d, want %d", name, res.code, tc.want)
		} else if name == "no type" && res.header.Get("Content-Type") != "audio/wav" {
			t.Errorf("no type: %v", res.header)
		}
	}
	for _, path := range []string{"/u/1/sleep/clips/x", "/u/2/sleep/clips/4"} {
		if res := fs.get(path); res.code != 404 {
			t.Errorf("%s: %d", path, res.code)
		}
	}
	fs.fail(serverError, "GET", "/users/1/sleep/clips")
	if res := fs.get("/u/1/sleep"); res.code != 503 {
		t.Errorf("sleep page without clips: %d", res.code)
	}
	fs.fail(answering(200, `{"start":"2026-03-01T23:00:00Z","end":"2026-03-02T07:00:00Z","kind":"night"}`), "GET", "/users/1/sleep/nights/1772406000")
	if res := fs.get("/u/1/sleep/night/1772406000"); res.code != 503 {
		t.Errorf("night page without clips: %d", res.code)
	}
	fs.fail(answering(200, `{"items":[]}`), "GET", "/users/1/sleep/clips")
	fs.fail(answering(200, `{"days":1,"nights":[]}`), "GET", "/users/1/sleep")
	if res := fs.get("/u/1/sleep?days=x"); res.code != 200 {
		t.Errorf("non-numeric days: %d", res.code)
	}
}
