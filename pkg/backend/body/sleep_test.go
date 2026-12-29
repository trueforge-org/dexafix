package bodybackend

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

func (f *faultyStore) PutSleep(ctx context.Context, deviceRef string, userID int64, minutes []models.SleepMinute, records []models.SleepRecord) (store.SleepCounts, error) {
	if err := f.err("PutSleep"); err != nil {
		return store.SleepCounts{}, err
	}
	return f.BodyStore.PutSleep(ctx, deviceRef, userID, minutes, records)
}

func (f *faultyStore) ListSleepMinutes(ctx context.Context, userID int64, from, to time.Time) ([]models.SleepMinute, error) {
	if err := f.err("ListSleepMinutes"); err != nil {
		return nil, err
	}
	return f.BodyStore.ListSleepMinutes(ctx, userID, from, to)
}

func (f *faultyStore) ListSleepRecords(ctx context.Context, userID int64, from, to time.Time) ([]models.SleepRecord, error) {
	if err := f.err("ListSleepRecords"); err != nil {
		return nil, err
	}
	return f.BodyStore.ListSleepRecords(ctx, userID, from, to)
}

func (f *faultyStore) LastSleep(ctx context.Context, userID int64) (models.SleepMinute, error) {
	if err := f.err("LastSleep"); err != nil {
		return models.SleepMinute{}, err
	}
	return f.BodyStore.LastSleep(ctx, userID)
}

func (f *faultyStore) ListUnassignedSleepSpans(ctx context.Context, deviceRef string, from, to time.Time) ([]models.SleepSpan, error) {
	if err := f.err("ListUnassignedSleepSpans"); err != nil {
		return nil, err
	}
	return f.BodyStore.ListUnassignedSleepSpans(ctx, deviceRef, from, to)
}

func (f *faultyStore) ClaimSleep(ctx context.Context, deviceRef string, from, to time.Time, toUserID int64) (store.SleepCounts, error) {
	if err := f.err("ClaimSleep"); err != nil {
		return store.SleepCounts{}, err
	}
	return f.BodyStore.ClaimSleep(ctx, deviceRef, from, to, toUserID)
}

func (f *faultyStore) DeleteUnassignedSleep(ctx context.Context, deviceRef string, from, to time.Time) (store.SleepCounts, error) {
	if err := f.err("DeleteUnassignedSleep"); err != nil {
		return store.SleepCounts{}, err
	}
	return f.BodyStore.DeleteUnassignedSleep(ctx, deviceRef, from, to)
}

func (f *faultyStore) PurgeUnassignedSleep(ctx context.Context, cutoff time.Time) (int, error) {
	if err := f.err("PurgeUnassignedSleep"); err != nil {
		return 0, err
	}
	return f.BodyStore.PurgeUnassignedSleep(ctx, cutoff)
}

func sleepMin(at time.Time, detail bool, hr int) models.SleepMinute {
	v := hr
	return models.SleepMinute{At: at.Unix(), Detail: detail, HRTenths: &v, Stage: ip(2)}
}

func sleepRec(kind, id string, start time.Time, raw string) models.SleepRecord {
	return models.SleepRecord{Kind: kind, ExternalID: id, Start: start, End: start.Add(8 * time.Hour), Raw: []byte(raw)}
}

func sleepQuery(from, to time.Time) string {
	return url.Values{
		"from": {from.UTC().Format(time.RFC3339Nano)},
		"to":   {to.UTC().Format(time.RFC3339Nano)},
	}.Encode()
}

func sleepPutBody(device, target string, minutes, records string) string {
	t := ""
	if target != "" {
		t = `,"target_user":` + target
	}
	return `{"device_ref":"` + device + `"` + t + `,"minutes":[` + minutes + `],"records":[` + records + `]}`
}

