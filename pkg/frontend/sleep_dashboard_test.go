package frontend

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

func TestSleepDashboardRendersMatsSharedBedAndSettingsWithoutPartnerLeak(t *testing.T) {
	fs := newFaultStack(t)
	overview := `{"days":7,"state":"away","mats":[{"device_ref":"device:5","label":"Bed",` +
		`"current":true,"state":"away","last_night":{"start":"2026-03-01T23:00:00Z","end":"2026-03-02T07:00:00Z",` +
		`"kind":"night","source":"Sleep mat (Bed)","in_bed_minutes":480,"asleep_minutes":420,"awake_minutes":30,` +
		`"out_of_bed_minutes":10,"unknown_minutes":20,"light_minutes":240,"deep_minutes":90,"rem_minutes":90,` +
		`"sleep_score":{"value":78},"recovery_score":{"value":65},"minutes":[{"at":1772406000,"st":1,"hr":600}]}}],` +
		`"beds":[{"mats":[{"label":"Bed","current":true,"state":"away"},{"label":"Other mat"}],"anyone":null,"both":null}]}`
	fs.fail(answering(200, overview), "GET", "/users/1/sleep")
	res := fs.get("/u/1/sleep")
	if res.code != 200 {
		t.Fatalf("sleep page: %d %s", res.code, res.body)
	}
	contains(t, res.body, "Current sleeper", "Bed now: <strong>Away</strong>", "Last night", "Shared bed",
		"Anyone in bed", "Both in bed", "Other mat", "not shared with you", `mat=device%3A5`)
	if !strings.Contains(res.body, `href="/u/1/sleep/night/1772406000?mat=device%3A5"`) {
		t.Errorf("night detail link missing: %s", res.body)
	}
}

func TestSleepDashboardNightDownloadWritesJSONAttachment(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, `{"start":"2026-03-01T23:00:00Z","end":"2026-03-02T00:00:00Z","kind":"night","source":"Sleep mat (Bed)","device_ref":"device:5"}`), "GET", "/users/1/sleep/nights/1772406000")
	res := fs.get("/u/1/sleep/night/1772406000?download=1")
	if res.code != 200 || !strings.Contains(res.header.Get("Content-Disposition"), `filename="sleep-night-1772406000.json"`) ||
		!strings.Contains(res.body, `"device_ref":"device:5"`) {
		t.Fatalf("download: %d %v %s", res.code, res.header, res.body)
	}
}

func TestSleepSettingsFormParsesSwitchesAndStoresSelectedState(t *testing.T) {
	form := url.Values{"lg": {" nl_NL "}, "mm": {"on"}, "ps": {"off"}, "apnea": {"on"}, "highfreqsync": {""}}
	r := httptest.NewRequest("POST", "/admin/sleep/5/settings", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	in, msg := parseSleepIndForm(r)
	if msg != "" || in.Locale != "nl_NL" || in.MuteMic == nil || !*in.MuteMic ||
		in.Presence == nil || *in.Presence || in.Apnea == nil || !*in.Apnea || in.HighFreqSync != nil {
		t.Fatalf("parsed form: %+v %q", in, msg)
	}
	v := buildSleepIndView(in)
	for _, sw := range v.Switches {
		want := ""
		switch sw.Key {
		case "mm", "apnea":
			want = "on"
		case "ps":
			want = "off"
		}
		if sw.Selected != want {
			t.Errorf("switch %s selected %q, want %q", sw.Key, sw.Selected, want)
		}
	}
	bad := httptest.NewRequest("POST", "/", strings.NewReader("mm=maybe"))
	bad.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if _, msg := parseSleepIndForm(bad); msg == "" {
		t.Fatal("bad switch accepted")
	}
}

func TestSleepDashboardHandlesUnknownOccupancyAndEmptyNight(t *testing.T) {
	u := models.User{ID: 1, Timezone: "UTC"}
	ov := apiclient.SleepOverview{
		Mats: []apiclient.SleepMatSummary{{DeviceRef: "device:5", Label: "Bed", Current: true, State: "in_bed_awake"}},
		Beds: []apiclient.SleepBedSummary{{Mats: []apiclient.SleepMatSummary{{Label: "Bed", Current: true}, {Label: "Other"}}, Anyone: nil, Both: nil}},
	}
	mats, beds := buildSleepDashboard(ov, u)
	if len(mats) != 1 || mats[0].State != "In bed, awake" || mats[0].NightURL != "" || mats[0].LastNight != nil {
		t.Fatalf("mat card: %+v", mats)
	}
	if len(beds) != 1 || beds[0].Anyone != "Unknown" || beds[0].Both != "Unknown" || len(beds[0].Mats) != 2 {
		t.Fatalf("bed card: %+v", beds)
	}
}
