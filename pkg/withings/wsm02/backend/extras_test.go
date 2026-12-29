package matbackend

import (
	"context"
	"encoding/binary"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	"github.com/trueforge-org/dexafix/pkg/withings/wsm02/extrasbackend"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	p "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

type fakeClipBody struct {
	putErr, deleteErr error
	puts, deletes     int
	clipID, deletedID string
	deviceID          int64
	target            int64
	upload            extrasbackend.ClipUpload
}

func (f *fakeClipBody) PutClip(_ context.Context, clipID string, deviceID, target int64, u extrasbackend.ClipUpload) error {
	f.puts++
	f.clipID, f.deviceID, f.target, f.upload = clipID, deviceID, target, u
	return f.putErr
}

func (f *fakeClipBody) DeleteClip(_ context.Context, deviceID int64, clipID string) error {
	f.deletes++
	f.deviceID, f.deletedID = deviceID, clipID
	return f.deleteErr
}

func extrasTestBackend(t *testing.T) (*Service, *matstore.SQL, *sqlstore.Store, matstore.Device, time.Time) {
	t.Helper()
	ctx := context.Background()
	st, err := sqlstore.Open(ctx, sqlstore.DriverSQLite,
		"file:"+filepath.Join(t.TempDir(), "extras.db")+"?_pragma=foreign_keys(1)", matstore.Options()...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	at := time.Unix(1_800_000_000, 0).UTC()
	if err := st.ExecForTests(ctx, "INSERT INTO shared_devices (id, kind, created_at, updated_at) VALUES (?, ?, ?, ?)",
		7, "wsm02-sleep", at, at); err != nil {
		t.Fatal(err)
	}
	y := matstore.NewSQL(st.DB(), st.Sealer())
	mat := matstore.Device{DeviceID: 7, MAC: "AABBCC000001", Secret: "0123456789abcdef", Firmware: 129, State: matstore.StateActive, Settings: `{"mm":false}`}
	if err := y.AddDevice(ctx, mat, at); err != nil {
		t.Fatal(err)
	}
	s := &Service{Registry: y, Active: func(context.Context, int64) (map[int64]models.HouseholdMember, error) {
		return map[int64]models.HouseholdMember{1: {UserID: 1, State: models.HouseholdMemberActive}}, nil
	}}
	return s, y, st, mat, at
}

func validClipBody(now time.Time) []byte {
	clip := make([]byte, 16+4+600)
	copy(clip, "YSNC")
	clip[4] = 1
	clip[5] = 1
	binary.LittleEndian.PutUint16(clip[8:], 4076)
	binary.LittleEndian.PutUint16(clip[10:], 1200)
	binary.LittleEndian.PutUint32(clip[12:], uint32(now.Add(-time.Hour).Unix()))
	return clip
}

func TestExtrasClipBodyHookStoresAndRollsBackMetadata(t *testing.T) {
	s, y, _, mat, now := extrasTestBackend(t)
	body := &fakeClipBody{}
	s.ConfigureExtras(y, body)
	ctx := context.Background()
	req := matapi.Request{Source: 1, Type: 9, Binary: validClipBody(now), TLS: true}
	if err := s.handleExtrasUpload(ctx, mat, req, now); err != nil {
		t.Fatal(err)
	}
	if body.puts != 1 || body.deletes != 0 {
		t.Fatalf("clip body calls: %+v", body)
	}
	if body.deviceID != 7 || body.target != 0 || body.upload.Clip.SampleRate != 4076 || body.clipID == "" {
		t.Fatalf("clip body put: %+v", body)
	}
	if clips, err := y.Clips(ctx, 7); err != nil || len(clips) != 1 || clips[0].ID != body.clipID {
		t.Fatalf("clip metadata: %+v %v", clips, err)
	}
	// A body failure removes the metadata row again and reports the error so the mat retries.
	body.putErr = errors.New("body down")
	// A failed resend keeps the clip stored before.
	if err := s.handleExtrasUpload(ctx, mat, req, now); !errors.Is(err, body.putErr) || body.deletes != 0 {
		t.Fatalf("failed resend: %v %+v", err, body)
	}
	other := validClipBody(now.Add(-time.Minute))
	if err := s.handleExtrasUpload(ctx, mat, matapi.Request{Source: 1, Type: 9, Binary: other, TLS: true}, now); !errors.Is(err, body.putErr) {
		t.Fatalf("body failure: %v", err)
	}
	if body.deletes != 1 || body.deviceID != 7 || body.deletedID == "" {
		t.Fatalf("metadata was not rolled back: %+v", body)
	}
	if clips, _ := y.Clips(ctx, 7); len(clips) != 1 {
		t.Fatalf("metadata after rollback: %+v", clips)
	}
	// A malformed clip and an unknown type 9 upload are acknowledged and dropped.
	if err := s.handleExtrasUpload(ctx, mat, matapi.Request{Source: 1, Type: 9, Binary: []byte("YSNC")}, now); err != nil {
		t.Fatal(err)
	}
	if err := s.handleExtrasUpload(ctx, mat, matapi.Request{Source: 1, Type: 9, Binary: []byte("NOPE"), TLS: true}, now); err != nil {
		t.Fatal(err)
	}
	if err := s.handleExtrasUpload(ctx, mat, matapi.Request{Source: 2, Type: 9, Binary: validClipBody(now)}, now); err != nil {
		t.Fatal(err)
	}
	if body.puts != 3 {
		t.Fatalf("dropped uploads reached the body: %+v", body)
	}
}

func TestExtrasClipsAreStoredForTheConsentingSleeperAndGatedByTheMicrophone(t *testing.T) {
	s, y, st, mat, now := extrasTestBackend(t)
	body := &fakeClipBody{}
	s.ConfigureExtras(y, body)
	ctx := context.Background()
	req := matapi.Request{Source: 1, Type: 9, Binary: validClipBody(now), TLS: true}

	// One sleeper consenting over the clip's window owns it.
	if err := y.SetSleeper(ctx, 7, 1, now.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.handleExtrasUpload(ctx, mat, req, now); err != nil {
		t.Fatal(err)
	}
	if body.puts != 1 || body.target != 1 {
		t.Fatalf("consenting sleeper was not the target: %+v", body)
	}

	// A clip outside the sleeper's consent is stored unassigned rather than guessed.
	early := validClipBody(now)
	binary.LittleEndian.PutUint32(early[12:], uint32(now.Add(-72*time.Hour).Unix()))
	if err := s.handleExtrasUpload(ctx, mat, matapi.Request{Source: 1, Type: 9, Binary: early}, now); err != nil {
		t.Fatal(err)
	}
	if body.puts != 2 || body.target != 0 {
		t.Fatalf("clip outside consent: %+v", body)
	}

	// Two active sleepers covering the same window leave the clip unassigned.
	s.Active = func(context.Context, int64) (map[int64]models.HouseholdMember, error) {
		return map[int64]models.HouseholdMember{1: {UserID: 1}, 2: {UserID: 2}}, nil
	}
	if err := st.ExecForTests(ctx, "INSERT INTO wsm02_sleepers (device_id, wire_id, user_id, valid_from, valid_until) VALUES (7, 9, 2, ?, ?)",
		now.Add(-48*time.Hour), now.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.handleExtrasUpload(ctx, mat, req, now); err != nil {
		t.Fatal(err)
	}
	if body.puts != 3 || body.target != 0 {
		t.Fatalf("ambiguous consent: %+v", body)
	}

	// A mat that is muted, not opted in or has unreadable settings stores nothing.
	for _, settings := range []string{`{"mm":true}`, "", `{}`, "{"} {
		closed := mat
		closed.Settings = settings
		late := validClipBody(now.Add(-time.Minute))
		if err := s.handleExtrasUpload(ctx, closed, matapi.Request{Source: 1, Type: 9, Binary: late, TLS: true}, now); err != nil {
			t.Fatal(err)
		}
		if body.puts != 3 {
			t.Fatalf("settings %q reached the body: %+v", settings, body)
		}
	}
	// A clip shorter than a millisecond still gets a one-second consent window.
	tiny := validClipBody(now.Add(-90 * time.Minute))
	binary.LittleEndian.PutUint16(tiny[10:], 2)
	tiny = append(tiny[:16], tiny[16:20]...)
	tiny = append(tiny, 0, 0)
	if err := s.handleExtrasUpload(ctx, mat, matapi.Request{Source: 1, Type: 9, Binary: tiny, TLS: true}, now); err != nil {
		t.Fatal(err)
	}
	if body.puts != 4 || body.target != 0 {
		t.Fatalf("tiny clip: %+v", body)
	}
	// The resends and the early clip are two clips in all, plus the tiny one.
	if clips, err := y.Clips(ctx, 7); err != nil || len(clips) != 3 {
		t.Fatalf("metadata: %+v %v", clips, err)
	}
	// A consent lookup failure is reported so the mat retries.
	s.Registry = failingSleepers{Registry: y}
	if err := s.handleExtrasUpload(ctx, mat, req, now); err == nil {
		t.Fatal("sleepers failure was swallowed")
	}
}

type failingSleepers struct{ matstore.Registry }

func (failingSleepers) Sleepers(context.Context, int64) ([]matstore.Sleeper, error) {
	return nil, errors.New("sleepers down")
}

func TestExtrasClipCommandFollowsMicrophoneAndSleeperConsent(t *testing.T) {
	s, y, _, mat, now := extrasTestBackend(t)
	s.ConfigureExtras(y, nil)
	ctx := context.Background()
	sleepers := consent{1: matstore.Sleeper{DeviceID: 7, WireID: 1, UserID: 1, ValidFrom: now.Add(-time.Hour)}}
	for name, tc := range map[string]struct {
		mat      matstore.Device
		fw       int
		sleepers consent
		want     matlive.Command
	}{
		"on with consent":           {mat, 129, sleepers, matlive.CommandClipsOn},
		"off with muted microphone": {matstore.Device{DeviceID: 7, Settings: `{"mm":true}`}, 129, sleepers, matlive.CommandClipsOff},
		"off without consent":       {mat, 129, consent{}, matlive.CommandClipsOff},
		"off without opt-in":        {matstore.Device{DeviceID: 7}, 129, sleepers, matlive.CommandClipsOff},
		"off with expired consent":  {mat, 129, consent{1: matstore.Sleeper{DeviceID: 7, WireID: 1, UserID: 1, ValidFrom: now.Add(-2 * time.Hour), ValidUntil: now.Add(-time.Hour)}}, matlive.CommandClipsOff},
	} {
		t.Run(name, func(t *testing.T) {
			if err := y.DeleteCommand(ctx, 7, matlive.CommandClipsOn); err != nil {
				t.Fatal(err)
			}
			if err := y.DeleteCommand(ctx, 7, matlive.CommandClipsOff); err != nil {
				t.Fatal(err)
			}
			s.queueClipCommand(ctx, tc.mat, tc.fw, tc.sleepers, now)
			cmds, err := y.Commands(ctx, 7)
			if err != nil || len(cmds) != 1 || cmds[0].Kind != tc.want {
				t.Fatalf("queued commands: %+v %v", cmds, err)
			}
		})
	}
	// A build below 109 gets no clip command.
	for _, kind := range []matlive.Command{matlive.CommandClipsOn, matlive.CommandClipsOff} {
		if err := y.DeleteCommand(ctx, 7, kind); err != nil {
			t.Fatal(err)
		}
	}
	s.queueClipCommand(ctx, mat, 108, sleepers, now)
	if cmds, _ := y.Commands(ctx, 7); len(cmds) != 0 {
		t.Fatalf("old build got a clip command: %+v", cmds)
	}
	// Without extras nothing is queued or panics.
	(&Service{}).queueClipCommand(ctx, mat, 129, sleepers, now)
}

func TestExtrasHeadersComeOnlyFromTLSAndCarryOffersAndCommands(t *testing.T) {
	s, y, _, mat, now := extrasTestBackend(t)
	s.ConfigureExtras(y, nil)
	ctx := context.Background()
	if err := y.PutCommand(ctx, 7, matstore.QueuedCommand{Kind: matlive.CommandReboot, QueuedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if got := s.extrasHeaders(ctx, mat, false); got != nil {
		t.Fatalf("plain HTTP headers: %+v", got)
	}
	hs := s.extrasHeaders(ctx, mat, true)
	if len(hs) != 1 || hs[0].Name != matlive.HeaderCommand || hs[0].Value != string(matlive.CommandReboot) {
		t.Fatalf("tls command header: %+v", hs)
	}
	if got := s.extrasHeaders(ctx, mat, true); got != nil {
		t.Fatalf("command was not consumed: %+v", got)
	}
	// Pending Wi-Fi and Bluetooth key offers ride on the same TLS reply and spend stamps.
	exp := now.Add(time.Hour)
	if err := y.SaveWifiState(ctx, 7, matstore.WifiState{Pending: &matstore.WifiPending{
		Offer: matstore.Network{SSID: "NewNet", Password: "newpassword1"}, StartedAt: now, ExpiresAt: exp,
	}}); err != nil {
		t.Fatal(err)
	}
	keyK, err := matextras.ParseBluetoothKey("101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	if err := y.SaveKeyState(ctx, 7, matstore.KeyState{Pending: &matstore.KeyPending{
		NewKey: keyK, StartedAt: now, ExpiresAt: exp,
	}}); err != nil {
		t.Fatal(err)
	}
	// Offers require a recent empty bed and build 119 for Wi-Fi.
	s.ObserveBed(7, true, time.Now().UTC())
	hs = s.extrasHeaders(ctx, mat, true)
	names := map[string]string{}
	for _, h := range hs {
		names[h.Name] = h.Value
	}
	if names["X-Yow-Wifi"] == "" || names["X-Yow-Kl"] == "" {
		t.Fatalf("offer headers: %+v", hs)
	}
	// A repeated check-in does not spend another stamp within five minutes, and a waiting change
	// keeps a queued command for a later reply.
	if again := s.extrasHeaders(ctx, mat, true); len(again) != 0 {
		t.Fatalf("spent a stamp again: %+v", again)
	}
	if err := y.PutCommand(ctx, 7, matstore.QueuedCommand{Kind: matlive.CommandReboot, QueuedAt: now, ExpiresAt: exp}); err != nil {
		t.Fatal(err)
	}
	if got := s.extrasHeaders(ctx, mat, true); len(got) != 0 {
		t.Fatalf("a command was delivered while a change is pending: %+v", got)
	}
	if err := y.SaveWifiState(ctx, 7, matstore.WifiState{}); err != nil {
		t.Fatal(err)
	}
	if err := y.SaveKeyState(ctx, 7, matstore.KeyState{}); err != nil {
		t.Fatal(err)
	}
	// A live command carries its key and target.
	if err := y.PutCommand(ctx, 7, matstore.QueuedCommand{Kind: matlive.CommandLive, QueuedAt: now, ExpiresAt: exp}); err != nil {
		t.Fatal(err)
	}
	s.LiveTarget = func(context.Context) string { return "203.0.113.9:8446" }
	hs = s.extrasHeaders(ctx, mat, true)
	names = map[string]string{}
	for _, h := range hs {
		names[h.Name] = h.Value
	}
	key, err := matlive.LiveKey(mat.MAC, mat.Secret)
	if err != nil {
		t.Fatal(err)
	}
	if names[matlive.HeaderCommand] != string(matlive.CommandLive) || names[matlive.HeaderLiveKey] != key.Hex() ||
		names[matlive.HeaderLiveTarget] != "203.0.113.9:8446" {
		t.Fatalf("live headers: %+v", hs)
	}
}

func TestExtrasUnconfiguredAndStoreFailurePaths(t *testing.T) {
	s, y, st, mat, now := extrasTestBackend(t)
	ctx := context.Background()
	if err := s.handleExtrasEvent(ctx, mat, p.Event{Type: p.EventAsleep, Time: time.Now().Add(-time.Minute).Unix()}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.PurgeExtras(ctx, now, 10); err != nil || n != 0 {
		t.Fatalf("unconfigured purge: %d %v", n, err)
	}
	s.ConfigureExtras(y, nil)
	if err := s.handleExtrasEvent(ctx, mat, p.Event{Type: p.EventAsleep, Time: time.Now().Add(-time.Minute).Unix()}); err != nil {
		t.Fatal(err)
	}
	got, ok, err := y.SleepState(ctx, 7)
	if err != nil || !ok || got.State != "asleep" {
		t.Fatalf("configured push: %+v %v %v", got, ok, err)
	}
	if n, err := s.PurgeExtras(ctx, now, 10); err != nil || n != 0 {
		t.Fatalf("configured purge: %d %v", n, err)
	}
	if err := st.ExecForTests(ctx, "ALTER TABLE wsm02_sleep_state RENAME TO wsm02_sleep_state_gone"); err != nil {
		t.Fatal(err)
	}
	if err := s.handleExtrasEvent(ctx, mat, p.Event{Type: p.EventAwake, Time: time.Now().Unix()}); err == nil {
		t.Fatal("store failure was swallowed")
	}
	s.ConfigureExtras(nil, nil)
	if s.extras != nil || s.extrasHeaders(ctx, mat, true) != nil {
		t.Fatal("extras not cleared")
	}
}

func signedReport(key matlive.Key, magic string, status byte, ts uint32) []byte {
	body := append([]byte(magic), 1, status, 0, 0)
	body = binary.LittleEndian.AppendUint32(body, ts)
	return binary.LittleEndian.AppendUint64(body, matlive.Tag(key, body))
}

func TestExtrasUploadHandlesSignedWifiAndKeyReports(t *testing.T) {
	s, y, _, mat, now := extrasTestBackend(t)
	s.ConfigureExtras(y, nil)
	ctx := context.Background()
	admin, err := matlive.AdminKey(mat.MAC, mat.Secret)
	if err != nil {
		t.Fatal(err)
	}
	now = time.Now().UTC()
	exp := now.Add(time.Hour)
	ts := uint32(now.Unix())
	if err := y.SaveWifiState(ctx, mat.DeviceID, matstore.WifiState{Pending: &matstore.WifiPending{
		Offer: matstore.Network{SSID: "NewNet", Password: "newpassword1"}, Stamps: matextras.Stamps{Last: ts, Sent: []uint32{ts}},
		StartedAt: now, ExpiresAt: exp,
	}}); err != nil {
		t.Fatal(err)
	}
	wifiBody := signedReport(admin, "YWFS", byte(matextras.WifiMoved), ts)
	if err := s.handleExtrasUpload(ctx, mat, matapi.Request{Source: 1, Type: 9, Binary: wifiBody, TLS: true}, now); err != nil {
		t.Fatal(err)
	}
	if w, _, _ := y.WifiState(ctx, mat.DeviceID); w.Pending != nil || w.Current.Password != "newpassword1" {
		t.Fatalf("wifi report not applied: %+v", w)
	}
	// A mat without a usable secret drops the Wi-Fi report without failing the sync.
	noSecret := mat
	noSecret.Secret = ""
	if err := s.handleExtrasUpload(ctx, noSecret, matapi.Request{Source: 1, Type: 9, Binary: wifiBody, TLS: true}, now); err != nil {
		t.Fatal(err)
	}

	newKey, err := matextras.ParseBluetoothKey("101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	if err := y.SaveKeyState(ctx, mat.DeviceID, matstore.KeyState{Pending: &matstore.KeyPending{
		NewKey: newKey, Stamps: matextras.Stamps{Last: ts, Sent: []uint32{ts}}, StartedAt: now, ExpiresAt: exp,
	}}); err != nil {
		t.Fatal(err)
	}
	keyBody := signedReport(admin, "YRKS", byte(matextras.KeyApplied), ts)
	if err := s.handleExtrasUpload(ctx, mat, matapi.Request{Source: 1, Type: 9, Binary: keyBody, TLS: true}, now); err != nil {
		t.Fatal(err)
	}
	if k, _, _ := y.KeyState(ctx, mat.DeviceID); k.Pending != nil || k.Current != newKey {
		t.Fatalf("key report not applied: %+v", k)
	}
	// Store failures on either report path are returned so the mat retries.
	s2, y2, st2, mat2, now2 := extrasTestBackend(t)
	s2.ConfigureExtras(y2, nil)
	now2 = time.Now().UTC()
	exp2 := now2.Add(time.Hour)
	ts2 := uint32(now2.Unix())
	if err := y2.SaveWifiState(ctx, mat2.DeviceID, matstore.WifiState{Pending: &matstore.WifiPending{
		Offer: matstore.Network{SSID: "NewNet", Password: "newpassword1"}, Stamps: matextras.Stamps{Last: ts2, Sent: []uint32{ts2}},
		StartedAt: now2, ExpiresAt: exp2,
	}}); err != nil {
		t.Fatal(err)
	}
	if err := st2.ExecForTests(ctx, "ALTER TABLE wsm02_wifi_state RENAME TO wsm02_wifi_state_gone"); err != nil {
		t.Fatal(err)
	}
	admin2, err := matlive.AdminKey(mat2.MAC, mat2.Secret)
	if err != nil {
		t.Fatal(err)
	}
	if err := s2.handleExtrasUpload(ctx, mat2, matapi.Request{Source: 1, Type: 9, Binary: signedReport(admin2, "YWFS", byte(matextras.WifiMoved), ts2), TLS: true}, now2); err == nil {
		t.Fatal("wifi store failure was swallowed")
	}
	if err := st2.ExecForTests(ctx, "ALTER TABLE wsm02_key_state RENAME TO wsm02_key_state_gone"); err != nil {
		t.Fatal(err)
	}
	if err := s2.handleExtrasUpload(ctx, mat2, matapi.Request{Source: 1, Type: 9, Binary: signedReport(admin2, "YRKS", byte(matextras.KeyApplied), ts2), TLS: true}, now2); err == nil {
		t.Fatal("key store failure was swallowed")
	}
}

type clipErrStore struct {
	matstore.Extras
	err error
}

func (c clipErrStore) AddClip(context.Context, matstore.Clip) error { return c.err }

func TestExtrasClipLimitAndStoreError(t *testing.T) {
	s, y, _, mat, now := extrasTestBackend(t)
	ctx := context.Background()
	clip := validClipBody(now)
	s.ConfigureExtras(clipErrStore{Extras: y, err: matstore.ErrTooManyClips}, nil)
	if err := s.handleExtrasUpload(ctx, mat, matapi.Request{Source: 1, Type: 9, Binary: clip, TLS: true}, now); err != nil {
		t.Fatalf("a full mat must still be acknowledged: %v", err)
	}
	sentinel := errors.New("store down")
	s.ConfigureExtras(clipErrStore{Extras: y, err: sentinel}, nil)
	if err := s.handleExtrasUpload(ctx, mat, matapi.Request{Source: 1, Type: 9, Binary: clip, TLS: true}, now); !errors.Is(err, sentinel) {
		t.Fatalf("store failure: %v", err)
	}
	// With no clip body hook attached, the metadata is still recorded and acknowledged.
	s.ConfigureExtras(y, nil)
	if err := s.handleExtrasUpload(ctx, mat, matapi.Request{Source: 1, Type: 9, Binary: clip, TLS: true}, now); err != nil {
		t.Fatalf("clip without body hook: %v", err)
	}
}
