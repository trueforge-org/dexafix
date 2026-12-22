package sqlstore

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// claimed makes a reading of user 5 on the device, with its measurement, and returns its id.
func claimed(t *testing.T, b *BodyStore, ext string) int64 {
	t.Helper()
	ctx := context.Background()
	uid, err := b.InsertUnattributed(ctx, devRef, devGroup(ext, devMAC), t0, false)
	if err != nil {
		t.Fatal(err)
	}
	id, err := b.ClaimUnattributed(ctx, devRef, uid, devMAC, 5, true)
	if err != nil || id == 0 {
		t.Fatalf("claim: %d %v", id, err)
	}
	return id
}

func TestAnUnassignedReadingBecomesAGroupOfTheDeviceAndCanBeClaimedAgain(t *testing.T) {
	ctx := context.Background()
	b := devBody(t)
	id := claimed(t, b, "u1")
	before, _ := b.BodyVersion(ctx, 5)
	uid, at, err := b.UnassignScaleReading(ctx, devRef, devMAC, 5, id)
	if err != nil || uid == 0 || !at.Equal(t0) {
		t.Fatalf("unassign: %d %v %v", uid, at, err)
	}
	if rs, _ := b.ListScaleReadings(ctx, 5); len(rs) != 0 {
		t.Errorf("the user kept %+v", rs)
	}
	if ms, _ := b.ListMeasurements(ctx, 5); len(ms) != 0 {
		t.Errorf("the user kept %+v", ms)
	}
	g, err := b.GetUnattributed(ctx, devRef, uid)
	if err != nil || g.Group.Reading == nil || g.Group.Reading.UserID != 0 || len(g.Group.Measurements) != 1 || g.Group.Reason != "rejected" {
		t.Fatalf("group: %+v %v", g, err)
	}
	if n, _ := b.BodyVersion(ctx, 5); n != before+1 {
		t.Errorf("version %d", n)
	}
	if _, err := b.ClaimUnattributed(ctx, devRef, uid, devMAC, 6, false); err != nil {
		t.Fatalf("claim again: %v", err)
	}
}

