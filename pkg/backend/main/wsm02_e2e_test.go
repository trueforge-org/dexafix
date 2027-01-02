package mainbackend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scalegateway "github.com/trueforge-org/dexafix/pkg/withings/gateway"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matgateway "github.com/trueforge-org/dexafix/pkg/withings/wsm02/gateway"
	p "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	matsim "github.com/trueforge-org/dexafix/pkg/withings/wsm02/sim"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

// The Sleep mat's end-to-end tests: a simulated mat that does not import the protocol package
// speaks to a real gateway over TCP, the gateway reaches the real api door, and the result is read
// back through the internal routes the Sleep pages use.

const e2eMatMAC = "00:11:22:aa:bb:cc"

func e2eMatGateway(t *testing.T, ctx context.Context, api http.Handler, matClient *matapi.Client) *scalegateway.Service {
	t.Helper()
	old := scalegateway.ConfigEvery
	scalegateway.ConfigEvery = 10 * time.Millisecond
	t.Cleanup(func() { scalegateway.ConfigEvery = old })
	gw, err := scalegateway.Start(ctx, scaleapi.InProcess(api, matDoor), scalegateway.StartOptions{
		Listen: "127.0.0.1:0", Version: "test", Sites: []scalegateway.Site{matgateway.Mount(matClient)},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gw.Close)
	deadline := time.Now().Add(5 * time.Second)
	for gw.G.Ready(ctx) != nil {
		if time.Now().After(deadline) {
			t.Fatal("the gateway never got its settings")
		}
		time.Sleep(2 * time.Millisecond)
	}
	return gw
}

// e2eMatPost sends one mat request over HTTP, as a firmware-like client does, with the Host of the
// mat or another site on the gateway.
func e2eMatPost(t *testing.T, addr, host, path, form string) (int, string, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+addr+path, strings.NewReader(form))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	// A fresh connection per request: the gateway may close after a reply that still says keep-alive.
	req.Close = true
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=utf-8")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header.Get("Content-Type"), raw
}

