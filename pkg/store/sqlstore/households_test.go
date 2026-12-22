package sqlstore

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// homeFixture is a household made by alice, who owns it; bob and carol are not in it. Somebody else
// is the server's administrator, so that they can all be deleted.
type homeFixture struct {
	s       *Store
	ctx     context.Context
	a, b, c models.User
	root    int64
	home    int64
}

func newHomeFixture(t *testing.T) *homeFixture {
	t.Helper()
	f := &homeFixture{s: newStore(t), ctx: context.Background()}
	root, err := f.s.CreateUser(f.ctx, "root")
	if err != nil {
		t.Fatal(err)
	}
	f.root = root.ID
	for name, u := range map[string]*models.User{"alice": &f.a, "bob": &f.b, "carol": &f.c} {
		made, err := f.s.CreateUser(f.ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		*u = made
	}
	h, err := f.s.CreateHousehold(f.ctx, models.Household{Name: "Home", CreatedBy: f.a.ID}, f.a.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.home = h.ID
	return f
}

func (f *homeFixture) add(t *testing.T, user int64, owner bool, state string) {
	t.Helper()
	if err := f.s.InviteHouseholdMember(f.ctx, f.root, models.HouseholdMember{HouseholdID: f.home, UserID: user, Owner: owner, State: state, InvitedBy: &f.a.ID}); err != nil {
		t.Fatal(err)
	}
}

func (f *homeFixture) user(t *testing.T, name string) int64 {
	t.Helper()
	u, err := f.s.CreateUser(f.ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

func (f *homeFixture) device(t *testing.T, home int64) models.SharedDevice {
	t.Helper()
	d, err := f.s.CreateSharedDevice(f.ctx, models.SharedDevice{Kind: "scale", Enabled: true, HouseholdID: home})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// gone checks that the household was removed and that its device stayed, unbound and disabled.
func (f *homeFixture) gone(t *testing.T, device int64) {
	t.Helper()
	if _, err := f.s.GetHousehold(f.ctx, f.home); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the household is still there: %v", err)
	}
	if d, err := f.s.GetSharedDevice(f.ctx, device); err != nil || d.HouseholdID != 0 || d.Enabled {
		t.Errorf("the device: %+v %v", d, err)
	}
}

func TestHouseholdsAreCreatedRenamedListedAndDeleted(t *testing.T) {
	f := newHomeFixture(t)
	s, ctx := f.s, f.ctx
	for _, name := range []string{"", "   ", strings.Repeat("n", maxHouseholdName+1)} {
		if _, err := s.CreateHousehold(ctx, models.Household{Name: name, CreatedBy: f.a.ID}, f.a.ID); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("create %q: %v", name, err)
		}
		if err := s.RenameHousehold(ctx, f.home, name); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("rename to %q: %v", name, err)
		}
	}
	if _, err := s.CreateHousehold(ctx, models.Household{Name: "x", CreatedBy: f.a.ID}, 12345); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an unknown owner: %v", err)
	}
	// An administrator names another first owner.
	h, err := s.CreateHousehold(ctx, models.Household{Name: " Cabin ", CreatedBy: f.a.ID}, f.b.ID)
	if err != nil || h.Name != "Cabin" || h.CreatedBy != f.a.ID || h.CreatedAt.IsZero() {
		t.Fatalf("create: %+v %v", h, err)
	}
	m, err := s.GetHouseholdMember(ctx, h.ID, f.b.ID)
	if err != nil || !m.Owner || m.State != models.HouseholdMemberActive || m.AcceptedAt == nil || m.InvitedBy == nil || *m.InvitedBy != f.a.ID {
		t.Fatalf("the first owner: %+v %v", m, err)
	}
	if m, _ := s.GetHouseholdMember(ctx, f.home, f.a.ID); m.InvitedBy != nil {
		t.Errorf("who invited the creator: %d", *m.InvitedBy)
	}
	if _, err := s.GetHouseholdMember(ctx, h.ID, f.a.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the creator is a member: %v", err)
	}
	if err := s.RenameHousehold(ctx, h.ID, " Boat "); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetHousehold(ctx, h.ID); err != nil || got.Name != "Boat" {
		t.Errorf("renamed: %+v %v", got, err)
	}
	if err := s.RenameHousehold(ctx, 999, "x"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("rename nothing: %v", err)
	}
	if hs, err := s.ListHouseholds(ctx); err != nil || len(hs) != 2 || hs[0].ID != f.home || hs[1].ID != h.ID {
		t.Errorf("list: %+v %v", hs, err)
	}
	if ms, err := s.ListUserHouseholdMemberships(ctx, f.b.ID); err != nil || len(ms) != 1 || ms[0].HouseholdID != h.ID {
		t.Errorf("memberships: %+v %v", ms, err)
	}

	d := f.device(t, f.home)
	if _, err := s.AddDeviceNotice(ctx, models.DeviceNotice{UserID: f.a.ID, HouseholdID: f.home, Kind: "k", Text: "t"}); err != nil {
		t.Fatal(err)
	}
	if ns, err := s.ListDeviceNotices(ctx, f.a.ID, true, 0); err != nil || len(ns) != 1 || ns[0].HouseholdID != f.home || ns[0].DeviceID != 0 {
		t.Fatalf("a notice of a household: %+v %v", ns, err)
	}
	if _, err := s.AddDeviceNotice(ctx, models.DeviceNotice{UserID: f.a.ID, HouseholdID: 999, Kind: "k", Text: "t"}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a notice of no household: %v", err)
	}
	if err := s.DeleteHousehold(ctx, f.home); err != nil {
		t.Fatal(err)
	}
	f.gone(t, d.ID)
	if ms, _ := s.ListHouseholdMembers(ctx, f.home); len(ms) != 0 {
		t.Errorf("members outlived the household: %+v", ms)
	}
	if ns, _ := s.ListDeviceNotices(ctx, f.a.ID, false, 0); len(ns) != 0 {
		t.Errorf("notices outlived the household: %+v", ns)
	}
	if err := s.DeleteHousehold(ctx, f.home); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("delete twice: %v", err)
	}
}

