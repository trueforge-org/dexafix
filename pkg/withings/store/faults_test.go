package yowstore

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

// Every method that touches a broken table says so. Each case breaks one table of a store that holds
// a scale, a slot and the rest, and runs one call.
func TestEveryCallFailsWhenItsTableIsBroken(t *testing.T) {
	later := t0.Add(time.Hour)
	cases := []struct {
		table string
		name  string
		run   func(y *SQL) error
	}{
		{"yow_scales", "upsert", func(y *SQL) error { return y.UpsertScale(ctx, scale(1, macA)) }},
		{"yow_scales", "by mac", func(y *SQL) error { _, err := y.ScaleByMAC(ctx, macA); return err }},
		{"yow_scales", "list", func(y *SQL) error { _, err := y.ListScales(ctx); return err }},
		{"yow_scales", "delete", func(y *SQL) error { return y.DeleteScale(ctx, 1) }},
		{"yow_slots", "delete scale", func(y *SQL) error { return y.DeleteScale(ctx, 1) }},
		{"yow_sessions", "delete scale", func(y *SQL) error { return y.DeleteScale(ctx, 1) }},
		{"yow_scales", "captured", func(y *SQL) error { return y.SetCaptured(ctx, 1, "x", t0) }},
		{"yow_scales", "capture state", func(y *SQL) error { return y.SetCaptureState(ctx, 1, "x", "y") }},
		{"yow_scales", "replace slots", func(y *SQL) error { return y.ReplaceSlots(ctx, 1, nil) }},
		{"yow_slots", "replace slots", func(y *SQL) error { return y.ReplaceSlots(ctx, 1, []Slot{{YOWUserID: 1}}) }},
		{"yow_scales", "update slots", func(y *SQL) error { return y.UpdateSlots(ctx, 1, keep) }},
		{"yow_slots", "update slots", func(y *SQL) error { return y.UpdateSlots(ctx, 1, keep) }},
		{"yow_slots", "list slots", func(y *SQL) error { _, err := y.ListSlots(ctx, 1); return err }},
		{"yow_slots", "reference", func(y *SQL) error { return y.UpdateReference(ctx, 1, 1, "x") }},
		{"yow_slots", "fm sent", func(y *SQL) error { return y.UpdateFMSent(ctx, 1, 1, "x") }},
		{"yow_bridge_invitations", "create invitation", func(y *SQL) error { return y.CreateInvitation(ctx, Invitation{TokenHash: "x", ExpiresAt: later}) }},
		{"yow_bridge_invitations", "consume invitation", func(y *SQL) error { _, err := y.ConsumeInvitation(ctx, "x", t0); return err }},
		{"yow_bridge_invitations", "purge invitations", func(y *SQL) error { _, err := y.PurgeInvitations(ctx, t0); return err }},
		{"yow_bridge_invitations", "delete user invitations", func(y *SQL) error { return y.DeleteUserInvitations(ctx, 1) }},
		{"yow_bridges", "create bridge", func(y *SQL) error { return y.CreateBridge(ctx, Bridge{HelperID: "z"}) }},
		{"yow_bridges", "bridge by credential", func(y *SQL) error { _, err := y.BridgeByCredential(ctx, "c", t0); return err }},
		{"yow_bridges", "list bridges", func(y *SQL) error { _, err := y.ListBridges(ctx); return err }},
		{"yow_bridges", "pair", func(y *SQL) error { return y.PairBridge(ctx, Bridge{HelperID: "z"}, t0) }},
		{"yow_bridges", "bridge of user", func(y *SQL) error { _, err := y.BridgeOfUser(ctx, 0, 0, t0); return err }},
		{"yow_firmware", "put", func(y *SQL) error { return y.PutFirmware(ctx, image(1, 4)) }},
		{"yow_firmware", "get", func(y *SQL) error { _, err := y.Firmware(ctx, "x"); return err }},
		{"yow_firmware", "list", func(y *SQL) error { _, err := y.ListFirmware(ctx); return err }},
		{"yow_firmware", "delete", func(y *SQL) error { return y.DeleteFirmware(ctx, "x") }},
		{"yow_firmware", "purge", func(y *SQL) error { _, err := y.PurgeFirmware(ctx, t0); return err }},
		{"yow_bridges", "revoke", func(y *SQL) error { return y.RevokeBridge(ctx, "h") }},
		{"yow_bridges", "acquire", func(y *SQL) error { return y.AcquireRun(ctx, "h", "r", t0, later) }},
		{"yow_bridges", "release", func(y *SQL) error { _, err := y.ReleaseRun(ctx, "h", "r", later); return err }},
		{"yow_login_codes", "issue", func(y *SQL) error { return y.IssueCode(ctx, "a", "c", t0, ttl, 5) }},
		{"yow_login_codes", "live", func(y *SQL) error { _, err := y.LiveCodes(ctx, t0, ttl); return err }},
		{"yow_login_codes", "consume", func(y *SQL) error { return y.ConsumeCode(ctx, "c", t0, ttl) }},
		{"yow_login_codes", "purge", func(y *SQL) error { _, err := y.PurgeExpired(ctx, t0, ttl); return err }},
		{"yow_sessions", "purge", func(y *SQL) error { _, err := y.PurgeExpired(ctx, t0, ttl); return err }},
		{"yow_sessions", "create session", func(y *SQL) error { return y.CreateSession(ctx, Session{TokenHash: "x", ExpiresAt: later}, t0) }},
		{"yow_sessions", "session", func(y *SQL) error { _, err := y.Session(ctx, "x", t0); return err }},
		{"yow_sessions", "delete session", func(y *SQL) error { return y.DeleteSession(ctx, "x") }},
		{"yow_sessions", "delete device sessions", func(y *SQL) error { return y.DeleteDeviceSessions(ctx, 1) }},
		{"yow_unsupported_calls", "record", func(y *SQL) error {
			_, err := y.RecordUnsupportedCalls(ctx, []UnsupportedCall{{Path: "/x"}}, t0, 5, 5)
			return err
		}},
		{"yow_unsupported_calls", "list", func(y *SQL) error { _, err := y.ListUnsupportedCalls(ctx); return err }},
		{"yow_unsupported_calls", "clear", func(y *SQL) error { return y.ClearUnsupportedCalls(ctx) }},
		{"yow_unsupported_calls", "purge", func(y *SQL) error { _, err := y.PurgeUnsupportedCalls(ctx, t0); return err }},
		{"yow_ecg_results", "stage", func(y *SQL) error {
			_, _, err := y.StageECGResult(ctx, ECGResult{DeviceID: 1, ClaimedUserID: 1, MeasTime: 1, Values: map[string]float64{}})
			return err
		}},
		{"yow_ecg_results", "by grpid", func(y *SQL) error { _, err := y.ECGResultByGrpID(ctx, 1, 1); return err }},
		{"yow_ecg_results", "mark signal received", func(y *SQL) error { return y.MarkECGSignalReceived(ctx, 1, 1, t0) }},
		{"yow_ecg_results", "delete", func(y *SQL) error { return y.DeleteECGResult(ctx, 1, 1) }},
		{"yow_ecg_results", "delete scale", func(y *SQL) error { return y.DeleteScale(ctx, 1) }},
	}
	for _, c := range cases {
		t.Run(c.table+"/"+c.name, func(t *testing.T) {
			s, y := open(t)
			if err := y.UpsertScale(ctx, scale(1, macA)); err != nil {
				t.Fatal(err)
			}
			if err := y.CreateBridge(ctx, Bridge{HelperID: "h", CredentialHash: "c", ExpiresAt: later}); err != nil {
				t.Fatal(err)
			}
			breakTable(t, s, c.table)
			err := c.run(y)
			if err == nil || errors.Is(err, ErrNotFound) {
				t.Fatalf("want a database error, got %v", err)
			}
		})
	}
}

