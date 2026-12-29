package extrasbackend

import (
	"context"
	"encoding/binary"
	"errors"
	"slices"
	"sort"
	"testing"
	"time"

	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

const (
	testMAC    = "aa:bb:cc:00:00:01"
	testSecret = "0123456789abcdef"
)

func testKeys(t testing.TB) (admin, live matlive.Key) {
	t.Helper()
	admin, err := matlive.AdminKey(testMAC, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	live, err = matlive.LiveKey(testMAC, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	return admin, live
}

func signedReport(key matlive.Key, magic string, status, detail0, detail1 byte, ts uint32) []byte {
	body := append([]byte(magic), 1, status, detail0, detail1)
	body = binary.LittleEndian.AppendUint32(body, ts)
	return binary.LittleEndian.AppendUint64(body, matlive.Tag(key, body))
}

type fakeRepo struct {
	sleep          map[int64]SleepState
	wifi           map[int64]WifiState
	key            map[int64]KeyState
	calibration    map[int64]Calibration
	commands       map[int64]map[matlive.Command]QueuedCommand
	errs           map[string]error
	transitions    []SleepTransition
	sleepSaves     int
	wifiSaves      int
	keySaves       int
	calibrationSet int
	commandDeletes int
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		sleep: map[int64]SleepState{}, wifi: map[int64]WifiState{}, key: map[int64]KeyState{},
		calibration: map[int64]Calibration{},
		commands:    map[int64]map[matlive.Command]QueuedCommand{}, errs: map[string]error{},
	}
}

func (f *fakeRepo) fail(op string, err error) { f.errs[op] = err }

func (f *fakeRepo) failOp(op string) error { return f.errs[op] }

func cloneStamps(s matextras.Stamps) matextras.Stamps {
	s.Sent = slices.Clone(s.Sent)
	return s
}

func cloneWifi(st WifiState) WifiState {
	if st.Pending != nil {
		p := *st.Pending
		p.Stamps = cloneStamps(p.Stamps)
		st.Pending = &p
	}
	if st.Last != nil {
		l := *st.Last
		st.Last = &l
	}
	return st
}

func cloneKey(st KeyState) KeyState {
	if st.Pending != nil {
		p := *st.Pending
		p.Stamps = cloneStamps(p.Stamps)
		st.Pending = &p
	}
	if st.Last != nil {
		l := *st.Last
		st.Last = &l
	}
	return st
}

func (f *fakeRepo) SleepState(_ context.Context, deviceID int64) (SleepState, bool, error) {
	if err := f.failOp("sleepState"); err != nil {
		return SleepState{}, false, err
	}
	st, ok := f.sleep[deviceID]
	return st, ok, nil
}

func (f *fakeRepo) SaveSleepState(_ context.Context, deviceID int64, st SleepState, tr *SleepTransition) error {
	if err := f.failOp("saveSleep"); err != nil {
		return err
	}
	f.sleep[deviceID] = st
	f.sleepSaves++
	if tr != nil {
		f.transitions = append(f.transitions, *tr)
	}
	return nil
}

func (f *fakeRepo) Commands(_ context.Context, deviceID int64) ([]QueuedCommand, error) {
	if err := f.failOp("commands"); err != nil {
		return nil, err
	}
	m := f.commands[deviceID]
	out := make([]QueuedCommand, 0, len(m))
	for _, c := range m {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kind < out[j].Kind })
	return out, nil
}

func (f *fakeRepo) PutCommand(_ context.Context, deviceID int64, c QueuedCommand) error {
	if err := f.failOp("putCommand"); err != nil {
		return err
	}
	if f.commands[deviceID] == nil {
		f.commands[deviceID] = map[matlive.Command]QueuedCommand{}
	}
	f.commands[deviceID][c.Kind] = c
	return nil
}

func (f *fakeRepo) DeleteCommand(_ context.Context, deviceID int64, kind matlive.Command) error {
	if err := f.failOp("deleteCommand"); err != nil {
		return err
	}
	delete(f.commands[deviceID], kind)
	f.commandDeletes++
	return nil
}

func (f *fakeRepo) WifiState(_ context.Context, deviceID int64) (WifiState, bool, error) {
	if err := f.failOp("wifiState"); err != nil {
		return WifiState{}, false, err
	}
	st, ok := f.wifi[deviceID]
	return cloneWifi(st), ok, nil
}

func (f *fakeRepo) SaveWifiState(_ context.Context, deviceID int64, st WifiState) error {
	if err := f.failOp("saveWifi"); err != nil {
		return err
	}
	f.wifi[deviceID] = cloneWifi(st)
	f.wifiSaves++
	return nil
}

func (f *fakeRepo) KeyState(_ context.Context, deviceID int64) (KeyState, bool, error) {
	if err := f.failOp("keyState"); err != nil {
		return KeyState{}, false, err
	}
	st, ok := f.key[deviceID]
	return cloneKey(st), ok, nil
}

func (f *fakeRepo) SaveKeyState(_ context.Context, deviceID int64, st KeyState) error {
	if err := f.failOp("saveKey"); err != nil {
		return err
	}
	f.key[deviceID] = cloneKey(st)
	f.keySaves++
	return nil
}

func (f *fakeRepo) storedWifi(deviceID int64) WifiState { return cloneWifi(f.wifi[deviceID]) }
func (f *fakeRepo) storedKey(deviceID int64) KeyState   { return cloneKey(f.key[deviceID]) }

func (f *fakeRepo) Calibration(_ context.Context, deviceID int64) (Calibration, bool, error) {
	if err := f.failOp("calibration"); err != nil {
		return Calibration{}, false, err
	}
	c, ok := f.calibration[deviceID]
	return c, ok, nil
}

func (f *fakeRepo) SetCalibration(_ context.Context, deviceID int64, c Calibration) error {
	if err := f.failOp("setCalibration"); err != nil {
		return err
	}
	f.calibration[deviceID] = c
	f.calibrationSet++
	return nil
}

func serviceAt(repo *fakeRepo, now time.Time) *Service {
	return New(Options{Repo: repo, Now: func() time.Time { return now }})
}

func mustKey(t testing.TB, hex string) matextras.BluetoothKey {
	t.Helper()
	k, err := matextras.ParseBluetoothKey(hex)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

var errBoom = errors.New("boom")