func TestHouseholdInvitationsAreAnsweredOnceAndCoolDownAfterADecline(t *testing.T) {
	f := newHomeFixture(t)
	s, ctx := f.s, f.ctx
	invite := func(home, user int64, state string) error {
		return s.InviteHouseholdMember(ctx, f.root, models.HouseholdMember{HouseholdID: home, UserID: user, Owner: true, State: state})
	}
	if err := invite(f.home, f.b.ID, models.HouseholdMemberDeclined); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("a declined invitation: %v", err)
	}
	if err := invite(999, f.b.ID, models.HouseholdMemberPending); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown household: %v", err)
	}
	if err := invite(f.home, 12345, models.HouseholdMemberPending); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown user: %v", err)
	}
	if err := s.AcceptHouseholdInvite(ctx, f.home, f.b.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("accept without an invitation: %v", err)
	}
	if err := s.AcceptHouseholdInvite(ctx, 999, f.b.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("accept in no household: %v", err)
	}
	f.add(t, f.b.ID, true, models.HouseholdMemberPending)
	if err := invite(f.home, f.b.ID, models.HouseholdMemberActive); !errors.Is(err, store.ErrExists) {
		t.Fatalf("invited twice: %v", err)
	}
	if err := s.DeclineHouseholdInvite(ctx, f.home, f.b.ID); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.GetHouseholdMember(ctx, f.home, f.b.ID); m.State != models.HouseholdMemberDeclined || m.Owner {
		t.Fatalf("declined: %+v", m)
	}
	for _, err := range []error{s.DeclineHouseholdInvite(ctx, f.home, f.b.ID), s.CancelHouseholdInvite(ctx, f.home, f.b.ID)} {
		if !errors.Is(err, store.ErrNotFound) {
			t.Errorf("answer or withdraw a declined invitation: %v", err)
		}
	}
	if err := invite(f.home, f.b.ID, models.HouseholdMemberPending); !errors.Is(err, store.ErrExists) {
		t.Fatalf("invited within the cooldown: %v", err)
	}
	if err := s.ExecForTests(ctx, `UPDATE household_members SET invited_at = ? WHERE user_id = ?`, time.Now().UTC().Add(-store.DeclinedInviteCooldown-time.Hour), f.b.ID); err != nil {
		t.Fatal(err)
	}
	if err := invite(f.home, f.b.ID, models.HouseholdMemberPending); err != nil {
		t.Fatalf("invited after the cooldown: %v", err)
	}
	if err := s.AcceptHouseholdInvite(ctx, f.home, f.b.ID); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.GetHouseholdMember(ctx, f.home, f.b.ID); m.State != models.HouseholdMemberActive || !m.Owner || m.AcceptedAt == nil {
		t.Fatalf("accepted: %+v", m)
	}
	if err := s.CancelHouseholdInvite(ctx, f.home, f.b.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("withdraw from a member: %v", err)
	}
	// An administrator adds one who declined a moment ago.
	f.add(t, f.c.ID, false, models.HouseholdMemberPending)
	if err := s.DeclineHouseholdInvite(ctx, f.home, f.c.ID); err != nil {
		t.Fatal(err)
	}
	f.add(t, f.c.ID, false, models.HouseholdMemberActive)

	d := f.user(t, "dave")
	f.add(t, d, false, models.HouseholdMemberPending)
	if err := s.CancelHouseholdInvite(ctx, f.home, d); err != nil {
		t.Fatal(err)
	}
	f.add(t, d, false, models.HouseholdMemberPending)
	if n, err := s.PurgeHouseholdInvites(ctx, time.Now().Add(-time.Hour)); err != nil || n != 0 {
		t.Fatalf("young: %d %v", n, err)
	}
	if n, err := s.PurgeHouseholdInvites(ctx, time.Now().Add(time.Hour)); err != nil || n != 1 {
		t.Fatalf("old: %d %v", n, err)
	}
	if ms, err := s.ListHouseholdMembers(ctx, f.home); err != nil || len(ms) != 3 || ms[0].UserID != f.a.ID {
		t.Errorf("members: %+v %v", ms, err)
	}
}

