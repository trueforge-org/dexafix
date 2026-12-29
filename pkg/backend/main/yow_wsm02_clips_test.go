package mainbackend

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	"github.com/trueforge-org/dexafix/pkg/withings/wsm02/extrasbackend"
	p "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	matsim "github.com/trueforge-org/dexafix/pkg/withings/wsm02/sim"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

func simClip(start time.Time) []byte {
	clip := make([]byte, 16+4+600)
	copy(clip, "YSNC")
	clip[4], clip[5] = 1, 1
	binary.LittleEndian.PutUint16(clip[8:], 4076)
	binary.LittleEndian.PutUint16(clip[10:], 1200)
	binary.LittleEndian.PutUint32(clip[12:], uint32(start.Unix()))
	return clip
}

func TestASimulatedSnoringClipIsPlayedOnlyByItsOwner(t *testing.T) {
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
	dev, hid := sleepHome(t, g, mats, aliceID, bobID)
	now := time.Now().UTC().Truncate(time.Second)
	if err := mats.SetSleeper(ctx, dev.ID, aliceID, now.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	c := matapi.InProcess(g.b.InternalHandler(), matDoor)
	upload := func(start time.Time) {
		t.Helper()
		sid := extrasLogin(t, c)
		out, err := c.Call(ctx, "clip", matapi.Request{Route: p.PathMaint, Kind: p.KindOther, Source: 1, Type: 9,
			Binary: simClip(start), TLS: true, SessionID: sid, MAC: matMAC, ClientAddr: "192.0.2.1", Host: matsim.DefaultHost})
		if err != nil || out.Status != 200 || string(out.Body) != string(p.OKReply()) {
			t.Fatalf("upload: %d %v %s", out.Status, err, out.Body)
		}
	}
	clips := func(id int64, ck *http.Cookie) []models.SleepClip {
		t.Helper()
		rep := g.do("GET", fmt.Sprintf("/users/%d/sleep/clips", id), nil, ck)
		if rep.Code != http.StatusOK {
			t.Fatalf("clips: %d %s", rep.Code, rep.body())
		}
		var out struct{ Items []models.SleepClip }
		rep.decode(t, &out)
		return out.Items
	}

	// Without an opt-in the upload is acknowledged and nothing is kept.
	upload(now.Add(-3 * time.Hour))
	if got := clips(aliceID, alice); len(got) != 0 {
		t.Fatalf("clip stored without opt-in: %+v", got)
	}
	save := func(on bool) {
		t.Helper()
		res := e2eDeviceResult(t, g, "POST", fmt.Sprintf("/users/%d/households/%d/sleep/%d", aliceID, hid, dev.ID),
			apiclient.SleepDeviceForm{Label: "Bed", TimeZone: "UTC", Enabled: true, SnoringClips: on}, alice)
		if res.Refused {
			t.Fatalf("save: %+v", res)
		}
	}
	save(true)
	upload(now.Add(-2 * time.Hour))
	upload(now.Add(-2 * time.Hour)) // a resend is the same clip
	got := clips(aliceID, alice)
	if len(got) != 1 || got[0].SampleRate != 4076 {
		t.Fatalf("alice clips: %+v", got)
	}
	path := fmt.Sprintf("/users/%d/sleep/clips/%d", aliceID, got[0].ID)
	rep := g.do("GET", path, nil, alice)
	if rep.Code != http.StatusOK || rep.Header().Get("Content-Type") != "audio/wav" || rep.body()[:4] != "RIFF" {
		t.Fatalf("audio: %d %v", rep.Code, rep.Header())
	}
	size := len(rep.body())
	rep = g.send("192.0.2.10", "GET", path, map[string]string{"Range": "bytes=0-3"}, nil, alice)
	if rep.Code != http.StatusPartialContent || rep.body() != "RIFF" || rep.Header().Get("Content-Range") != fmt.Sprintf("bytes 0-3/%d", size) {
		t.Fatalf("range: %d %v", rep.Code, rep.Header())
	}
	rep = g.send("192.0.2.10", "GET", path, map[string]string{"Range": fmt.Sprintf("bytes=%d-", size)}, nil, alice)
	if rep.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("bad range: %d", rep.Code)
	}

	// Another member sees nothing, neither on alice's path nor on their own.
	if len(clips(bobID, bob)) != 0 {
		t.Fatal("bob sees alice's clips")
	}
	for name, path := range map[string]string{
		"alice's path": path,
		"own path":     fmt.Sprintf("/users/%d/sleep/clips/%d", bobID, got[0].ID),
		"bad id":       fmt.Sprintf("/users/%d/sleep/clips/x", bobID),
	} {
		if rep := g.do("GET", path, nil, bob); rep.Code != http.StatusNotFound {
			t.Fatalf("%s: %d %s", name, rep.Code, rep.body())
		}
	}
	if rep := g.do("GET", path, nil); rep.Code != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", rep.Code)
	}
	if rep := g.do("GET", fmt.Sprintf("/users/%d/sleep/clips?from=x&to=y", aliceID), nil, alice); rep.Code != http.StatusBadRequest {
		t.Fatalf("bad window: %d", rep.Code)
	}

	// A clip from before the sleeper's consent is unassigned; it is nobody's until claimed, and an
	// owner can delete it.
	early := now.Add(-48 * time.Hour)
	upload(early)
	if len(clips(aliceID, alice)) != 1 {
		t.Fatal("unassigned clip was given to alice")
	}
	ref := bodyapi.DeviceRef(dev.ID)
	free, err := g.b.body.c.ListUnassignedSleepClips(ctx, ref, early.Add(-time.Hour), early.Add(time.Hour))
	if err != nil || len(free) != 1 {
		t.Fatalf("unassigned: %+v %v", free, err)
	}
	res := e2eDeviceResult(t, g, "POST", fmt.Sprintf("/users/%d/households/%d/sleep/%d/unassigned/delete", aliceID, hid, dev.ID),
		apiclient.SleepUnassignedForm{From: early.Add(-time.Hour), To: early.Add(time.Hour)}, alice)
	if res.Refused {
		t.Fatalf("delete unassigned: %+v", res)
	}
	if free, _ = g.b.body.c.ListUnassignedSleepClips(ctx, ref, early.Add(-time.Hour), early.Add(time.Hour)); len(free) != 0 {
		t.Fatalf("unassigned left: %+v", free)
	}

	// Opting out keeps the stored clip until retention and stops new ones. Other settings are kept.
	if err := mats.SetSettings(ctx, dev.ID, `{"lg":"nl"}`, now); err != nil {
		t.Fatal(err)
	}
	save(true)
	checkSettings := func(wantMM bool) {
		t.Helper()
		d, err := mats.DeviceByID(ctx, dev.ID)
		if err != nil || !strings.Contains(d.Settings, `"lg":"nl"`) || strings.Contains(d.Settings, `"mm"`) != wantMM {
			t.Fatalf("settings %q %v", d.Settings, err)
		}
	}
	checkSettings(true)
	save(true) // already on
	checkSettings(true)
	save(false)
	checkSettings(false)
	upload(now.Add(-time.Hour))
	if len(clips(aliceID, alice)) != 1 {
		t.Fatal("clip stored after opting out")
	}
	// Settings that are not JSON are reported, not overwritten.
	if err := mats.SetSettings(ctx, dev.ID, "{", now); err != nil {
		t.Fatal(err)
	}
	if err := g.b.sleepSaveClips(ctx, dev.ID, true); err == nil {
		t.Fatal("invalid settings were accepted")
	}

	// Retention removes old clips from the body service.
	if err := g.st.ExecForTests(ctx, `UPDATE sleep_clips SET created_at = ?`, now.AddDate(0, 0, -8)); err != nil {
		t.Fatal(err)
	}
	g.b.purgeWSM02(ctx, now.Add(8*24*time.Hour))
	if got := clips(aliceID, alice); len(got) != 0 {
		t.Fatalf("old clips kept: %+v", got)
	}
	// Store failures are answered as errors, not empty pages or silent success.
	if err := g.st.ExecForTests(ctx, `ALTER TABLE sleep_clips RENAME TO sleep_clips_gone`); err != nil {
		t.Fatal(err)
	}
	if rep := g.do("GET", fmt.Sprintf("/users/%d/sleep/clips", aliceID), nil, alice); rep.Code != http.StatusServiceUnavailable {
		t.Fatalf("clips with broken store: %d", rep.Code)
	}
	if rep := g.do("GET", fmt.Sprintf("/users/%d/sleep/clips/1", aliceID), nil, alice); rep.Code != http.StatusServiceUnavailable {
		t.Fatalf("audio with broken store: %d", rep.Code)
	}
	g.b.purgeWSM02(ctx, now.Add(8*24*time.Hour))
	seedSleep(t, g.b, dev.ID, 0, now.Add(-3*time.Hour), 5, 1)
	if rep := g.do("POST", fmt.Sprintf("/users/%d/households/%d/sleep/%d/unassigned/delete", aliceID, hid, dev.ID),
		apiclient.SleepUnassignedForm{From: now.Add(-4 * time.Hour), To: now.Add(-2 * time.Hour)}, alice); rep.Code != http.StatusServiceUnavailable {
		t.Fatalf("delete unassigned with broken clips: %d", rep.Code)
	}
	seedSleep(t, g.b, dev.ID, 0, now.Add(-3*time.Hour), 5, 1)
	if rep := g.do("POST", fmt.Sprintf("/users/%d/households/%d/sleep/%d/unassigned/claim", aliceID, hid, dev.ID),
		apiclient.SleepUnassignedForm{From: now.Add(-4 * time.Hour), To: now.Add(-2 * time.Hour), ToUserID: aliceID}, alice); rep.Code != http.StatusServiceUnavailable {
		t.Fatalf("claim with broken clips: %d", rep.Code)
	}
}