func e2eEnvelopeStatus(t *testing.T, raw []byte) int {
	t.Helper()
	var env struct {
		Status *int `json:"status"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || env.Status == nil {
		t.Fatalf("not a mat answer: %q", raw)
	}
	return *env.Status
}

func e2eDeviceResult(t *testing.T, g *rig, method, path string, body any, cookie *http.Cookie) apiclient.DeviceResult {
	t.Helper()
	rep := g.do(method, path, body, cookie)
	if rep.Code != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, path, rep.Code, rep.body())
	}
	var res apiclient.DeviceResult
	rep.decode(t, &res)
	return res
}

func e2eFindNight(nights []apiclient.SleepNightSummary, start time.Time) *apiclient.SleepNightSummary {
	for i := range nights {
		if nights[i].Start.Equal(start.UTC()) {
			return &nights[i]
		}
	}
	return nil
}

func e2eSleepQuery(from, to time.Time) string {
	q := url.Values{}
	q.Set("from", from.UTC().Format(time.RFC3339))
	q.Set("to", to.UTC().Format(time.RFC3339))
	return q.Encode()
}

func e2eNightRow(wire int64, at time.Time, stage, hr int) matsim.DetailRow {
	return matsim.DetailRow{
		UserID: wire, StartTime: at.Unix(), Stage: stage, StageBeforeRewrite: 1, StillAwake: 0,
		HRTenths: hr, RRTenths: 140, Snoring: 0, Gain: 255, Pressure: 4080,
		MCUTenths: 291, MicRMS: 710, Breathing: 95, AHI: 2, SDNN: 60, RMSSD: 50,
		AFib: -3, Movement: 6, HRVQuality: 90,
	}
}

func TestASimulatedMatWalksTheWholeNightThroughTheGatewayIntoTheSleepPages(t *testing.T) {
	g, mats := newSleepRig(t)
	ctx := t.Context()
	for name, value := range map[string]string{settingWSM02Enabled: valueEnabled, settingWSM02Host: matsim.DefaultHost} {
		if err := g.st.PutSetting(ctx, name, value); err != nil {
			t.Fatal(err)
		}
	}
	g.b.SetYowSecrets(matDoor)
	if err := g.b.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}

	aliceID, alice := g.signUp("alice")
	bobID, bob := g.signUp("bob")
	carolID, _ := g.signUp("carol")
	dev, hid := sleepHome(t, g, mats, aliceID, bobID)
	now := time.Now().UTC().Truncate(time.Minute)
	nightStart := now.Add(-12 * time.Hour)
	nightEnd := nightStart.Add(180 * time.Minute)
	unassignedStart := now.Add(-6 * time.Hour)
	switchAt := now.Add(-7 * time.Hour)
	sleeperURL := fmt.Sprintf("/users/%d/households/%d/sleep/%d/sleeper", aliceID, hid, dev.ID)
	householdSleepURL := fmt.Sprintf("/users/%d/households/%d/sleep", aliceID, hid)
	claimURL := fmt.Sprintf("/users/%d/households/%d/sleep/%d/unassigned/claim", aliceID, hid, dev.ID)

	if res := e2eDeviceResult(t, g, "POST", sleeperURL, apiclient.SleepSleeperForm{UserID: aliceID, From: now.Add(-4 * 24 * time.Hour)}, alice); res.Refused {
		t.Fatalf("map alice: %+v", res)
	}
	rows, err := mats.Sleepers(ctx, dev.ID)
	if err != nil || len(rows) != 1 || rows[0].UserID != aliceID || rows[0].WireID != 1 || !rows[0].ValidUntil.IsZero() {
		t.Fatalf("alice sleeper mapping: %+v %v", rows, err)
	}
	wireAlice := int64(rows[0].WireID)

	api := g.b.InternalHandler()
	gw := e2eMatGateway(t, ctx, api, matapi.InProcess(api, matDoor))
	mat, err := matsim.New(e2eMatMAC, matSecret)
	if err != nil {
		t.Fatal(err)
	}
	client, err := mat.NewClient(gw.Addrs()[0].String(), matsim.ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	var csvRows []matsim.DetailRow
	for i := 0; i < 180; i++ {
		if i == 61 {
			continue // the live minute of this minute stays
		}
		hr := 600
		if i == 10 {
			hr = 612 // the CSV detail replaces the live minute of this minute
		}
		csvRows = append(csvRows, e2eNightRow(wireAlice, nightStart.Add(time.Duration(i)*time.Minute), 2, hr))
	}
	for i := 0; i < 10; i++ {
		csvRows = append(csvRows, e2eNightRow(999, unassignedStart.Add(time.Duration(i)*time.Minute), 1, 550))
	}
	duplicate := csvRows[20]
	summary := &matsim.SummaryData{
		StartDate: nightStart.Unix(), EndDate: nightEnd.Unix(), Awake: 5, SleepDeep: 10000,
		Completed: 1, ApneaMedicalResult: 1.5, AHIAsleepSum: 3,
	}
	activity := &matsim.ActivityData{WakeupCount: 2, HRAverage: 58.5, Snoring: 120, ApneaActivated: true, ApneaHypopneaIndex: 1.25}

	res, err := mat.Run(ctx, client, matsim.Scenario{Name: "night", Steps: []matsim.Step{
		{Kind: matsim.StepProbe},
		{Kind: matsim.StepLogin, WrongSecret: true},
		{Kind: matsim.StepLogin},
		{Kind: matsim.StepLive, Live: []matsim.LiveSample{
			{Time: nightStart.Add(10 * time.Minute).Unix(), Stage: 1, HR: 60, RR: 14},
			{Time: nightStart.Add(61 * time.Minute).Unix(), Stage: 1, HR: 58, RR: 15},
		}},
		{Kind: matsim.StepCSV, CSV: csvRows, Chunked: true},
		{Kind: matsim.StepCSV, CSV: []matsim.DetailRow{duplicate}},
		{Kind: matsim.StepSummary, Summary: summary},
		{Kind: matsim.StepActivity, Activity: &matsim.ActivityStep{
			Model: 63, Subcategory: 1, StartDate: nightStart.Unix(), EndDate: nightEnd.Unix(), Completed: 1,
			SnoringEnabled: 1, DebugData: `{"snoringepisodecount":2}`, Data: activity,
		}},
		{Kind: matsim.StepActivity, Activity: &matsim.ActivityStep{
			Update: true, Model: 63, StartDate: nightStart.Unix(), EndDate: nightEnd.Unix(), Completed: 1,
			Data: &matsim.ActivityData{WakeupCount: 3},
		}},
		{Kind: matsim.StepEvent, Event: &matsim.EventStep{Type: 76, Epoch: nightStart.Add(30 * time.Minute).Unix(), Data: `{"a":1}`}},
		{Kind: matsim.StepDelete},
	}})
	if err != nil || res.Err() != nil {
		t.Fatalf("simulated mat: %v / %v", err, res.Err())
	}
	if res.ActivityID != nightStart.Unix() || res.SessionID == "" || len(res.SessionID) > p.MaxSessionID || client.Dials != 1 {
		t.Fatalf("result %+v dials=%d", res, client.Dials)
	}
	if _, err := mats.Session(ctx, hashToken(res.SessionID), time.Now().UTC()); !errors.Is(err, matstore.ErrNotFound) {
		t.Fatalf("deleted session still exists: %v", err)
	}
	code, ct, raw := e2eMatPost(t, gw.Addrs()[0].String(), matsim.DefaultHost, p.PathDevice, "sessionid="+url.QueryEscape(res.SessionID))
	if code != http.StatusOK || !strings.Contains(ct, "application/json") || e2eEnvelopeStatus(t, raw) != p.StatusLoginAgain {
		t.Fatalf("deleted session at the gateway: %d %s %s", code, ct, raw)
	}

	d, err := mats.DeviceByID(ctx, dev.ID)
	if err != nil || d.State != matstore.StateActive || d.Firmware != matsim.DefaultFirmware || d.LastSecure || d.LastUploadAt.IsZero() {
		t.Fatalf("mat after login and upload: %+v %v", d, err)
	}

	aliceUser, err := g.st.GetUser(ctx, aliceID)
	if err != nil {
		t.Fatal(err)
	}
	ms, err := g.b.body.SleepMinutes(ctx, aliceUser, nightStart.Add(-time.Hour), nightEnd.Add(time.Hour))
	if err != nil || len(ms) != 180 {
		t.Fatalf("assigned minutes: %d %v", len(ms), err)
	}
	byAt := map[int64]models.SleepMinute{}
	details := 0
	for _, m := range ms {
		byAt[m.At] = m
		if m.Detail {
			details++
		}
	}
	if details != 179 {
		t.Fatalf("detail minutes: %d, want the 179 CSV minutes", details)
	}
	if m, ok := byAt[nightStart.Add(10*time.Minute).Unix()]; !ok || !m.Detail || m.Stage == nil || *m.Stage != 2 ||
		m.HRTenths == nil || *m.HRTenths != 612 || m.AFib == nil || *m.AFib != -3 || m.MCUTempTenths == nil ||
		*m.MCUTempTenths != 291 || m.MicRMS == nil || *m.MicRMS != 710 {
		t.Fatalf("CSV detail did not replace the live minute: %+v", m)
	}
	if m, ok := byAt[nightStart.Add(61*time.Minute).Unix()]; !ok || m.Detail || m.Stage == nil || *m.Stage != 1 ||
		m.HRTenths == nil || *m.HRTenths != 580 {
		t.Fatalf("live minute did not stay: %+v", m)
	}
	recs, err := g.b.body.SleepRecords(ctx, aliceUser, nightStart.Add(-time.Hour), nightEnd.Add(time.Hour))
	if err != nil || len(recs) != 2 {
		t.Fatalf("records: %d %v", len(recs), err)
	}
	rawByKind := map[string]string{}
	for _, r := range recs {
		rawByKind[r.Kind] = string(r.Raw)
		if r.ExternalID != fmt.Sprint(nightStart.Unix()) {
			t.Fatalf("record external id %q", r.ExternalID)
		}
	}
	if !strings.Contains(rawByKind[models.SleepRecordSummary], "apnea_medical_result") ||
		!strings.Contains(rawByKind[models.SleepRecordActivity], `"wakeupcount":3`) {
		t.Fatalf("records raw: %+v", rawByKind)
	}
	spans, err := g.b.body.UnassignedSleep(ctx, bodyapi.DeviceRef(dev.ID), unassignedStart.Add(-time.Hour), unassignedStart.Add(time.Hour))
	unassignedMinutes := 0
	for _, sp := range spans {
		unassignedMinutes += sp.Count
	}
	if err != nil || unassignedMinutes != 10 {
		t.Fatalf("unassigned minutes: %d %v", unassignedMinutes, err)
	}

	// The Sleep pages: the night and its detail belong to alice, with the mat's label as source.
	rep := g.do("GET", fmt.Sprintf("/users/%d/sleep?days=7", aliceID), nil, alice)
	if rep.Code != http.StatusOK {
		t.Fatalf("alice sleep page: %d %s", rep.Code, rep.body())
	}
	var ov apiclient.SleepOverview
	rep.decode(t, &ov)
	night := e2eFindNight(ov.Nights, nightStart)
	if night == nil || night.Kind != "night" || night.Source != "Sleep mat (Bed)" || night.AsleepMinutes != 180 ||
		night.InBedMinutes != 180 || night.HR == nil || night.HR.Minutes != 180 || night.HR.Avg < 55 || night.HR.Avg > 65 ||
		night.SleepScore.Value == nil {
		t.Fatalf("alice night summary: %+v", night)
	}
	if e2eFindNight(ov.Nights, unassignedStart) != nil {
		t.Fatal("unassigned minutes appeared in alice's nights")
	}
	rep = g.do("GET", fmt.Sprintf("/users/%d/sleep/nights/%d", aliceID, nightStart.Unix()), nil, alice)
	if rep.Code != http.StatusOK {
		t.Fatalf("alice night detail: %d %s", rep.Code, rep.body())
	}
	var detail apiclient.SleepNightDetail
	rep.decode(t, &detail)
	if detail.Source != "Sleep mat (Bed)" || len(detail.Minutes) != 180 || len(detail.Records) != 2 {
		t.Fatalf("detail source=%q minutes=%d records=%d", detail.Source, len(detail.Minutes), len(detail.Records))
	}
	dByAt := map[int64]models.SleepMinute{}
	for _, m := range detail.Minutes {
		dByAt[m.At] = m
	}
	if m := dByAt[nightStart.Add(10*time.Minute).Unix()]; !m.Detail || m.HRTenths == nil || *m.HRTenths != 612 {
		t.Fatalf("detail CSV minute: %+v", m)
	}
	if m := dByAt[nightStart.Add(61*time.Minute).Unix()]; m.Detail || m.HRTenths == nil || *m.HRTenths != 580 {
		t.Fatalf("detail live minute: %+v", m)
	}

	// Sleep data has its own source and does not feed the scale readings.
	readings, _, err := g.b.body.Readings(ctx, aliceUser, bodyapi.Page{})
	if err != nil || len(readings) != 0 {
		t.Fatalf("sleep uploads reached the scale readings: %d %v", len(readings), err)
	}
	if models.WithingsFamily(models.SourceWSM02) {
		t.Fatal("the Sleep mat source was added to the Withings family")
	}

	// The owner's household page shows the unassigned minutes and only the owner may list them.
	q := e2eSleepQuery(unassignedStart.Add(-time.Hour), unassignedStart.Add(time.Hour))
	rep = g.do("GET", householdSleepURL+"?"+q, nil, alice)
	if rep.Code != http.StatusOK {
		t.Fatalf("household sleep page: %d %s", rep.Code, rep.body())
	}
	var page apiclient.SleepDevicesPage
	rep.decode(t, &page)
	if len(page.Devices) != 1 || len(page.Devices[0].Unassigned) != 1 ||
		page.Devices[0].Unassigned[0].Minutes != 10 || !page.Devices[0].Unassigned[0].From.Equal(unassignedStart) {
		t.Fatalf("household unassigned nights: %+v", page)
	}
	bobHouseholdURL := fmt.Sprintf("/users/%d/households/%d/sleep", bobID, hid)
	if rep := g.do("GET", bobHouseholdURL+"?"+q, nil, bob); rep.Code != http.StatusForbidden {
		t.Fatalf("a member listed the owner's unassigned nights: %d %s", rep.Code, rep.body())
	}

	// Sleepers: only an active member of the household, and a claim needs consent covering the night.
	if res := e2eDeviceResult(t, g, "POST", sleeperURL, apiclient.SleepSleeperForm{UserID: carolID}, alice); !res.Refused || !strings.Contains(res.Message, "active member") {
		t.Fatalf("map a non-member: %+v", res)
	}
	claimRange := apiclient.SleepUnassignedForm{From: unassignedStart, To: unassignedStart.Add(10 * time.Minute), ToUserID: bobID}
	if res := e2eDeviceResult(t, g, "POST", claimURL, claimRange, alice); !res.Refused || !strings.Contains(res.Message, "Map this mat") {
		t.Fatalf("claim without bob's consent: %+v", res)
	}
	if res := e2eDeviceResult(t, g, "POST", sleeperURL, apiclient.SleepSleeperForm{UserID: bobID, From: switchAt}, alice); res.Refused {
		t.Fatalf("map bob: %+v", res)
	}
	rows, err = mats.Sleepers(ctx, dev.ID)
	if err != nil || len(rows) != 2 || rows[0].UserID != aliceID || rows[0].ValidUntil.IsZero() || !rows[0].ValidUntil.Equal(switchAt) ||
		rows[1].UserID != bobID || !rows[1].ValidUntil.IsZero() || rows[1].WireID != int(wireAlice)+1 {
		t.Fatalf("sleeper change: %+v %v", rows, err)
	}
	wireBob := int64(rows[1].WireID)
	if res := e2eDeviceResult(t, g, "POST", claimURL, claimRange, alice); res.Refused {
		t.Fatalf("claim with bob's consent: %+v", res)
	}
	spans, err = g.b.body.UnassignedSleep(ctx, bodyapi.DeviceRef(dev.ID), unassignedStart.Add(-time.Hour), unassignedStart.Add(time.Hour))
	if err != nil || len(spans) != 0 {
		t.Fatalf("unassigned after claim: %+v %v", spans, err)
	}
	bobUser, err := g.st.GetUser(ctx, bobID)
	if err != nil {
		t.Fatal(err)
	}
	bobMinutes, err := g.b.body.SleepMinutes(ctx, bobUser, unassignedStart.Add(-time.Hour), unassignedStart.Add(time.Hour))
	if err != nil || len(bobMinutes) != 10 {
		t.Fatalf("bob minutes after claim: %d %v", len(bobMinutes), err)
	}

	// A new login names bob with the new wire id; a late upload with the old wire id still goes to
	// alice for the time it covered and stays unassigned after it.
	lateRow := e2eNightRow(wireAlice, nightStart.Add(61*time.Minute), 2, 613)
	strayRow := e2eNightRow(wireAlice, now.Add(-3*time.Hour), 1, 500)
	res2, err := mat.Run(ctx, client, matsim.Scenario{Name: "relogin", Steps: []matsim.Step{
		{Kind: matsim.StepLogin},
		{Kind: matsim.StepLive, Live: []matsim.LiveSample{{Time: now.Add(-2 * time.Hour).Unix(), Stage: 1, HR: 55, RR: 13}}},
		{Kind: matsim.StepCSV, CSV: []matsim.DetailRow{lateRow, strayRow}, Chunked: true},
	}})
	if err != nil || res2.Err() != nil {
		t.Fatalf("relogin as bob: %v / %v", err, res2.Err())
	}
	ms, _ = g.b.body.SleepMinutes(ctx, aliceUser, nightStart.Add(-time.Hour), nightEnd.Add(time.Hour))
	for _, m := range ms {
		if m.At == lateRow.StartTime {
			if !m.Detail || m.HRTenths == nil || *m.HRTenths != 613 {
				t.Fatalf("late upload with alice's old wire id did not reach alice: %+v", m)
			}
		}
	}
	if n := len(ms); n != 180 {
		t.Fatalf("alice minutes after late upload: %d", n)
	}
	bobMinutes, err = g.b.body.SleepMinutes(ctx, bobUser, now.Add(-3*time.Hour), now.Add(-time.Hour))
	if err != nil || len(bobMinutes) != 1 || bobMinutes[0].At != now.Add(-2*time.Hour).Unix() ||
		bobMinutes[0].HRTenths == nil || *bobMinutes[0].HRTenths != 550 {
		t.Fatalf("bob live minute after relogin (wire %d): %+v %v", wireBob, bobMinutes, err)
	}
	spans, err = g.b.body.UnassignedSleep(ctx, bodyapi.DeviceRef(dev.ID), now.Add(-4*time.Hour), now.Add(-2*time.Hour))
	unassignedMinutes = 0
	for _, sp := range spans {
		unassignedMinutes += sp.Count
	}
	if err != nil || unassignedMinutes != 1 {
		t.Fatalf("late upload after alice's mapping: %d %v", unassignedMinutes, err)
	}

	// Both people's pages show only their own nights, with the source label from their mapping.
	rep = g.do("GET", fmt.Sprintf("/users/%d/sleep?days=7", bobID), nil, bob)
	if rep.Code != http.StatusOK {
		t.Fatalf("bob sleep page: %d %s", rep.Code, rep.body())
	}
	var bov apiclient.SleepOverview
	rep.decode(t, &bov)
	claimed := e2eFindNight(bov.Nights, unassignedStart)
	if claimed == nil || claimed.Kind != "nap" || claimed.Source != "Sleep mat (Bed)" || claimed.AsleepMinutes != 10 {
		t.Fatalf("bob claimed night: %+v (all %+v)", claimed, bov.Nights)
	}
	rep = g.do("GET", fmt.Sprintf("/users/%d/sleep/nights/%d", bobID, unassignedStart.Unix()), nil, bob)
	if rep.Code != http.StatusOK {
		t.Fatalf("bob night detail: %d %s", rep.Code, rep.body())
	}
	var bdetail apiclient.SleepNightDetail
	rep.decode(t, &bdetail)
	if bdetail.Source != "Sleep mat (Bed)" || len(bdetail.Minutes) != 10 {
		t.Fatalf("bob night detail: source=%q minutes=%d", bdetail.Source, len(bdetail.Minutes))
	}
	rep = g.do("GET", fmt.Sprintf("/users/%d/sleep?days=7", aliceID), nil, alice)
	rep.decode(t, &ov)
	if e2eFindNight(ov.Nights, unassignedStart) != nil {
		t.Fatal("bob's claimed night appeared in alice's page")
	}

	// The administrator sees the mat, its firmware and both sleeper mappings.
	if err := g.st.SetUserRole(ctx, aliceID, models.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	rep = g.do("GET", "/admin/sleep", nil, alice)
	if rep.Code != http.StatusOK {
		t.Fatalf("admin sleep page: %d %s", rep.Code, rep.body())
	}
	var adminPage apiclient.SleepDevicesPage
	rep.decode(t, &adminPage)
	if len(adminPage.Devices) != 1 {
		t.Fatalf("admin devices: %d", len(adminPage.Devices))
	}
	ad := adminPage.Devices[0]
	if ad.DeviceID != dev.ID || ad.MAC != matMAC || ad.Label != "Bed" || ad.Household != "Home" || ad.HouseholdID != hid ||
		ad.State != matstore.StateActive || ad.Firmware != matsim.DefaultFirmware || ad.LastSecure || ad.LastSeen == nil ||
		ad.LastUpload == nil || len(ad.Sleepers) != 2 {
		t.Fatalf("admin mat view: %+v", ad)
	}
	if ad.Sleepers[0].UserID != aliceID || ad.Sleepers[0].ValidUntil == nil ||
		ad.Sleepers[1].UserID != bobID || ad.Sleepers[1].ValidUntil != nil {
		t.Fatalf("admin sleepers: %+v", ad.Sleepers)
	}
}

func TestAnExpiredSessionIsRefusedWith2555AndTheMatLogsInAgain(t *testing.T) {
	g, mats := newSleepRig(t)
	ctx := t.Context()
	for name, value := range map[string]string{settingWSM02Enabled: valueEnabled, settingWSM02Host: matsim.DefaultHost} {
		if err := g.st.PutSetting(ctx, name, value); err != nil {
			t.Fatal(err)
		}
	}
	g.b.SetYowSecrets(matDoor)
	if err := g.b.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	aliceID, _ := g.signUp("alice")
	dev, _ := sleepHome(t, g, mats, aliceID)
	now := time.Now().UTC().Truncate(time.Minute)
	if err := mats.SetSleeper(ctx, dev.ID, aliceID, now.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	expired := false
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == matapi.PathRequest && r.Method == http.MethodPost {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("reading the api request: %v", err)
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			var in matapi.Request
			if json.Unmarshal(body, &in) == nil && in.Kind == p.KindMeasure {
				mu.Lock()
				if !expired {
					expired = true
					past := time.Now().UTC().Add(-time.Minute)
					if _, err := g.st.DB().NewUpdate().Table("wsm02_sessions").Set("expires_at = ?", past).Where("expires_at > ?", past).Exec(ctx); err != nil {
						t.Errorf("expiring the session: %v", err)
					}
				}
				mu.Unlock()
			}
		}
		g.b.InternalHandler().ServeHTTP(w, r)
	})
	apiHandler := g.b.InternalHandler()
	gw := e2eMatGateway(t, ctx, apiHandler, matapi.InProcess(api, matDoor))
	mat, err := matsim.New(e2eMatMAC, matSecret)
	if err != nil {
		t.Fatal(err)
	}
	client, err := mat.NewClient(gw.Addrs()[0].String(), matsim.ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	at := now.Add(-time.Hour).Unix()
	res, err := mat.Run(ctx, client, matsim.Scenario{Name: "expiry", Steps: []matsim.Step{
		{Kind: matsim.StepProbe},
		{Kind: matsim.StepLogin},
		{Kind: matsim.StepLive, Live: []matsim.LiveSample{{Time: at, Stage: 1, HR: 60, RR: 14}}},
	}})
	if err != nil || res.Err() != nil {
		t.Fatalf("simulated mat: %v / %v", err, res.Err())
	}
	if res.Logins != 2 || res.Relogins != 1 {
		t.Fatalf("logins %d relogins %d: %+v", res.Logins, res.Relogins, res.Calls)
	}
	var refused, accepted bool
	for _, c := range res.Calls {
		if c.Path == p.PathMeasure {
			if c.HTTP != http.StatusOK {
				t.Fatalf("measure call HTTP %d", c.HTTP)
			}
			switch c.Status {
			case p.StatusLoginAgain:
				refused = true
			case 0:
				accepted = true
			}
		}
	}
	if !refused || !accepted {
		t.Fatalf("calls %+v, want a 2555 and then an accepted retry", res.Calls)
	}
	u, err := g.st.GetUser(ctx, aliceID)
	if err != nil {
		t.Fatal(err)
	}
	ms, err := g.b.body.SleepMinutes(ctx, u, time.Unix(at, 0).Add(-time.Minute), time.Unix(at, 0).Add(time.Minute))
	if err != nil || len(ms) != 1 {
		t.Fatalf("minute after relogin: %d %v", len(ms), err)
	}
}

type e2eFlakyMatAPI struct {
	next http.Handler
	mu   sync.Mutex
	mode string
}

func (f *e2eFlakyMatAPI) set(mode string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mode = mode
}

func (f *e2eFlakyMatAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == matapi.PathRequest && r.Method == http.MethodPost {
		f.mu.Lock()
		mode := f.mode
		f.mu.Unlock()
		switch mode {
		case "500":
			w.WriteHeader(http.StatusInternalServerError)
			return
		case "401":
			w.WriteHeader(http.StatusUnauthorized)
			return
		case "404":
			w.WriteHeader(http.StatusNotFound)
			return
		case "badjson":
			_, _ = io.WriteString(w, "{")
			return
		case "nobody":
			_, _ = io.WriteString(w, `{"status":200}`)
			return
		case "badstatus":
			_, _ = io.WriteString(w, `{"status":999,"body":"e30="}`)
			return
		}
	}
	f.next.ServeHTTP(w, r)
}

func TestTheGatewayKeepsTheSleepMatSiteToItsHostAndAnswersApiFailuresWith503(t *testing.T) {
	g, mats := newSleepRig(t)
	ctx := t.Context()
	for name, value := range map[string]string{
		settingWSM02Enabled: valueEnabled, settingWSM02Host: matsim.DefaultHost,
		settingYowEnabled: valueEnabled, settingYowHost: "yow.test",
	} {
		if err := g.st.PutSetting(ctx, name, value); err != nil {
			t.Fatal(err)
		}
	}
	g.b.SetYowSecrets(matDoor)
	if err := g.b.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	realAPI := g.b.InternalHandler()
	flaky := &e2eFlakyMatAPI{next: realAPI}
	gw := e2eMatGateway(t, ctx, realAPI, matapi.InProcess(flaky, matDoor))
	addr := gw.Addrs()[0].String()

	matCodes := func() int {
		t.Helper()
		codes, err := mats.LiveCodes(ctx, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		return len(codes)
	}
	before := matCodes()
	code, ct, raw := e2eMatPost(t, addr, matsim.DefaultHost, p.PathOnce, "action=get")
	if code != http.StatusOK || !strings.Contains(ct, "application/json") {
		t.Fatalf("mat host: %d %s %s", code, ct, raw)
	}
	var once struct {
		Status int `json:"status"`
		Body   struct {
			Once string `json:"once"`
		} `json:"body"`
	}
	if err := json.Unmarshal(raw, &once); err != nil || once.Status != 0 || once.Body.Once == "" {
		t.Fatalf("once reply: %s", raw)
	}
	if got := matCodes(); got != before+1 {
		t.Fatalf("mat codes after /once on the mat host: %d, want %d", got, before+1)
	}
	afterMat := matCodes()

	// The scale host handles its own site: a mat path does not issue a mat code there, and a mat
	// route is not the scale gateway's.
	_, _, _ = e2eMatPost(t, addr, "yow.test", p.PathOnce, "action=get")
	if got := matCodes(); got != afterMat {
		t.Fatalf("a request on the scale host issued a mat code: %d, want %d", got, afterMat)
	}
	code, ct, raw = e2eMatPost(t, addr, "yow.test", p.PathMaint, "action=store")
	if code != http.StatusNotFound || strings.Contains(ct, "application/json") || strings.Contains(string(raw), `"status"`) {
		t.Fatalf("mat route on the scale host: %d %s %q", code, ct, raw)
	}
	code, _, _ = e2eMatPost(t, addr, "other.test", p.PathOnce, "action=get")
	if code != http.StatusForbidden {
		t.Fatalf("unknown host: %d", code)
	}
	if got := matCodes(); got != afterMat {
		t.Fatalf("a request on another host issued a mat code: %d, want %d", got, afterMat)
	}
	// Host matching ignores case and the port on the mat site.
	code, _, raw = e2eMatPost(t, addr, "WSM02.TEST:443", p.PathOnce, "action=get")
	if code != http.StatusOK || e2eEnvelopeStatus(t, raw) != 0 {
		t.Fatalf("mat host with port and case: %d %s", code, raw)
	}
	if got := matCodes(); got != afterMat+1 {
		t.Fatalf("mat codes after the uppercase host: %d, want %d", got, afterMat+1)
	}

	// The api checks the host again behind the gateway.
	direct := matapi.InProcess(realAPI, matDoor)
	if _, err := direct.Call(ctx, "wrong-host", matapi.Request{Route: p.PathOnce, Kind: p.KindOnce, Host: "yow.test", ClientAddr: "192.0.2.1"}); err == nil {
		t.Fatal("the api accepted a mat request on the scale host")
	}
	if out, err := direct.Call(ctx, "right-host", matapi.Request{Route: p.PathOnce, Kind: p.KindOnce, Host: "WSM02.TEST:443", ClientAddr: "192.0.2.1"}); err != nil || out.Status != http.StatusOK {
		t.Fatalf("the api refused the mat host with a port: %d %v", out.Status, err)
	}

	// Gateway parse errors are mat JSON, made without calling the api.
	code, ct, raw = e2eMatPost(t, addr, matsim.DefaultHost, p.PathOnce, "action=nope")
	if code != http.StatusBadRequest || !strings.Contains(ct, "application/json") || e2eEnvelopeStatus(t, raw) != http.StatusBadRequest {
		t.Fatalf("an unknown action: %d %s %s", code, ct, raw)
	}
	code, ct, raw = e2eMatPost(t, addr, matsim.DefaultHost, "/cgi-bin/once", "action=get")
	if code != http.StatusNotFound || !strings.Contains(ct, "application/json") || e2eEnvelopeStatus(t, raw) != http.StatusNotFound {
		t.Fatalf("an unknown route: %d %s %s", code, ct, raw)
	}

	for name, mode := range map[string]string{
		"the api answers 500":             "500",
		"the api answers 401":             "401",
		"the api answers 404":             "404",
		"the api answers garbage":         "badjson",
		"the api sends an empty body":     "nobody",
		"the api sends an unknown status": "badstatus",
	} {
		t.Run(name, func(t *testing.T) {
			flaky.set(mode)
			defer flaky.set("")
			code, ct, raw := e2eMatPost(t, addr, matsim.DefaultHost, p.PathOnce, "action=probe")
			if code != http.StatusServiceUnavailable || !strings.Contains(ct, "application/json") || e2eEnvelopeStatus(t, raw) != http.StatusServiceUnavailable {
				t.Fatalf("api %s: %d %s %s", mode, code, ct, raw)
			}
		})
	}
	t.Run("the api is gone", func(t *testing.T) {
		gone := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		base := gone.URL
		gone.Close()
		c, err := matapi.New(base, nil, matDoor)
		if err != nil {
			t.Fatal(err)
		}
		gw2 := e2eMatGateway(t, ctx, realAPI, c)
		code, ct, raw := e2eMatPost(t, gw2.Addrs()[0].String(), matsim.DefaultHost, p.PathOnce, "action=probe")
		if code != http.StatusServiceUnavailable || !strings.Contains(ct, "application/json") || e2eEnvelopeStatus(t, raw) != http.StatusServiceUnavailable {
			t.Fatalf("unreachable api: %d %s %s", code, ct, raw)
		}
	})
}