func TestAHouseholdTakesEightActiveMembersAndTwentyPendingInvitations(t *testing.T) {
	f := newHomeFixture(t)
	s, ctx := f.s, f.ctx
	late := f.user(t, "late")
	f.add(t, late, false, models.HouseholdMemberPending)
	for i := 1; i < store.MaxHouseholdMembers-1; i++ {
		f.add(t, f.user(t, "m"+strconv.Itoa(i)), false, models.HouseholdMemberActive)
	}
	// Two accept the last place at once: one gets it.
	f.add(t, f.b.ID, false, models.HouseholdMemberPending)
	errs := together(func() error { return s.AcceptHouseholdInvite(ctx, f.home, late) },
		func() error { return s.AcceptHouseholdInvite(ctx, f.home, f.b.ID) })
	oneRefused(t, errs, store.ErrHouseholdFull)
	if err := s.InviteHouseholdMember(ctx, f.root, models.HouseholdMember{HouseholdID: f.home, UserID: f.c.ID, State: models.HouseholdMemberActive}); !errors.Is(err, store.ErrHouseholdFull) {
		t.Fatalf("an administrator adds a ninth: %v", err)
	}
	if _, err := s.GetHouseholdMember(ctx, f.home, f.c.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the refused member was stored: %v", err)
	}
	// One of late and bob is still pending.
	for i := 1; i < store.MaxPendingHouseholdInvites; i++ {
		f.add(t, f.user(t, "p"+strconv.Itoa(i)), false, models.HouseholdMemberPending)
	}
	if err := s.InviteHouseholdMember(ctx, f.root, models.HouseholdMember{HouseholdID: f.home, UserID: f.c.ID, State: models.HouseholdMemberPending}); !errors.Is(err, store.ErrTooManyInvites) {
		t.Fatalf("one invitation too many: %v", err)
	}
}

