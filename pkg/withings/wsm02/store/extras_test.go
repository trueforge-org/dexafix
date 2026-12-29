package matstore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/sleepnight"
	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

func testClip(id string, deviceID int64) Clip {
	return Clip{
		ID: id, DeviceID: deviceID, Start: t0.Add(-time.Minute), ReceivedAt: t0,
		ExpiresAt: t0.Add(matextras.ClipRetention), Duration: 4 * time.Second, SampleRate: 4076,
		Samples: 16288, Shift: 2, Aborted: false,
	}
}

func TestCommandsQueueUpsertListAndDelete(t *testing.T) {
	s, y := open(t)
	newMat(t, s, y, 7)
	if err := y.PutCommand(ctx, 7, QueuedCommand{Kind: matlive.CommandReboot, QueuedAt: t0, ExpiresAt: t0.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := y.PutCommand(ctx, 7, QueuedCommand{Kind: matlive.CommandClipsOn, QueuedAt: t0.Add(time.Second), ExpiresAt: t0.Add(2 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	// A second command of the same kind replaces the first.
	if err := y.PutCommand(ctx, 7, QueuedCommand{Kind: matlive.CommandReboot, QueuedAt: t0.Add(2 * time.Second), ExpiresAt: t0.Add(3 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	got, err := y.Commands(ctx, 7)
	if err != nil || len(got) != 2 || got[0].Kind != matlive.CommandClipsOn || got[1].Kind != matlive.CommandReboot ||
		!got[1].QueuedAt.Equal(t0.Add(2*time.Second)) || !got[1].ExpiresAt.Equal(t0.Add(3*time.Hour)) {
		t.Fatalf("commands: %+v %v", got, err)
	}
	if err := y.DeleteCommand(ctx, 7, matlive.CommandReboot); err != nil {
		t.Fatal(err)
	}
	if err := y.DeleteCommand(ctx, 7, matlive.CommandReboot); err != nil {
		t.Fatalf("deleting a missing command: %v", err)
	}
	if got, err = y.Commands(ctx, 7); err != nil || len(got) != 1 || got[0].Kind != matlive.CommandClipsOn {
		t.Fatalf("after delete: %+v %v", got, err)
	}
	if err := y.PutCommand(ctx, 99, QueuedCommand{Kind: matlive.CommandBLE, QueuedAt: t0, ExpiresAt: t0.Add(time.Hour)}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing device: %v", err)
	}
}

func TestSleepStateAndTransitionsAreSavedTogetherAndSealed(t *testing.T) {
	s, y := open(t)
	newMat(t, s, y, 7)
	if _, ok, err := y.SleepState(ctx, 7); err != nil || ok {
		t.Fatalf("empty state: %v %v", ok, err)
	}
	st := SleepState{
		State: sleepnight.StateAsleep, Since: t0, InBedSince: t0.Add(-time.Minute),
		ObservedAt: t0.Add(time.Minute), LastEventAt: t0.Add(time.Minute), LastEventType: 76,
	}
	tr := &SleepTransition{
		DeviceID: 7, At: t0.Add(time.Minute), From: sleepnight.StateAwake, To: sleepnight.StateAsleep,
		Since: t0.Add(time.Minute), Cause: "push_76",
	}
	if err := y.SaveSleepState(ctx, 7, st, tr); err != nil {
		t.Fatal(err)
	}
	got, ok, err := y.SleepState(ctx, 7)
	if err != nil || !ok || got.State != st.State || !got.Since.Equal(st.Since) ||
		!got.InBedSince.Equal(st.InBedSince) || !got.ObservedAt.Equal(st.ObservedAt) ||
		!got.LastEventAt.Equal(st.LastEventAt) || got.LastEventType != st.LastEventType {
		t.Fatalf("sleep state: %+v %v %v", got, ok, err)
	}
	var raw string
	if err := s.DB().NewSelect().TableExpr("wsm02_sleep_state").Column("data").Where("device_id = ?", 7).Scan(ctx, &raw); err != nil ||
		raw == "" || strings.Contains(raw, "asleep") {
		t.Fatalf("sleep state not sealed: %q %v", raw, err)
	}
	trs, err := y.SleepTransitions(ctx, 7, time.Time{})
	if err != nil || len(trs) != 1 || trs[0].DeviceID != 7 || trs[0].From != sleepnight.StateAwake ||
		trs[0].To != sleepnight.StateAsleep || trs[0].Cause != "push_76" || !trs[0].At.Equal(tr.At) ||
		!trs[0].Since.Equal(tr.Since) {
		t.Fatalf("transitions: %+v %v", trs, err)
	}
	if trs, err = y.SleepTransitions(ctx, 7, t0.Add(2*time.Minute)); err != nil || len(trs) != 0 {
		t.Fatalf("since filter: %+v %v", trs, err)
	}
	// A later state without a transition changes only the state.
	st.State = sleepnight.StateAwake
	st.ObservedAt = t0.Add(2 * time.Minute)
	if err := y.SaveSleepState(ctx, 7, st, nil); err != nil {
		t.Fatal(err)
	}
	if got, _, _ = y.SleepState(ctx, 7); got.State != sleepnight.StateAwake {
		t.Fatalf("updated state: %+v", got)
	}
	if trs, _ = y.SleepTransitions(ctx, 7, time.Time{}); len(trs) != 1 {
		t.Fatalf("transition count: %+v", trs)
	}
	if err := y.SaveSleepState(ctx, 99, st, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing device: %v", err)
	}
}

func TestSaveSleepStateRollsBackWhenTheTransitionFails(t *testing.T) {
	s, y := open(t)
	newMat(t, s, y, 7)
	if err := s.ExecForTests(ctx, "CREATE TRIGGER refuse BEFORE INSERT ON wsm02_sleep_transitions BEGIN SELECT RAISE(ABORT, 'refused'); END"); err != nil {
		t.Fatal(err)
	}
	st := SleepState{State: sleepnight.StateAsleep, ObservedAt: t0}
	tr := &SleepTransition{At: t0, From: sleepnight.StateAwake, To: sleepnight.StateAsleep, Cause: "push_76"}
	if err := y.SaveSleepState(ctx, 7, st, tr); err == nil {
		t.Fatal("no error")
	}
	if _, ok, err := y.SleepState(ctx, 7); err != nil || ok {
		t.Fatalf("the state was kept without its transition: %v %v", ok, err)
	}
}

func TestWifiAndKeyStatesRoundTripSealedAndClear(t *testing.T) {
	s, y := open(t)
	newMat(t, s, y, 7)
	if _, ok, err := y.WifiState(ctx, 7); err != nil || ok {
		t.Fatalf("empty wifi: %v %v", ok, err)
	}
	if _, ok, err := y.KeyState(ctx, 7); err != nil || ok {
		t.Fatalf("empty key: %v %v", ok, err)
	}
	wifi := WifiState{
		Current: Network{SSID: "home", Password: "current-password"},
		Pending: &WifiPending{
			Offer:     Network{SSID: "new-net", Password: "pending-password"},
			Stamps:    matextras.Stamps{Last: 100, Sent: []uint32{90, 100}},
			StartedAt: t0, ExpiresAt: t0.Add(2 * time.Hour),
		},
		Last: &WifiOutcome{At: t0, Kind: WifiOutcomeMoved, Status: matextras.WifiMoved, JoinCode: 1, DHCPCode: 2, TS: 88},
	}
	if err := y.SaveWifiState(ctx, 7, wifi); err != nil {
		t.Fatal(err)
	}
	gotWifi, ok, err := y.WifiState(ctx, 7)
	if err != nil || !ok || gotWifi.Current != wifi.Current || gotWifi.Pending == nil ||
		gotWifi.Pending.Offer != wifi.Pending.Offer || gotWifi.Pending.Stamps.Last != 100 ||
		len(gotWifi.Pending.Stamps.Sent) != 2 || gotWifi.Pending.Stamps.Sent[0] != 90 ||
		!gotWifi.Pending.StartedAt.Equal(t0) || !gotWifi.Pending.ExpiresAt.Equal(t0.Add(2*time.Hour)) ||
		gotWifi.Last == nil || *gotWifi.Last != *wifi.Last {
		t.Fatalf("wifi state: %+v %v %v", gotWifi, ok, err)
	}
	var raw string
	if err := s.DB().NewSelect().TableExpr("wsm02_wifi_state").Column("data").Where("device_id = ?", 7).Scan(ctx, &raw); err != nil ||
		strings.Contains(raw, "current-password") || strings.Contains(raw, "pending-password") {
		t.Fatalf("wifi secrets not sealed: %q %v", raw, err)
	}
	keyK := mustBluetoothKey(t, "000102030405060708090a0b0c0d0e0f")
	keyNew := mustBluetoothKey(t, "101112131415161718191a1b1c1d1e1f")
	keySt := KeyState{
		Current: keyK,
		Pending: &KeyPending{
			NewKey: keyNew, Stamps: matextras.Stamps{Last: 200, Sent: []uint32{180, 200}},
			StartedAt: t0, ExpiresAt: t0.Add(2 * time.Hour),
		},
		Last: &KeyOutcome{At: t0, Kind: KeyOutcomeRejected, Status: matextras.KeyWriteFailed, TS: 180, Terminal: false},
	}
	if err := y.SaveKeyState(ctx, 7, keySt); err != nil {
		t.Fatal(err)
	}
	gotKey, ok, err := y.KeyState(ctx, 7)
	if err != nil || !ok || gotKey.Current != keyK || gotKey.Pending == nil || gotKey.Pending.NewKey != keyNew ||
		gotKey.Pending.Stamps.Last != 200 || len(gotKey.Pending.Stamps.Sent) != 2 ||
		!gotKey.Pending.ExpiresAt.Equal(t0.Add(2*time.Hour)) || gotKey.Last == nil || *gotKey.Last != *keySt.Last {
		t.Fatalf("key state: %+v %v %v", gotKey, ok, err)
	}
	var rawKey string
	if err := s.DB().NewSelect().TableExpr("wsm02_key_state").Column("data").Where("device_id = ?", 7).Scan(ctx, &rawKey); err != nil ||
		strings.Contains(rawKey, keyK.Hex()) || strings.Contains(rawKey, keyNew.Hex()) {
		t.Fatalf("bluetooth keys not sealed: %q %v", rawKey, err)
	}
	// Clearing pending and last works, and a zero current key stays zero.
	if err := y.SaveWifiState(ctx, 7, WifiState{Current: Network{SSID: "home"}}); err != nil {
		t.Fatal(err)
	}
	if gotWifi, _, _ = y.WifiState(ctx, 7); gotWifi.Pending != nil || gotWifi.Last != nil || gotWifi.Current.Password != "" {
		t.Fatalf("cleared wifi: %+v", gotWifi)
	}
	if err := y.SaveKeyState(ctx, 7, KeyState{}); err != nil {
		t.Fatal(err)
	}
	if gotKey, _, _ = y.KeyState(ctx, 7); gotKey.Current != (matextras.BluetoothKey{}) || gotKey.Pending != nil || gotKey.Last != nil {
		t.Fatalf("cleared key: %+v", gotKey)
	}
	if err := y.SaveWifiState(ctx, 99, wifi); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wifi missing device: %v", err)
	}
	if err := y.SaveKeyState(ctx, 99, keySt); !errors.Is(err, ErrNotFound) {
		t.Fatalf("key missing device: %v", err)
	}
}

func mustBluetoothKey(t *testing.T, s string) matextras.BluetoothKey {
	t.Helper()
	k, err := matextras.ParseBluetoothKey(s)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestCalibrationRoundTripsAndUpserts(t *testing.T) {
	s, y := open(t)
	newMat(t, s, y, 7)
	if _, ok, err := y.Calibration(ctx, 7); err != nil || ok {
		t.Fatalf("empty calibration: %v %v", ok, err)
	}
	c := Calibration{Enabled: true, Limits: matextras.Limits{Entry: 500, Score: 600, ExitTicks: 12, PartnerRatio: 3, PartnerWeight: 4}}
	if err := y.SetCalibration(ctx, 7, c); err != nil {
		t.Fatal(err)
	}
	got, ok, err := y.Calibration(ctx, 7)
	if err != nil || !ok || got != c {
		t.Fatalf("calibration: %+v %v %v", got, ok, err)
	}
	c.Enabled = false
	c.Limits.Entry = 120
	if err := y.SetCalibration(ctx, 7, c); err != nil {
		t.Fatal(err)
	}
	if got, _, _ = y.Calibration(ctx, 7); got != c {
		t.Fatalf("updated calibration: %+v", got)
	}
	if err := y.SetCalibration(ctx, 99, c); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing device: %v", err)
	}
	if err := s.ExecForTests(ctx, "UPDATE wsm02_calibration SET entry_limit = -1"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := y.Calibration(ctx, 7); err == nil {
		t.Fatal("a corrupt calibration value was accepted")
	}
}

func TestClipsAddListGetDeleteCapAndExpiredDrop(t *testing.T) {
	s, y := open(t)
	newMat(t, s, y, 7)
	newMat(t, s, y, 8)
	c := testClip("clip-1", 7)
	if err := y.AddClip(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err := y.AddClip(ctx, c); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate clip: %v", err)
	}
	if err := y.AddClip(ctx, Clip{ID: "", DeviceID: 7}); !errors.Is(err, ErrBadClip) {
		t.Fatalf("bad clip: %v", err)
	}
	bad := testClip("bad-time", 7)
	bad.ExpiresAt = bad.ReceivedAt
	if err := y.AddClip(ctx, bad); !errors.Is(err, ErrBadClip) {
		t.Fatalf("bad times: %v", err)
	}
	second := testClip("clip-2", 7)
	second.Start = t0.Add(time.Second)
	second.ReceivedAt = t0.Add(time.Minute)
	second.ExpiresAt = t0.Add(time.Hour)
	if err := y.AddClip(ctx, second); err != nil {
		t.Fatal(err)
	}
	clips, err := y.Clips(ctx, 7)
	if err != nil || len(clips) != 2 || clips[0].ID != "clip-1" || clips[1].ID != "clip-2" ||
		clips[0].Start != c.Start || clips[0].Duration != c.Duration || clips[0].SampleRate != c.SampleRate ||
		clips[0].Samples != c.Samples || clips[0].Shift != c.Shift || clips[0].Aborted != c.Aborted ||
		!clips[0].ExpiresAt.Equal(c.ExpiresAt) {
		t.Fatalf("clips: %+v %v", clips, err)
	}
	var raw string
	if err := s.DB().NewSelect().TableExpr("wsm02_clips").Column("data").Where("clip_id = ?", "clip-1").Scan(ctx, &raw); err != nil ||
		strings.Contains(raw, "4076") {
		t.Fatalf("clip metadata not sealed: %q %v", raw, err)
	}
	got, err := y.Clip(ctx, "clip-1")
	if err != nil || got.ID != "clip-1" || got.DeviceID != 7 {
		t.Fatalf("clip: %+v %v", got, err)
	}
	if _, err := y.Clip(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing clip: %v", err)
	}
	if err := y.DeleteClip(ctx, 8, "clip-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("clip of another mat: %v", err)
	}
	if err := y.DeleteClip(ctx, 7, "clip-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := y.Clip(ctx, "clip-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted clip: %v", err)
	}
	// An expired clip of the same mat is dropped when a new one arrives.
	expired := testClip("expired", 7)
	expired.ReceivedAt = t0.Add(-2 * time.Hour)
	expired.Start = t0.Add(-2 * time.Hour)
	expired.ExpiresAt = t0.Add(-time.Hour)
	if err := y.AddClip(ctx, expired); err != nil {
		t.Fatal(err)
	}
	if cl, _ := y.Clips(ctx, 7); len(cl) != 2 {
		t.Fatalf("before expired drop: %+v", cl)
	}
	next := testClip("clip-3", 7)
	next.ReceivedAt = t0
	next.ExpiresAt = t0.Add(time.Hour)
	if err := y.AddClip(ctx, next); err != nil {
		t.Fatal(err)
	}
	if cl, _ := y.Clips(ctx, 7); len(cl) != 2 {
		t.Fatalf("expired clip kept: %+v", cl)
	}
	if err := y.AddClip(ctx, testClip("nope", 99)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing device: %v", err)
	}
	// The per-mat cap is 60 live clips.
	for i := range matextras.MaxClipsPerMat - 2 {
		c := testClip(fmt.Sprintf("cap-%d", i), 8)
		c.ReceivedAt = t0.Add(time.Duration(i) * time.Second)
		c.ExpiresAt = c.ReceivedAt.Add(matextras.ClipRetention)
		if err := y.AddClip(ctx, c); err != nil {
			t.Fatalf("cap clip %d: %v", i, err)
		}
	}
	for i := range 2 {
		c := testClip(fmt.Sprintf("cap-extra-%d", i), 8)
		c.ReceivedAt = t0.Add(time.Minute + time.Duration(i)*time.Second)
		c.ExpiresAt = c.ReceivedAt.Add(matextras.ClipRetention)
		if err := y.AddClip(ctx, c); err != nil {
			t.Fatalf("extra cap clip %d: %v", i, err)
		}
	}
	full := testClip("too-many", 8)
	full.ReceivedAt = t0.Add(2 * time.Minute)
	full.ExpiresAt = full.ReceivedAt.Add(matextras.ClipRetention)
	if err := y.AddClip(ctx, full); !errors.Is(err, ErrTooManyClips) {
		t.Fatalf("clip cap: %v", err)
	}
}

func TestPurgeExtrasIsBoundedAndRemovesOnlyExpiredRows(t *testing.T) {
	now := t0
	s, y := open(t)
	newMat(t, s, y, 7)
	for i, expires := range []time.Time{now.Add(-2 * time.Minute), now.Add(-time.Minute), now.Add(time.Hour)} {
		if err := y.PutCommand(ctx, 7, QueuedCommand{
			Kind: matlive.Command(fmt.Sprintf("cmd-%d", i)), QueuedAt: now.Add(-time.Hour), ExpiresAt: expires,
		}); err != nil {
			t.Fatal(err)
		}
	}
	oldAt := now.Add(-TransitionRetention - time.Hour)
	for i := range 2 {
		st := SleepState{State: sleepnight.StateAsleep, ObservedAt: oldAt.Add(time.Duration(i) * time.Minute)}
		tr := &SleepTransition{DeviceID: 7, At: oldAt.Add(time.Duration(i) * time.Minute), From: sleepnight.StateAway, To: sleepnight.StateAsleep, Cause: "minutes"}
		if err := y.SaveSleepState(ctx, 7, st, tr); err != nil {
			t.Fatal(err)
		}
	}
	fresh := SleepState{State: sleepnight.StateAwake, ObservedAt: now}
	if err := y.SaveSleepState(ctx, 7, fresh, &SleepTransition{DeviceID: 7, At: now, From: sleepnight.StateAsleep, To: sleepnight.StateAwake, Cause: "push_77"}); err != nil {
		t.Fatal(err)
	}
	newClip := testClip("new-clip", 7)
	if err := y.AddClip(ctx, newClip); err != nil {
		t.Fatal(err)
	}
	oldClip := testClip("old-clip", 7)
	oldClip.ReceivedAt = now.Add(-2 * time.Hour)
	oldClip.ExpiresAt = now.Add(-time.Hour)
	if err := y.AddClip(ctx, oldClip); err != nil {
		t.Fatal(err)
	}
	if n, err := y.PurgeExtras(ctx, now, 1); err != nil || n != 3 {
		t.Fatalf("first bounded purge: %d %v", n, err)
	}
	if got, _ := y.Commands(ctx, 7); len(got) != 2 {
		t.Fatalf("commands after first purge: %+v", got)
	}
	if n, err := y.PurgeExtras(ctx, now, 10); err != nil || n != 2 {
		t.Fatalf("second purge: %d %v", n, err)
	}
	if got, _ := y.Commands(ctx, 7); len(got) != 1 || !got[0].ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("live command went: %+v", got)
	}
	if got, _ := y.SleepTransitions(ctx, 7, time.Time{}); len(got) != 1 || !got[0].At.Equal(now) {
		t.Fatalf("transitions after purge: %+v", got)
	}
	if got, _ := y.Clips(ctx, 7); len(got) != 1 || got[0].ID != "new-clip" {
		t.Fatalf("clips after purge: %+v", got)
	}
	if n, err := y.PurgeExtras(ctx, now, 10); err != nil || n != 0 {
		t.Fatalf("third purge: %d %v", n, err)
	}
	if n, err := y.PurgeExtras(ctx, now, 0); err != nil || n != 0 {
		t.Fatalf("zero batch: %d %v", n, err)
	}
}

func TestCorruptSealedExtrasFailClosed(t *testing.T) {
	s, y := open(t)
	newMat(t, s, y, 7)
	sealedBad := y.sealer.Seal(sleepStateContext(7), "{not json")
	if err := s.ExecForTests(ctx, "INSERT INTO wsm02_sleep_state (device_id, data, updated_at) VALUES (?, ?, ?)", 7, sealedBad, t0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := y.SleepState(ctx, 7); err == nil {
		t.Fatal("corrupt sleep state accepted")
	}
	if err := s.ExecForTests(ctx, "INSERT INTO wsm02_wifi_state (device_id, data, updated_at) VALUES (?, ?, ?)", 7,
		y.sealer.Seal(wifiStateContext(7), "{bad"), t0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := y.WifiState(ctx, 7); err == nil {
		t.Fatal("corrupt wifi state accepted")
	}
	if err := s.ExecForTests(ctx, "INSERT INTO wsm02_key_state (device_id, data, updated_at) VALUES (?, ?, ?)", 7,
		y.sealer.Seal(keyStateContext(7), `{"current":"not-a-key"}`), t0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := y.KeyState(ctx, 7); err == nil {
		t.Fatal("corrupt bluetooth key accepted")
	}
	id := "tr-bad"
	if err := s.ExecForTests(ctx, "INSERT INTO wsm02_sleep_transitions (transition_id, device_id, created_at, data) VALUES (?, ?, ?, ?)",
		id, 7, t0, y.sealer.Seal(sleepTransitionContext(id), "{bad")); err != nil {
		t.Fatal(err)
	}
	if _, err := y.SleepTransitions(ctx, 7, time.Time{}); err == nil {
		t.Fatal("corrupt transition accepted")
	}
	if err := s.ExecForTests(ctx, "INSERT INTO wsm02_clips (clip_id, device_id, expires_at, data) VALUES (?, ?, ?, ?)",
		"clip-bad", 7, t0.Add(time.Hour), y.sealer.Seal(clipContext("clip-bad"), "{bad")); err != nil {
		t.Fatal(err)
	}
	if _, err := y.Clips(ctx, 7); err == nil {
		t.Fatal("corrupt clip metadata accepted")
	}
	if _, err := y.Clip(ctx, "clip-bad"); err == nil {
		t.Fatal("corrupt single clip metadata accepted")
	}
}

func TestExtrasCallsFailWhenTheirTableIsBroken(t *testing.T) {
	cases := []struct {
		table string
		name  string
		run   func(y *SQL) error
	}{
		{"wsm02_commands", "put", func(y *SQL) error {
			return y.PutCommand(ctx, 7, QueuedCommand{Kind: matlive.CommandReboot, QueuedAt: t0, ExpiresAt: t0.Add(time.Hour)})
		}},
		{"wsm02_commands", "list", func(y *SQL) error { _, err := y.Commands(ctx, 7); return err }},
		{"wsm02_commands", "delete", func(y *SQL) error { return y.DeleteCommand(ctx, 7, matlive.CommandReboot) }},
		{"wsm02_sleep_state", "get", func(y *SQL) error { _, _, err := y.SleepState(ctx, 7); return err }},
		{"wsm02_sleep_state", "save", func(y *SQL) error {
			return y.SaveSleepState(ctx, 7, SleepState{State: sleepnight.StateAway, ObservedAt: t0}, nil)
		}},
		{"wsm02_sleep_transitions", "list", func(y *SQL) error { _, err := y.SleepTransitions(ctx, 7, time.Time{}); return err }},
		{"wsm02_wifi_state", "get", func(y *SQL) error { _, _, err := y.WifiState(ctx, 7); return err }},
		{"wsm02_wifi_state", "save", func(y *SQL) error { return y.SaveWifiState(ctx, 7, WifiState{}) }},
		{"wsm02_key_state", "get", func(y *SQL) error { _, _, err := y.KeyState(ctx, 7); return err }},
		{"wsm02_key_state", "save", func(y *SQL) error { return y.SaveKeyState(ctx, 7, KeyState{}) }},
		{"wsm02_calibration", "get", func(y *SQL) error { _, _, err := y.Calibration(ctx, 7); return err }},
		{"wsm02_calibration", "set", func(y *SQL) error { return y.SetCalibration(ctx, 7, Calibration{}) }},
		{"wsm02_clips", "add", func(y *SQL) error { return y.AddClip(ctx, testClip("c", 7)) }},
		{"wsm02_clips", "list", func(y *SQL) error { _, err := y.Clips(ctx, 7); return err }},
		{"wsm02_clips", "get", func(y *SQL) error { _, err := y.Clip(ctx, "c"); return err }},
		{"wsm02_clips", "delete", func(y *SQL) error { return y.DeleteClip(ctx, 7, "c") }},
		{"wsm02_commands", "purge", func(y *SQL) error { _, err := y.PurgeExtras(ctx, t0, 10); return err }},
		{"wsm02_clips", "purge", func(y *SQL) error { _, err := y.PurgeExtras(ctx, t0, 10); return err }},
	}
	for _, c := range cases {
		t.Run(c.table+"/"+c.name, func(t *testing.T) {
			s, y := open(t)
			newMat(t, s, y, 7)
			breakTable(t, s, c.table)
			err := c.run(y)
			if err == nil || errors.Is(err, ErrNotFound) {
				t.Fatalf("want a database error, got %v", err)
			}
		})
	}
}

func TestExtrasEncodingFallbacksAndTamperedCiphertext(t *testing.T) {
	s, y := open(t)
	newMat(t, s, y, 7)
	far := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := y.SaveSleepState(ctx, 7, SleepState{State: sleepnight.StateAsleep, Since: far, ObservedAt: t0}, nil); err == nil {
		t.Fatal("sleep state with an out-of-range time was encoded")
	}
	if err := y.SaveSleepState(ctx, 7, SleepState{State: sleepnight.StateAsleep, ObservedAt: t0}, &SleepTransition{At: far}); err == nil {
		t.Fatal("sleep transition with an out-of-range time was encoded")
	}
	if err := y.SaveWifiState(ctx, 7, WifiState{Pending: &WifiPending{StartedAt: far, ExpiresAt: t0}}); err == nil {
		t.Fatal("wifi state with an out-of-range time was encoded")
	}
	if err := y.SaveKeyState(ctx, 7, KeyState{Pending: &KeyPending{StartedAt: t0, ExpiresAt: far}}); err == nil {
		t.Fatal("key state with an out-of-range time was encoded")
	}
	badClip := testClip("far", 7)
	badClip.Start = far
	if err := y.AddClip(ctx, badClip); err == nil {
		t.Fatal("clip with an out-of-range time was encoded")
	}
	// Zero times take the store's clock and the transition falls back to the state's observation time.
	if err := y.SaveSleepState(ctx, 7, SleepState{State: sleepnight.StateAway}, &SleepTransition{From: sleepnight.StateUnknown, To: sleepnight.StateAway}); err != nil {
		t.Fatal(err)
	}
	// Two clips received at the same moment sort by id.
	for _, id := range []string{"clip-b", "clip-a"} {
		c := testClip(id, 7)
		c.ReceivedAt = t0
		c.ExpiresAt = t0.Add(time.Hour)
		if err := y.AddClip(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	if cl, err := y.Clips(ctx, 7); err != nil || len(cl) < 2 || cl[0].ID != "clip-a" || cl[1].ID != "clip-b" {
		t.Fatalf("tie order: %+v %v", cl, err)
	}
	// A clip insert that fails for a reason other than a duplicate is reported as that error.
	if err := s.ExecForTests(ctx, "CREATE TRIGGER refuse_clip BEFORE INSERT ON wsm02_clips BEGIN SELECT RAISE(ABORT, 'refused'); END"); err != nil {
		t.Fatal(err)
	}
	if err := y.AddClip(ctx, testClip("refused", 7)); err == nil || errors.Is(err, ErrDuplicate) {
		t.Fatalf("insert failure: %v", err)
	}
	if err := s.ExecForTests(ctx, "DROP TRIGGER refuse_clip"); err != nil {
		t.Fatal(err)
	}

	// Ciphertext from another key or tampered bytes fails to open instead of reading as empty.
	s2, y2 := open(t)
	newMat(t, s2, y2, 7)
	if err := s2.ExecForTests(ctx, "INSERT INTO wsm02_sleep_state (device_id, data, updated_at) VALUES (?, ?, ?)", 7,
		y2.sealer.Seal(sleepStateContext(8), "{}"), t0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := y2.SleepState(ctx, 7); err == nil {
		t.Fatal("sleep state sealed for another row opened")
	}
	if err := s2.ExecForTests(ctx, "INSERT INTO wsm02_wifi_state (device_id, data, updated_at) VALUES (?, ?, ?)", 7,
		y2.sealer.Seal(wifiStateContext(8), "{}"), t0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := y2.WifiState(ctx, 7); err == nil {
		t.Fatal("wifi state sealed for another row opened")
	}
	if err := s2.ExecForTests(ctx, "INSERT INTO wsm02_key_state (device_id, data, updated_at) VALUES (?, ?, ?)", 7,
		y2.sealer.Seal(keyStateContext(8), "{}"), t0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := y2.KeyState(ctx, 7); err == nil {
		t.Fatal("key state sealed for another row opened")
	}
	if err := s2.ExecForTests(ctx, "INSERT INTO wsm02_sleep_transitions (transition_id, device_id, created_at, data) VALUES (?, ?, ?, ?)",
		"tr-tampered", 7, t0, y2.sealer.Seal(sleepTransitionContext("other"), "{}")); err != nil {
		t.Fatal(err)
	}
	if _, err := y2.SleepTransitions(ctx, 7, time.Time{}); err == nil {
		t.Fatal("transition sealed for another row opened")
	}
	if err := s2.ExecForTests(ctx, "INSERT INTO wsm02_clips (clip_id, device_id, expires_at, data) VALUES (?, ?, ?, ?)",
		"clip-tampered", 7, t0.Add(time.Hour), y2.sealer.Seal(clipContext("other"), "{}")); err != nil {
		t.Fatal(err)
	}
	if _, err := y2.Clips(ctx, 7); err == nil {
		t.Fatal("clip sealed for another row opened")
	}
	if _, err := y2.Clip(ctx, "clip-tampered"); err == nil {
		t.Fatal("tampered single clip opened")
	}
	// A corrupt pending Bluetooth key also fails closed.
	if err := s2.ExecForTests(ctx, "UPDATE wsm02_key_state SET data = ? WHERE device_id = ?",
		y2.sealer.Seal(keyStateContext(7), `{"pending":{"new_key":"bad"}}`), 7); err != nil {
		t.Fatal(err)
	}
	if _, _, err := y2.KeyState(ctx, 7); err == nil {
		t.Fatal("corrupt pending key accepted")
	}
}

func TestWithDeviceExtrasRollsBackAndRotateSecretsClearsExtras(t *testing.T) {
	s, y := open(t)
	newMat(t, s, y, 7)
	boom := errors.New("rollback")
	if err := y.WithDeviceExtras(ctx, 7, func(ctx context.Context, tx Extras) error {
		if err := tx.SaveWifiState(ctx, 7, WifiState{Current: Network{SSID: "Net", Password: "password"}}); err != nil {
			return err
		}
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("rollback error: %v", err)
	}
	if _, ok, err := y.WifiState(ctx, 7); err != nil || ok {
		t.Fatalf("rolled back wifi: %v %v", ok, err)
	}
	if err := y.PutCommand(ctx, 7, QueuedCommand{Kind: matlive.CommandReboot, QueuedAt: t0, ExpiresAt: t0.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := y.SaveWifiState(ctx, 7, WifiState{Current: Network{SSID: "Net", Password: "password"}, LastStamp: 55}); err != nil {
		t.Fatal(err)
	}
	if err := y.SaveKeyState(ctx, 7, KeyState{Current: matextras.BluetoothKey{1}, LastStamp: 66}); err != nil {
		t.Fatal(err)
	}
	if err := y.SaveSleepState(ctx, 7, SleepState{State: sleepnight.StateAsleep, ObservedAt: t0}, nil); err != nil {
		t.Fatal(err)
	}
	if err := y.RotateSecrets(ctx, 7, "new-secret", "new-account", 130, 6, "shared", t0); err != nil {
		t.Fatal(err)
	}
	d, err := y.DeviceByID(ctx, 7)
	if err != nil || d.Secret != "new-secret" || d.AccountSecret != "new-account" || d.Firmware != 130 {
		t.Fatalf("rotated device: %+v %v", d, err)
	}
	if cmds, err := y.Commands(ctx, 7); err != nil || len(cmds) != 0 {
		t.Fatalf("commands after reset: %+v %v", cmds, err)
	}
	if _, ok, err := y.WifiState(ctx, 7); err != nil || ok {
		t.Fatalf("wifi after reset: %v %v", ok, err)
	}
	if _, ok, err := y.KeyState(ctx, 7); err != nil || ok {
		t.Fatalf("key after reset: %v %v", ok, err)
	}
	if _, ok, err := y.SleepState(ctx, 7); err != nil || ok {
		t.Fatalf("sleep state after reset: %v %v", ok, err)
	}
	if err := y.WithDeviceExtras(ctx, 7, func(ctx context.Context, tx Extras) error {
		return tx.SaveKeyState(ctx, 7, KeyState{LastStamp: 77})
	}); err != nil {
		t.Fatal(err)
	}
	if err := y.RotateSecrets(ctx, 99, "s", "a", 130, 6, "shared", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing device rotation: %v", err)
	}
	if err := y.WithDeviceExtras(ctx, 99, func(context.Context, Extras) error { return nil }); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing device transaction: %v", err)
	}
	if ks, ok, err := y.KeyState(ctx, 7); err != nil || !ok || ks.LastStamp != 77 {
		t.Fatalf("committed key state: %+v %v %v", ks, ok, err)
	}
}
