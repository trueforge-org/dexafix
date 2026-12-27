package yowstore

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
)

var ctx = context.Background()

const (
	macA = "AABBCCDDEEFF"
	macB = "001122334455"
)

func TestFoldersAgreeAndTheDomainRoundTrips(t *testing.T) {
	if err := sqlstore.DomainFoldersAgree(Migrations()); err != nil {
		t.Fatal(err)
	}
	s, _ := open(t)
	exists := func() bool { return s.ExecForTests(ctx, "SELECT 1 FROM yow_scales") == nil }
	if !exists() {
		t.Fatal("the tables are missing after Open")
	}
	if _, err := s.MigrateDomainTo(ctx, DomainName, 0); err != nil || exists() {
		t.Fatalf("down: %v exists=%v", err, exists())
	}
	if _, err := s.MigrateDomainTo(ctx, DomainName, 1); err != nil || !exists() {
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

func TestScalesRoundTripAndTheSecretIsSealed(t *testing.T) {
	s, y := open(t)
	if err := y.UpsertScale(ctx, scale(7, "bad")); !errors.Is(err, ErrBadMAC) {
		t.Fatalf("bad mac: %v", err)
	}
	sc := scale(7, macA)
	if err := y.UpsertScale(ctx, sc); err != nil {
		t.Fatal(err)
	}
	got, err := y.ScaleByMAC(ctx, macA)
	if err != nil || got != sc {
		t.Fatalf("got %+v %v", got, err)
	}
	var raw string
	if err := s.DB().NewSelect().TableExpr("yow_scales").Column("secret").Where("device_id = 7").Scan(ctx, &raw); err != nil || raw == "" || strings.Contains(raw, "s3cret") {
		t.Fatalf("secret not sealed: %q %v", raw, err)
	}

	// Captured settings survive an upsert; the other fields change.
	at := t0.Add(time.Hour)
	if err := y.SetCaptured(ctx, 7, `{"ctp":1}`, at); err != nil {
		t.Fatal(err)
	}
	if err := y.SetCaptureState(ctx, 7, "failed", "boom"); err != nil {
		t.Fatal(err)
	}
	sc.Model, sc.FirmwareVersion = "WS50", 9
	if err := y.UpsertScale(ctx, sc); err != nil {
		t.Fatal(err)
	}
	got, err = y.ScaleByDevice(ctx, 7)
	if err != nil || got.Model != "WS50" || got.FirmwareVersion != 9 || got.Captured != `{"ctp":1}` || !got.CapturedAt.Equal(at) || got.CaptureState != "failed" || got.CaptureError != "boom" {
		t.Fatalf("after upsert: %+v %v", got, err)
	}
	if err := y.SetCaptured(ctx, 7, `{"ctp":2}`, at); err != nil {
		t.Fatal(err)
	}
	if got, _ = y.ScaleByDevice(ctx, 7); got.CaptureState != "captured" || got.CaptureError != "" {
		t.Fatalf("capture state: %+v", got)
	}

	// Another scale; the MAC and the device id each belong to one scale.
	if err := y.UpsertScale(ctx, scale(8, macB)); err != nil {
		t.Fatal(err)
	}
	if err := y.UpsertScale(ctx, scale(8, macA)); !errors.Is(err, ErrDeviceMismatch) {
		t.Fatalf("mac of another scale: %v", err)
	}
	if err := y.UpsertScale(ctx, scale(7, "112233445566")); !errors.Is(err, ErrDeviceMismatch) {
		t.Fatalf("device id of another scale: %v", err)
	}
	list, err := y.ListScales(ctx)
	if err != nil || len(list) != 2 || list[0].DeviceID != 7 || list[0].Secret != "" || list[0].Captured != "" || list[0].Model != "WS50" {
		t.Fatalf("list: %+v %v", list, err)
	}

	for _, err := range []error{
		y.SetCaptured(ctx, 99, "x", at), y.SetCaptureState(ctx, 99, "a", "b"), y.DeleteScale(ctx, 99),
		y.UpdateReference(ctx, 7, 1, "x"), y.ReplaceSlots(ctx, 99, nil),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("unknown scale: %v", err)
		}
	}
	if _, err := y.ScaleByMAC(ctx, "FFFFFFFFFFFF"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown mac: %v", err)
	}
	if _, err := y.ScaleByDevice(ctx, 99); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown device: %v", err)
	}
}

