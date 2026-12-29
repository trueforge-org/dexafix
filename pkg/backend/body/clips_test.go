package bodybackend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

func (f *faultyStore) PutSleepClip(ctx context.Context, deviceRef string, userID int64, clip models.SleepClip, audio []byte) (models.SleepClip, error) {
	if err := f.err("PutSleepClip"); err != nil {
		return models.SleepClip{}, err
	}
	return f.BodyStore.PutSleepClip(ctx, deviceRef, userID, clip, audio)
}

func (f *faultyStore) ListSleepClips(ctx context.Context, userID int64, from, to time.Time) ([]models.SleepClip, error) {
	if err := f.err("ListSleepClips"); err != nil {
		return nil, err
	}
	return f.BodyStore.ListSleepClips(ctx, userID, from, to)
}

func (f *faultyStore) SleepClipAudio(ctx context.Context, userID, id int64) ([]byte, error) {
	if err := f.err("SleepClipAudio"); err != nil {
		return nil, err
	}
	return f.BodyStore.SleepClipAudio(ctx, userID, id)
}

func (f *faultyStore) ListUnassignedSleepClips(ctx context.Context, deviceRef string, from, to time.Time) ([]models.SleepClip, error) {
	if err := f.err("ListUnassignedSleepClips"); err != nil {
		return nil, err
	}
	return f.BodyStore.ListUnassignedSleepClips(ctx, deviceRef, from, to)
}

func (f *faultyStore) ClaimSleepClips(ctx context.Context, deviceRef string, from, to time.Time, toUserID int64) (int, error) {
	if err := f.err("ClaimSleepClips"); err != nil {
		return 0, err
	}
	return f.BodyStore.ClaimSleepClips(ctx, deviceRef, from, to, toUserID)
}

func (f *faultyStore) DeleteUnassignedSleepClips(ctx context.Context, deviceRef string, from, to time.Time) (int, error) {
	if err := f.err("DeleteUnassignedSleepClips"); err != nil {
		return 0, err
	}
	return f.BodyStore.DeleteUnassignedSleepClips(ctx, deviceRef, from, to)
}

func (f *faultyStore) DeleteSleepClip(ctx context.Context, userID, id int64) error {
	if err := f.err("DeleteSleepClip"); err != nil {
		return err
	}
	return f.BodyStore.DeleteSleepClip(ctx, userID, id)
}

func (f *faultyStore) DeleteSleepClipRef(ctx context.Context, deviceRef, clipID string) error {
	if err := f.err("DeleteSleepClipRef"); err != nil {
		return err
	}
	return f.BodyStore.DeleteSleepClipRef(ctx, deviceRef, clipID)
}

func (f *faultyStore) PurgeSleepClips(ctx context.Context, cutoff time.Time) (int, error) {
	if err := f.err("PurgeSleepClips"); err != nil {
		return 0, err
	}
	return f.BodyStore.PurgeSleepClips(ctx, cutoff)
}

func bodyWAV(tag byte) []byte {
	b := make([]byte, 64)
	copy(b, "RIFF")
	copy(b[8:], "WAVE")
	for i := 44; i < len(b); i++ {
		b[i] = tag + byte(i)
	}
	return b
}

func clipPutBody(device string, target int64, mutate func(*bodyapi.SleepClipPutRequest)) string {
	in := bodyapi.SleepClipPutRequest{
		DeviceRef: device, TargetUser: target, ClipID: "c1", Start: day(0),
		DurationMs: 4000, SampleRate: 4076, Shift: 1, Audio: bodyWAV(1),
	}
	if mutate != nil {
		mutate(&in)
	}
	b, _ := json.Marshal(in)
	return string(b)
}

func clipQuery(from, to time.Time) string {
	return url.Values{
		"from": {from.UTC().Format(time.RFC3339Nano)},
		"to":   {to.UTC().Format(time.RFC3339Nano)},
	}.Encode()
}

func clipRequest(t *testing.T, r *rig, method, path string, header map[string]string, body string) (int, http.Header, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, r.ts.URL+bodyapi.Prefix+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := r.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, raw
}

