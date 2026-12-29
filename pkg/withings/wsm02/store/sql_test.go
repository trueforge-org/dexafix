package matstore

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

func TestFoldersAgreeAndTheDomainRoundTrips(t *testing.T) {
	if err := sqlstore.DomainFoldersAgree(Migrations()); err != nil {
		t.Fatal(err)
	}
	s, _ := open(t)
	for _, tb := range DomainTables() {
		if err := s.ExecForTests(ctx, "SELECT 1 FROM "+tb.Name); err != nil {
			t.Fatalf("%s missing: %v", tb.Name, err)
		}
	}
	if len(DomainTables()) != 11 {
		t.Fatal("a table of the migration is not listed")
	}
	exists := func() bool { return s.ExecForTests(ctx, "SELECT 1 FROM wsm02_devices") == nil }
	if !exists() {
		t.Fatal("the tables are missing after Open")
	}
	if _, err := s.MigrateDomainTo(ctx, DomainName, 0); err != nil || exists() {
		t.Fatalf("down: %v exists=%v", err, exists())
	}
	for _, tb := range DomainTables() {
		if err := s.ExecForTests(ctx, "SELECT 1 FROM "+tb.Name); err == nil {
			t.Fatalf("%s is still there after down", tb.Name)
		}
	}
	if _, err := s.MigrateDomainTo(ctx, DomainName, 2); err != nil || !exists() {
		t.Fatalf("up: %v exists=%v", err, exists())
	}
	if got := s.MigrationDomains(); len(got) != 1 || got[0] != DomainName {
		t.Fatalf("domains: %v", got)
	}
}

func TestValidMAC(t *testing.T) {
	for mac, want := range map[string]bool{macA: true, macB: true, "aabbccddeeff": false, "AABBCCDDEE": false, "AABBCCDDEEFG": false, "": false} {
		if ValidMAC(mac) != want {
			t.Errorf("%q: want %v", mac, want)
		}
	}
}

func TestAddDeviceRoundTripsAndItsSecretsAreSealed(t *testing.T) {
	s, y := open(t)
	if err := y.AddDevice(ctx, mat(7, macA), t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown shared device: %v", err)
	}
	sharedDevice(t, s, 7)
	sharedDevice(t, s, 8)
	sharedDevice(t, s, 9)
	sharedDevice(t, s, 10)
	if err := y.AddDevice(ctx, mat(7, "bad"), t0); !errors.Is(err, ErrBadMAC) {
		t.Fatalf("bad mac: %v", err)
	}
	badState := mat(7, macA)
	badState.State = "other"
	if err := y.AddDevice(ctx, badState, t0); !errors.Is(err, ErrBadState) {
		t.Fatalf("bad state: %v", err)
	}

	d := mat(7, macA)
	d.State = ""
	d.LastUploadAt = t0.Add(-time.Hour)
	at := t0.Add(time.Minute)
	if err := y.AddDevice(ctx, d, at); err != nil {
		t.Fatal(err)
	}
	got, err := y.DeviceByID(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if got.DeviceID != 7 || got.MAC != macA || got.Secret != d.Secret || got.AccountSecret != d.AccountSecret ||
		got.Firmware != d.Firmware || got.Bootloader != d.Bootloader || got.GATTLayout != d.GATTLayout ||
		got.State != StatePending || got.Settings != d.Settings || got.LastSecure != d.LastSecure ||
		!got.LastUploadAt.Equal(d.LastUploadAt) || !got.CreatedAt.Equal(at) || !got.UpdatedAt.Equal(at) {
		t.Fatalf("got %+v", got)
	}
	var rawSecret, rawAccount string
	if err := s.DB().NewSelect().TableExpr("wsm02_devices").Column("secret").Where("device_id = ?", 7).Scan(ctx, &rawSecret); err != nil ||
		rawSecret == "" || strings.Contains(rawSecret, d.Secret) {
		t.Fatalf("secret not sealed: %q %v", rawSecret, err)
	}
	if err := s.DB().NewSelect().TableExpr("wsm02_devices").Column("account_secret").Where("device_id = ?", 7).Scan(ctx, &rawAccount); err != nil ||
		rawAccount == "" || strings.Contains(rawAccount, d.AccountSecret) {
		t.Fatalf("account secret not sealed: %q %v", rawAccount, err)
	}
	byMAC, err := y.DeviceByMAC(ctx, macA)
	if err != nil || byMAC.Secret != d.Secret || byMAC.AccountSecret != d.AccountSecret || byMAC.DeviceID != 7 || byMAC.MAC != macA {
		t.Fatalf("by mac: %+v %v", byMAC, err)
	}

	d2 := mat(8, macB)
	d2.State = StateActive
	if err := y.AddDevice(ctx, d2, t0); err != nil {
		t.Fatal(err)
	}
	if err := y.AddDevice(ctx, mat(9, macA), t0); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("mac of another mat: %v", err)
	}
	if err := y.AddDevice(ctx, mat(7, "112233445566"), t0); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("device id of another mat: %v", err)
	}
	list, err := y.ListDevices(ctx)
	if err != nil || len(list) != 2 || list[0].DeviceID != 7 || list[1].DeviceID != 8 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if list[0].Secret != "" || list[0].AccountSecret != "" || list[0].MAC != macA || list[0].State != StatePending ||
		list[1].Secret != "" || list[1].AccountSecret != "" || list[1].State != StateActive {
		t.Fatalf("list leaked secrets or lost fields: %+v", list)
	}

	if _, err := y.DeviceByID(ctx, 99); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown device: %v", err)
	}
	if _, err := y.DeviceByMAC(ctx, "FFFFFFFFFFFF"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown mac: %v", err)
	}

	empty := mat(10, "112233445566")
	empty.Secret, empty.AccountSecret = "", ""
	if err := y.AddDevice(ctx, empty, t0); err != nil {
		t.Fatal(err)
	}
	if got, err := y.DeviceByID(ctx, 10); err != nil || got.Secret != "" || got.AccountSecret != "" {
		t.Fatalf("empty secrets: %+v %v", got, err)
	}
}