func TestTheLastOwnerOfAHouseholdCannotLeaveOrStepDown(t *testing.T) {
	f := newHomeFixture(t)
	s, ctx := f.s, f.ctx
	// Alone or not: a lone owner deletes the household instead.
	for range 2 {
		if err := s.RemoveHouseholdMember(ctx, f.root, f.home, f.a.ID); !errors.Is(err, store.ErrLastOwner) {
			t.Fatalf("the last owner leaving: %v", err)
		}
		if err := s.SetHouseholdMemberOwner(ctx, f.root, f.home, f.a.ID, false); !errors.Is(err, store.ErrLastOwner) {
			t.Fatalf("the last owner stepping down: %v", err)
		}
		if _, err := s.GetHouseholdMember(ctx, f.home, f.b.ID); err != nil {
			f.add(t, f.b.ID, false, models.HouseholdMemberActive)
		}
	}
	f.add(t, f.c.ID, true, models.HouseholdMemberPending)
	for _, err := range []error{
		s.SetHouseholdMemberOwner(ctx, f.root, f.home, f.c.ID, true), s.SetHouseholdMemberOwner(ctx, f.root, f.home, f.c.ID, false),
		s.SetHouseholdMemberOwner(ctx, f.root, f.home, 12345, false), s.SetHouseholdMemberOwner(ctx, f.root, 999, f.a.ID, false),
		s.SetHouseholdMemberOwner(ctx, f.root, 999, f.a.ID, true), s.RemoveHouseholdMember(ctx, f.root, f.home, 12345),
		s.RemoveHouseholdMember(ctx, f.root, 999, f.a.ID),
	} {
		if !errors.Is(err, store.ErrNotFound) {
			t.Errorf("a member who is not there: %v", err)
		}
	}
	if err := s.SetHouseholdMemberOwner(ctx, f.root, f.home, f.b.ID, false); err != nil {
		t.Fatalf("demoting a plain member: %v", err)
	}
	// With a second owner the first may go, and their unanswered invitations go along.
	if err := s.SetHouseholdMemberOwner(ctx, f.root, f.home, f.b.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHouseholdMemberOwner(ctx, f.root, f.home, f.a.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetHouseholdMember(ctx, f.home, f.c.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the invitation of a demoted owner stayed: %v", err)
	}
	if err := s.RemoveHouseholdMember(ctx, f.root, f.home, f.a.ID); err != nil {
		t.Fatal(err)
	}
}

// together runs the functions at once and returns their errors.
func together(fs ...func() error) []error {
	errs := make([]error, len(fs))
	var wg sync.WaitGroup
	for i, fn := range fs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = fn()
		}()
	}
	wg.Wait()
	return errs
}

// oneRefused checks that of two changes one passed and the other got the error.
func oneRefused(t *testing.T, errs []error, want error) {
	t.Helper()
	if (errs[0] == nil) == (errs[1] == nil) || !errors.Is(errors.Join(errs...), want) {
		t.Errorf("want one %v, got %v", want, errs)
	}
}

func TestTwoHouseholdOwnersCannotBothLeaveAtOnce(t *testing.T) {
	for _, step := range []bool{false, true} {
		for round := range 5 {
			t.Run(fmt.Sprint("step down ", step, " ", round), func(t *testing.T) {
				f := newHomeFixture(t)
				f.add(t, f.b.ID, true, models.HouseholdMemberActive)
				leave := func(id int64) func() error {
					return func() error {
						if step {
							return f.s.SetHouseholdMemberOwner(f.ctx, f.root, f.home, id, false)
						}
						return f.s.RemoveHouseholdMember(f.ctx, f.root, f.home, id)
					}
				}
				oneRefused(t, together(leave(f.a.ID), leave(f.b.ID)), store.ErrLastOwner)
			})
		}
	}
}

