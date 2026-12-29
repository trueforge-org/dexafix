package matbackend

import (
	"context"
	"errors"
	"testing"
	"time"

	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	"github.com/trueforge-org/dexafix/pkg/withings/wsm02/extrasbackend"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

func TestExtrasAdminQueuesWifiReportsRollsBackAndExpires(t *testing.T) {
	s, y, _, mat, _ := extrasTestBackend(t)
	s.ConfigureExtras(y, nil)
	ctx := context.Background()
	mat.Firmware = 118
	if err := s.QueueWifiChange(ctx, mat, "NewNet", "newpassword1"); !errors.Is(err, extrasbackend.ErrUnsupportedBuild) {
		t.Fatalf("old build: %v", err)
	}
	mat.Firmware = 129
	if err := s.QueueWifiChange(ctx, mat, "NewNet", "newpassword1"); !errors.Is(err, extrasbackend.ErrBedNotEmpty) {
		t.Fatalf("occupied bed: %v", err)
	}
	s.ObserveBed(mat.DeviceID, true, time.Now().UTC())
	if err := s.QueueWifiChange(ctx, mat, "NewNet", "newpassword1"); err != nil {
		t.Fatal(err)
	}
	if err := s.QueueWifiChange(ctx, mat, "OtherNet", "otherpassword"); !errors.Is(err, extrasbackend.ErrPending) {
		t.Fatalf("second wifi: %v", err)
	}
	if err := s.QueueBluetoothRotation(ctx, mat); !errors.Is(err, extrasbackend.ErrPending) {
		t.Fatalf("rekey during wifi: %v", err)
	}
	st, ok, err := y.WifiState(ctx, mat.DeviceID)
	if err != nil || !ok || st.Pending == nil || st.Pending.Offer.SSID != "NewNet" {
		t.Fatalf("pending wifi: %+v %v %v", st, ok, err)
	}
	headers := s.extrasHeaders(ctx, mat, true)
	found := false
	for _, h := range headers {
		found = found || h.Name == matextras.HeaderWifi
	}
	if !found {
		t.Fatalf("wifi offer not delivered: %+v", headers)
	}
	st, _, _ = y.WifiState(ctx, mat.DeviceID)
	admin, err := matlive.AdminKey(mat.MAC, mat.Secret)
	if err != nil {
		t.Fatal(err)
	}
	ts := st.Pending.Stamps.Sent[len(st.Pending.Stamps.Sent)-1]
	report := signedReport(admin, "YWFS", byte(matextras.WifiMoved), ts)
	if err := s.handleExtrasUpload(ctx, mat, matapi.Request{Source: 1, Type: 9, Binary: report, TLS: true}, time.Now()); err != nil {
		t.Fatal(err)
	}
	st, _, _ = y.WifiState(ctx, mat.DeviceID)
	if st.Pending != nil || st.Current.SSID != "NewNet" || st.Current.Password != "newpassword1" {
		t.Fatalf("moved wifi: %+v", st)
	}
	status, err := s.ExtrasStatus(ctx, mat.DeviceID)
	if err != nil || status.Wifi != "moved" || status.WifiCode != int(matextras.WifiMoved) {
		t.Fatalf("status after moved: %+v %v", status, err)
	}
	// A failed report rolls the pending change back while the old network remains current.
	s.ObserveBed(mat.DeviceID, true, time.Now().UTC())
	if err := s.QueueWifiChange(ctx, mat, "RollbackNet", "rollbackpass"); err != nil {
		t.Fatal(err)
	}
	if hs := s.extrasHeaders(ctx, mat, true); len(hs) == 0 {
		t.Fatal("no offer for the second Wi-Fi change")
	}
	st, _, _ = y.WifiState(ctx, mat.DeviceID)
	ts = st.Pending.Stamps.Sent[len(st.Pending.Stamps.Sent)-1]
	report = signedReport(admin, "YWFS", byte(matextras.WifiJoinFailed), ts)
	if err := s.handleExtrasUpload(ctx, mat, matapi.Request{Source: 1, Type: 9, Binary: report, TLS: true}, time.Now()); err != nil {
		t.Fatal(err)
	}
	st, _, _ = y.WifiState(ctx, mat.DeviceID)
	if st.Pending != nil || st.Current.SSID != "NewNet" || st.Last == nil || st.Last.Kind != matstore.WifiOutcomeRolledBack || st.Last.Status != matextras.WifiJoinFailed {
		t.Fatalf("rolled back wifi: %+v", st)
	}
	// An expired offer is settled as unknown without changing the current network.
	if err := y.SaveWifiState(ctx, mat.DeviceID, matstore.WifiState{
		Current: st.Current, Pending: &matstore.WifiPending{Offer: matstore.Network{SSID: "Old", Password: "password1"}, StartedAt: time.Now().Add(-3 * time.Hour), ExpiresAt: time.Now().Add(-time.Hour)},
	}); err != nil {
		t.Fatal(err)
	}
	status, err = s.ExtrasStatus(ctx, mat.DeviceID)
	if err != nil || status.Wifi != "unknown" {
		t.Fatalf("expired wifi status: %+v %v", status, err)
	}
}

func TestExtrasAdminRekeyUsesConfirmedKeyAndCommandsRequireEmptyBed(t *testing.T) {
	s, y, _, mat, _ := extrasTestBackend(t)
	s.ConfigureExtras(y, nil)
	ctx := context.Background()
	if err := s.QueueBluetoothRotation(ctx, mat); err != nil {
		t.Fatal(err)
	}
	if err := s.QueueBluetoothRotation(ctx, mat); !errors.Is(err, extrasbackend.ErrPending) {
		t.Fatalf("second rekey: %v", err)
	}
	old, err := s.BluetoothAccountKey(ctx, mat)
	if err != nil || old != mat.AccountSecret {
		t.Fatalf("old key before report: %q %v", old, err)
	}
	headers := s.extrasHeaders(ctx, mat, true)
	found := false
	for _, h := range headers {
		found = found || h.Name == matextras.HeaderBluetoothKey
	}
	if !found {
		t.Fatalf("key offer not delivered: %+v", headers)
	}
	st, ok, err := y.KeyState(ctx, mat.DeviceID)
	if err != nil || !ok || st.Pending == nil {
		t.Fatalf("pending key: %+v %v %v", st, ok, err)
	}
	newKey := st.Pending.NewKey
	admin, _ := matlive.AdminKey(mat.MAC, mat.Secret)
	ts := st.Pending.Stamps.Sent[len(st.Pending.Stamps.Sent)-1]
	// A retryable failure keeps the old key and the pending rotation.
	report := signedReport(admin, "YRKS", byte(matextras.KeyWriteFailed), ts)
	if err := s.handleExtrasUpload(ctx, mat, matapi.Request{Source: 1, Type: 9, Binary: report, TLS: true}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if key, _ := s.BluetoothAccountKey(ctx, mat); key != mat.AccountSecret {
		t.Fatalf("old key replaced before applied: %q", key)
	}
	if st, _, _ := y.KeyState(ctx, mat.DeviceID); st.Pending == nil || st.Last == nil || st.Last.Kind != matstore.KeyOutcomeRejected || st.Last.Terminal {
		t.Fatalf("rejected key state: %+v", st)
	}
	// The rejected stamp was consumed, so the next header makes a fresh stamp, and an applied
	// report rotates the key.
	if hs := s.extrasHeaders(ctx, mat, true); len(hs) == 0 {
		t.Fatal("no new key offer after the retryable failure")
	}
	st, _, _ = y.KeyState(ctx, mat.DeviceID)
	ts = st.Pending.Stamps.Sent[len(st.Pending.Stamps.Sent)-1]
	if st.Pending.Stamps.Last == 0 {
		t.Fatal("stamp not remembered")
	}
	report = signedReport(admin, "YRKS", byte(matextras.KeyApplied), ts)
	if err := s.handleExtrasUpload(ctx, mat, matapi.Request{Source: 1, Type: 9, Binary: report, TLS: true}, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := s.BluetoothAccountKey(ctx, mat)
	if err != nil || got != newKey.Hex() {
		t.Fatalf("confirmed key: %q want %q %v", got, newKey.Hex(), err)
	}
	status, err := s.ExtrasStatus(ctx, mat.DeviceID)
	if err != nil || status.Bluetooth != "applied" || status.BluetoothCode != int(matextras.KeyApplied) {
		t.Fatalf("status after applied: %+v %v", status, err)
	}
	// Commands need a recent empty bed.
	if err := s.QueueBedCommand(ctx, mat.DeviceID, matlive.CommandReboot); !errors.Is(err, extrasbackend.ErrBedNotEmpty) {
		t.Fatalf("command on occupied bed: %v", err)
	}
	s.ObserveBed(mat.DeviceID, true, time.Now().UTC())
	if err := s.QueueBedCommand(ctx, mat.DeviceID, matlive.CommandReboot); err != nil {
		t.Fatal(err)
	}
	if cmds, err := y.Commands(ctx, mat.DeviceID); err != nil || len(cmds) != 1 || cmds[0].Kind != matlive.CommandReboot {
		t.Fatalf("queued command: %+v %v", cmds, err)
	}
	// A persisted empty-bed event also satisfies the check when this process saw no minute.
	s2, y2, _, mat2, _ := extrasTestBackend(t)
	s2.ConfigureExtras(y2, nil)
	now := time.Now().UTC()
	if err := y2.SaveSleepState(ctx, mat2.DeviceID, matstore.SleepState{State: "away", ObservedAt: now}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s2.QueueBedCommand(ctx, mat2.DeviceID, matlive.CommandBLE); err != nil {
		t.Fatalf("persisted empty bed: %v", err)
	}
}

func TestExtrasAdminRejectsTerminalKeyReportsAndResolvesExpiry(t *testing.T) {
	s, y, _, mat, _ := extrasTestBackend(t)
	s.ConfigureExtras(y, nil)
	ctx := context.Background()
	if err := s.QueueBluetoothRotation(ctx, mat); err != nil {
		t.Fatal(err)
	}
	_ = s.extrasHeaders(ctx, mat, true)
	st, _, _ := y.KeyState(ctx, mat.DeviceID)
	admin, _ := matlive.AdminKey(mat.MAC, mat.Secret)
	ts := st.Pending.Stamps.Sent[len(st.Pending.Stamps.Sent)-1]
	// Terminal failure clears the pending rotation so the user can try again.
	report := signedReport(admin, "YRKS", byte(matextras.KeyNoAccount), ts)
	if err := s.handleExtrasUpload(ctx, mat, matapi.Request{Source: 1, Type: 9, Binary: report, TLS: true}, time.Now()); err != nil {
		t.Fatal(err)
	}
	status, err := s.ExtrasStatus(ctx, mat.DeviceID)
	if err != nil || status.Bluetooth != "rejected" || status.BluetoothCode != int(matextras.KeyNoAccount) {
		t.Fatalf("terminal key status: %+v %v", status, err)
	}
	if got, _ := s.BluetoothAccountKey(ctx, mat); got != mat.AccountSecret {
		t.Fatalf("key changed on failure: %q", got)
	}
	// Expiry settles a pending offer to unknown.
	if err := y.SaveKeyState(ctx, mat.DeviceID, matstore.KeyState{Pending: &matstore.KeyPending{
		NewKey: matextras.BluetoothKey{1}, StartedAt: time.Now().Add(-3 * time.Hour), ExpiresAt: time.Now().Add(-time.Hour),
	}}); err != nil {
		t.Fatal(err)
	}
	status, err = s.ExtrasStatus(ctx, mat.DeviceID)
	if err != nil || status.Bluetooth != "unknown" {
		t.Fatalf("expired key status: %+v %v", status, err)
	}
	if got, _ := s.BluetoothAccountKey(ctx, mat); got != mat.AccountSecret {
		t.Fatalf("expired key replaced the current key: %q", got)
	}
}

func TestExtrasAdminStatusWithoutExtrasAndStoreErrors(t *testing.T) {
	s, _, _, mat, _ := extrasTestBackend(t)
	if _, err := s.ExtrasStatus(context.Background(), mat.DeviceID); !errors.Is(err, extrasbackend.ErrExtrasMissing) {
		t.Fatalf("missing extras status: %v", err)
	}
	if got, err := s.BluetoothAccountKey(context.Background(), mat); err != nil || got != mat.AccountSecret {
		t.Fatalf("fallback key: %q %v", got, err)
	}
	if _, ok, err := s.ResolvedSleepState(context.Background(), mat.DeviceID); err != nil || ok {
		t.Fatalf("unconfigured sleep state: %v %v", ok, err)
	}
}
