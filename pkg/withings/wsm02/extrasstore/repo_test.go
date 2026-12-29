package extrasstore

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/sleepnight"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	"github.com/trueforge-org/dexafix/pkg/withings/wsm02/extrasbackend"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	matproto "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

const (
	testMAC    = "AABBCC000001"
	testSecret = "0123456789abcdef"
)

func testStore(t *testing.T) (*matstore.SQL, *sqlstore.Store, *extrasbackend.Service, time.Time) {
	t.Helper()
	key := bytes.Repeat([]byte{1}, sqlstore.KeySize)
	c, err := sqlstore.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	st, err := sqlstore.Open(context.Background(), sqlstore.DriverSQLite,
		"file:"+filepath.Join(t.TempDir(), "extras.db"), append(matstore.Options(), sqlstore.WithCipher(c))...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	at := time.Unix(1_800_000_000, 0).UTC()
	if err := st.ExecForTests(context.Background(),
		"INSERT INTO shared_devices (id, kind, created_at, updated_at) VALUES (?, ?, ?, ?)",
		7, "wsm02-sleep", at, at); err != nil {
		t.Fatal(err)
	}
	y := matstore.NewSQL(st.DB(), st.Sealer())
	if err := y.AddDevice(context.Background(), matstore.Device{
		DeviceID: 7, MAC: testMAC, Secret: testSecret, Firmware: 129, Bootloader: 6, State: matstore.StateActive,
	}, at); err != nil {
		t.Fatal(err)
	}
	svc := extrasbackend.New(extrasbackend.Options{Repo: NewRepo(y), Now: func() time.Time { return at }})
	return y, st, svc, at
}

func signedReport(key matlive.Key, magic string, status, d0, d1 byte, ts uint32) []byte {
	body := append([]byte(magic), 1, status, d0, d1)
	body = binary.LittleEndian.AppendUint32(body, ts)
	return binary.LittleEndian.AppendUint64(body, matlive.Tag(key, body))
}

func TestRepositoryRunsCommandsSleepWifiAndKeyThroughSQL(t *testing.T) {
	y, st, svc, now := testStore(t)
	ctx := context.Background()
	if _, err := svc.QueueCommand(ctx, 7, matlive.CommandReboot); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.QueueCommand(ctx, 7, matlive.CommandClipsOn); err != nil {
		t.Fatal(err)
	}
	if cmd, ok, err := svc.NextCommand(ctx, 7, 129, false); err != nil || ok || cmd != "" {
		t.Fatalf("plain command: %q %v %v", cmd, ok, err)
	}
	if cmd, ok, err := svc.NextCommand(ctx, 7, 129, true); err != nil || !ok || cmd != matlive.CommandReboot {
		t.Fatalf("tls command: %q %v %v", cmd, ok, err)
	}
	if cmds, err := y.Commands(ctx, 7); err != nil || len(cmds) != 1 || cmds[0].Kind != matlive.CommandClipsOn {
		t.Fatalf("stored commands: %+v %v", cmds, err)
	}
	if cmd, ok, err := svc.NextCommand(ctx, 7, 129, true); err != nil || !ok || cmd != matlive.CommandClipsOn {
		t.Fatalf("second tls command: %q %v %v", cmd, ok, err)
	}

	asleepAt := now.Add(-time.Minute)
	u, err := svc.HandleSleepEvent(ctx, 7, matproto.Event{Type: matproto.EventAsleep, Time: asleepAt.Unix()})
	if err != nil || u.Ignored != "" || u.State.State != sleepnight.StateAsleep || u.Transition == nil {
		t.Fatalf("asleep push: %+v %v", u, err)
	}
	if st, ok, err := y.SleepState(ctx, 7); err != nil || !ok || st.State != sleepnight.StateAsleep || !st.InBedSince.Equal(asleepAt) {
		t.Fatalf("stored sleep: %+v %v %v", st, ok, err)
	}
	if st, ok, err := NewRepo(y).SleepState(ctx, 7); err != nil || !ok || st.State != sleepnight.StateAsleep || !st.InBedSince.Equal(asleepAt) {
		t.Fatalf("adapter sleep: %+v %v %v", st, ok, err)
	}
	if trs, err := y.SleepTransitions(ctx, 7, time.Time{}); err != nil || len(trs) != 1 || trs[0].Cause != string(extrasbackend.CausePushAsleep) {
		t.Fatalf("stored transitions: %+v %v", trs, err)
	}

	admin, err := matlive.AdminKey(testMAC, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartWifiOffer(ctx, 7, extrasbackend.WifiOfferRequest{
		Build: 129, Network: extrasbackend.Network{SSID: "NewNet", Password: "newpassword1"}, AdminKey: admin, BedEmpty: true,
	}); err != nil {
		t.Fatal(err)
	}
	if header, ok, err := svc.WifiHeader(ctx, 7, admin, true); err != nil || !ok || header == "" {
		t.Fatalf("wifi header: %q %v %v", header, ok, err)
	}
	wst, _, err := y.WifiState(ctx, 7)
	if err != nil || wst.Pending == nil || len(wst.Pending.Stamps.Sent) == 0 {
		t.Fatalf("wifi pending: %+v %v", wst, err)
	}
	ts := wst.Pending.Stamps.Sent[len(wst.Pending.Stamps.Sent)-1]
	body := signedReport(admin, "YWFS", byte(matextras.WifiMoved), 1, 2, ts)
	if d, err := svc.HandleWifiReport(ctx, 7, admin, body, true); err != nil || d.Verdict != extrasbackend.ChangeConfirmed {
		t.Fatalf("wifi report: %+v %v", d, err)
	}
	if wst.LastStamp == 0 {
		t.Fatalf("wifi last stamp not kept: %+v", wst)
	}
	var rawWifi string
	if err := st.DB().NewSelect().TableExpr("wsm02_wifi_state").Column("data").Where("device_id = ?", 7).Scan(ctx, &rawWifi); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rawWifi, "newpassword1") || strings.Contains(rawWifi, "NewNet") {
		t.Fatalf("wifi state stored in the clear: %q", rawWifi)
	}
	if wst, ok, err := y.WifiState(ctx, 7); err != nil || !ok || wst.Pending != nil ||
		wst.Current.SSID != "NewNet" || wst.Current.Password != "newpassword1" ||
		wst.Last == nil || wst.Last.Kind != matstore.WifiOutcomeMoved {
		t.Fatalf("wifi after report: %+v %v %v", wst, ok, err)
	}
	if wst, ok, err := NewRepo(y).WifiState(ctx, 7); err != nil || !ok || wst.Pending != nil ||
		wst.Current.Password != "newpassword1" || wst.Last == nil || wst.Last.Kind != extrasbackend.WifiOutcomeMoved {
		t.Fatalf("adapter wifi after report: %+v %v %v", wst, ok, err)
	}

	newKey, err := matextras.ParseBluetoothKey("101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartKeyRotation(ctx, 7, 129, newKey); err != nil {
		t.Fatal(err)
	}
	proof, err := matextras.ProofKey(129, testMAC, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	if header, ok, err := svc.KeyHeader(ctx, 7, proof, true); err != nil || !ok || header == "" {
		t.Fatalf("key header: %q %v %v", header, ok, err)
	}
	kst, _, err := y.KeyState(ctx, 7)
	if err != nil || kst.Pending == nil || len(kst.Pending.Stamps.Sent) == 0 {
		t.Fatalf("key pending: %+v %v", kst, err)
	}
	kts := kst.Pending.Stamps.Sent[len(kst.Pending.Stamps.Sent)-1]
	kbody := signedReport(admin, "YRKS", byte(matextras.KeyApplied), 0, 0, kts)
	if d, err := svc.HandleKeyReport(ctx, 7, 129, testMAC, testSecret, kbody, true); err != nil || !d.Accepted {
		t.Fatalf("key report: %+v %v", d, err)
	}
	if kst, ok, err := y.KeyState(ctx, 7); err != nil || !ok || kst.Pending != nil || kst.Current != newKey ||
		kst.Last == nil || kst.Last.Kind != matstore.KeyOutcomeApplied {
		t.Fatalf("key after report: %+v %v %v", kst, ok, err)
	}
	if kst, ok, err := NewRepo(y).KeyState(ctx, 7); err != nil || !ok || kst.Pending != nil || kst.Current != newKey ||
		kst.Last == nil || kst.Last.Kind != extrasbackend.KeyOutcomeApplied {
		t.Fatalf("adapter key after report: %+v %v %v", kst, ok, err)
	}
	cal := extrasbackend.Calibration{Enabled: true, Limits: matextras.Limits{Entry: 500, Score: 600, ExitTicks: 12}}
	if _, err := svc.SaveCalibration(ctx, 7, 129, cal); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := NewRepo(y).Calibration(ctx, 7); err != nil || !ok || got != cal {
		t.Fatalf("adapter calibration: %+v %v %v", got, ok, err)
	}
	if _, ok, err := NewRepo(y).Calibration(ctx, 99); err != nil || ok {
		t.Fatalf("adapter missing calibration: %v %v", ok, err)
	}
}

type failingStore struct{ matstore.Extras }

func (failingStore) SleepState(context.Context, int64) (matstore.SleepState, bool, error) {
	return matstore.SleepState{}, false, errTest
}
func (failingStore) SaveSleepState(context.Context, int64, matstore.SleepState, *matstore.SleepTransition) error {
	return errTest
}
func (failingStore) Commands(context.Context, int64) ([]matstore.QueuedCommand, error) {
	return nil, errTest
}
func (failingStore) PutCommand(context.Context, int64, matstore.QueuedCommand) error {
	return errTest
}
func (failingStore) DeleteCommand(context.Context, int64, matlive.Command) error {
	return errTest
}
func (failingStore) WifiState(context.Context, int64) (matstore.WifiState, bool, error) {
	return matstore.WifiState{}, false, errTest
}
func (failingStore) SaveWifiState(context.Context, int64, matstore.WifiState) error {
	return errTest
}
func (failingStore) KeyState(context.Context, int64) (matstore.KeyState, bool, error) {
	return matstore.KeyState{}, false, errTest
}
func (failingStore) SaveKeyState(context.Context, int64, matstore.KeyState) error {
	return errTest
}
func (failingStore) Calibration(context.Context, int64) (matstore.Calibration, bool, error) {
	return matstore.Calibration{}, false, errTest
}
func (failingStore) SetCalibration(context.Context, int64, matstore.Calibration) error {
	return errTest
}

func TestRepositoryPassesErrorsThrough(t *testing.T) {
	repo := NewRepo(failingStore{})
	ctx := context.Background()
	if _, _, err := repo.SleepState(ctx, 1); err != errTest {
		t.Fatalf("sleep state: %v", err)
	}
	if err := repo.SaveSleepState(ctx, 1, extrasbackend.SleepState{}, nil); err != errTest {
		t.Fatalf("save sleep: %v", err)
	}
	if _, err := repo.Commands(ctx, 1); err != errTest {
		t.Fatalf("commands: %v", err)
	}
	if err := repo.PutCommand(ctx, 1, extrasbackend.QueuedCommand{}); err != errTest {
		t.Fatalf("put command: %v", err)
	}
	if err := repo.DeleteCommand(ctx, 1, matlive.CommandReboot); err != errTest {
		t.Fatalf("delete command: %v", err)
	}
	if _, _, err := repo.WifiState(ctx, 1); err != errTest {
		t.Fatalf("wifi state: %v", err)
	}
	if err := repo.SaveWifiState(ctx, 1, extrasbackend.WifiState{}); err != errTest {
		t.Fatalf("save wifi: %v", err)
	}
	if _, _, err := repo.KeyState(ctx, 1); err != errTest {
		t.Fatalf("key state: %v", err)
	}
	if err := repo.SaveKeyState(ctx, 1, extrasbackend.KeyState{}); err != errTest {
		t.Fatalf("save key: %v", err)
	}
	if _, _, err := repo.Calibration(ctx, 1); err != errTest {
		t.Fatalf("calibration: %v", err)
	}
	if err := repo.SetCalibration(ctx, 1, extrasbackend.Calibration{}); err != errTest {
		t.Fatalf("set calibration: %v", err)
	}
}

var errTest = errors.New("test store failure")