func TestDeletingAUserLeavesTheirHouseholds(t *testing.T) {
	t.Run("the last owner leaves a household without one", func(t *testing.T) {
		f := newHomeFixture(t)
		s, ctx := f.s, f.ctx
		f.add(t, f.b.ID, false, models.HouseholdMemberActive)
		f.add(t, f.c.ID, false, models.HouseholdMemberPending)
		if err := s.DeleteUser(ctx, f.a.ID); err != nil {
			t.Fatal(err)
		}
		ms, err := s.ListHouseholdMembers(ctx, f.home)
		if err != nil || len(ms) != 1 || ms[0].UserID != f.b.ID || ms[0].Owner {
			t.Fatalf("nobody is promoted and the invitation goes: %+v %v", ms, err)
		}
		// The last member of a household without an owner takes it with them.
		d := f.device(t, f.home)
		if err := s.RemoveHouseholdMember(ctx, f.root, f.home, f.b.ID); err != nil {
			t.Fatal(err)
		}
		f.gone(t, d.ID)
	})
	t.Run("a household with nobody left is removed", func(t *testing.T) {
		f := newHomeFixture(t)
		f.add(t, f.b.ID, false, models.HouseholdMemberPending)
		d := f.device(t, f.home)
		if err := f.s.DeleteUser(f.ctx, f.a.ID); err != nil {
			t.Fatal(err)
		}
		f.gone(t, d.ID)
	})
	t.Run("a refused deletion changes nothing", func(t *testing.T) {
		f := newHomeFixture(t)
		if err := errors.Join(f.s.SetUserRole(f.ctx, f.a.ID, models.RoleAdmin), f.s.SetUserRole(f.ctx, f.root, models.RoleUser)); err != nil {
			t.Fatal(err)
		}
		if err := f.s.InviteHouseholdMember(f.ctx, f.a.ID, models.HouseholdMember{HouseholdID: f.home, UserID: f.b.ID, State: models.HouseholdMemberPending}); err != nil {
			t.Fatal(err)
		}
		if err := f.s.DeleteUser(f.ctx, f.a.ID); !errors.Is(err, store.ErrLastAdmin) {
			t.Fatal(err)
		}
		if ms, _ := f.s.ListHouseholdMembers(f.ctx, f.home); len(ms) != 2 {
			t.Errorf("members: %+v", ms)
		}
	})
	t.Run("an owner leaves while the other is deleted", func(t *testing.T) {
		for round := range 5 {
			t.Run(strconv.Itoa(round), func(t *testing.T) {
				f := newHomeFixture(t)
				f.add(t, f.b.ID, true, models.HouseholdMemberActive)
				f.add(t, f.c.ID, false, models.HouseholdMemberActive)
				errs := together(func() error { return f.s.DeleteUser(f.ctx, f.a.ID) },
					func() error { return f.s.RemoveHouseholdMember(f.ctx, f.root, f.home, f.b.ID) })
				// Either bob left first, or he stayed as the only owner.
				if errs[0] != nil || (errs[1] != nil && !errors.Is(errs[1], store.ErrLastOwner)) {
					t.Fatalf("%v", errs)
				}
			})
		}
	})
}

func TestDevicesAreBoundToOneHouseholdAndAtMostEight(t *testing.T) {
	f := newHomeFixture(t)
	s, ctx := f.s, f.ctx
	if _, err := s.CreateSharedDevice(ctx, models.SharedDevice{Kind: "scale", HouseholdID: 999}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a device of no household: %v", err)
	}
	other, err := s.CreateHousehold(ctx, models.Household{Name: "Other", CreatedBy: f.b.ID}, f.b.ID)
	if err != nil {
		t.Fatal(err)
	}
	loose := f.device(t, 0)
	if err := s.BindSharedDevice(ctx, loose.ID, 999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("to no household: %v", err)
	}
	if err := s.BindSharedDevice(ctx, 999, f.home); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("no device: %v", err)
	}
	if err := s.BindSharedDevice(ctx, loose.ID, f.home); err != nil {
		t.Fatal(err)
	}
	if err := s.BindSharedDevice(ctx, loose.ID, other.ID); !errors.Is(err, store.ErrExists) {
		t.Fatalf("a device changing household: %v", err)
	}
	// An update leaves the household alone.
	if err := s.UpdateSharedDevice(ctx, loose.ID, "Hall", "UTC", true); err != nil {
		t.Fatal(err)
	}
	for range store.MaxHouseholdDevices - 2 {
		f.device(t, f.home)
	}
	// Two take the last place at once: one gets it.
	second := f.device(t, 0)
	errs := together(func() error { return s.BindSharedDevice(ctx, second.ID, f.home) }, func() error {
		_, err := s.CreateSharedDevice(ctx, models.SharedDevice{Kind: "scale", HouseholdID: f.home})
		return err
	})
	oneRefused(t, errs, store.ErrHouseholdDevicesFull)
	if ds, err := s.ListHouseholdDevices(ctx, f.home); err != nil || len(ds) != store.MaxHouseholdDevices || ds[0].ID != loose.ID || ds[0].HouseholdID != f.home {
		t.Fatalf("devices: %+v %v", ds, err)
	}
}

