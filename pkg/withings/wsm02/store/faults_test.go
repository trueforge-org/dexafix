package matstore

import (
	"errors"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

// Every method that touches a broken table says so. Each case breaks one table of a store that holds
// a mat, its sleeper and the rest, and runs one call.
func TestEveryCallFailsWhenItsTableIsBroken(t *testing.T) {
	later := t0.Add(time.Hour)
	cases := []struct {
		table string
		name  string
		run   func(y *SQL) error
	}{
		{"shared_devices", "add device", func(y *SQL) error { return y.AddDevice(ctx, mat(9, macB), t0) }},
		{"wsm02_devices", "add device", func(y *SQL) error { return y.AddDevice(ctx, mat(9, macB), t0) }},
		{"wsm02_devices", "by id", func(y *SQL) error { _, err := y.DeviceByID(ctx, 7); return err }},
		{"wsm02_devices", "by mac", func(y *SQL) error { _, err := y.DeviceByMAC(ctx, macOf(7)); return err }},
		{"wsm02_devices", "list", func(y *SQL) error { _, err := y.ListDevices(ctx); return err }},
		{"wsm02_devices", "after login", func(y *SQL) error { return y.UpdateAfterLogin(ctx, 7, 1, true, later) }},
		{"wsm02_devices", "upload", func(y *SQL) error { return y.MarkUpload(ctx, 7, later) }},
		{"wsm02_devices", "settings", func(y *SQL) error { return y.SetSettings(ctx, 7, "{}", later) }},
		{"wsm02_devices", "account secret", func(y *SQL) error { return y.SetAccountSecret(ctx, 7, "0123456789abcdef0123456789abcdef", later) }},
		{"wsm02_devices", "set sleeper lock", func(y *SQL) error { return y.SetSleeper(ctx, 7, 100, later) }},
		{"wsm02_sleepers", "set sleeper", func(y *SQL) error { return y.SetSleeper(ctx, 7, 100, later) }},
		{"wsm02_sleepers", "sleepers", func(y *SQL) error { _, err := y.Sleepers(ctx, 7); return err }},
		{"wsm02_sleepers", "sleeper at", func(y *SQL) error { _, err := y.SleeperAt(ctx, 7, 1); return err }},
		{"wsm02_sleepers", "close user", func(y *SQL) error { return y.CloseSleepersOfUser(ctx, 1, []int64{7}, later) }},
		{"wsm02_sleepers", "delete user", func(y *SQL) error { return y.DeleteUser(ctx, 1) }},
		{"wsm02_once", "issue", func(y *SQL) error { return y.IssueCode(ctx, "a", "c", t0) }},
		{"wsm02_once", "live", func(y *SQL) error { _, err := y.LiveCodes(ctx, t0); return err }},
		{"wsm02_once", "consume", func(y *SQL) error { return y.ConsumeCode(ctx, "c", t0) }},
		{"wsm02_once", "purge", func(y *SQL) error { _, err := y.Purge(ctx, t0, 10); return err }},
		{"wsm02_sessions", "create", func(y *SQL) error {
			return y.CreateSession(ctx, Session{TokenHash: "h", DeviceID: 7, ExpiresAt: later}, t0)
		}},
		{"wsm02_sessions", "session", func(y *SQL) error { _, err := y.Session(ctx, "h", t0); return err }},
		{"wsm02_sessions", "delete", func(y *SQL) error { return y.DeleteSession(ctx, "h") }},
		{"wsm02_sessions", "delete device", func(y *SQL) error { return y.DeleteDeviceSessions(ctx, 7) }},
		{"wsm02_sessions", "purge", func(y *SQL) error { _, err := y.Purge(ctx, t0, 10); return err }},
	}
	for _, c := range cases {
		t.Run(c.table+"/"+c.name, func(t *testing.T) {
			s, y := open(t)
			newMat(t, s, y, 7)
			sharedDevice(t, s, 9)
			breakTable(t, s, c.table)
			err := c.run(y)
			if err == nil || errors.Is(err, ErrNotFound) {
				t.Fatalf("want a database error, got %v", err)
			}
		})
	}
}

// A trigger that refuses one kind of write makes the later statements of a transaction fail.
func TestWritesFailInsideTransactions(t *testing.T) {
	refuse := func(t *testing.T, s *sqlstore.Store, event, table string) {
		t.Helper()
		q := "CREATE TRIGGER refuse BEFORE " + event + " ON " + table + " BEGIN SELECT RAISE(ABORT, 'refused'); END"
		if err := s.ExecForTests(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("add device insert", func(t *testing.T) {
		s, y := open(t)
		sharedDevice(t, s, 9)
		refuse(t, s, "INSERT", "wsm02_devices")
		err := y.AddDevice(ctx, mat(9, macB), t0)
		if err == nil || errors.Is(err, ErrDuplicate) || errors.Is(err, ErrNotFound) {
			t.Fatalf("want the insert error, got %v", err)
		}
	})
	withMat := func(t *testing.T) (*sqlstore.Store, *SQL) {
		s, y := open(t)
		newMat(t, s, y, 7)
		return s, y
	}
	t.Run("set sleeper close", func(t *testing.T) {
		s, y := withMat(t)
		if err := y.SetSleeper(ctx, 7, 100, t0); err != nil {
			t.Fatal(err)
		}
		refuse(t, s, "UPDATE", "wsm02_sleepers")
		if err := y.SetSleeper(ctx, 7, 200, t0.Add(time.Hour)); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("set sleeper insert", func(t *testing.T) {
		s, y := withMat(t)
		if err := y.SetSleeper(ctx, 7, 100, t0); err != nil {
			t.Fatal(err)
		}
		refuse(t, s, "INSERT", "wsm02_sleepers")
		if err := y.SetSleeper(ctx, 7, 200, t0.Add(time.Hour)); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("set sleeper counter read", func(t *testing.T) {
		s, y := withMat(t)
		// SQLite keeps text in an integer column, which then cannot be read as a number.
		if err := s.ExecForTests(ctx, "UPDATE wsm02_devices SET last_wire_id = 'abc'"); err != nil {
			t.Fatal(err)
		}
		if err := y.SetSleeper(ctx, 7, 200, t0); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("set sleeper counter write", func(t *testing.T) {
		s, y := withMat(t)
		if err := s.ExecForTests(ctx, "CREATE TRIGGER refuse BEFORE UPDATE OF last_wire_id ON wsm02_devices BEGIN SELECT RAISE(ABORT, 'refused'); END"); err != nil {
			t.Fatal(err)
		}
		if err := y.SetSleeper(ctx, 7, 200, t0); err == nil {
			t.Fatal("no error")
		}
		if rows, err := y.Sleepers(ctx, 7); err != nil || len(rows) != 0 {
			t.Fatalf("a sleeper without a counted wire id: %+v %v", rows, err)
		}
	})
	t.Run("issue code expired delete", func(t *testing.T) {
		s, y := open(t)
		if err := y.IssueCode(ctx, "a", "old", t0); err != nil {
			t.Fatal(err)
		}
		refuse(t, s, "DELETE", "wsm02_once")
		if err := y.IssueCode(ctx, "a", "new", t0.Add(CodeTTL+time.Second)); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("issue code count", func(t *testing.T) {
		s, y := open(t)
		if err := s.ExecForTests(ctx, "ALTER TABLE wsm02_once RENAME COLUMN addr_key TO gone"); err != nil {
			t.Fatal(err)
		}
		if err := y.IssueCode(ctx, "a", "c", t0); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("issue code pool drop", func(t *testing.T) {
		s, y := open(t)
		fillPool(t, y, t0)
		refuse(t, s, "DELETE", "wsm02_once")
		if err := y.IssueCode(ctx, "late", "new", t0.Add(2*time.Second)); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("issue code insert", func(t *testing.T) {
		s, y := open(t)
		refuse(t, s, "INSERT", "wsm02_once")
		if err := y.IssueCode(ctx, "a", "c", t0); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("create session cleanup", func(t *testing.T) {
		s, y := withMat(t)
		if err := y.CreateSession(ctx, Session{TokenHash: "old", DeviceID: 7, ExpiresAt: t0.Add(time.Minute)}, t0); err != nil {
			t.Fatal(err)
		}
		refuse(t, s, "DELETE", "wsm02_sessions")
		if err := y.CreateSession(ctx, Session{TokenHash: "new", DeviceID: 7, ExpiresAt: t0.Add(time.Hour)}, t0.Add(2*time.Minute)); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("create session count", func(t *testing.T) {
		s, y := withMat(t)
		if err := s.ExecForTests(ctx, "ALTER TABLE wsm02_sessions RENAME COLUMN device_id TO gone"); err != nil {
			t.Fatal(err)
		}
		if err := y.CreateSession(ctx, Session{TokenHash: "h", DeviceID: 7, ExpiresAt: t0.Add(time.Hour)}, t0); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("create session drop oldest", func(t *testing.T) {
		s, y := withMat(t)
		for i := 0; i < MaxSessionsPerDevice; i++ {
			if err := y.CreateSession(ctx, Session{TokenHash: "s" + string(rune('a'+i)), DeviceID: 7, ExpiresAt: t0.Add(time.Hour)}, t0); err != nil {
				t.Fatal(err)
			}
		}
		refuse(t, s, "DELETE", "wsm02_sessions")
		if err := y.CreateSession(ctx, Session{TokenHash: "new", DeviceID: 7, ExpiresAt: t0.Add(time.Hour)}, t0.Add(time.Second)); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("create session insert", func(t *testing.T) {
		s, y := withMat(t)
		refuse(t, s, "INSERT", "wsm02_sessions")
		if err := y.CreateSession(ctx, Session{TokenHash: "h", DeviceID: 7, ExpiresAt: t0.Add(time.Hour)}, t0); err == nil {
			t.Fatal("no error")
		}
	})
}