func TestWithoutAKeyValuesAreStoredAsTheyAre(t *testing.T) {
	s, err := sqlstore.Open(ctx, sqlstore.DriverSQLite, "file:"+filepath.Join(t.TempDir(), "n.db"), Options()...)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	y := NewSQL(s.DB(), s.Sealer())
	if err := y.UpsertScale(ctx, scale(1, macA)); err != nil {
		t.Fatal(err)
	}
	if got, err := y.ScaleByDevice(ctx, 1); err != nil || got.Secret != "s3cret" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestSlotsAreReplacedAsASetAndTheReferenceIsSealed(t *testing.T) {
	s, y := open(t)
	if err := y.UpsertScale(ctx, scale(7, macA)); err != nil {
		t.Fatal(err)
	}
	if err := y.UpsertScale(ctx, scale(8, macB)); err != nil {
		t.Fatal(err)
	}
	slots := []Slot{
		{YOWUserID: 2, UserID: 20, ShortName: "BOB", Screens: "2,1,3", BodyType: "athlete", Reference: `{"kg":80}`},
		{YOWUserID: 1, UserID: 10, ShortName: "ANN"},
	}
	if err := y.ReplaceSlots(ctx, 7, slots); err != nil {
		t.Fatal(err)
	}
	if err := y.ReplaceSlots(ctx, 8, []Slot{{YOWUserID: 1, UserID: 10, ShortName: "ANN"}}); err != nil {
		t.Fatal(err)
	}
	got, err := y.ListSlots(ctx, 7)
	if err != nil || len(got) != 2 || got[0].YOWUserID != 1 || got[1].Reference != `{"kg":80}` || got[1].DeviceID != 7 || got[1].ShortName != "BOB" || got[1].BodyType != "athlete" {
		t.Fatalf("slots: %+v %v", got, err)
	}
	var raw string
	if err := s.DB().NewSelect().TableExpr("yow_slots").Column("reference").Where("device_id = 7 AND yow_user_id = 2").Scan(ctx, &raw); err != nil || strings.Contains(raw, `"kg"`) {
		t.Fatalf("reference not sealed: %q %v", raw, err)
	}
	if err := y.UpdateReference(ctx, 7, 1, `{"kg":70}`); err != nil {
		t.Fatal(err)
	}
	// What the scale was sent survives a write of the slots, and only for the same person.
	if err := y.UpdateFMSent(ctx, 7, 1, "[1]"); err != nil {
		t.Fatal(err)
	}
	if err := y.UpdateFMSent(ctx, 7, 2, "[2]"); err != nil {
		t.Fatal(err)
	}
	if err := y.UpdateFMSent(ctx, 7, 3, "[3]"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := y.UpdateSlots(ctx, 7, func([]Slot) ([]Slot, error) {
		return []Slot{{YOWUserID: 1, UserID: 10, ShortName: "ANN"}, {YOWUserID: 2, UserID: 99, ShortName: "NEW"}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if kept, err := y.ListSlots(ctx, 7); err != nil || kept[0].FMSent != "[1]" || kept[1].FMSent != "" {
		t.Fatalf("%+v %v", kept, err)
	}
	if err := y.UpdateReference(ctx, 7, 1, `{"kg":70}`); err != nil {
		t.Fatal(err)
	}
	of, err := y.SlotsOfUser(ctx, 10)
	if err != nil || len(of) != 2 || of[0].DeviceID != 7 || of[0].Reference != `{"kg":70}` || of[1].DeviceID != 8 {
		t.Fatalf("slots of user: %+v %v", of, err)
	}

	// Replacing drops the old members; nil empties the set.
	if err := y.ReplaceSlots(ctx, 7, []Slot{{YOWUserID: 3, UserID: 30}}); err != nil {
		t.Fatal(err)
	}
	if got, _ = y.ListSlots(ctx, 7); len(got) != 1 || got[0].YOWUserID != 3 {
		t.Fatalf("after replace: %+v", got)
	}
	if err := y.ReplaceSlots(ctx, 7, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ = y.ListSlots(ctx, 7); len(got) != 0 {
		t.Fatalf("after empty: %+v", got)
	}

	// At most 8, with distinct numbers.
	var nine []Slot
	for i := 1; i <= 9; i++ {
		nine = append(nine, Slot{YOWUserID: i, UserID: int64(i)})
	}
	if err := y.ReplaceSlots(ctx, 7, nine); !errors.Is(err, ErrTooManySlots) {
		t.Fatalf("nine: %v", err)
	}
	if err := y.ReplaceSlots(ctx, 7, []Slot{{YOWUserID: 1}, {YOWUserID: 1}}); !errors.Is(err, ErrTooManySlots) {
		t.Fatalf("duplicate: %v", err)
	}
	if got, _ = y.ListSlots(ctx, 8); len(got) != 1 {
		t.Fatalf("the other scale changed: %+v", got)
	}
}

func TestDeletingAScaleRemovesItsSlotsAndSessions(t *testing.T) {
	_, y := open(t)
	for id, mac := range map[int64]string{7: macA, 8: macB} {
		if err := y.UpsertScale(ctx, scale(id, mac)); err != nil {
			t.Fatal(err)
		}
		if err := y.ReplaceSlots(ctx, id, []Slot{{YOWUserID: 1, UserID: 1}}); err != nil {
			t.Fatal(err)
		}
		if err := y.CreateSession(ctx, Session{TokenHash: "h" + mac, DeviceID: id, ExpiresAt: t0.Add(time.Hour)}, t0); err != nil {
			t.Fatal(err)
		}
	}
	if err := y.DeleteScale(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := y.ScaleByDevice(ctx, 7); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if sl, _ := y.ListSlots(ctx, 7); len(sl) != 0 {
		t.Fatalf("slots left: %v", sl)
	}
	if _, err := y.Session(ctx, "h"+macA, t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session left: %v", err)
	}
	if _, err := y.Session(ctx, "h"+macB, t0); err != nil {
		t.Fatalf("the other session: %v", err)
	}
}

func TestInvitationsAreSingleUseAndExpire(t *testing.T) {
	_, y := open(t)
	if err := y.CreateInvitation(ctx, Invitation{TokenHash: "tok", UserID: 1, HouseholdID: 9, ExpiresAt: t0.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err := y.CreateInvitation(ctx, Invitation{TokenHash: "late", UserID: 2, ExpiresAt: t0.Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if _, err := y.ConsumeInvitation(ctx, "late", "yow", "", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired: %v", err)
	}
	if _, err := y.ConsumeInvitation(ctx, "nope", "yow", "", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	// Exactly one of several racing consumers wins.
	wins := make(chan bool, 8)
	for i := 0; i < 8; i++ {
		go func() {
			inv, err := y.ConsumeInvitation(ctx, "tok", "yow", "", t0)
			wins <- err == nil && inv.UserID == 1 && inv.HouseholdID == 9
		}()
	}
	n := 0
	for i := 0; i < 8; i++ {
		if <-wins {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d winners", n)
	}
	purged, err := y.PurgeInvitations(ctx, t0)
	if err != nil || purged != 1 {
		t.Fatalf("purged %d %v", purged, err)
	}
}

func TestBridgesCredentialsAndTheRunLease(t *testing.T) {
	_, y := open(t)
	b := Bridge{HelperID: "h1", CredentialHash: "c1", UserID: 1, ExpiresAt: t0.Add(time.Hour)}
	if err := y.CreateBridge(ctx, b); err != nil {
		t.Fatal(err)
	}
	if err := y.CreateBridge(ctx, Bridge{HelperID: "h2", CredentialHash: "c2", UserID: 2, ExpiresAt: t0.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	got, err := y.BridgeByCredential(ctx, "c1", t0)
	if err != nil || got.HelperID != "h1" || got.Revoked || !got.RunLeaseUntil.IsZero() || !got.ExpiresAt.Equal(b.ExpiresAt) {
		t.Fatalf("lookup: %+v %v", got, err)
	}
	if _, err := y.BridgeByCredential(ctx, "c2", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired: %v", err)
	}
	if _, err := y.BridgeByCredential(ctx, "zz", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}

	until := t0.Add(30 * time.Second)
	if err := y.AcquireRun(ctx, "h1", "runA", t0, until); err != nil {
		t.Fatal(err)
	}
	if err := y.AcquireRun(ctx, "h1", "runB", t0.Add(10*time.Second), until.Add(time.Minute)); !errors.Is(err, ErrLeaseHeld) {
		t.Fatalf("second run: %v", err)
	}
	if err := y.AcquireRun(ctx, "h1", "runA", t0.Add(10*time.Second), t0.Add(time.Minute)); err != nil {
		t.Fatalf("renew: %v", err)
	}
	if got, _ = y.BridgeByCredential(ctx, "c1", t0); got.RunID != "runA" || !got.RunLeaseUntil.Equal(t0.Add(time.Minute)) {
		t.Fatalf("lease: %+v", got)
	}
	if err := y.AcquireRun(ctx, "h1", "runB", t0.Add(2*time.Minute), t0.Add(3*time.Minute)); err != nil {
		t.Fatalf("after expiry: %v", err)
	}
	if ok, err := y.ReleaseRun(ctx, "h1", "runA", t0.Add(time.Hour)); ok || err != nil { // not the holder: no change
		t.Fatal(ok, err)
	}
	if err := y.AcquireRun(ctx, "h1", "runC", t0.Add(2*time.Minute), t0.Add(3*time.Minute)); !errors.Is(err, ErrLeaseHeld) {
		t.Fatalf("still held: %v", err)
	}
	// A lease renewed since it was last set belongs to whoever renewed it.
	if ok, err := y.ReleaseRun(ctx, "h1", "runB", t0.Add(3*time.Minute-time.Second)); ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := y.ReleaseRun(ctx, "h1", "runB", t0.Add(3*time.Minute)); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := y.AcquireRun(ctx, "h1", "runC", t0.Add(2*time.Minute), t0.Add(3*time.Minute)); err != nil {
		t.Fatalf("after release: %v", err)
	}
	if err := y.AcquireRun(ctx, "nobody", "r", t0, until); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown helper: %v", err)
	}

	if err := y.RevokeBridge(ctx, "h1"); err != nil {
		t.Fatal(err)
	}
	if err := y.RevokeBridge(ctx, "nobody"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := y.BridgeByCredential(ctx, "c1", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked: %v", err)
	}
	if err := y.AcquireRun(ctx, "h1", "runD", t0, until); !errors.Is(err, ErrNotFound) {
		t.Fatalf("run on a revoked bridge: %v", err)
	}
	all, err := y.ListBridges(ctx)
	if err != nil || len(all) != 2 || all[0].HelperID != "h1" || !all[0].Revoked || all[0].RunID != "" {
		t.Fatalf("list: %+v %v", all, err)
	}
}

// A user keeps a pairing for each household, no household included: inviting, pairing and the live
// check of one leave the others alone.
func TestAUserHasOnePairingForEachHousehold(t *testing.T) {
	_, y := open(t)
	bridge := func(id string, household int64) Bridge {
		return Bridge{HelperID: id, CredentialHash: "c" + id, UserID: 1, HouseholdID: household, CreatedAt: t0, ExpiresAt: t0.Add(time.Hour)}
	}
	for _, household := range []int64{0, 3, 4} {
		if err := y.CreateInvitation(ctx, Invitation{TokenHash: fmt.Sprintf("t%d", household), UserID: 1, HouseholdID: household, ExpiresAt: t0.Add(time.Minute)}); err != nil {
			t.Fatal(err)
		}
		if err := y.PairBridge(ctx, bridge(fmt.Sprintf("h%d", household), household), t0); err != nil {
			t.Fatal(err)
		}
		if err := y.AcquireRun(ctx, fmt.Sprintf("h%d", household), "run", t0, t0.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	for _, household := range []int64{0, 3, 4} {
		if got, err := y.BridgeOfUser(ctx, 1, household, t0); err != nil || got.HelperID != fmt.Sprintf("h%d", household) || !got.Connected(t0) {
			t.Fatal(household, got, err)
		}
		if _, err := y.ConsumeInvitation(ctx, fmt.Sprintf("t%d", household), "yow", "", t0); err != nil {
			t.Fatal(household, err)
		}
	}
	if err := y.PairBridge(ctx, bridge("again", 3), t0); !errors.Is(err, ErrLive) {
		t.Fatal(err)
	}
	if err := y.CreateBridge(ctx, bridge("x", 4)); err == nil {
		t.Fatal("a second pairing of one household was stored")
	}
	if _, err := y.BridgeOfUser(ctx, 1, 5, t0); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestANewInvitationEndsOnlyTheEarlierOnesOfTheSameUser(t *testing.T) {
	_, y := open(t)
	for user, token := range []string{"a1", "b1"} {
		if err := y.CreateInvitation(ctx, Invitation{TokenHash: token, UserID: int64(user), ExpiresAt: t0.Add(time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := y.CreateInvitation(ctx, Invitation{TokenHash: "a2", UserID: 0, ExpiresAt: t0.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	for token, want := range map[string]error{"a1": ErrNotFound, "a2": nil, "b1": nil} {
		if _, err := y.ConsumeInvitation(ctx, token, "yow", "", t0); !errors.Is(err, want) {
			t.Errorf("%s: %v", token, err)
		}
	}
}

func TestPairingReplacesOnlyTheUsersOwnBridgeUnlessItIsLive(t *testing.T) {
	_, y := open(t)
	later := t0.Add(time.Hour)
	bridge := func(id string, user int64) Bridge {
		return Bridge{HelperID: id, CredentialHash: "c" + id, UserID: user, HouseholdID: 3, CreatedAt: t0, ExpiresAt: later}
	}
	for _, b := range []Bridge{bridge("a", 1), bridge("b", 2)} {
		if err := y.PairBridge(ctx, b, t0); err != nil {
			t.Fatal(err)
		}
	}
	if err := y.CreateBridge(ctx, bridge("x", 1)); err == nil {
		t.Fatal("a second live pairing of one user was stored")
	}
	if err := y.AcquireRun(ctx, "a", "run", t0, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := y.PairBridge(ctx, bridge("a2", 1), t0); !errors.Is(err, ErrLive) {
		t.Fatal("replaced a connected bridge:", err)
	}
	if got, err := y.BridgeOfUser(ctx, 1, 3, t0); err != nil || got.HelperID != "a" || !got.Connected(t0) || got.HouseholdID != 3 || !got.CreatedAt.Equal(t0) {
		t.Fatal(got, err)
	}
	// Another user's live bridge is no hindrance; an expired lease is none either.
	if err := y.PairBridge(ctx, bridge("b2", 2), t0); err != nil {
		t.Fatal(err)
	}
	if err := y.PairBridge(ctx, bridge("a2", 1), t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	for user, want := range map[int64]string{1: "a2", 2: "b2"} {
		if got, err := y.BridgeOfUser(ctx, user, 3, t0); err != nil || got.HelperID != want {
			t.Fatal(user, got, err)
		}
	}
	if _, err := y.BridgeByCredential(ctx, "ca", t0); !errors.Is(err, ErrNotFound) {
		t.Fatal("the replaced pairing still works:", err)
	}
	for user, now := range map[int64]time.Time{1: later, 3: t0} {
		if _, err := y.BridgeOfUser(ctx, user, 3, now); !errors.Is(err, ErrNotFound) {
			t.Fatal(user, err)
		}
	}
	// A pairing that fails leaves the earlier one.
	if err := y.PairBridge(ctx, bridge("b2", 1), t0); err == nil {
		t.Fatal("a helper id was used twice")
	}
	if got, err := y.BridgeOfUser(ctx, 1, 3, t0); err != nil || got.HelperID != "a2" {
		t.Fatal(got, err)
	}
}

// An invitation with a challenge stays unused until the matching one is shown.
func TestAnInvitationWithAChallengeIsNotUsedUpByAnother(t *testing.T) {
	_, y := open(t)
	if err := y.CreateInvitation(ctx, Invitation{TokenHash: "bound", UserID: 1, Kind: "dexafix", Challenge: "right", ExpiresAt: t0.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []string{"", "wrong"} {
		if _, err := y.ConsumeInvitation(ctx, "bound", "dexafix", wrong, t0); !errors.Is(err, ErrNotFound) {
			t.Fatal(wrong, err)
		}
	}
	if inv, err := y.ConsumeInvitation(ctx, "bound", "dexafix", "right", t0); err != nil || inv.Challenge != "right" {
		t.Fatalf("%+v %v", inv, err)
	}
	if _, err := y.ConsumeInvitation(ctx, "bound", "dexafix", "right", t0); !errors.Is(err, ErrNotFound) {
		t.Fatal("used twice:", err)
	}
}