func TestMatClipBodyStoresPlaybackWAVAndDeletesByReference(t *testing.T) {
	g, _ := newSleepRig(t)
	ctx := context.Background()
	aliceID, _ := g.signUp("alice")
	u, err := g.st.GetUser(ctx, aliceID)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)
	upload, err := extrasbackend.ValidateClip(simClip(start), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	clip := matClipBody{g.b}
	if err := clip.PutClip(ctx, "c5-1", 5, aliceID, upload); err != nil {
		t.Fatal(err)
	}
	list, err := g.b.body.SleepClips(ctx, u, start.Add(-time.Hour), start.Add(time.Hour))
	if err != nil || len(list) != 1 || list[0].ClipID != "c5-1" || list[0].DurationMs != upload.Duration().Milliseconds() {
		t.Fatalf("stored clip: %+v %v", list, err)
	}
	audio, err := g.b.body.SleepClipData(ctx, u, list[0].ID)
	if err != nil || len(audio) < 44 || string(audio[:4]) != "RIFF" || binary.LittleEndian.Uint32(audio[24:28]) != 8152 {
		t.Fatalf("playback wav: %v %d", err, len(audio))
	}
	if err := clip.DeleteClip(ctx, 5, "c5-1"); err != nil {
		t.Fatal(err)
	}
	if err := clip.DeleteClip(ctx, 5, "c5-1"); err == nil {
		t.Fatal("deleting a missing clip succeeded")
	}
	if err := clip.PutClip(ctx, "bad", 5, 0, extrasbackend.ClipUpload{}); err == nil {
		t.Fatal("an invalid clip was accepted")
	}
}

type failingDeviceLookup struct {
	matstore.Registry
	err error
}

func (f failingDeviceLookup) DeviceByID(context.Context, int64) (matstore.Device, error) {
	return matstore.Device{}, f.err
}

func TestSleepClipOptInHandlesMissingAndFailingMatRows(t *testing.T) {
	g, _ := newSleepRig(t)
	ctx := context.Background()
	if err := (&Backend{}).sleepSaveClips(ctx, 1, true); err != nil {
		t.Fatalf("backend without mats: %v", err)
	}
	if err := g.b.sleepSaveClips(ctx, 99, true); err != nil {
		t.Fatalf("missing mat: %v", err)
	}
	orig := g.b.yow.mats.Service.Registry
	t.Cleanup(func() { g.b.yow.mats.Service.Registry = orig })
	g.b.yow.mats.Service.Registry = failingDeviceLookup{Registry: orig, err: errors.New("db down")}
	if err := g.b.sleepSaveClips(ctx, 1, true); err == nil {
		t.Fatal("lookup failure was swallowed")
	}
}