func keep(s []Slot) ([]Slot, error) { return s, nil }

// A trigger that refuses one kind of write makes the later statements of a transaction fail.
func TestWritesFailInsideTransactions(t *testing.T) {
	refuse := func(t *testing.T, s *sqlstore.Store, event, table string) {
		t.Helper()
		q := "CREATE TRIGGER refuse BEFORE " + event + " ON " + table + " BEGIN SELECT RAISE(ABORT, 'refused'); END"
		if err := s.ExecForTests(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	withScale := func(t *testing.T) (*sqlstore.Store, *SQL) {
		s, y := open(t)
		if err := y.UpsertScale(ctx, scale(1, macA)); err != nil {
			t.Fatal(err)
		}
		if err := y.ReplaceSlots(ctx, 1, []Slot{{YOWUserID: 1, UserID: 1}}); err != nil {
			t.Fatal(err)
		}
		return s, y
	}
	t.Run("upsert update", func(t *testing.T) {
		s, y := withScale(t)
		refuse(t, s, "UPDATE", "yow_scales")
		if err := y.UpsertScale(ctx, scale(1, macA)); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("upsert insert", func(t *testing.T) {
		s, y := withScale(t)
		refuse(t, s, "INSERT", "yow_scales")
		if err := y.UpsertScale(ctx, scale(2, macB)); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("replace slots delete", func(t *testing.T) {
		s, y := withScale(t)
		refuse(t, s, "DELETE", "yow_slots")
		if err := y.ReplaceSlots(ctx, 1, nil); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("replace slots insert", func(t *testing.T) {
		s, y := withScale(t)
		refuse(t, s, "INSERT", "yow_slots")
		if err := y.ReplaceSlots(ctx, 1, []Slot{{YOWUserID: 2}}); err == nil {
			t.Fatal("no error")
		}
	})
	for name, event := range map[string]string{"lock": "UPDATE", "delete": "DELETE"} {
		t.Run("update slots "+name, func(t *testing.T) {
			s, y := withScale(t)
			refuse(t, s, event, "yow_slots")
			if err := y.UpdateSlots(ctx, 1, keep); err == nil {
				t.Fatal("no error")
			}
		})
	}
	for name, event := range map[string]string{"invitation delete": "DELETE", "invitation insert": "INSERT"} {
		t.Run(name, func(t *testing.T) {
			s, y := open(t)
			if err := y.CreateInvitation(ctx, Invitation{TokenHash: "a", ExpiresAt: t0}); err != nil {
				t.Fatal(err)
			}
			refuse(t, s, event, "yow_bridge_invitations")
			if err := y.CreateInvitation(ctx, Invitation{TokenHash: "b", ExpiresAt: t0}); err == nil {
				t.Fatal("no error")
			}
		})
	}
	t.Run("pair lock and revoke", func(t *testing.T) {
		s, y := open(t)
		if err := y.CreateBridge(ctx, Bridge{HelperID: "h", CredentialHash: "c", ExpiresAt: t0}); err != nil {
			t.Fatal(err)
		}
		// The lock changes nothing; the revocation does.
		if err := s.ExecForTests(ctx, "CREATE TRIGGER refuse BEFORE UPDATE ON yow_bridges WHEN NEW.revoked BEGIN SELECT RAISE(ABORT, 'refused'); END"); err != nil {
			t.Fatal(err)
		}
		if err := y.PairBridge(ctx, Bridge{HelperID: "i", CredentialHash: "d"}, t0); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("pair live check", func(t *testing.T) {
		s, y := open(t)
		if err := s.ExecForTests(ctx, "ALTER TABLE yow_bridges RENAME COLUMN run_lease_until TO other"); err != nil {
			t.Fatal(err)
		}
		if err := y.PairBridge(ctx, Bridge{HelperID: "i", CredentialHash: "d"}, t0); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("firmware insert", func(t *testing.T) {
		s, y := open(t)
		refuse(t, s, "INSERT", "yow_firmware")
		if err := y.PutFirmware(ctx, image(1, 4)); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("firmware count", func(t *testing.T) {
		s, y := open(t)
		// The renewal finds no row, and the count cannot add up what is not a number.
		if err := s.ExecForTests(ctx, "ALTER TABLE yow_firmware RENAME COLUMN size TO other"); err != nil {
			t.Fatal(err)
		}
		if err := y.PutFirmware(ctx, image(1, 4)); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("acquire update", func(t *testing.T) {
		s, y := open(t)
		if err := y.CreateBridge(ctx, Bridge{HelperID: "h", CredentialHash: "c", ExpiresAt: t0}); err != nil {
			t.Fatal(err)
		}
		refuse(t, s, "UPDATE", "yow_bridges")
		if err := y.AcquireRun(ctx, "h", "r", t0, t0.Add(time.Hour)); err == nil || errors.Is(err, ErrLeaseHeld) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("a full pool cannot drop a code", func(t *testing.T) {
		s, y := open(t)
		for i := 0; i < PoolCap; i++ {
			if err := y.IssueCode(ctx, "a", fmt.Sprintf("c%d", i), t0, ttl, PoolCap); err != nil {
				t.Fatal(err)
			}
		}
		refuse(t, s, "DELETE", "yow_login_codes")
		if err := y.IssueCode(ctx, "b", "new", t0, ttl, 5); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("issue insert", func(t *testing.T) {
		s, y := open(t)
		refuse(t, s, "INSERT", "yow_login_codes")
		if err := y.IssueCode(ctx, "b", "new", t0, ttl, 5); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("stage ecg trim", func(t *testing.T) {
		s, y := open(t)
		// The trim only deletes once the scale holds its cap of staged results.
		for i := 0; i < MaxECGResultsPerScale; i++ {
			if _, _, err := y.StageECGResult(ctx, ECGResult{DeviceID: 1, ClaimedUserID: 17, MeasTime: t0.Unix() + int64(i),
				Values: map[string]float64{}, Raw: []byte(`{}`)}); err != nil {
				t.Fatal(err)
			}
		}
		refuse(t, s, "DELETE", "yow_ecg_results")
		if _, _, err := y.StageECGResult(ctx, ECGResult{DeviceID: 1, ClaimedUserID: 17, MeasTime: t0.Unix() + MaxECGResultsPerScale,
			Values: map[string]float64{}, Raw: []byte(`{}`)}); err == nil {
			t.Fatal("no error")
		}
	})
}

func TestASealedValueOfAnotherRowCannotBeOpened(t *testing.T) {
	s, y := open(t)
	if err := y.UpsertScale(ctx, scale(1, macA)); err != nil {
		t.Fatal(err)
	}
	if err := y.ReplaceSlots(ctx, 1, []Slot{{YOWUserID: 1, UserID: 1, Reference: "r"}}); err != nil {
		t.Fatal(err)
	}
	other := s.Sealer().Seal("elsewhere", "x")
	for _, q := range []string{
		"UPDATE yow_scales SET secret = ? WHERE device_id = 1",
		"UPDATE yow_scales SET captured = ? WHERE device_id = 1",
		"UPDATE yow_slots SET reference = ? WHERE device_id = 1",
	} {
		if err := s.ExecForTests(ctx, q, other); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := y.ScaleByMAC(ctx, macA); err == nil {
		t.Error("a foreign secret was opened")
	}
	if err := s.ExecForTests(ctx, "UPDATE yow_scales SET secret = '' WHERE device_id = 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := y.ScaleByDevice(ctx, 1); err == nil {
		t.Error("foreign captured settings were opened")
	}
	if _, err := y.ListSlots(ctx, 1); err == nil {
		t.Error("a foreign reference was opened")
	}
	if _, err := y.SlotsOfUser(ctx, 1); err == nil {
		t.Error("a foreign reference was opened")
	}
}

func TestSlotsChangedAtOnceAreAllKept(t *testing.T) {
	s, y := open(t)
	if err := y.UpsertScale(ctx, scale(1, macA)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range MaxSlots {
		wg.Go(func() {
			err := y.UpdateSlots(ctx, 1, func(old []Slot) ([]Slot, error) {
				return append(old, Slot{DeviceID: 1, YOWUserID: i + 1, UserID: int64(i + 1), Reference: "r"}), nil
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got, err := y.ListSlots(ctx, 1)
	if err != nil || len(got) != MaxSlots || got[0].Reference != "r" {
		t.Fatalf("%+v %v", got, err)
	}
	no := errors.New("no")
	if err := y.UpdateSlots(ctx, 1, func([]Slot) ([]Slot, error) { return nil, no }); !errors.Is(err, no) {
		t.Fatal(err)
	}
	if err := y.UpdateSlots(ctx, 1, func(old []Slot) ([]Slot, error) { return append(old, Slot{YOWUserID: 99}), nil }); !errors.Is(err, ErrTooManySlots) {
		t.Fatal(err)
	}
	if err := y.UpdateSlots(ctx, 2, keep); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.ExecForTests(ctx, "UPDATE yow_slots SET reference = ?", s.Sealer().Seal("elsewhere", "x")); err != nil {
		t.Fatal(err)
	}
	if err := y.UpdateSlots(ctx, 1, keep); err == nil {
		t.Fatal("unreadable slots were rewritten")
	}
}
