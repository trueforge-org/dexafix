package matbackend

import (
	"context"
	"encoding/binary"
	"errors"
	"path/filepath"
	"testing"
	"time"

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
}

func (f *fakeClipBody) PutClip(context.Context, string, int64, extrasbackend.ClipUpload) error {
	f.puts++
	return f.putErr
}

func (f *fakeClipBody) DeleteClip(context.Context, string) error {
	f.deletes++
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
	mat := matstore.Device{DeviceID: 7, MAC: "AABBCC000001", Secret: "0123456789abcdef", Firmware: 129, State: matstore.StateActive}
	if err := y.AddDevice(ctx, mat, at); err != nil {
		t.Fatal(err)
	}
	return &Service{}, y, st, mat, at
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
	if clips, err := y.Clips(ctx, 7); err != nil || len(clips) != 1 {
		t.Fatalf("clip metadata: %+v %v", clips, err)
	}
	// A body failure removes the metadata row again and reports the error so the mat retries.
	body.putErr = errors.New("body down")
	if err := s.handleExtrasUpload(ctx, mat, req, now); !errors.Is(err, body.putErr) {
		t.Fatalf("body failure: %v", err)
	}
	if body.deletes != 1 {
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
	if body.puts != 2 {
		t.Fatalf("dropped uploads reached the body: %+v", body)
	}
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
	hs = s.extrasHeaders(ctx, mat, true)
	names := map[string]string{}
	for _, h := range hs {
		names[h.Name] = h.Value
	}
	if names["X-Yow-Wifi"] == "" || names["X-Yow-Kl"] == "" {
		t.Fatalf("offer headers: %+v", hs)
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