func TestAnUnassignThatDoesNotFitChangesNothing(t *testing.T) {
	ctx := context.Background()
	cases := map[string]struct {
		setup func(b *BodyStore)
		ref   string
		mac   string
		user  int64
		want  error
	}{
		"no device":              {nil, "", devMAC, 5, store.ErrInvalid},
		"another user":           {nil, devRef, devMAC, 6, store.ErrNotFound},
		"another device ref":     {nil, "device:8", devMAC, 5, store.ErrNotFound},
		"another device id":      {nil, devRef, "FFFFFFFFFFFF", 5, store.ErrNotFound},
		"no external id":         {func(b *BodyStore) { mustExecBody(t, b, `UPDATE scale_readings SET external_id = NULL`) }, devRef, devMAC, 5, store.ErrInvalid},
		"no readings table":      {func(b *BodyStore) { mustExecBody(t, b, `ALTER TABLE scale_readings RENAME TO x`) }, devRef, devMAC, 5, nil},
		"a broken reading":       {func(b *BodyStore) { mustExecBody(t, b, `UPDATE scale_readings SET data = 'x'`) }, devRef, devMAC, 5, nil},
		"no measurements table":  {func(b *BodyStore) { mustExecBody(t, b, `ALTER TABLE measurements RENAME TO x`) }, devRef, devMAC, 5, nil},
		"a broken measurement":   {func(b *BodyStore) { mustExecBody(t, b, `UPDATE measurements SET data = 'x'`) }, devRef, devMAC, 5, nil},
		"measurement not gone":   {func(b *BodyStore) { failOn(t, b, "DELETE", "measurements") }, devRef, devMAC, 5, nil},
		"reading not gone":       {func(b *BodyStore) { failOn(t, b, "DELETE", "scale_readings") }, devRef, devMAC, 5, nil},
		"group cannot be stored": {func(b *BodyStore) { failOn(t, b, "INSERT", "unattributed_readings") }, devRef, devMAC, 5, nil},
		"version cannot grow":    {func(b *BodyStore) { mustExecBody(t, b, `ALTER TABLE body_user_state RENAME TO x`) }, devRef, devMAC, 5, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			b := devBody(t)
			id := claimed(t, b, "u1")
			if tc.setup != nil {
				tc.setup(b)
			}
			_, _, err := b.UnassignScaleReading(ctx, tc.ref, tc.mac, tc.user, id)
			if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

// deviceWith makes a device with active members 1..n (the first an owner).
func deviceWith(t *testing.T, s *Store, n int) (int64, []models.User) {
	t.Helper()
	ctx := context.Background()
	d, err := s.CreateSharedDevice(ctx, models.SharedDevice{Kind: "k", Label: "l"})
	if err != nil {
		t.Fatal(err)
	}
	var us []models.User
	for i := range n {
		u, err := s.CreateUser(ctx, "member"+strconv.Itoa(i))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.InviteDeviceMember(ctx, models.DeviceMember{DeviceID: d.ID, UserID: u.ID, State: models.DeviceMemberActive, Owner: i == 0}); err != nil {
			t.Fatal(err)
		}
		us = append(us, u)
	}
	return d.ID, us
}

func TestAnInvitationIsNotAcceptedPastEightActiveMembers(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	d, _ := deviceWith(t, s, store.MaxActiveDeviceMembers)
	u, _ := s.CreateUser(ctx, "ninth")
	if err := s.InviteDeviceMember(ctx, models.DeviceMember{DeviceID: d, UserID: u.ID, State: models.DeviceMemberPending}); err != nil {
		t.Fatal(err)
	}
	if err := s.AcceptDeviceInvite(ctx, d, u.ID); !errors.Is(err, store.ErrDeviceFull) {
		t.Fatalf("accept: %v", err)
	}
	if m, _ := s.GetDeviceMember(ctx, d, u.ID); m.State != models.DeviceMemberPending {
		t.Errorf("state = %s", m.State)
	}
	if err := s.AcceptDeviceInvite(ctx, d+1, u.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("no device: %v", err)
	}
	if err := s.ExecForTests(ctx, `ALTER TABLE device_members RENAME TO x`); err != nil {
		t.Fatal(err)
	}
	if err := s.AcceptDeviceInvite(ctx, d, u.ID); err == nil {
		t.Error("accepting without a table succeeded")
	}
}

func TestOldPendingInvitationsArePurged(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	d, us := deviceWith(t, s, 1)
	u, _ := s.CreateUser(ctx, "invited")
	if err := s.InviteDeviceMember(ctx, models.DeviceMember{DeviceID: d, UserID: u.ID, State: models.DeviceMemberPending}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.PurgeDeviceInvites(ctx, time.Now().Add(-time.Hour)); err != nil || n != 0 {
		t.Fatalf("young: %d %v", n, err)
	}
	if n, err := s.PurgeDeviceInvites(ctx, time.Now().Add(time.Hour)); err != nil || n != 1 {
		t.Fatalf("old: %d %v", n, err)
	}
	if _, err := s.GetDeviceMember(ctx, d, us[0].ID); err != nil {
		t.Errorf("an active member was purged: %v", err)
	}
}

func TestACandidateTakesThemselvesOffAWeighIn(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	d, us := deviceWith(t, s, 2)
	if err := s.AddUnattributedRef(ctx, models.UnattributedRef{ID: 4, DeviceID: d, MeasuredAt: t0, Candidates: []int64{us[0].ID, us[1].ID}}); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveUnattributedCandidate(ctx, 4, us[0].ID); err != nil {
		t.Fatal(err)
	}
	ref, _ := s.GetUnattributedRef(ctx, 4)
	if !slices.Equal(ref.Candidates, []int64{us[1].ID}) {
		t.Errorf("candidates %v", ref.Candidates)
	}
	if err := s.RemoveUnattributedCandidate(ctx, 4, us[0].ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("twice: %v", err)
	}
	if err := s.RemoveUnattributedCandidate(ctx, 5, us[1].ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("no pointer: %v", err)
	}
	if err := s.ExecForTests(ctx, `ALTER TABLE unattributed_refs RENAME COLUMN created_at TO x`); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveUnattributedCandidate(ctx, 4, us[1].ID); err == nil || errors.Is(err, store.ErrNotFound) {
		t.Errorf("an unreadable pointer: %v", err)
	}
	if err := s.ExecForTests(ctx, `ALTER TABLE unattributed_refs RENAME COLUMN x TO created_at`); err != nil {
		t.Fatal(err)
	}
	if err := s.ExecForTests(ctx, `UPDATE unattributed_refs SET candidates = 'x'`); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveUnattributedCandidate(ctx, 4, us[1].ID); err == nil {
		t.Error("broken candidates were accepted")
	}
}

func TestACappedAuditEventIsRecordedOnlyWhileThereIsRoom(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	a, _ := s.CreateUser(ctx, "actor")
	b, _ := s.CreateUser(ctx, "other")
	since := time.Now().Add(-time.Hour)
	add := func(target int64, detail string, cp store.AuditCap) bool {
		t.Helper()
		e := models.AuditEvent{ActorID: &a.ID, Action: "x", Detail: detail}
		if target != 0 {
			e.TargetID = &target
		}
		cp.Since = since
		ok, err := s.AddAuditEventCapped(ctx, &e, cp)
		if err != nil || (ok && e.ID == 0) {
			t.Fatalf("add: %v %+v", err, e)
		}
		return ok
	}
	if !add(0, "d", store.AuditCap{Max: 2}) || !add(b.ID, "e", store.AuditCap{Max: 2}) || add(0, "f", store.AuditCap{Max: 2}) {
		t.Error("the cap of two did not hold")
	}
	same := store.AuditCap{Max: 1, SameTarget: true, SameDetail: true}
	if !add(b.ID, "d", same) || add(b.ID, "d", same) || !add(a.ID, "d", same) {
		t.Error("the cap per target and detail did not hold")
	}
	// Parallel requests cannot all see room.
	var won atomicCount
	done := make(chan struct{})
	for range 8 {
		go func() {
			defer func() { done <- struct{}{} }()
			e := models.AuditEvent{ActorID: &a.ID, Action: "race"}
			if ok, _ := s.AddAuditEventCapped(ctx, &e, store.AuditCap{Since: since, Max: 3}); ok {
				won.add()
			}
		}()
	}
	for range 8 {
		<-done
	}
	if won.n > 3 {
		t.Errorf("%d got through a cap of 3", won.n)
	}
	nobody := int64(12345)
	if _, err := s.AddAuditEventCapped(ctx, &models.AuditEvent{ActorID: &nobody, Action: "x"}, store.AuditCap{Max: 1}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown actor: %v", err)
	}
	for _, e := range []models.AuditEvent{{Action: "x"}, {ActorID: &a.ID}} {
		if _, err := s.AddAuditEventCapped(ctx, &e, store.AuditCap{Max: 1}); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("%+v: %v", e, err)
		}
	}
	// Counts over every actor, over details with a prefix, and several caps at once.
	if !add(0, "house=1 a", store.AuditCap{Max: 9}) {
		t.Fatal("no room")
	}
	other := func(detail string, cp store.AuditCap) bool {
		t.Helper()
		cp.Since = since
		ok, err := s.AddAuditEventCapped(ctx, &models.AuditEvent{ActorID: &b.ID, Action: "x", Detail: detail}, cp)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if other("house=1 b", store.AuditCap{Max: 1, DetailPrefix: "house=1 ", AnyActor: true}) {
		t.Error("another actor passed the cap of the prefix")
	}
	if other("house=2 b", store.AuditCap{Max: 9, Also: []store.AuditCap{{Since: since, Max: 1, SameDetail: true}, {Since: since, Max: 1, AnyActor: true}}}) {
		t.Error("the second of the other caps did not hold")
	}
	if !other("house=2 b", store.AuditCap{Max: 9, Also: []store.AuditCap{{Since: since, Max: 1, DetailPrefix: "house=2 ", AnyActor: true}}}) {
		t.Error("caps with room refused")
	}
	if err := s.ExecForTests(ctx, `CREATE TRIGGER no_lock BEFORE UPDATE ON users WHEN old.id = `+strconv.FormatInt(a.ID, 10)+` BEGIN SELECT RAISE(ABORT, 'no'); END`); err == nil {
		if _, err := s.AddAuditEventCapped(ctx, &models.AuditEvent{ActorID: &b.ID, Action: "x"}, store.AuditCap{Max: 99, AnyActor: true}); err == nil {
			t.Error("counted without the lock over all actors")
		}
		if err := s.ExecForTests(ctx, "DROP TRIGGER no_lock"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ExecForTests(ctx, `CREATE TRIGGER no_audit BEFORE INSERT ON audit_log BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
		t.Skip("not SQLite: " + err.Error())
	}
	e := models.AuditEvent{ActorID: &a.ID, Action: "z"}
	if ok, err := s.AddAuditEventCapped(ctx, &e, store.AuditCap{Since: since, Max: 1}); ok || err == nil {
		t.Errorf("insert failure: %v %v", ok, err)
	}
}

type atomicCount struct {
	mu sync.Mutex
	n  int
}

func (c *atomicCount) add() { c.mu.Lock(); c.n++; c.mu.Unlock() }