func TestSleepClipCallsRequireTheRightSecretScopeDeviceAndTarget(t *testing.T) {
	r := newRig(t)
	a, b := r.users[0], r.users[1]
	from, to := day(0), day(1)
	q := clipQuery(from, to)
	dev := testDev
	devSleep := r.devToken(0, bodyapi.ScopeDeviceSleep, dev)
	userRead := r.token(a.ID, bodyapi.ScopeRead)
	userWrite := r.token(a.ID, bodyapi.ScopeWrite)
	writeB := r.token(b.ID, bodyapi.ScopeWrite)
	good := clipPutBody(dev, 0, nil)
	claimBody := `{"from":"` + day(10).Format(time.RFC3339Nano) + `","to":"` + day(11).Format(time.RFC3339Nano) + `"}`

	for name, tc := range map[string]struct {
		method, path string
		secret       bool
		primary      string
		target       string
		body         string
		want         int
	}{
		"user clips without secret":       {"GET", "/users/" + itoa(a.ID) + "/sleep/clips?" + q, false, userRead, "", "", 401},
		"user clips without token":        {"GET", "/users/" + itoa(a.ID) + "/sleep/clips?" + q, true, "", "", "", 401},
		"user clips of another user":      {"GET", "/users/" + itoa(b.ID) + "/sleep/clips?" + q, true, userRead, "", "", 403},
		"user clips with a device token":  {"GET", "/users/" + itoa(a.ID) + "/sleep/clips?" + q, true, devSleep, "", "", 403},
		"user clips own":                  {"GET", "/users/" + itoa(a.ID) + "/sleep/clips?" + q, true, userRead, "", "", 200},
		"user clips bad from":             {"GET", "/users/" + itoa(a.ID) + "/sleep/clips?from=x&to=" + to.Format(time.RFC3339Nano), true, userRead, "", "", 400},
		"user clips window too long":      {"GET", "/users/" + itoa(a.ID) + "/sleep/clips?" + clipQuery(from, from.AddDate(0, 0, 32)), true, userRead, "", "", 400},
		"download without secret":         {"GET", "/users/" + itoa(a.ID) + "/sleep/clips/1/data", false, userRead, "", "", 401},
		"download of another user":        {"GET", "/users/" + itoa(b.ID) + "/sleep/clips/1/data", true, userRead, "", "", 403},
		"download bad item":               {"GET", "/users/" + itoa(a.ID) + "/sleep/clips/x/data", true, userRead, "", "", 404},
		"download missing":                {"GET", "/users/" + itoa(a.ID) + "/sleep/clips/999/data", true, userRead, "", "", 404},
		"delete without secret":           {"DELETE", "/users/" + itoa(a.ID) + "/sleep/clips/1", false, userWrite, "", "", 401},
		"delete with a read token":        {"DELETE", "/users/" + itoa(a.ID) + "/sleep/clips/1", true, userRead, "", "", 403},
		"delete of another user":          {"DELETE", "/users/" + itoa(b.ID) + "/sleep/clips/1", true, userWrite, "", "", 403},
		"delete bad item":                 {"DELETE", "/users/" + itoa(a.ID) + "/sleep/clips/x", true, userWrite, "", "", 404},
		"delete missing":                  {"DELETE", "/users/" + itoa(a.ID) + "/sleep/clips/999", true, userWrite, "", "", 404},
		"put no secret":                   {"POST", "/devices/" + dev + "/sleep/clips", false, devSleep, "", good, 401},
		"put garbage token":               {"POST", "/devices/" + dev + "/sleep/clips", true, "x.y", "", good, 401},
		"put ranked admin token":          {"POST", "/devices/" + dev + "/sleep/clips", true, r.token(0, bodyapi.ScopeAdmin), "", good, 403},
		"put the other device scope":      {"POST", "/devices/" + dev + "/sleep/clips", true, r.devToken(0, bodyapi.ScopeDeviceUnattributed, dev), "", good, 403},
		"put a user subject":              {"POST", "/devices/" + dev + "/sleep/clips", true, r.devToken(a.ID, bodyapi.ScopeDeviceSleep, dev), "", good, 403},
		"put another device":              {"POST", "/devices/" + dev + "/sleep/clips", true, r.devToken(0, bodyapi.ScopeDeviceSleep, "device:8"), "", good, 403},
		"put an over long device":         {"POST", "/devices/" + strings.Repeat("d", bodyapi.MaxDeviceRef+1) + "/sleep/clips", true, r.devToken(0, bodyapi.ScopeDeviceSleep, strings.Repeat("d", bodyapi.MaxDeviceRef+1)), "", good, 403},
		"put no body":                     {"POST", "/devices/" + dev + "/sleep/clips", true, devSleep, "", "{", 400},
		"put missing device_ref":          {"POST", "/devices/" + dev + "/sleep/clips", true, devSleep, "", clipPutBody("", 0, nil), 400},
		"put mismatched device_ref":       {"POST", "/devices/" + dev + "/sleep/clips", true, devSleep, "", clipPutBody("device:8", 0, nil), 400},
		"put negative target user":        {"POST", "/devices/" + dev + "/sleep/clips", true, devSleep, "", clipPutBody(dev, -1, nil), 400},
		"put target user without token":   {"POST", "/devices/" + dev + "/sleep/clips", true, devSleep, "", clipPutBody(dev, a.ID, nil), 401},
		"put target with a bad token":     {"POST", "/devices/" + dev + "/sleep/clips", true, devSleep, "x.y", clipPutBody(dev, a.ID, nil), 401},
		"put target with a read token":    {"POST", "/devices/" + dev + "/sleep/clips", true, devSleep, userRead, clipPutBody(dev, a.ID, nil), 403},
		"put target with a device token":  {"POST", "/devices/" + dev + "/sleep/clips", true, devSleep, r.devToken(a.ID, bodyapi.ScopeDeviceMove, dev), clipPutBody(dev, a.ID, nil), 403},
		"put target of another user":      {"POST", "/devices/" + dev + "/sleep/clips", true, devSleep, writeB, clipPutBody(dev, a.ID, nil), 403},
		"put target token without target": {"POST", "/devices/" + dev + "/sleep/clips", true, devSleep, writeB, clipPutBody(dev, 0, nil), 403},
		"put for target user":             {"POST", "/devices/" + dev + "/sleep/clips", true, devSleep, userWrite, clipPutBody(dev, a.ID, nil), 200},
		"put for nobody":                  {"POST", "/devices/" + dev + "/sleep/clips", true, devSleep, "", good, 200},
		"list unassigned no secret":       {"GET", "/devices/" + dev + "/sleep/clips/unassigned?" + q, false, devSleep, "", "", 401},
		"list unassigned wrong scope":     {"GET", "/devices/" + dev + "/sleep/clips/unassigned?" + q, true, r.devToken(0, bodyapi.ScopeDeviceUnattributed, dev), "", "", 403},
		"list unassigned bad window":      {"GET", "/devices/" + dev + "/sleep/clips/unassigned?" + clipQuery(to, from), true, devSleep, "", "", 400},
		"list unassigned ok":              {"GET", "/devices/" + dev + "/sleep/clips/unassigned?" + q, true, devSleep, "", "", 200},
		"delete unassigned wrong device":  {"DELETE", "/devices/" + dev + "/sleep/clips/unassigned?" + q, true, r.devToken(0, bodyapi.ScopeDeviceSleep, "device:8"), "", "", 403},
		"delete unassigned no secret":     {"DELETE", "/devices/" + dev + "/sleep/clips/unassigned?" + q, false, devSleep, "", "", 401},
		"delete unassigned bad window":    {"DELETE", "/devices/" + dev + "/sleep/clips/unassigned?" + clipQuery(to, from), true, devSleep, "", "", 400},
		"delete unassigned ok":            {"DELETE", "/devices/" + dev + "/sleep/clips/unassigned?" + q, true, devSleep, "", "", 200},
		"claim no target":                 {"POST", "/devices/" + dev + "/sleep/clips/unassigned/claim", true, devSleep, "", claimBody, 401},
		"claim bad target":                {"POST", "/devices/" + dev + "/sleep/clips/unassigned/claim", true, devSleep, "x.y", claimBody, 401},
		"claim read target":               {"POST", "/devices/" + dev + "/sleep/clips/unassigned/claim", true, devSleep, userRead, claimBody, 403},
		"claim nobody target":             {"POST", "/devices/" + dev + "/sleep/clips/unassigned/claim", true, devSleep, r.token(0, bodyapi.ScopeWrite), claimBody, 403},
		"claim bad body":                  {"POST", "/devices/" + dev + "/sleep/clips/unassigned/claim", true, devSleep, userWrite, "{", 400},
		"claim bad window":                {"POST", "/devices/" + dev + "/sleep/clips/unassigned/claim", true, devSleep, userWrite, `{"from":"2026-01-02T00:00:00Z","to":"2026-01-01T00:00:00Z"}`, 400},
		"claim nothing there":             {"POST", "/devices/" + dev + "/sleep/clips/unassigned/claim", true, devSleep, userWrite, claimBody, 404},
		"delete ref no secret":            {"DELETE", "/devices/" + dev + "/sleep/clips/missing", false, devSleep, "", "", 401},
		"delete ref wrong scope":          {"DELETE", "/devices/" + dev + "/sleep/clips/missing", true, r.devToken(0, bodyapi.ScopeDeviceUnattributed, dev), "", "", 403},
		"delete ref another device":       {"DELETE", "/devices/" + dev + "/sleep/clips/missing", true, r.devToken(0, bodyapi.ScopeDeviceSleep, "device:8"), "", "", 403},
		"delete ref missing":              {"DELETE", "/devices/" + dev + "/sleep/clips/missing", true, devSleep, "", "", 404},
		"delete ref long clip":            {"DELETE", "/devices/" + dev + "/sleep/clips/" + strings.Repeat("x", models.MaxSleepClipID+1), true, devSleep, "", "", 400},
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
		req, _ := http.NewRequest("POST", r.ts.URL+bodyapi.Prefix+"/sleep/clips/purge", strings.NewReader(body))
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
		"negative days":  {true, r.token(0, bodyapi.ScopeAdmin), `{"days":-1}`, 400},
		"too many days":  {true, r.token(0, bodyapi.ScopeAdmin), `{"days":3651}`, 400},
		"default days":   {true, r.token(0, bodyapi.ScopeAdmin), `{}`, 200},
		"ok":             {true, r.token(0, bodyapi.ScopeAdmin), `{"days":30}`, 200},
	} {
		if got := purge(tc.secret, tc.token, tc.body); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
}

func TestSleepClipUploadsAreValidatedAgain(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	u := r.sub(0)
	at := day(0)
	for name, mutate := range map[string]func(*bodyapi.SleepClipPutRequest){
		"no clip id":   func(in *bodyapi.SleepClipPutRequest) { in.ClipID = "" },
		"long clip id": func(in *bodyapi.SleepClipPutRequest) { in.ClipID = strings.Repeat("x", models.MaxSleepClipID+1) },
		"start before 2000": func(in *bodyapi.SleepClipPutRequest) {
			in.Start = time.Date(1999, 12, 31, 23, 59, 0, 0, time.UTC)
		},
		"start after tomorrow": func(in *bodyapi.SleepClipPutRequest) { in.Start = time.Now().Add(48 * time.Hour) },
		"no duration":          func(in *bodyapi.SleepClipPutRequest) { in.DurationMs = 0 },
		"long duration":        func(in *bodyapi.SleepClipPutRequest) { in.DurationMs = models.MaxSleepClipDurationMs + 1 },
		"slow rate":            func(in *bodyapi.SleepClipPutRequest) { in.SampleRate = models.MinSleepClipRate - 1 },
		"fast rate":            func(in *bodyapi.SleepClipPutRequest) { in.SampleRate = models.MaxSleepClipRate + 1 },
		"negative shift":       func(in *bodyapi.SleepClipPutRequest) { in.Shift = -1 },
		"large shift":          func(in *bodyapi.SleepClipPutRequest) { in.Shift = models.MaxSleepClipShift + 1 },
		"no audio":             func(in *bodyapi.SleepClipPutRequest) { in.Audio = nil },
		"short audio":          func(in *bodyapi.SleepClipPutRequest) { in.Audio = []byte("RIFF") },
		"not a wav":            func(in *bodyapi.SleepClipPutRequest) { in.Audio = make([]byte, 64) },
	} {
		t.Run(name, func(t *testing.T) {
			in := bodyapi.SleepClipPutRequest{
				ClipID: "c1", Start: at, DurationMs: 4000, SampleRate: 4076, Audio: bodyWAV(1),
			}
			mutate(&in)
			if _, err := r.client.PutSleepClip(ctx, testDev, u.ID, in); !errors.Is(err, bodyapi.ErrInvalid) {
				t.Fatalf("got %v, want invalid", err)
			}
		})
	}
	// The edge values are accepted, and the largest audio is bounded without going through JSON.
	in := bodyapi.SleepClipPutRequest{
		ClipID: strings.Repeat("x", models.MaxSleepClipID), Start: at, DurationMs: 4000,
		SampleRate: models.MaxSleepClipRate, Shift: models.MaxSleepClipShift, Aborted: true, Audio: bodyWAV(2),
	}
	got, err := r.client.PutSleepClip(ctx, testDev, u.ID, in)
	if err != nil || got.ClipID != in.ClipID || got.SampleRate != models.MaxSleepClipRate || got.Shift != models.MaxSleepClipShift || !got.Aborted {
		t.Fatalf("edge clip: %+v, %v", got, err)
	}
	big := make([]byte, models.MaxSleepClipAudio+1)
	copy(big, "RIFF")
	copy(big[8:], "WAVE")
	if err := validSleepClip(&models.SleepClip{ClipID: "c", Start: at, DurationMs: 1, SampleRate: 4076}, big, time.Now()); err == nil || !strings.Contains(err.Error(), "audio must be") {
		t.Fatalf("huge audio: %v", err)
	}
	exact := make([]byte, models.MaxSleepClipAudio)
	copy(exact, "RIFF")
	copy(exact[8:], "WAVE")
	if err := validSleepClip(&models.SleepClip{ClipID: "c", Start: at, DurationMs: 1, SampleRate: 4076}, exact, time.Now()); err != nil {
		t.Fatalf("exact max audio: %v", err)
	}
}

func TestSleepClipsUploadListDownloadClaimDeleteExportAndPurge(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	a, b := r.sub(0), r.sub(1)
	from, to := day(0).Add(-time.Hour), day(0).Add(4*time.Hour)
	audio := bodyWAV(5)

	// An unassigned upload is listed and read through the device token only.
	free, err := r.client.PutSleepClip(ctx, testDev, 0, bodyapi.SleepClipPutRequest{
		ClipID: "free", Start: day(0), DurationMs: 4000, SampleRate: 4076, Shift: 1, Audio: audio,
	})
	if err != nil || free.ClipID != "free" || free.Size != len(audio) {
		t.Fatalf("unassigned upload: %+v, %v", free, err)
	}
	owned, err := r.client.PutSleepClip(ctx, testDev, a.ID, bodyapi.SleepClipPutRequest{
		ClipID: "owned", Start: day(0).Add(time.Minute), DurationMs: 5000, SampleRate: 4076, Shift: 2, Audio: audio,
	})
	if err != nil || owned.Size != len(audio) {
		t.Fatalf("owned upload: %+v, %v", owned, err)
	}
	v1, _ := r.svc.store.BodyVersion(ctx, a.ID)
	if v1 == 0 {
		t.Fatal("the body version did not grow")
	}
	// An identical resend does not duplicate and leaves the version alone.
	again, err := r.client.PutSleepClip(ctx, testDev, a.ID, bodyapi.SleepClipPutRequest{
		ClipID: "owned", Start: day(0).Add(time.Minute), DurationMs: 5000, SampleRate: 4076, Shift: 2, Audio: audio,
	})
	if err != nil || again.ID != owned.ID {
		t.Fatalf("resend: %+v, %v", again, err)
	}
	if v, _ := r.svc.store.BodyVersion(ctx, a.ID); v != v1 {
		t.Errorf("version %d -> %d on a resend", v1, v)
	}

	listA, err := r.client.ListSleepClips(ctx, a, from, to)
	if err != nil || len(listA) != 1 || listA[0].ID != owned.ID || listA[0].ClipID != "owned" {
		t.Fatalf("a's clips: %+v, %v", listA, err)
	}
	if listB, err := r.client.ListSleepClips(ctx, b, from, to); err != nil || len(listB) != 0 {
		t.Fatalf("b's clips: %+v, %v", listB, err)
	}
	if got, err := r.client.SleepClipData(ctx, a, owned.ID); err != nil || !bytes.Equal(got, audio) {
		t.Fatalf("data: %x, %v", got, err)
	}
	for _, tc := range []struct {
		first, last int64
		want        []byte
	}{
		{0, 9, audio[:10]},
		{10, -1, audio[10:]},
		{-8, 0, audio[len(audio)-8:]},
		{50, 999, audio[50:]},
	} {
		got, err := r.client.SleepClipDataRange(ctx, a, owned.ID, tc.first, tc.last)
		if err != nil || !bytes.Equal(got, tc.want) {
			t.Fatalf("range %d,%d: %x, %v", tc.first, tc.last, got, err)
		}
	}
	if _, err := r.client.SleepClipData(ctx, b, owned.ID); !errors.Is(err, bodyapi.ErrNotFound) {
		t.Fatalf("another user's data: %v", err)
	}
	if err := r.client.DeleteSleepClip(ctx, b, owned.ID); !errors.Is(err, bodyapi.ErrNotFound) {
		t.Fatalf("another user's delete: %v", err)
	}

	// Raw range requests on the download route.
	download := func(token, rangeSpec string) (int, http.Header, []byte) {
		h := map[string]string{bodyapi.HeaderSecret: testSecret, bodyapi.HeaderToken: token}
		if rangeSpec != "" {
			h["Range"] = rangeSpec
		}
		return clipRequest(t, r, "GET", "/users/"+itoa(a.ID)+"/sleep/clips/"+itoa(owned.ID)+"/data", h, "")
	}
	if status, h, body := download(r.token(a.ID, bodyapi.ScopeRead), ""); status != 200 || !bytes.Equal(body, audio) ||
		h.Get("Content-Type") != "audio/wav" || h.Get("Accept-Ranges") != "bytes" || h.Get("Content-Length") != itoa(int64(len(audio))) {
		t.Fatalf("full download: %d %v %x", status, h, body)
	}
	if status, h, body := download(r.token(a.ID, bodyapi.ScopeRead), "bytes=0-9"); status != 206 || !bytes.Equal(body, audio[:10]) ||
		h.Get("Content-Range") != fmt.Sprintf("bytes 0-9/%d", len(audio)) || h.Get("Content-Length") != "10" {
		t.Fatalf("closed range: %d %v %x", status, h, body)
	}
	if status, h, body := download(r.token(a.ID, bodyapi.ScopeRead), "bytes=10-"); status != 206 || !bytes.Equal(body, audio[10:]) ||
		h.Get("Content-Range") != fmt.Sprintf("bytes 10-%d/%d", len(audio)-1, len(audio)) {
		t.Fatalf("open range: %d %v %x", status, h, body)
	}
	if status, h, body := download(r.token(a.ID, bodyapi.ScopeRead), "bytes=-4"); status != 206 || !bytes.Equal(body, audio[len(audio)-4:]) ||
		h.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", len(audio)-4, len(audio)-1, len(audio)) {
		t.Fatalf("suffix range: %d %v %x", status, h, body)
	}
	if status, h, body := download(r.token(a.ID, bodyapi.ScopeRead), "bytes=-999"); status != 206 || !bytes.Equal(body, audio) ||
		h.Get("Content-Range") != fmt.Sprintf("bytes 0-%d/%d", len(audio)-1, len(audio)) {
		t.Fatalf("clamped suffix range: %d %v %x", status, h, body)
	}
	for _, spec := range []string{"items=0-1", "bytes=0-1,2-3", "bytes=x", "bytes=999-", "bytes=10-5", "bytes=abc-def", "bytes=-0", "bytes=-"} {
		status, h, body := download(r.token(a.ID, bodyapi.ScopeRead), spec)
		if status != 416 || h.Get("Content-Range") != fmt.Sprintf("bytes */%d", len(audio)) || !strings.Contains(string(body), `"range not satisfiable"`) {
			t.Fatalf("bad range %q: %d %v %s", spec, status, h, body)
		}
	}

	// Unassigned list, claim and delete.
	un, err := r.client.ListUnassignedSleepClips(ctx, testDev, from, to)
	if err != nil || len(un) != 1 || un[0].ID != free.ID {
		t.Fatalf("unassigned: %+v, %v", un, err)
	}
	if n, err := r.client.ClaimSleepClips(ctx, testDev, from, to, b.ID); err != nil || n != 1 {
		t.Fatalf("claim: %d %v", n, err)
	}
	listB, err := r.client.ListSleepClips(ctx, b, from, to)
	if err != nil || len(listB) != 1 || listB[0].ID != free.ID {
		t.Fatalf("b's claimed clips: %+v, %v", listB, err)
	}
	if got, err := r.client.SleepClipData(ctx, b, free.ID); err != nil || !bytes.Equal(got, audio) {
		t.Fatalf("claimed data: %x, %v", got, err)
	}
	if n, err := r.client.ClaimSleepClips(ctx, testDev, from, to, b.ID); !errors.Is(err, bodyapi.ErrNotFound) || n != 0 {
		t.Fatalf("claim twice: %d %v", n, err)
	}
	if _, err := r.client.PutSleepClip(ctx, testDev, 0, bodyapi.SleepClipPutRequest{
		ClipID: "loose", Start: day(0).Add(2 * time.Minute), DurationMs: 1000, SampleRate: 4076, Audio: audio,
	}); err != nil {
		t.Fatal(err)
	}
	if n, err := r.client.DeleteUnassignedSleepClips(ctx, testDev, from, to); err != nil || n != 1 {
		t.Fatalf("delete unassigned: %d %v", n, err)
	}
	if un, _ := r.client.ListUnassignedSleepClips(ctx, testDev, from, to); len(un) != 0 {
		t.Fatalf("unassigned after delete: %+v", un)
	}

	// The export carries clip metadata (not audio); deleting a user removes their clips.
	exp, err := r.client.Export(ctx, a)
	if err != nil || len(exp.SleepClips) != 1 || exp.SleepClips[0].ID != owned.ID || exp.SleepClips[0].ClipID != "owned" {
		t.Fatalf("export: %+v, %v", exp.SleepClips, err)
	}
	if err := r.client.DeleteSleepClip(ctx, a, owned.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.client.DeleteSleepClip(ctx, a, owned.ID); !errors.Is(err, bodyapi.ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
	if _, err := r.client.PutSleepClip(ctx, testDev, a.ID, bodyapi.SleepClipPutRequest{
		ClipID: "gone", Start: day(0).Add(3 * time.Minute), DurationMs: 1000, SampleRate: 4076, Audio: audio,
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.client.DeleteUser(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := r.client.ListSleepClips(ctx, a, from, to); err != nil || len(list) != 0 {
		t.Fatalf("after user delete: %+v, %v", list, err)
	}
	if exp, err := r.client.Export(ctx, a); err != nil || exp.SleepClips == nil || len(exp.SleepClips) != 0 {
		t.Fatalf("empty export: %+v, %v", exp.SleepClips, err)
	}

	// A device can delete a clip by its device and clip id, whoever owns it or not; a missing one
	// is not found and invalid references are refused.
	ref, err := r.client.PutSleepClip(ctx, testDev, a.ID, bodyapi.SleepClipPutRequest{
		ClipID: "by-ref", Start: day(0).Add(4 * time.Minute), DurationMs: 1000, SampleRate: 4076, Audio: audio,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.client.DeleteSleepClipRef(ctx, testDev, "by-ref"); err != nil {
		t.Fatalf("delete by ref: %v", err)
	}
	if err := r.client.DeleteSleepClipRef(ctx, testDev, "by-ref"); !errors.Is(err, bodyapi.ErrNotFound) {
		t.Fatalf("delete by ref twice: %v", err)
	}
	if _, err := r.client.SleepClipData(ctx, a, ref.ID); !errors.Is(err, bodyapi.ErrNotFound) {
		t.Fatalf("clip after delete by ref: %v", err)
	}
}

func TestPurgeSleepClipsDefaultsToSevenDaysAndTakesACallerWindow(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	a := r.sub(0)
	st := r.st.(*sqlstore.Store)
	upload := func(id string, ageDays int) int64 {
		t.Helper()
		c, err := r.client.PutSleepClip(ctx, testDev, a.ID, bodyapi.SleepClipPutRequest{
			ClipID: id, Start: day(0), DurationMs: 1000, SampleRate: 4076, Audio: bodyWAV(1),
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := st.ExecForTests(ctx, `UPDATE sleep_clips SET created_at = ? WHERE id = ?`, time.Now().UTC().AddDate(0, 0, -ageDays), c.ID); err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	upload("two-days-old", 2)
	if n, err := r.client.PurgeSleepClips(ctx, 7); err != nil || n != 0 {
		t.Fatalf("purge with a caller window: %d %v", n, err)
	}
	if n, err := r.client.PurgeSleepClips(ctx, 1); err != nil || n != 1 {
		t.Fatalf("purge with one day: %d %v", n, err)
	}
	upload("eight-days-old", 8)
	if n, err := r.client.PurgeSleepClips(ctx, 0); err != nil || n != 1 {
		t.Fatalf("default purge: %d %v", n, err)
	}
	for _, days := range []int{-1, maxPurgeDays + 1} {
		if _, err := r.client.PurgeSleepClips(ctx, days); !errors.Is(err, bodyapi.ErrInvalid) {
			t.Errorf("purge %d days: %v", days, err)
		}
	}
}

func TestSleepClipStoreFailuresAreAnsweredAsInternalErrors(t *testing.T) {
	boom := errors.New("disk on fire")
	from, to := day(0), day(1)
	q := clipQuery(from, to)
	putBody := clipPutBody(testDev, 0, nil)
	claimBody := `{"from":"` + from.Format(time.RFC3339Nano) + `","to":"` + to.Format(time.RFC3339Nano) + `"}`
	for name, tc := range map[string]struct {
		fail, method, path string
		scope              bodyapi.Scope
		device             bool
		target             bool
		body               string
		seed               func(*faultyStore, int64) int64
	}{
		"putting":       {"PutSleepClip", "POST", "/devices/" + testDev + "/sleep/clips", bodyapi.ScopeDeviceSleep, true, false, putBody, nil},
		"listing clips": {"ListSleepClips", "GET", "/users/{id}/sleep/clips?" + q, bodyapi.ScopeRead, false, false, "", nil},
		"downloading audio": {"SleepClipAudio", "GET", "/users/{id}/sleep/clips/1/data", bodyapi.ScopeRead, false, false, "", func(fs *faultyStore, uid int64) int64 {
			c, err := fs.BodyStore.PutSleepClip(context.Background(), testDev, uid, models.SleepClip{ClipID: "c1", Start: from, DurationMs: 1000, SampleRate: 4076}, bodyWAV(1))
			if err != nil {
				panic(err)
			}
			return c.ID
		}},
		"listing unassigned": {"ListUnassignedSleepClips", "GET", "/devices/" + testDev + "/sleep/clips/unassigned?" + q, bodyapi.ScopeDeviceSleep, true, false, "", nil},
		"claiming": {"ClaimSleepClips", "POST", "/devices/" + testDev + "/sleep/clips/unassigned/claim", bodyapi.ScopeDeviceSleep, true, true, claimBody, func(fs *faultyStore, _ int64) int64 {
			if _, err := fs.BodyStore.PutSleepClip(context.Background(), testDev, 0, models.SleepClip{ClipID: "c1", Start: from, DurationMs: 1000, SampleRate: 4076}, bodyWAV(1)); err != nil {
				panic(err)
			}
			return 0
		}},
		"deleting unassigned": {"DeleteUnassignedSleepClips", "DELETE", "/devices/" + testDev + "/sleep/clips/unassigned?" + q, bodyapi.ScopeDeviceSleep, true, false, "", func(fs *faultyStore, _ int64) int64 {
			if _, err := fs.BodyStore.PutSleepClip(context.Background(), testDev, 0, models.SleepClip{ClipID: "c1", Start: from, DurationMs: 1000, SampleRate: 4076}, bodyWAV(1)); err != nil {
				panic(err)
			}
			return 0
		}},
		"deleting a clip by ref": {"DeleteSleepClipRef", "DELETE", "/devices/" + testDev + "/sleep/clips/c1", bodyapi.ScopeDeviceSleep, true, false, "", nil},
		"deleting a clip": {"DeleteSleepClip", "DELETE", "/users/{id}/sleep/clips/1", bodyapi.ScopeWrite, false, false, "", func(fs *faultyStore, uid int64) int64 {
			c, err := fs.BodyStore.PutSleepClip(context.Background(), testDev, uid, models.SleepClip{ClipID: "c1", Start: from, DurationMs: 1000, SampleRate: 4076}, bodyWAV(1))
			if err != nil {
				panic(err)
			}
			return c.ID
		}},
		"purging":      {"PurgeSleepClips", "POST", "/sleep/clips/purge", bodyapi.ScopeAdmin, true, false, `{"days":3}`, nil},
		"export clips": {"ListSleepClips", "GET", "/users/{id}/export", bodyapi.ScopeRead, false, false, "", nil},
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
			if tc.seed != nil {
				id := tc.seed(fs, uid)
				path = strings.Replace(path, "/sleep/clips/1", "/sleep/clips/"+itoa(id), 1)
			}
			a := r.sleepCall(t, tc.method, path, primary, target, tc.body)
			if a.status != http.StatusInternalServerError || strings.Contains(a.raw, "disk") {
				t.Fatalf("got %d %s", a.status, a.raw)
			}
		})
	}
}