func TestUpdateAfterLoginUploadSettingsAndAccountSecret(t *testing.T) {
	s, y := open(t)
	newMat(t, s, y, 7)
	sharedDevice(t, s, 8)
	d2 := mat(8, macB)
	d2.State = StateActive
	if err := y.AddDevice(ctx, d2, t0); err != nil {
		t.Fatal(err)
	}

	at := t0.Add(time.Minute)
	if err := y.UpdateAfterLogin(ctx, 7, 6300, true, at); err != nil {
		t.Fatal(err)
	}
	got, err := y.DeviceByID(ctx, 7)
	if err != nil || got.Firmware != 6300 || !got.LastSecure || got.State != StateActive || !got.UpdatedAt.Equal(at) {
		t.Fatalf("after login: %+v %v", got, err)
	}
	at2 := at.Add(time.Minute)
	if err := y.UpdateAfterLogin(ctx, 7, 6400, false, at2); err != nil {
		t.Fatal(err)
	}
	got, err = y.DeviceByID(ctx, 7)
	if err != nil || got.Firmware != 6400 || got.LastSecure || got.State != StateActive || !got.UpdatedAt.Equal(at2) {
		t.Fatalf("second login: %+v %v", got, err)
	}
	if err := y.UpdateAfterLogin(ctx, 8, 6200, true, at); err != nil {
		t.Fatal(err)
	}
	if got, _ := y.DeviceByID(ctx, 8); got.State != StateActive {
		t.Fatalf("an active mat went back: %+v", got)
	}
	if err := y.UpdateAfterLogin(ctx, 99, 1, true, at); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown device: %v", err)
	}

	up := at.Add(2 * time.Minute)
	if err := y.MarkUpload(ctx, 7, up); err != nil {
		t.Fatal(err)
	}
	got, err = y.DeviceByID(ctx, 7)
	if err != nil || !got.LastUploadAt.Equal(up) || !got.UpdatedAt.Equal(up) {
		t.Fatalf("upload: %+v %v", got, err)
	}
	if err := y.MarkUpload(ctx, 99, up); !errors.Is(err, ErrNotFound) {
		t.Fatalf("upload unknown: %v", err)
	}

	settings := `{"mm":false,"ps":true,"apnea":true,"highfreqsync":false,"lg":"nl_NL"}`
	stAt := at.Add(3 * time.Minute)
	if err := y.SetSettings(ctx, 7, settings, stAt); err != nil {
		t.Fatal(err)
	}
	got, err = y.DeviceByID(ctx, 7)
	if err != nil || got.Settings != settings || !got.UpdatedAt.Equal(stAt) {
		t.Fatalf("settings: %+v %v", got, err)
	}
	if err := y.SetSettings(ctx, 99, "{}", stAt); !errors.Is(err, ErrNotFound) {
		t.Fatalf("settings unknown: %v", err)
	}

	newSecret := "abcdefabcdefabcdefabcdefabcdefab"
	secAt := at.Add(4 * time.Minute)
	if err := y.SetAccountSecret(ctx, 7, newSecret, secAt); err != nil {
		t.Fatal(err)
	}
	got, err = y.DeviceByID(ctx, 7)
	if err != nil || got.AccountSecret != newSecret || !got.UpdatedAt.Equal(secAt) {
		t.Fatalf("account secret: %+v %v", got, err)
	}
	var raw string
	if err := s.DB().NewSelect().TableExpr("wsm02_devices").Column("account_secret").Where("device_id = ?", 7).Scan(ctx, &raw); err != nil ||
		raw == "" || strings.Contains(raw, newSecret) {
		t.Fatalf("account secret not sealed: %q %v", raw, err)
	}
	if err := y.SetAccountSecret(ctx, 99, newSecret, secAt); !errors.Is(err, ErrNotFound) {
		t.Fatalf("secret unknown: %v", err)
	}
}