func TestCopyTakesHouseholdsAlong(t *testing.T) {
	ctx := context.Background()
	src, err := Open(ctx, DriverSQLite, "file:"+filepath.Join(t.TempDir(), "src.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst := newStore(t)
	u, err := src.CreateUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	h, err := src.CreateHousehold(ctx, models.Household{Name: "Home", CreatedBy: u.ID}, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.CreateSharedDevice(ctx, models.SharedDevice{Kind: "scale", HouseholdID: h.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := src.AddDeviceNotice(ctx, models.DeviceNotice{UserID: u.ID, HouseholdID: h.ID, Kind: "k", Text: "t"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Copy(ctx, src, dst); err != nil {
		t.Fatal(err)
	}
	if got, err := dst.GetSharedDevice(ctx, d.ID); err != nil || got.HouseholdID != h.ID {
		t.Errorf("device: %+v %v", got, err)
	}
	if m, err := dst.GetHouseholdMember(ctx, h.ID, u.ID); err != nil || !m.Owner {
		t.Errorf("member: %+v %v", m, err)
	}
	if ns, err := dst.ListDeviceNotices(ctx, u.ID, false, 0); err != nil || len(ns) != 1 || ns[0].HouseholdID != h.ID {
		t.Errorf("notices: %+v %v", ns, err)
	}
	if next, err := dst.CreateHousehold(ctx, models.Household{Name: "Next", CreatedBy: u.ID}, u.ID); err != nil || next.ID <= h.ID {
		t.Errorf("a household after the copy: %+v %v", next, err)
	}
}

func TestOnlyAnOwnerAtTheTimeOfTheWriteChangesMembers(t *testing.T) {
	t.Run("a member, a demoted owner and a stranger are refused", func(t *testing.T) {
		f := newHomeFixture(t)
		s, ctx := f.s, f.ctx
		f.add(t, f.b.ID, false, models.HouseholdMemberActive)
		outsider := f.user(t, "dave")
		for _, actor := range []int64{f.b.ID, f.c.ID, outsider} {
			for i, err := range []error{
				s.InviteHouseholdMember(ctx, actor, models.HouseholdMember{HouseholdID: f.home, UserID: f.c.ID, State: models.HouseholdMemberPending}),
				s.RemoveHouseholdMember(ctx, actor, f.home, f.a.ID),
				s.SetHouseholdMemberOwner(ctx, actor, f.home, f.b.ID, true),
				s.SetHouseholdMemberOwner(ctx, actor, f.home, f.a.ID, false),
			} {
				if !errors.Is(err, store.ErrNotOwner) {
					t.Errorf("actor %d, change %d: %v", actor, i, err)
				}
			}
		}
		if ms, err := s.ListHouseholdMembers(ctx, f.home); err != nil || len(ms) != 2 {
			t.Errorf("changed: %+v %v", ms, err)
		}
		// Leaving needs no role, and an administrator needs no membership.
		if err := s.RemoveHouseholdMember(ctx, f.b.ID, f.home, f.b.ID); err != nil {
			t.Error(err)
		}
		if err := s.InviteHouseholdMember(ctx, f.root, models.HouseholdMember{HouseholdID: f.home, UserID: f.c.ID, State: models.HouseholdMemberPending}); err != nil {
			t.Error(err)
		}
	})
	// Two owners act against each other at once: the one who loses the role does nothing.
	for name, change := range map[string]func(f *homeFixture, actor, other int64) error{
		"demote": func(f *homeFixture, actor, other int64) error {
			return f.s.SetHouseholdMemberOwner(f.ctx, actor, f.home, other, false)
		},
		"remove": func(f *homeFixture, actor, other int64) error {
			return f.s.RemoveHouseholdMember(f.ctx, actor, f.home, other)
		},
	} {
		for round := range 5 {
			t.Run(fmt.Sprint(name, " each other ", round), func(t *testing.T) {
				f := newHomeFixture(t)
				f.add(t, f.b.ID, true, models.HouseholdMemberActive)
				// The first user of a store is its administrator; these two are not.
				oneRefused(t, together(func() error { return change(f, f.a.ID, f.b.ID) }, func() error { return change(f, f.b.ID, f.a.ID) }), store.ErrNotOwner)
			})
		}
	}
}