func (r *rig) sleepCall(t *testing.T, method, path, primary, target, body string) answer {
	t.Helper()
	h := map[string]string{bodyapi.HeaderSecret: testSecret, bodyapi.HeaderToken: primary}
	if target != "" {
		h[bodyapi.HeaderTargetToken] = target
	}
	req, err := http.NewRequest(method, r.ts.URL+bodyapi.Prefix+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range h {
		req.Header.Set(k, v)
	}
	resp, err := r.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	a := answer{status: resp.StatusCode}
	raw := make([]byte, 4096)
	n, _ := resp.Body.Read(raw)
	a.raw = string(raw[:n])
	return a
}

func TestSleepCallsRequireTheRightSecretScopeDeviceAndTarget(t *testing.T) {
	r := newRig(t)
	a, b := r.users[0], r.users[1]
	from, to := day(0), day(1)
	q := sleepQuery(from, to)
	dev := testDev
	devSleep := r.devToken(0, bodyapi.ScopeDeviceSleep, dev)
	userRead := r.token(a.ID, bodyapi.ScopeRead)
	userWrite := r.token(a.ID, bodyapi.ScopeWrite)
	writeB := r.token(b.ID, bodyapi.ScopeWrite)
	putBody := sleepPutBody(dev, "", `{"at":`+fmt.Sprint(day(0).Unix())+`}`, "")
	claimFrom, claimTo := day(10), day(11)
	claimBody := `{"from":"` + claimFrom.Format(time.RFC3339Nano) + `","to":"` + claimTo.Format(time.RFC3339Nano) + `"}`

	for name, tc := range map[string]struct {
		method, path string
		secret       bool
		primary      string
		target       string
		body         string
		want         int
	}{
		"user minutes without secret":      {"GET", "/users/" + itoa(a.ID) + "/sleep/minutes?" + q, false, userRead, "", "", 401},
		"user minutes without token":       {"GET", "/users/" + itoa(a.ID) + "/sleep/minutes?" + q, true, "", "", "", 401},
		"user minutes of another user":     {"GET", "/users/" + itoa(b.ID) + "/sleep/minutes?" + q, true, userRead, "", "", 403},
		"user minutes with a device token": {"GET", "/users/" + itoa(a.ID) + "/sleep/minutes?" + q, true, devSleep, "", "", 403},
		"user minutes of own user":         {"GET", "/users/" + itoa(a.ID) + "/sleep/minutes?" + q, true, userRead, "", "", 200},
		"user minutes bad from":            {"GET", "/users/" + itoa(a.ID) + "/sleep/minutes?from=x&to=" + to.Format(time.RFC3339Nano), true, userRead, "", "", 400},
		"user records bad to":              {"GET", "/users/" + itoa(a.ID) + "/sleep/records?from=" + from.Format(time.RFC3339Nano) + "&to=x", true, userRead, "", "", 400},
		"user records from after to":       {"GET", "/users/" + itoa(a.ID) + "/sleep/records?" + sleepQuery(to, from), true, userRead, "", "", 400},
		"user minutes window too long":     {"GET", "/users/" + itoa(a.ID) + "/sleep/minutes?" + sleepQuery(from, from.AddDate(0, 0, 32)), true, userRead, "", "", 400},
		"user last another user":           {"GET", "/users/" + itoa(b.ID) + "/sleep/last", true, userRead, "", "", 403},
		"user last own":                    {"GET", "/users/" + itoa(a.ID) + "/sleep/last", true, userRead, "", "", 404},
		"put no secret":                    {"POST", "/devices/" + dev + "/sleep", false, devSleep, "", putBody, 401},
		"put garbage token":                {"POST", "/devices/" + dev + "/sleep", true, "x.y", "", putBody, 401},
		"put ranked admin token":           {"POST", "/devices/" + dev + "/sleep", true, r.token(0, bodyapi.ScopeAdmin), "", putBody, 403},
		"put the other device scope":       {"POST", "/devices/" + dev + "/sleep", true, r.devToken(0, bodyapi.ScopeDeviceUnattributed, dev), "", putBody, 403},
		"put a user subject":               {"POST", "/devices/" + dev + "/sleep", true, r.devToken(a.ID, bodyapi.ScopeDeviceSleep, dev), "", putBody, 403},
		"put another device":               {"POST", "/devices/" + dev + "/sleep", true, r.devToken(0, bodyapi.ScopeDeviceSleep, "device:8"), "", putBody, 403},
		"put an over long device":          {"POST", "/devices/" + strings.Repeat("d", bodyapi.MaxDeviceRef+1) + "/sleep", true, r.devToken(0, bodyapi.ScopeDeviceSleep, strings.Repeat("d", bodyapi.MaxDeviceRef+1)), "", putBody, 403},
		"put no body":                      {"POST", "/devices/" + dev + "/sleep", true, devSleep, "", "{", 400},
		"put missing device_ref":           {"POST", "/devices/" + dev + "/sleep", true, devSleep, "", `{"minutes":[]}`, 400},
		"put mismatched device_ref":        {"POST", "/devices/" + dev + "/sleep", true, devSleep, "", sleepPutBody("device:8", "", "", ""), 400},
		"put negative target user":         {"POST", "/devices/" + dev + "/sleep", true, devSleep, "", sleepPutBody(dev, "-1", "", ""), 400},
		"put target user without token":    {"POST", "/devices/" + dev + "/sleep", true, devSleep, "", sleepPutBody(dev, fmt.Sprint(a.ID), "", ""), 401},
		"put target with a bad token":      {"POST", "/devices/" + dev + "/sleep", true, devSleep, "x.y", sleepPutBody(dev, fmt.Sprint(a.ID), "", ""), 401},
		"put target with a read token":     {"POST", "/devices/" + dev + "/sleep", true, devSleep, r.token(a.ID, bodyapi.ScopeRead), sleepPutBody(dev, fmt.Sprint(a.ID), "", ""), 403},
		"put target with a device token":   {"POST", "/devices/" + dev + "/sleep", true, devSleep, r.devToken(a.ID, bodyapi.ScopeDeviceMove, dev), sleepPutBody(dev, fmt.Sprint(a.ID), "", ""), 403},
		"put target of another user":       {"POST", "/devices/" + dev + "/sleep", true, devSleep, writeB, sleepPutBody(dev, fmt.Sprint(a.ID), "", ""), 403},
		"put target token without target":  {"POST", "/devices/" + dev + "/sleep", true, devSleep, writeB, sleepPutBody(dev, "", "", ""), 403},
		"put for target user":              {"POST", "/devices/" + dev + "/sleep", true, devSleep, userWrite, sleepPutBody(dev, fmt.Sprint(a.ID), "", ""), 200},
		"put for nobody":                   {"POST", "/devices/" + dev + "/sleep", true, devSleep, "", putBody, 200},
		"list no secret":                   {"GET", "/devices/" + dev + "/sleep/unassigned?" + q, false, devSleep, "", "", 401},
		"list wrong scope":                 {"GET", "/devices/" + dev + "/sleep/unassigned?" + q, true, r.devToken(0, bodyapi.ScopeDeviceUnattributed, dev), "", "", 403},
		"list bad window":                  {"GET", "/devices/" + dev + "/sleep/unassigned?" + sleepQuery(to, from), true, devSleep, "", "", 400},
		"list ok":                          {"GET", "/devices/" + dev + "/sleep/unassigned?" + q, true, devSleep, "", "", 200},
		"delete wrong device":              {"DELETE", "/devices/" + dev + "/sleep/unassigned?" + q, true, r.devToken(0, bodyapi.ScopeDeviceSleep, "device:8"), "", "", 403},
		"delete no secret":                 {"DELETE", "/devices/" + dev + "/sleep/unassigned?" + q, false, devSleep, "", "", 401},
		"delete ok":                        {"DELETE", "/devices/" + dev + "/sleep/unassigned?" + q, true, devSleep, "", "", 200},
		"claim no target":                  {"POST", "/devices/" + dev + "/sleep/unassigned/claim", true, devSleep, "", claimBody, 401},
		"claim bad target":                 {"POST", "/devices/" + dev + "/sleep/unassigned/claim", true, devSleep, "x.y", claimBody, 401},
		"claim read target":                {"POST", "/devices/" + dev + "/sleep/unassigned/claim", true, devSleep, userRead, claimBody, 403},
		"claim nobody target":              {"POST", "/devices/" + dev + "/sleep/unassigned/claim", true, devSleep, r.token(0, bodyapi.ScopeWrite), claimBody, 403},
		"claim bad body":                   {"POST", "/devices/" + dev + "/sleep/unassigned/claim", true, devSleep, userWrite, "{", 400},
		"claim bad window":                 {"POST", "/devices/" + dev + "/sleep/unassigned/claim", true, devSleep, userWrite, `{"from":"2026-01-02T00:00:00Z","to":"2026-01-01T00:00:00Z"}`, 400},
		"claim nothing there":              {"POST", "/devices/" + dev + "/sleep/unassigned/claim", true, devSleep, userWrite, claimBody, 404},
	} {
		t.Run(name, func(t *testing.T) {
			h := map[string]string{bodyapi.HeaderToken: tc.primary}
			if tc.secret {
				h[bodyapi.HeaderSecret] = testSecret
			}
			if tc.primary == "" {
				delete(h, bodyapi.HeaderToken)
			}
			if tc.target != "" {
				h[bodyapi.HeaderTargetToken] = tc.target
			}
			req, err := http.NewRequest(tc.method, r.ts.URL+bodyapi.Prefix+tc.path, strings.NewReader(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			for k, v := range h {
				req.Header.Set(k, v)
			}
			resp, err := r.ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Errorf("status %d, want %d", resp.StatusCode, tc.want)
			}
		})
	}
	// The purge is for an administrator about nobody in particular.
	purge := func(secret bool, token string, body string) int {
		h := map[string]string{bodyapi.HeaderToken: token, bodyapi.HeaderSecret: testSecret}
		if !secret {
			delete(h, bodyapi.HeaderSecret)
		}
		req, _ := http.NewRequest("POST", r.ts.URL+bodyapi.Prefix+"/sleep/purge", strings.NewReader(body))
		for k, v := range h {
			req.Header.Set(k, v)
		}
		resp, err := r.ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	for name, tc := range map[string]struct {
		secret bool
		token  string
		body   string
		want   int
	}{
		"no secret":      {false, r.token(0, bodyapi.ScopeAdmin), `{"days":1}`, 401},
		"read token":     {true, r.token(0, bodyapi.ScopeRead), `{"days":1}`, 403},
		"device token":   {true, devSleep, `{"days":1}`, 403},
		"a user's token": {true, r.token(a.ID, bodyapi.ScopeAdmin), `{"days":1}`, 403},
		"bad body":       {true, r.token(0, bodyapi.ScopeAdmin), `{`, 400},
		"no days":        {true, r.token(0, bodyapi.ScopeAdmin), `{}`, 400},
		"too many days":  {true, r.token(0, bodyapi.ScopeAdmin), `{"days":3651}`, 400},
		"ok":             {true, r.token(0, bodyapi.ScopeAdmin), `{"days":30}`, 200},
	} {
		if got := purge(tc.secret, tc.token, tc.body); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
}

func TestSleepUploadsAreValidatedAgain(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	u := r.sub(0)
	at := day(0)
	other := at.Add(time.Minute)
	validRec := sleepRec(models.SleepRecordSummary, "r1", at, `{"a":1}`)
	mut := func(f func(*models.SleepMinute)) []models.SleepMinute {
		m := sleepMin(at, false, 60)
		f(&m)
		return []models.SleepMinute{m}
	}
	mutRec := func(f func(*models.SleepRecord)) []models.SleepRecord {
		rec := validRec
		f(&rec)
		return []models.SleepRecord{rec}
	}
	cases := []struct {
		name string
		ms   []models.SleepMinute
		recs []models.SleepRecord
		want string
	}{
		{"minute without time", mut(func(m *models.SleepMinute) { m.At = 0 }), nil, "at is required"},
		{"minute before 2000", mut(func(m *models.SleepMinute) { m.At = time.Date(1999, 12, 31, 23, 59, 0, 0, time.UTC).Unix() }), nil, "at must be between"},
		{"minute after tomorrow", mut(func(m *models.SleepMinute) { m.At = time.Now().Add(48 * time.Hour).Unix() }), nil, "at must be between"},
		{"duplicate minute", []models.SleepMinute{sleepMin(at, false, 1), sleepMin(at, true, 2)}, nil, "duplicate minute"},
		{"unknown record kind", nil, mutRec(func(rec *models.SleepRecord) { rec.Kind = "sleep" }), "kind must be"},
		{"record without id", nil, mutRec(func(rec *models.SleepRecord) { rec.ExternalID = "" }), "external_id"},
		{"record long id", nil, mutRec(func(rec *models.SleepRecord) { rec.ExternalID = strings.Repeat("x", 129) }), "external_id"},
		{"record start before 2000", nil, mutRec(func(rec *models.SleepRecord) { rec.Start = time.Date(1999, 1, 1, 0, 0, 0, 0, time.UTC) }), "start must be"},
		{"record end after tomorrow", nil, mutRec(func(rec *models.SleepRecord) { rec.End = time.Now().Add(48 * time.Hour) }), "end must be"},
		{"record ends before it starts", nil, mutRec(func(rec *models.SleepRecord) { rec.End = rec.Start.Add(-time.Minute) }), "end cannot be"},
		{"record raw too large", nil, mutRec(func(rec *models.SleepRecord) {
			rec.Raw = []byte(`"` + strings.Repeat("x", models.MaxSleepRecordRaw) + `"`)
		}), "raw is limited"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := r.client.PutSleep(ctx, testDev, u.ID, tc.ms, tc.recs)
			if !errors.Is(err, bodyapi.ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want invalid containing %q", err, tc.want)
			}
		})
	}
	t.Run("too many minutes", func(t *testing.T) {
		ms := make([]models.SleepMinute, models.MaxSleepMinutes+1)
		for i := range ms {
			ms[i] = models.SleepMinute{At: at.Unix() + int64(i)*60}
		}
		if _, err := r.client.PutSleep(ctx, testDev, u.ID, ms, nil); !errors.Is(err, bodyapi.ErrInvalid) || !strings.Contains(err.Error(), "batch too large") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("too many records", func(t *testing.T) {
		recs := make([]models.SleepRecord, models.MaxSleepRecords+1)
		for i := range recs {
			recs[i] = sleepRec(models.SleepRecordSummary, fmt.Sprint("r", i), at, `{}`)
		}
		if _, err := r.client.PutSleep(ctx, testDev, u.ID, nil, recs); !errors.Is(err, bodyapi.ErrInvalid) || !strings.Contains(err.Error(), "batch too large") {
			t.Fatalf("got %v", err)
		}
	})
	// The edges are accepted, with negatives and zero values kept as sent and raw compacted.
	neg, zero := -1, 0
	edge := models.SleepMinute{At: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC).Unix(), Detail: true, AHI: &neg, HRTenths: &zero}
	exactRaw := `"` + strings.Repeat("x", models.MaxSleepRecordRaw-2) + `"`
	rec := sleepRec(models.SleepRecordActivity, "edge", at, ` { "a" : 1 } `)
	rec.End = rec.Start
	if _, err := r.client.PutSleep(ctx, testDev, u.ID, []models.SleepMinute{edge}, []models.SleepRecord{rec}); err != nil {
		t.Fatalf("edges: %v", err)
	}
	edgeAt := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	got, err := r.client.ListSleepMinutes(ctx, u, edgeAt, edgeAt.Add(time.Hour))
	if err != nil || len(got) != 1 || got[0].AHI == nil || *got[0].AHI != -1 || got[0].HRTenths == nil || *got[0].HRTenths != 0 || got[0].RRTenths != nil || !got[0].Detail {
		t.Fatalf("minutes: %+v, %v", got, err)
	}
	recs, err := r.client.ListSleepRecords(ctx, u, at, other)
	if err != nil || len(recs) != 1 || string(recs[0].Raw) != `{"a":1}` {
		t.Fatalf("records: %+v, %v", recs, err)
	}
	if _, err := r.client.PutSleep(ctx, testDev, u.ID, nil, []models.SleepRecord{sleepRec(models.SleepRecordSummary, "maxraw", at, exactRaw)}); err != nil {
		t.Fatalf("exact max raw: %v", err)
	}
	// Window errors through the client.
	for name, tc := range map[string]struct {
		from, to time.Time
		want     string
	}{
		"zero window":     {time.Time{}, time.Time{}, "from and to are required"},
		"empty window":    {at, at, "from must be before to"},
		"window too long": {at, at.AddDate(0, 0, 32), "limited to 31 days"},
	} {
		if _, err := r.client.ListSleepMinutes(ctx, u, tc.from, tc.to); !errors.Is(err, bodyapi.ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s minutes: %v", name, err)
		}
		if _, err := r.client.ListSleepRecords(ctx, u, tc.from, tc.to); !errors.Is(err, bodyapi.ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s records: %v", name, err)
		}
		if _, err := r.client.UnassignedSleep(ctx, testDev, tc.from, tc.to); !errors.Is(err, bodyapi.ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s spans: %v", name, err)
		}
		if _, err := r.client.ClaimSleep(ctx, testDev, tc.from, tc.to, u.ID); !errors.Is(err, bodyapi.ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s claim: %v", name, err)
		}
		if _, err := r.client.DeleteUnassignedSleep(ctx, testDev, tc.from, tc.to); !errors.Is(err, bodyapi.ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s delete: %v", name, err)
		}
	}
	for _, days := range []int{0, -1, maxPurgeDays + 1} {
		if _, err := r.client.PurgeUnassignedSleep(ctx, days); !errors.Is(err, bodyapi.ErrInvalid) {
			t.Errorf("purge %d days: %v", days, err)
		}
	}
	// A raw that is not JSON cannot come through encoding/json, but the check still refuses it.
	badRaw := validRec
	badRaw.Raw = []byte("{")
	if err := validSleepRecord(&badRaw, time.Now()); err == nil || !strings.Contains(err.Error(), "raw must be valid JSON") {
		t.Errorf("invalid raw: %v", err)
	}
}

func TestSleepMinutesAndRecordsUploadListExportAndDelete(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	a, b := r.sub(0), r.sub(1)
	h := day(0).Truncate(time.Hour)
	ms := []models.SleepMinute{sleepMin(h.Add(2*time.Minute), false, 70), sleepMin(h, false, 60), sleepMin(h.Add(time.Minute), true, 61)}
	recs := []models.SleepRecord{
		sleepRec(models.SleepRecordSummary, "s1", h.Add(time.Minute), `{"awake":1}`),
		sleepRec(models.SleepRecordActivity, "a1", h.Add(2*time.Hour), `{"steps":0}`),
	}
	res, err := r.client.PutSleep(ctx, testDev, a.ID, ms, recs)
	if err != nil || res.Minutes != 3 || res.Records != 2 {
		t.Fatalf("put: %+v, %v", res, err)
	}
	v1, _ := r.svc.store.BodyVersion(ctx, a.ID)
	if v1 == 0 {
		t.Fatal("the body version did not grow")
	}
	wideFrom, wideTo := h.Add(-time.Hour), h.Add(24*time.Hour)
	all, err := r.client.ListSleepMinutes(ctx, a, wideFrom, wideTo)
	if err != nil || len(all) != 3 || all[0].At != h.Unix() || all[1].At != h.Add(time.Minute).Unix() || all[2].At != h.Add(2*time.Minute).Unix() {
		t.Fatalf("all: %+v, %v", all, err)
	}
	win, err := r.client.ListSleepMinutes(ctx, a, h.Add(time.Minute), h.Add(2*time.Minute))
	if err != nil || len(win) != 1 || win[0].At != h.Add(time.Minute).Unix() {
		t.Fatalf("window: %+v, %v", win, err)
	}
	if other, err := r.client.ListSleepMinutes(ctx, b, h, h.Add(time.Hour)); err != nil || len(other) != 0 {
		t.Fatalf("another user sees %+v, %v", other, err)
	}
	recsWin, err := r.client.ListSleepRecords(ctx, a, h, h.Add(time.Hour))
	if err != nil || len(recsWin) != 1 || recsWin[0].ExternalID != "s1" || string(recsWin[0].Raw) != `{"awake":1}` {
		t.Fatalf("records window: %+v, %v", recsWin, err)
	}
	if allRecs, err := r.client.ListSleepRecords(ctx, a, h.Add(-time.Hour), h.Add(24*time.Hour)); err != nil || len(allRecs) != 2 {
		t.Fatalf("all records: %+v, %v", allRecs, err)
	}
	last, err := r.client.LastSleep(ctx, a)
	if err != nil || last.At != h.Add(2*time.Minute).Unix() {
		t.Fatalf("last: %+v, %v", last, err)
	}
	if _, err := r.client.LastSleep(ctx, b); !errors.Is(err, bodyapi.ErrNotFound) {
		t.Fatalf("bob's empty last: %v", err)
	}
	// A repeated upload changes nothing and leaves the version alone.
	res, err = r.client.PutSleep(ctx, testDev, a.ID, ms, recs)
	if err != nil || res.Minutes != 0 || res.Records != 0 {
		t.Fatalf("repeat: %+v, %v", res, err)
	}
	if v2, _ := r.svc.store.BodyVersion(ctx, a.ID); v2 != v1 {
		t.Errorf("version %d -> %d on a repeat", v1, v2)
	}
	// An empty upload is accepted and does nothing.
	if res, err := r.client.PutSleep(ctx, testDev, a.ID, nil, nil); err != nil || res.Minutes != 0 || res.Records != 0 {
		t.Fatalf("empty: %+v, %v", res, err)
	}
	// The export carries the user's sleep data.
	exp, err := r.client.Export(ctx, a)
	if err != nil || len(exp.SleepMinutes) != 3 || len(exp.SleepRecords) != 2 {
		t.Fatalf("export: %d minutes, %d records, %v", len(exp.SleepMinutes), len(exp.SleepRecords), err)
	}
	if ids, err := r.client.UserIDs(ctx); err != nil || len(ids) != 1 || ids[0] != a.ID {
		t.Fatalf("user ids: %v, %v", ids, err)
	}
	if err := r.client.DeleteUser(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if rest, err := r.client.ListSleepMinutes(ctx, a, wideFrom, wideTo); err != nil || len(rest) != 0 {
		t.Fatalf("after delete: %+v, %v", rest, err)
	}
	if exp, err := r.client.Export(ctx, b); err != nil || len(exp.SleepMinutes) != 0 || len(exp.SleepRecords) != 0 || exp.SleepMinutes == nil || exp.SleepRecords == nil {
		t.Fatalf("bob's export: %+v, %v", exp, err)
	}
}

func TestSleepMergeRulesAndOwnershipThroughTheClient(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	a, b := r.sub(0), r.sub(1)
	h := day(0).Truncate(time.Hour)
	one := func(m models.SleepMinute) []models.SleepMinute { return []models.SleepMinute{m} }
	put := func(target int64, ms []models.SleepMinute, recs []models.SleepRecord) bodyapi.SleepResult {
		t.Helper()
		res, err := r.client.PutSleep(ctx, testDev, target, ms, recs)
		if err != nil {
			t.Fatalf("put: %v", err)
		}
		return res
	}
	live1 := sleepMin(h, false, 1)
	if res := put(a.ID, one(live1), nil); res.Minutes != 1 {
		t.Fatalf("first live: %+v", res)
	}
	live2 := sleepMin(h, false, 2)
	if res := put(a.ID, one(live2), nil); res.Minutes != 1 {
		t.Fatalf("newer live did not win: %+v", res)
	}
	detail3 := sleepMin(h, true, 3)
	if res := put(a.ID, one(detail3), nil); res.Minutes != 1 {
		t.Fatalf("detail did not replace live: %+v", res)
	}
	if res := put(a.ID, one(sleepMin(h, false, 4)), nil); res.Minutes != 0 {
		t.Fatalf("a live minute replaced a detail one: %+v", res)
	}
	if res := put(a.ID, one(detail3), nil); res.Minutes != 0 {
		t.Fatalf("an identical detail changed something: %+v", res)
	}
	detail5 := sleepMin(h, true, 5)
	if res := put(a.ID, one(detail5), nil); res.Minutes != 1 {
		t.Fatalf("a newer detail did not win: %+v", res)
	}
	got, _ := r.client.ListSleepMinutes(ctx, a, h, h.Add(time.Hour))
	if len(got) != 1 || !got[0].Detail || *got[0].HRTenths != 5 {
		t.Fatalf("merged minute: %+v", got)
	}

	// A record is updated when it differs and changes nothing when it is the same.
	r1 := sleepRec(models.SleepRecordSummary, "r1", h, `{"a":1}`)
	if res := put(a.ID, nil, []models.SleepRecord{r1}); res.Records != 1 {
		t.Fatalf("first record: %+v", res)
	}
	if res := put(a.ID, nil, []models.SleepRecord{r1}); res.Records != 0 {
		t.Fatalf("same record: %+v", res)
	}
	r1b := sleepRec(models.SleepRecordSummary, "r1", h, `{"a":2}`)
	if res := put(a.ID, nil, []models.SleepRecord{r1b}); res.Records != 1 {
		t.Fatalf("changed record: %+v", res)
	}
	// A resend for nobody keeps the owner and does not make a second row.
	if res := put(0, nil, []models.SleepRecord{sleepRec(models.SleepRecordSummary, "r1", h, `{"a":3}`)}); res.Records != 1 {
		t.Fatalf("resend for nobody: %+v", res)
	}
	recs, err := r.client.ListSleepRecords(ctx, a, h, h.Add(time.Hour))
	if err != nil || len(recs) != 1 || string(recs[0].Raw) != `{"a":3}` {
		t.Fatalf("record after resend: %+v, %v", recs, err)
	}
	if _, err := r.client.ClaimSleep(ctx, testDev, h, h.Add(time.Hour), b.ID); !errors.Is(err, bodyapi.ErrNotFound) {
		t.Fatalf("a record that belongs to a user was also unassigned: %v", err)
	}

	// Unassigned minutes and records move to a target when an upload names one.
	at2 := h.Add(10 * time.Minute)
	put(0, one(sleepMin(at2, false, 10)), []models.SleepRecord{sleepRec(models.SleepRecordSummary, "r2", h.Add(20*time.Minute), `{"u":1}`)})
	put(b.ID, one(sleepMin(at2, true, 11)), []models.SleepRecord{sleepRec(models.SleepRecordSummary, "r2", h.Add(20*time.Minute), `{"u":2}`)})
	bMinutes, _ := r.client.ListSleepMinutes(ctx, b, h, h.Add(time.Hour))
	if len(bMinutes) != 1 || !bMinutes[0].Detail || *bMinutes[0].HRTenths != 11 {
		t.Fatalf("upgraded minutes: %+v", bMinutes)
	}
	bRecs, _ := r.client.ListSleepRecords(ctx, b, h, h.Add(time.Hour))
	if len(bRecs) != 1 || string(bRecs[0].Raw) != `{"u":2}` {
		t.Fatalf("upgraded records: %+v", bRecs)
	}
	spans, err := r.client.UnassignedSleep(ctx, testDev, h, h.Add(time.Hour))
	if err != nil || len(spans) != 0 {
		t.Fatalf("unassigned after upgrade: %+v, %v", spans, err)
	}

	// After a claim, a resend for nobody updates the owner's minute and does not recreate it as
	// unassigned.
	at3 := h.Add(30 * time.Minute)
	put(0, one(sleepMin(at3, false, 20)), nil)
	if _, err := r.client.ClaimSleep(ctx, testDev, at3.Add(-time.Minute), at3.Add(time.Minute), b.ID); err != nil {
		t.Fatal(err)
	}
	put(0, one(sleepMin(at3, true, 21)), nil)
	spans, _ = r.client.UnassignedSleep(ctx, testDev, h, h.Add(time.Hour))
	if len(spans) != 0 {
		t.Fatalf("a claimed minute reappeared as unassigned: %+v", spans)
	}
	bMinutes, _ = r.client.ListSleepMinutes(ctx, b, h, h.Add(time.Hour))
	if len(bMinutes) != 2 {
		t.Fatalf("bob's minutes: %+v", bMinutes)
	}
	found := false
	for _, m := range bMinutes {
		if m.At == at3.Unix() && m.Detail && *m.HRTenths == 21 {
			found = true
		}
	}
	if !found {
		t.Fatalf("the resend did not reach the owner: %+v", bMinutes)
	}
}

func TestSleepSpansClaimSplitDeleteAndPurgeThroughTheClient(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	a, b := r.sub(0), r.sub(1)
	h := day(0).Truncate(time.Hour)
	var ms []models.SleepMinute
	for _, min := range []int{0, 5, 10, 20} {
		ms = append(ms, sleepMin(h.Add(time.Duration(min)*time.Minute), false, 60+min))
	}
	ms = append(ms, sleepMin(h.Add(time.Hour), false, 70))
	var recs []models.SleepRecord
	recs = append(recs, sleepRec(models.SleepRecordSummary, "s1", h.Add(5*time.Minute), `{"s":1}`))
	recs = append(recs, sleepRec(models.SleepRecordActivity, "a1", h.Add(time.Hour+5*time.Minute), `{"a":1}`))
	recs = append(recs, sleepRec(models.SleepRecordActivity, "a2", h.Add(3*time.Hour), `{"a":2}`))
	if _, err := r.client.PutSleep(ctx, testDev, 0, ms, recs); err != nil {
		t.Fatal(err)
	}
	spans, err := r.client.UnassignedSleep(ctx, testDev, h, h.Add(2*time.Hour))
	if err != nil || len(spans) != 2 || spans[0].Count != 4 || spans[0].HourStart != h || !spans[0].First.Equal(h) || !spans[0].Last.Equal(h.Add(20*time.Minute)) ||
		spans[1].Count != 1 || !spans[1].First.Equal(h.Add(time.Hour)) {
		t.Fatalf("spans: %+v, %v", spans, err)
	}
	if partial, err := r.client.UnassignedSleep(ctx, testDev, h.Add(6*time.Minute), h.Add(15*time.Minute)); err != nil || len(partial) != 1 || partial[0].Count != 1 || !partial[0].First.Equal(h.Add(10*time.Minute)) {
		t.Fatalf("partial spans: %+v, %v", partial, err)
	}

	claimFrom, claimTo := h.Add(3*time.Minute), h.Add(30*time.Minute)
	res, err := r.client.ClaimSleep(ctx, testDev, claimFrom, claimTo, a.ID)
	if err != nil || res.Minutes != 3 || res.Records != 1 {
		t.Fatalf("claim: %+v, %v", res, err)
	}
	aMinutes, _ := r.client.ListSleepMinutes(ctx, a, h, h.Add(2*time.Hour))
	if len(aMinutes) != 3 || aMinutes[0].At != h.Add(5*time.Minute).Unix() || aMinutes[2].At != h.Add(20*time.Minute).Unix() {
		t.Fatalf("claimed minutes: %+v", aMinutes)
	}
	aRecs, _ := r.client.ListSleepRecords(ctx, a, h, h.Add(4*time.Hour))
	if len(aRecs) != 1 || aRecs[0].ExternalID != "s1" {
		t.Fatalf("claimed records: %+v", aRecs)
	}
	spans, _ = r.client.UnassignedSleep(ctx, testDev, h, h.Add(2*time.Hour))
	if len(spans) != 2 || spans[0].Count != 1 || spans[0].First != h || spans[1].Count != 1 {
		t.Fatalf("unassigned after split: %+v", spans)
	}
	if _, err := r.client.ClaimSleep(ctx, testDev, claimFrom, claimTo, a.ID); !errors.Is(err, bodyapi.ErrNotFound) {
		t.Fatalf("claiming twice: %v", err)
	}
	res, err = r.client.ClaimSleep(ctx, testDev, h, h.Add(2*time.Hour), b.ID)
	if err != nil || res.Minutes != 2 || res.Records != 1 {
		t.Fatalf("second claim: %+v, %v", res, err)
	}
	if left, _ := r.client.UnassignedSleep(ctx, testDev, h, h.Add(4*time.Hour)); len(left) != 0 {
		t.Fatalf("unassigned after claim: %+v", left)
	}
	if recsA, _ := r.client.ListSleepRecords(ctx, a, h, h.Add(4*time.Hour)); len(recsA) != 1 {
		t.Errorf("a's records changed: %+v", recsA)
	}
	if recsB, _ := r.client.ListSleepRecords(ctx, b, h, h.Add(4*time.Hour)); len(recsB) != 1 || recsB[0].ExternalID != "a1" {
		t.Errorf("b's records: %+v", recsB)
	}

	// Delete part of an unassigned hour and its record; a second delete is empty.
	fresh := h.Add(5 * time.Hour)
	if _, err := r.client.PutSleep(ctx, testDev, 0, []models.SleepMinute{sleepMin(fresh, false, 1), sleepMin(fresh.Add(10*time.Minute), false, 2)},
		[]models.SleepRecord{sleepRec(models.SleepRecordSummary, "ds", fresh.Add(5*time.Minute), `{}`)}); err != nil {
		t.Fatal(err)
	}
	res, err = r.client.DeleteUnassignedSleep(ctx, testDev, fresh.Add(5*time.Minute), fresh.Add(15*time.Minute))
	if err != nil || res.Minutes != 1 || res.Records != 1 {
		t.Fatalf("delete: %+v, %v", res, err)
	}
	if again, err := r.client.DeleteUnassignedSleep(ctx, testDev, fresh.Add(5*time.Minute), fresh.Add(15*time.Minute)); err != nil || again.Minutes != 0 || again.Records != 0 {
		t.Fatalf("delete twice: %+v, %v", again, err)
	}
	spans, _ = r.client.UnassignedSleep(ctx, testDev, fresh, fresh.Add(time.Hour))
	if len(spans) != 1 || spans[0].Count != 1 || !spans[0].First.Equal(fresh) {
		t.Fatalf("after delete: %+v", spans)
	}

}

func TestPurgeUnassignedSleepThroughTheClient(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	a := r.sub(0)
	purgeDev := "device:purge"
	now := time.Now().UTC().Truncate(time.Minute)
	old := now.AddDate(0, 0, -40)
	if _, err := r.client.PutSleep(ctx, purgeDev, 0, []models.SleepMinute{sleepMin(old, false, 1)}, []models.SleepRecord{sleepRec(models.SleepRecordSummary, "old", old, `{}`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.client.PutSleep(ctx, purgeDev, a.ID, []models.SleepMinute{sleepMin(old.Add(time.Minute), false, 2)}, []models.SleepRecord{sleepRec(models.SleepRecordSummary, "owned", old, `{}`)}); err != nil {
		t.Fatal(err)
	}
	recent := now.Add(-time.Hour)
	if _, err := r.client.PutSleep(ctx, purgeDev, 0, []models.SleepMinute{sleepMin(recent, false, 3)}, nil); err != nil {
		t.Fatal(err)
	}
	n, err := r.client.PurgeUnassignedSleep(ctx, 30)
	spansOld, _ := r.client.UnassignedSleep(ctx, purgeDev, old.Add(-time.Hour), old.Add(time.Hour))
	spansRecent, _ := r.client.UnassignedSleep(ctx, purgeDev, recent.Add(-time.Hour), recent.Add(time.Hour))
	if err != nil || n != 2 {
		t.Fatalf("purge: %d, %v; old %+v recent %+v", n, err, spansOld, spansRecent)
	}
	if len(spansOld) != 0 || len(spansRecent) != 1 {
		t.Fatalf("spans after purge: old %+v recent %+v", spansOld, spansRecent)
	}
	if owned, _ := r.client.ListSleepRecords(ctx, a, old.Add(-time.Hour), old.Add(time.Hour)); len(owned) != 1 || owned[0].ExternalID != "owned" {
		t.Fatalf("owned data was purged: %+v", owned)
	}
}

func TestConcurrentSleepUploadsAndClaims(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	a, b := r.sub(0), r.sub(1)
	h := day(0).Truncate(time.Hour)
	ms := []models.SleepMinute{sleepMin(h, false, 60), sleepMin(h.Add(time.Minute), true, 61)}
	recs := []models.SleepRecord{sleepRec(models.SleepRecordSummary, "c1", h, `{"c":1}`)}

	// The same upload at the same moment is stored once, with no error.
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = r.client.PutSleep(ctx, testDev, a.ID, ms, recs)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent upload %d: %v", i, err)
		}
	}
	if got, _ := r.client.ListSleepMinutes(ctx, a, h, h.Add(time.Hour)); len(got) != 2 {
		t.Fatalf("minutes after concurrent uploads: %+v", got)
	}
	if got, _ := r.client.ListSleepRecords(ctx, a, h, h.Add(time.Hour)); len(got) != 1 {
		t.Fatalf("records after concurrent uploads: %+v", got)
	}

	// Four claims of the same unassigned minutes give them to exactly one user.
	at := h.Add(30 * time.Minute)
	if _, err := r.client.PutSleep(ctx, testDev, 0, []models.SleepMinute{sleepMin(at, false, 62)}, nil); err != nil {
		t.Fatal(err)
	}
	targets := []int64{a.ID, b.ID, r.users[2].ID, a.ID}
	claimErrs := make([]error, len(targets))
	wg = sync.WaitGroup{}
	for i, uid := range targets {
		wg.Add(1)
		go func(i int, uid int64) {
			defer wg.Done()
			_, claimErrs[i] = r.client.ClaimSleep(ctx, testDev, at.Add(-time.Minute), at.Add(time.Minute), uid)
		}(i, uid)
	}
	wg.Wait()
	wins := 0
	for _, err := range claimErrs {
		switch {
		case err == nil:
			wins++
		case !errors.Is(err, bodyapi.ErrNotFound):
			t.Errorf("claim error: %v", err)
		}
	}
	if wins != 1 {
		t.Fatalf("%d claims won: %v", wins, claimErrs)
	}
	holders := 0
	for _, u := range []bodyapi.Subject{a, b, r.sub(2)} {
		if list, _ := r.client.ListSleepMinutes(ctx, u, at.Add(-time.Minute), at.Add(time.Minute)); len(list) == 1 {
			holders++
		}
	}
	if holders != 1 {
		t.Fatalf("the minute is held by %d users", holders)
	}
}

func TestSleepStoreFailuresAreAnsweredAsInternalErrors(t *testing.T) {
	boom := errors.New("disk on fire")
	from, to := day(0), day(1)
	q := sleepQuery(from, to)
	putBody := sleepPutBody(testDev, "", `{"at":`+fmt.Sprint(from.Unix())+`}`, "")
	claimBody := `{"from":"` + from.Format(time.RFC3339Nano) + `","to":"` + to.Format(time.RFC3339Nano) + `"}`
	for name, tc := range map[string]struct {
		fail, method, path string
		scope              bodyapi.Scope
		device             bool
		target             bool
		body               string
	}{
		"putting":             {"PutSleep", "POST", "/devices/" + testDev + "/sleep", bodyapi.ScopeDeviceSleep, true, false, putBody},
		"listing minutes":     {"ListSleepMinutes", "GET", "/users/{id}/sleep/minutes?" + q, bodyapi.ScopeRead, false, false, ""},
		"listing records":     {"ListSleepRecords", "GET", "/users/{id}/sleep/records?" + q, bodyapi.ScopeRead, false, false, ""},
		"last minute":         {"LastSleep", "GET", "/users/{id}/sleep/last", bodyapi.ScopeRead, false, false, ""},
		"listing spans":       {"ListUnassignedSleepSpans", "GET", "/devices/" + testDev + "/sleep/unassigned?" + q, bodyapi.ScopeDeviceSleep, true, false, ""},
		"claiming":            {"ClaimSleep", "POST", "/devices/" + testDev + "/sleep/unassigned/claim", bodyapi.ScopeDeviceSleep, true, true, claimBody},
		"deleting unassigned": {"DeleteUnassignedSleep", "DELETE", "/devices/" + testDev + "/sleep/unassigned?" + q, bodyapi.ScopeDeviceSleep, true, false, ""},
		"purging":             {"PurgeUnassignedSleep", "POST", "/sleep/purge", bodyapi.ScopeAdmin, true, false, `{"days":3}`},
		"export minutes":      {"ListSleepMinutes", "GET", "/users/{id}/export", bodyapi.ScopeRead, false, false, ""},
		"export records":      {"ListSleepRecords", "GET", "/users/{id}/export", bodyapi.ScopeRead, false, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			r, fs := newFaultRig(t)
			fs.failWith(tc.fail, boom)
			uid := r.users[0].ID
			path := strings.ReplaceAll(tc.path, "{id}", itoa(uid))
			primary := r.token(uid, tc.scope)
			if tc.device {
				primary = r.devToken(0, tc.scope, testDev)
			}
			if tc.scope == bodyapi.ScopeAdmin {
				primary = r.token(0, tc.scope)
			}
			target := ""
			if tc.target {
				target = r.token(uid, bodyapi.ScopeWrite)
			}
			a := r.sleepCall(t, tc.method, path, primary, target, tc.body)
			if a.status != http.StatusInternalServerError || strings.Contains(a.raw, "disk") {
				t.Fatalf("got %d %s", a.status, a.raw)
			}
		})
	}
}