func TestSetSleeperCloseAndDeleteUser(t *testing.T) {
	s, y := open(t)
	newMat(t, s, y, 7)
	newMat(t, s, y, 8)
	t1 := t0.Add(time.Hour)
	if err := y.SetSleeper(ctx, 99, 100, t1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown device: %v", err)
	}
	if err := y.SetSleeper(ctx, 7, 100, t1); err != nil {
		t.Fatal(err)
	}
	rows, err := y.Sleepers(ctx, 7)
	if err != nil || len(rows) != 1 || rows[0].WireID != 1 || rows[0].UserID != 100 || rows[0].DeviceID != 7 ||
		!rows[0].ValidFrom.Equal(t1) || !rows[0].ValidUntil.IsZero() {
		t.Fatalf("first sleeper: %+v %v", rows, err)
	}
	got, err := y.SleeperAt(ctx, 7, 1)
	if err != nil || got.UserID != 100 || !got.ValidFrom.Equal(t1) || !got.ValidUntil.IsZero() {
		t.Fatalf("sleeper at: %+v %v", got, err)
	}
	// Setting the same person again changes nothing.
	t2 := t1.Add(time.Minute)
	if err := y.SetSleeper(ctx, 7, 100, t2); err != nil {
		t.Fatal(err)
	}
	if rows, _ = y.Sleepers(ctx, 7); len(rows) != 1 || !rows[0].ValidFrom.Equal(t1) || !rows[0].ValidUntil.IsZero() {
		t.Fatalf("same person again: %+v", rows)
	}
	// Changing the person closes the open row and starts the next wire id.
	if err := y.SetSleeper(ctx, 7, 200, t2); err != nil {
		t.Fatal(err)
	}
	rows, err = y.Sleepers(ctx, 7)
	if err != nil || len(rows) != 2 || rows[0].WireID != 1 || !rows[0].ValidUntil.Equal(t2) || rows[1].WireID != 2 ||
		rows[1].UserID != 200 || !rows[1].ValidFrom.Equal(t2) || !rows[1].ValidUntil.IsZero() {
		t.Fatalf("changed sleeper: %+v %v", rows, err)
	}
	if old, err := y.SleeperAt(ctx, 7, 1); err != nil || !old.ValidUntil.Equal(t2) || old.UserID != 100 {
		t.Fatalf("closed row: %+v %v", old, err)
	}
	// Clearing the sleeper closes the open row.
	t3 := t2.Add(time.Minute)
	if err := y.SetSleeper(ctx, 7, 0, t3); err != nil {
		t.Fatal(err)
	}
	if rows, _ = y.Sleepers(ctx, 7); len(rows) != 2 || !rows[1].ValidUntil.Equal(t3) {
		t.Fatalf("cleared: %+v", rows)
	}
	if err := y.SetSleeper(ctx, 7, 0, t3.Add(time.Minute)); err != nil {
		t.Fatalf("clearing an open mat: %v", err)
	}
	// The next sleeper takes the next wire id, never one of the two before.
	if err := y.SetSleeper(ctx, 7, 300, t3.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if rows, _ = y.Sleepers(ctx, 7); len(rows) != 3 || rows[2].WireID != 3 || rows[2].UserID != 300 {
		t.Fatalf("after clear: %+v", rows)
	}
	t4 := t3.Add(3 * time.Minute)
	if err := y.SetSleeper(ctx, 7, 400, t4); err != nil {
		t.Fatal(err)
	}
	if rows, _ = y.Sleepers(ctx, 7); len(rows) != 4 || rows[3].WireID != 4 || rows[3].UserID != 400 || !rows[3].ValidUntil.IsZero() ||
		!rows[2].ValidUntil.Equal(t4) {
		t.Fatalf("fourth sleeper: %+v", rows)
	}
	if sl, err := y.Sleepers(ctx, 8); err != nil || len(sl) != 0 {
		t.Fatalf("device 8 sleepers: %+v %v", sl, err)
	}
	if err := y.SetSleeper(ctx, 8, 500, t1); err != nil {
		t.Fatal(err)
	}
	if sl, _ := y.Sleepers(ctx, 8); len(sl) != 1 || sl[0].WireID != 1 || sl[0].UserID != 500 {
		t.Fatalf("device 8 first sleeper: %+v", sl)
	}
	if _, err := y.SleeperAt(ctx, 7, 99); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown wire id: %v", err)
	}

	// Leaving closes only the open rows of that person on the named devices.
	t5 := t4.Add(time.Minute)
	if err := y.CloseSleepersOfUser(ctx, 400, []int64{7, 8}, t5); err != nil {
		t.Fatal(err)
	}
	if rows, _ = y.Sleepers(ctx, 7); !rows[3].ValidUntil.Equal(t5) {
		t.Fatalf("leave did not close: %+v", rows)
	}
	if sl, _ := y.Sleepers(ctx, 8); !sl[0].ValidUntil.IsZero() {
		t.Fatalf("another user was closed: %+v", sl)
	}
	if err := y.CloseSleepersOfUser(ctx, 400, []int64{7}, t5.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if rows, _ = y.Sleepers(ctx, 7); !rows[3].ValidUntil.Equal(t5) {
		t.Fatalf("a closed row was closed again: %+v", rows)
	}
	if err := y.CloseSleepersOfUser(ctx, 500, []int64{8}, t5); err != nil {
		t.Fatal(err)
	}
	if sl, _ := y.Sleepers(ctx, 8); !sl[0].ValidUntil.Equal(t5) {
		t.Fatalf("device 8 leave: %+v", sl)
	}
	if err := y.CloseSleepersOfUser(ctx, 999, nil, t5); err != nil {
		t.Fatalf("no devices: %v", err)
	}
	if err := y.CloseSleepersOfUser(ctx, 999, []int64{7}, t5); err != nil {
		t.Fatalf("unknown user: %v", err)
	}

	// Deleting a user removes their rows and only theirs.
	if err := y.DeleteUser(ctx, 200); err != nil {
		t.Fatal(err)
	}
	rows, err = y.Sleepers(ctx, 7)
	if err != nil || len(rows) != 3 || rows[0].WireID != 1 || rows[1].WireID != 3 || rows[2].WireID != 4 {
		t.Fatalf("after delete user: %+v %v", rows, err)
	}
	if err := y.DeleteUser(ctx, 200); err != nil {
		t.Fatalf("delete user again: %v", err)
	}
}

func TestASealedValueOfAnotherRowCannotBeOpened(t *testing.T) {
	s, y := open(t)
	newMat(t, s, y, 7)
	other := s.Sealer().Seal("elsewhere", "x")
	if err := s.ExecForTests(ctx, "UPDATE wsm02_devices SET secret = ? WHERE device_id = 7", other); err != nil {
		t.Fatal(err)
	}
	if _, err := y.DeviceByID(ctx, 7); err == nil {
		t.Error("a foreign secret was opened")
	}
	if _, err := y.DeviceByMAC(ctx, macOf(7)); err == nil {
		t.Error("a foreign secret was opened by mac")
	}
	if err := s.ExecForTests(ctx, "UPDATE wsm02_devices SET secret = '' WHERE device_id = 7"); err != nil {
		t.Fatal(err)
	}
	if err := s.ExecForTests(ctx, "UPDATE wsm02_devices SET account_secret = ? WHERE device_id = 7", other); err != nil {
		t.Fatal(err)
	}
	if _, err := y.DeviceByID(ctx, 7); err == nil {
		t.Error("a foreign account secret was opened")
	}
	if _, err := y.DeviceByMAC(ctx, macOf(7)); err == nil {
		t.Error("a foreign account secret was opened by mac")
	}
}

func TestWithoutAKeyValuesAreStoredAsTheyAre(t *testing.T) {
	s, err := sqlstore.Open(ctx, sqlstore.DriverSQLite, "file:"+filepath.Join(t.TempDir(), "n.db"), Options()...)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	y := NewSQL(s.DB(), s.Sealer())
	sharedDevice(t, s, 1)
	d := mat(1, macA)
	if err := y.AddDevice(ctx, d, t0); err != nil {
		t.Fatal(err)
	}
	if got, err := y.DeviceByID(ctx, 1); err != nil || got.Secret != d.Secret || got.AccountSecret != d.AccountSecret {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestDeletingASharedDeviceCascadesToItsMatSleepersAndSessions(t *testing.T) {
	s, y := open(t)
	newMat(t, s, y, 7)
	newMat(t, s, y, 8)
	for _, id := range []int64{7, 8} {
		if err := y.SetSleeper(ctx, id, 100+id, t0.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		if err := y.CreateSession(ctx, Session{TokenHash: fmt.Sprintf("t%d", id), DeviceID: id, ExpiresAt: t0.Add(2 * time.Hour)}, t0); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteSharedDevice(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := y.DeviceByID(ctx, 7); !errors.Is(err, ErrNotFound) {
		t.Fatalf("mat left: %v", err)
	}
	if sl, _ := y.Sleepers(ctx, 7); len(sl) != 0 {
		t.Fatalf("sleepers left: %+v", sl)
	}
	if _, err := y.Session(ctx, "t7", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session left: %v", err)
	}
	if _, err := y.Session(ctx, "t8", t0); err != nil {
		t.Fatalf("the other session: %v", err)
	}
	if err := s.ExecForTests(ctx, "DELETE FROM wsm02_devices WHERE device_id = ?", 8); err != nil {
		t.Fatal(err)
	}
	if sl, _ := y.Sleepers(ctx, 8); len(sl) != 0 {
		t.Fatalf("sleepers of the deleted mat left: %+v", sl)
	}
	if _, err := y.Session(ctx, "t8", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session of the deleted mat left: %v", err)
	}
}

func TestSQLPurgeDeletesExpiredCodesAndSessionsInBatches(t *testing.T) {
	s, y := open(t)
	newMat(t, s, y, 7)
	for i, c := range []string{"c1", "c2", "c3"} {
		if err := y.IssueCode(ctx, "a", c, t0.Add(time.Duration(i)*time.Millisecond)); err != nil {
			t.Fatal(err)
		}
	}
	for i, h := range []string{"x1", "x2"} {
		if err := y.CreateSession(ctx, Session{TokenHash: h, DeviceID: 7, ExpiresAt: t0.Add(time.Duration(i+1) * 30 * time.Second)}, t0); err != nil {
			t.Fatal(err)
		}
	}
	now := t0.Add(CodeTTL + time.Second)
	count := func(table string) int64 {
		t.Helper()
		n, err := s.DB().NewSelect().TableExpr(table).Count(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n, err := y.Purge(ctx, now, 1); err != nil || n != 2 {
		t.Fatalf("first batch: %d %v", n, err)
	}
	if count("wsm02_once") != 2 || count("wsm02_sessions") != 1 {
		t.Fatalf("after first batch: codes=%d sessions=%d", count("wsm02_once"), count("wsm02_sessions"))
	}
	if n, err := y.Purge(ctx, now, 2); err != nil || n != 3 {
		t.Fatalf("second batch: %d %v", n, err)
	}
	if count("wsm02_once") != 0 || count("wsm02_sessions") != 0 {
		t.Fatalf("after second batch: codes=%d sessions=%d", count("wsm02_once"), count("wsm02_sessions"))
	}
	if n, err := y.Purge(ctx, now, 10); err != nil || n != 0 {
		t.Fatalf("empty purge: %d %v", n, err)
	}
}

func TestSQLPurgeStopsAtTheFirstBrokenTable(t *testing.T) {
	t.Run("codes first", func(t *testing.T) {
		s, y := open(t)
		newMat(t, s, y, 7)
		breakTable(t, s, "wsm02_once")
		if n, err := y.Purge(ctx, t0, 10); err == nil || n != 0 {
			t.Fatalf("got %d %v", n, err)
		}
	})
	t.Run("sessions second", func(t *testing.T) {
		s, y := open(t)
		newMat(t, s, y, 7)
		if err := y.IssueCode(ctx, "a", "c1", t0); err != nil {
			t.Fatal(err)
		}
		breakTable(t, s, "wsm02_sessions")
		if n, err := y.Purge(ctx, t0.Add(CodeTTL+time.Second), 10); err == nil || n != 1 {
			t.Fatalf("got %d %v", n, err)
		}
	})
}

// Rolling the main schema back below the shared devices takes this domain down first, rows and all.
func TestRollingBackTheMainSchemaTakesTheDomainDownFirst(t *testing.T) {
	s, y := open(t)
	newMat(t, s, y, 7)
	if _, err := s.MigrateTo(ctx, 13); err != nil { // 00014 makes shared_devices
		t.Fatal(err)
	}
	for _, table := range []string{"wsm02_devices", "wsm02_sleepers", "wsm02_once", "wsm02_sessions", "shared_devices"} {
		if err := s.ExecForTests(ctx, "SELECT 1 FROM "+table); err == nil {
			t.Errorf("%s is still there", table)
		}
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if list, err := y.ListDevices(ctx); err != nil || len(list) != 0 {
		t.Fatalf("after migrating up again: %+v %v", list, err)
	}
}

// A wire id is never told to a mat twice, also after its row went with a deleted user: the mat may
// still upload under it, and those nights are not the next person's.
func TestAWireIDIsNotReusedAfterItsUserIsDeleted(t *testing.T) {
	s, y := open(t)
	newMat(t, s, y, 7)
	for _, user := range []int64{100, 200} {
		if err := y.SetSleeper(ctx, 7, user, t0); err != nil {
			t.Fatal(err)
		}
	}
	if err := y.DeleteUser(ctx, 200); err != nil {
		t.Fatal(err)
	}
	if err := y.SetSleeper(ctx, 7, 300, t0); err != nil {
		t.Fatal(err)
	}
	rows, err := y.Sleepers(ctx, 7)
	if err != nil || len(rows) != 2 || rows[1].WireID != 3 || rows[1].UserID != 300 {
		t.Fatalf("sleepers: %+v %v", rows, err)
	}
}
