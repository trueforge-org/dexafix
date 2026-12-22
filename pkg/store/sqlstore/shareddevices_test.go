package sqlstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// deviceFaultOps are the shared-device methods, each run with every statement failed in turn.
func deviceFaultOps() []faultOp {
	member := func(f faultData, user int64, state string) models.DeviceMember {
		return models.DeviceMember{DeviceID: f.device, UserID: user, State: state}
	}
	return []faultOp{
		{"CreateSharedDevice", func(c context.Context, s *Store, f faultData) error {
			seen := time.Now()
			battery := 80
			return e1(s.CreateSharedDevice(c, models.SharedDevice{Kind: "scale", LastSeenAt: &seen, BatteryLevel: &battery, TimeZone: "Europe/Amsterdam"}))
		}},
		{"GetSharedDevice", func(c context.Context, s *Store, f faultData) error { return e1(s.GetSharedDevice(c, f.device)) }},
		{"ListSharedDevices", func(c context.Context, s *Store, f faultData) error { return e1(s.ListSharedDevices(c)) }},
		{"UpdateSharedDevice", func(c context.Context, s *Store, f faultData) error {
			return s.UpdateSharedDevice(c, f.device, "Kitchen", "UTC", false)
		}},
		{"TouchSharedDevice", func(c context.Context, s *Store, f faultData) error {
			battery := 50
			return s.TouchSharedDevice(c, f.device, &battery, time.Now())
		}},
		{"DeleteSharedDevice", func(c context.Context, s *Store, f faultData) error { return s.DeleteSharedDevice(c, f.device) }},
		{"InviteDeviceMember", func(c context.Context, s *Store, f faultData) error {
			return s.InviteDeviceMember(c, member(f, f.other, models.DeviceMemberPending))
		}},
		{"InviteDeviceMember as active", func(c context.Context, s *Store, f faultData) error {
			return s.InviteDeviceMember(c, member(f, f.other, models.DeviceMemberActive))
		}},
		{"CancelDeviceInvite", func(c context.Context, s *Store, f faultData) error {
			if err := s.InviteDeviceMember(c, member(f, f.other, models.DeviceMemberPending)); err != nil {
				return err
			}
			return s.CancelDeviceInvite(c, f.device, f.other)
		}},
		{"SetUnattributedCandidates", func(c context.Context, s *Store, f faultData) error {
			return s.SetUnattributedCandidates(c, f.device, f.ref, []int64{f.user})
		}},
		{"DeleteAuditEvent", func(c context.Context, s *Store, f faultData) error { return s.DeleteAuditEvent(c, 1) }},
		{"AcceptDeviceInvite", func(c context.Context, s *Store, f faultData) error {
			if err := s.InviteDeviceMember(c, member(f, f.other, models.DeviceMemberPending)); err != nil {
				return err
			}
			return s.AcceptDeviceInvite(c, f.device, f.other)
		}},
		{"DeclineDeviceInvite", func(c context.Context, s *Store, f faultData) error {
			if err := s.InviteDeviceMember(c, member(f, f.other, models.DeviceMemberPending)); err != nil {
				return err
			}
			return s.DeclineDeviceInvite(c, f.device, f.other)
		}},
		{"RemoveDeviceMember", func(c context.Context, s *Store, f faultData) error { return s.RemoveDeviceMember(c, f.device, f.user) }},
		{"RemoveDeviceMember of a missing member", func(c context.Context, s *Store, f faultData) error {
			err := s.RemoveDeviceMember(c, f.device, f.other)
			if errors.Is(err, store.ErrNotFound) {
				return nil
			}
			return err
		}},
		{"RemoveDeviceMember of the last owner", func(c context.Context, s *Store, f faultData) error {
			err := s.RemoveDeviceMember(c, f.device, f.admin)
			if errors.Is(err, store.ErrLastOwner) {
				return nil
			}
			return err
		}},
		{"SetDeviceMemberOwner on", func(c context.Context, s *Store, f faultData) error {
			return s.SetDeviceMemberOwner(c, f.device, f.user, true)
		}},
		{"SetDeviceMemberOwner off", func(c context.Context, s *Store, f faultData) error {
			if err := s.SetDeviceMemberOwner(c, f.device, f.user, true); err != nil {
				return err
			}
			return s.SetDeviceMemberOwner(c, f.device, f.admin, false)
		}},
		{"GetDeviceMember", func(c context.Context, s *Store, f faultData) error {
			return e1(s.GetDeviceMember(c, f.device, f.user))
		}},
		{"ListDeviceMembers", func(c context.Context, s *Store, f faultData) error { return e1(s.ListDeviceMembers(c, f.device)) }},
		{"ListUserMemberships", func(c context.Context, s *Store, f faultData) error { return e1(s.ListUserMemberships(c, f.user)) }},
		{"AddUnattributedRef", func(c context.Context, s *Store, f faultData) error {
			return s.AddUnattributedRef(c, models.UnattributedRef{ID: 9, DeviceID: f.device, MeasuredAt: f.at, Candidates: []int64{f.user, f.other, f.user}})
		}},
		{"ListUnattributedRefs", func(c context.Context, s *Store, f faultData) error { return e1(s.ListUnattributedRefs(c, f.device)) }},
		{"ListUnattributedRefsForUser", func(c context.Context, s *Store, f faultData) error {
			return e1(s.ListUnattributedRefsForUser(c, f.user))
		}},
		{"GetUnattributedRef", func(c context.Context, s *Store, f faultData) error { return e1(s.GetUnattributedRef(c, f.ref)) }},
		{"DeleteUnattributedRef", func(c context.Context, s *Store, f faultData) error { return s.DeleteUnattributedRef(c, f.ref) }},
		{"PurgeUnattributedRefs", func(c context.Context, s *Store, f faultData) error {
			return e1(s.PurgeUnattributedRefs(c, time.Now().Add(time.Hour)))
		}},
		{"AppendRelayMessage", func(c context.Context, s *Store, f faultData) error {
			return e1(s.AppendRelayMessage(c, "ch", "down", "x"))
		}},
		{"ReadRelayMessages", func(c context.Context, s *Store, f faultData) error {
			return e1(s.ReadRelayMessages(c, "ch", "up", 0, 10))
		}},
		{"ReadRelayMessages in both directions", func(c context.Context, s *Store, f faultData) error {
			return e1(s.ReadRelayMessages(c, "ch", "", 0, 10))
		}},
		{"DeleteRelayMessages", func(c context.Context, s *Store, f faultData) error {
			return e1(s.DeleteRelayMessages(c, "ch", "up", f.relay))
		}},
		{"PurgeRelayMessages", func(c context.Context, s *Store, f faultData) error {
			return e1(s.PurgeRelayMessages(c, time.Now().Add(time.Hour)))
		}},
		{"AddDeviceNotice", func(c context.Context, s *Store, f faultData) error {
			return e1(s.AddDeviceNotice(c, models.DeviceNotice{UserID: f.user, DeviceID: f.device, Kind: "k", Text: "t"}))
		}},
		{"ListDeviceNotices", func(c context.Context, s *Store, f faultData) error {
			return e1(s.ListDeviceNotices(c, f.user, true, 0))
		}},
		{"MarkDeviceNoticesRead", func(c context.Context, s *Store, f faultData) error {
			return e1(s.MarkDeviceNoticesRead(c, f.user, []int64{f.notice}))
		}},
		{"PurgeDeviceNotices", func(c context.Context, s *Store, f faultData) error {
			return e1(s.PurgeDeviceNotices(c, time.Now().Add(time.Hour)))
		}},
		{"RecordDeviceMove", func(c context.Context, s *Store, f faultData) error {
			return e1(s.RecordDeviceMove(c, models.DeviceMove{DeviceID: f.device, ReadingID: 1, FromUser: f.admin, ToUser: f.user, ByUser: f.admin}))
		}},
		{"GetDeviceMove", func(c context.Context, s *Store, f faultData) error { return e1(s.GetDeviceMove(c, f.move)) }},
		{"ListDeviceMoves", func(c context.Context, s *Store, f faultData) error { return e1(s.ListDeviceMoves(c, f.device, 5)) }},
		{"ListUserDeviceMoves", func(c context.Context, s *Store, f faultData) error { return e1(s.ListUserDeviceMoves(c, f.user)) }},
		{"MarkDeviceMoveUndone", func(c context.Context, s *Store, f faultData) error { return s.MarkDeviceMoveUndone(c, f.move) }},
		{"CreateSharedDevice in a household", func(c context.Context, s *Store, f faultData) error {
			return e1(s.CreateSharedDevice(c, models.SharedDevice{Kind: "scale", HouseholdID: f.household}))
		}},
		{"BindSharedDevice", func(c context.Context, s *Store, f faultData) error {
			return s.BindSharedDevice(c, f.device, f.household)
		}},
		{"BindSharedDevice of a missing device", func(c context.Context, s *Store, f faultData) error {
			if err := s.BindSharedDevice(c, 999, f.household); !errors.Is(err, store.ErrNotFound) {
				return err
			}
			return nil
		}},
		{"ListHouseholdDevices", func(c context.Context, s *Store, f faultData) error {
			return e1(s.ListHouseholdDevices(c, f.household))
		}},
		{"CreateHousehold", func(c context.Context, s *Store, f faultData) error {
			return e1(s.CreateHousehold(c, models.Household{Name: "New", CreatedBy: f.admin}, f.other))
		}},
		{"GetHousehold", func(c context.Context, s *Store, f faultData) error {
			return e1(s.GetHousehold(c, f.household))
		}},
		{"ListHouseholds", func(c context.Context, s *Store, f faultData) error {
			return e1(s.ListHouseholds(c))
		}},
		{"RenameHousehold", func(c context.Context, s *Store, f faultData) error {
			return s.RenameHousehold(c, f.household, "Attic")
		}},
		{"DeleteHousehold", func(c context.Context, s *Store, f faultData) error {
			return s.DeleteHousehold(c, f.ownHome)
		}},
		{"InviteHouseholdMember", func(c context.Context, s *Store, f faultData) error {
			if err := s.InviteHouseholdMember(c, f.admin, models.HouseholdMember{HouseholdID: f.household, UserID: f.other, State: models.HouseholdMemberPending}); err != nil {
				return err
			}
			return nil
		}},
		{"AcceptHouseholdInvite", func(c context.Context, s *Store, f faultData) error {
			if err := s.InviteHouseholdMember(c, f.admin, models.HouseholdMember{HouseholdID: f.household, UserID: f.other, State: models.HouseholdMemberPending}); err != nil {
				return err
			}
			return s.AcceptHouseholdInvite(c, f.household, f.other)
		}},
		{"DeclineHouseholdInvite", func(c context.Context, s *Store, f faultData) error {
			if err := s.InviteHouseholdMember(c, f.admin, models.HouseholdMember{HouseholdID: f.household, UserID: f.other, State: models.HouseholdMemberPending}); err != nil {
				return err
			}
			return s.DeclineHouseholdInvite(c, f.household, f.other)
		}},
		{"CancelHouseholdInvite", func(c context.Context, s *Store, f faultData) error {
			if err := s.InviteHouseholdMember(c, f.admin, models.HouseholdMember{HouseholdID: f.household, UserID: f.other, State: models.HouseholdMemberPending}); err != nil {
				return err
			}
			return s.CancelHouseholdInvite(c, f.household, f.other)
		}},
		{"PurgeHouseholdInvites", func(c context.Context, s *Store, f faultData) error {
			return e1(s.PurgeHouseholdInvites(c, time.Now().Add(time.Hour)))
		}},
		{"RemoveHouseholdMember", func(c context.Context, s *Store, f faultData) error {
			return s.RemoveHouseholdMember(c, f.admin, f.household, f.user)
		}},
		{"RemoveHouseholdMember of the last owner", func(c context.Context, s *Store, f faultData) error {
			if err := s.RemoveHouseholdMember(c, f.admin, f.household, f.admin); !errors.Is(err, store.ErrLastOwner) {
				return err
			}
			return nil
		}},
		{"SetHouseholdMemberOwner on", func(c context.Context, s *Store, f faultData) error {
			return s.SetHouseholdMemberOwner(c, f.admin, f.household, f.user, true)
		}},
		{"SetHouseholdMemberOwner off", func(c context.Context, s *Store, f faultData) error {
			return s.SetHouseholdMemberOwner(c, f.admin, f.household, f.user, false)
		}},
		{"GetHouseholdMember", func(c context.Context, s *Store, f faultData) error {
			return e1(s.GetHouseholdMember(c, f.household, f.user))
		}},
		{"ListHouseholdMembers", func(c context.Context, s *Store, f faultData) error {
			return e1(s.ListHouseholdMembers(c, f.household))
		}},
		{"ListUserHouseholdMemberships", func(c context.Context, s *Store, f faultData) error {
			return e1(s.ListUserHouseholdMemberships(c, f.user))
		}},
		{"DeleteUser who is a candidate and took part in a move", func(c context.Context, s *Store, f faultData) error {
			return s.DeleteUser(c, f.user)
		}},
	}
}

type deviceFixture struct {
	s             *Store
	ctx           context.Context
	admin, a, b   models.User
	device        models.SharedDevice
	adminIDPtr    *int64
	adminID, aID  int64
	bID           int64
	deviceID      int64
	deviceCreated time.Time
}

func newDeviceFixture(t *testing.T) *deviceFixture {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	f := &deviceFixture{s: s, ctx: ctx}
	var err error
	if f.admin, err = s.CreateUser(ctx, "admin"); err != nil {
		t.Fatal(err)
	}
	if f.a, err = s.CreateUser(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if f.b, err = s.CreateUser(ctx, "bob"); err != nil {
		t.Fatal(err)
	}
	if f.device, err = s.CreateSharedDevice(ctx, models.SharedDevice{Kind: "scale", Label: "Bathroom", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	f.adminID, f.aID, f.bID, f.deviceID, f.adminIDPtr = f.admin.ID, f.a.ID, f.b.ID, f.device.ID, &f.admin.ID
	return f
}

func (f *deviceFixture) member(t *testing.T, user int64, owner bool, state string) {
	t.Helper()
	if err := f.s.InviteDeviceMember(f.ctx, models.DeviceMember{DeviceID: f.deviceID, UserID: user, Owner: owner, State: state, InvitedBy: f.adminIDPtr}); err != nil {
		t.Fatal(err)
	}
}

func TestSharedDevicesAreCreatedChangedTouchedAndDeleted(t *testing.T) {
	f := newDeviceFixture(t)
	s, ctx := f.s, f.ctx
	if f.device.ID == 0 || f.device.CreatedAt.IsZero() || f.device.BatteryLevel != nil || f.device.LastSeenAt != nil {
		t.Fatalf("created: %+v", f.device)
	}
	for name, d := range map[string]models.SharedDevice{
		"a device without a kind":   {Label: "x"},
		"a kind that is too long":   {Kind: strings.Repeat("k", maxDeviceKind+1)},
		"a label that is too long":  {Kind: "scale", Label: strings.Repeat("l", maxDeviceLabel+1)},
		"an unknown time zone":      {Kind: "scale", TimeZone: "Mars/Olympus"},
		"the zone called Local":     {Kind: "scale", TimeZone: "Local"},
		"a kind of only whitespace": {Kind: "  "},
	} {
		if _, err := s.CreateSharedDevice(ctx, d); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	seen := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	battery := 77
	full, err := s.CreateSharedDevice(ctx, models.SharedDevice{Kind: " scale ", Label: " Kitchen ", TimeZone: "Europe/Amsterdam", BatteryLevel: &battery, LastSeenAt: &seen})
	if err != nil || full.Kind != "scale" || full.Label != "Kitchen" || *full.BatteryLevel != 77 || !full.LastSeenAt.Equal(seen) {
		t.Fatalf("full: %+v %v", full, err)
	}
	got, err := s.GetSharedDevice(ctx, full.ID)
	if err != nil || got.TimeZone != "Europe/Amsterdam" || got.Enabled || !got.LastSeenAt.Equal(seen) {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := s.GetSharedDevice(ctx, 999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if list, err := s.ListSharedDevices(ctx); err != nil || len(list) != 2 || list[0].ID != f.deviceID {
		t.Fatalf("list: %+v %v", list, err)
	}

	if err := s.UpdateSharedDevice(ctx, f.deviceID, " Hall ", "UTC", false); err != nil {
		t.Fatal(err)
	}
	if d, _ := s.GetSharedDevice(ctx, f.deviceID); d.Label != "Hall" || d.TimeZone != "UTC" || d.Enabled || !d.UpdatedAt.After(f.device.UpdatedAt.Add(-time.Second)) {
		t.Fatalf("updated: %+v", d)
	}
	if err := s.UpdateSharedDevice(ctx, f.deviceID, "x", "Nowhere/Land", true); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("zone: %v", err)
	}
	if err := s.UpdateSharedDevice(ctx, f.deviceID, strings.Repeat("l", maxDeviceLabel+1), "", true); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("label: %v", err)
	}
	if err := s.UpdateSharedDevice(ctx, 999, "x", "", true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}

	if err := s.TouchSharedDevice(ctx, f.deviceID, &battery, seen); err != nil {
		t.Fatal(err)
	}
	if err := s.TouchSharedDevice(ctx, f.deviceID, nil, seen.Add(time.Hour)); err != nil { // keeps the battery
		t.Fatal(err)
	}
	if d, _ := s.GetSharedDevice(ctx, f.deviceID); d.BatteryLevel == nil || *d.BatteryLevel != 77 || !d.LastSeenAt.Equal(seen.Add(time.Hour)) {
		t.Fatalf("touched: %+v", d)
	}
	if err := s.TouchSharedDevice(ctx, 999, nil, seen); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("touch missing: %v", err)
	}

	f.member(t, f.aID, true, models.DeviceMemberActive)
	if err := s.DeleteSharedDevice(ctx, f.deviceID); err != nil {
		t.Fatal(err)
	}
	if ms, _ := s.ListUserMemberships(ctx, f.aID); len(ms) != 0 {
		t.Fatalf("members outlived the device: %+v", ms)
	}
	if err := s.DeleteSharedDevice(ctx, f.deviceID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
}

func TestMembersAreInvitedAcceptAndDeclineOnlyOnce(t *testing.T) {
	f := newDeviceFixture(t)
	s, ctx := f.s, f.ctx
	if err := s.InviteDeviceMember(ctx, models.DeviceMember{DeviceID: f.deviceID, UserID: f.aID, State: models.DeviceMemberDeclined}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("a declined invitation: %v", err)
	}
	f.member(t, f.aID, false, models.DeviceMemberPending)
	if err := s.InviteDeviceMember(ctx, models.DeviceMember{DeviceID: f.deviceID, UserID: f.aID, State: models.DeviceMemberActive}); !errors.Is(err, store.ErrExists) {
		t.Fatalf("invited twice: %v", err)
	}
	if err := s.InviteDeviceMember(ctx, models.DeviceMember{DeviceID: f.deviceID, UserID: 12345, State: models.DeviceMemberPending}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown user: %v", err)
	}
	if err := s.InviteDeviceMember(ctx, models.DeviceMember{DeviceID: 999, UserID: f.aID, State: models.DeviceMemberPending}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown device: %v", err)
	}
	m, err := s.GetDeviceMember(ctx, f.deviceID, f.aID)
	if err != nil || m.State != models.DeviceMemberPending || m.AcceptedAt != nil || m.InvitedBy == nil || *m.InvitedBy != f.adminID || m.InvitedAt.IsZero() {
		t.Fatalf("pending: %+v %v", m, err)
	}
	// Nobody who is not invited can accept, and nobody answers twice.
	if err := s.AcceptDeviceInvite(ctx, f.deviceID, f.bID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("accept without an invitation: %v", err)
	}
	if err := s.AcceptDeviceInvite(ctx, f.deviceID, f.aID); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.GetDeviceMember(ctx, f.deviceID, f.aID); m.State != models.DeviceMemberActive || m.AcceptedAt == nil {
		t.Fatalf("accepted: %+v", m)
	}
	if err := s.AcceptDeviceInvite(ctx, f.deviceID, f.aID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("accept twice: %v", err)
	}
	if err := s.DeclineDeviceInvite(ctx, f.deviceID, f.aID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("decline an accepted invitation: %v", err)
	}

	// A declined invitation can be made again, and the new one replaces the old.
	f.member(t, f.bID, true, models.DeviceMemberPending)
	if err := s.DeclineDeviceInvite(ctx, f.deviceID, f.bID); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.GetDeviceMember(ctx, f.deviceID, f.bID); m.State != models.DeviceMemberDeclined || m.Owner {
		t.Fatalf("declined: %+v", m)
	}
	f.member(t, f.bID, false, models.DeviceMemberActive)
	if m, _ := s.GetDeviceMember(ctx, f.deviceID, f.bID); m.State != models.DeviceMemberActive || m.AcceptedAt == nil {
		t.Fatalf("invited again, as active: %+v", m)
	}
	if _, err := s.GetDeviceMember(ctx, f.deviceID, f.adminID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("not a member: %v", err)
	}
	ms, err := s.ListDeviceMembers(ctx, f.deviceID)
	if err != nil || len(ms) != 2 || ms[0].UserID != f.aID || ms[1].UserID != f.bID {
		t.Fatalf("members: %+v %v", ms, err)
	}
	if ms, err := s.ListUserMemberships(ctx, f.bID); err != nil || len(ms) != 1 || ms[0].DeviceID != f.deviceID {
		t.Fatalf("memberships: %+v %v", ms, err)
	}
}

func TestTheLastOwnerOfADeviceWithMembersCannotLeaveOrStepDown(t *testing.T) {
	f := newDeviceFixture(t)
	s, ctx := f.s, f.ctx
	f.member(t, f.aID, true, models.DeviceMemberActive)

	// Alone, the only owner may leave: the device has no members then.
	if err := s.SetDeviceMemberOwner(ctx, f.deviceID, f.aID, false); !errors.Is(err, store.ErrLastOwner) {
		t.Fatalf("a sole owner stepping down: %v", err)
	}
	f.member(t, f.bID, false, models.DeviceMemberActive)
	if err := s.RemoveDeviceMember(ctx, f.deviceID, f.aID); !errors.Is(err, store.ErrLastOwner) {
		t.Fatalf("the last owner leaving: %v", err)
	}
	if err := s.SetDeviceMemberOwner(ctx, f.deviceID, f.aID, false); !errors.Is(err, store.ErrLastOwner) {
		t.Fatalf("the last owner stepping down: %v", err)
	}
	// A member who is not active cannot be made an owner, or anything else.
	if err := s.SetDeviceMemberOwner(ctx, f.deviceID, f.adminID, true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a stranger as owner: %v", err)
	}
	if err := s.SetDeviceMemberOwner(ctx, f.deviceID, f.adminID, false); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a stranger stepping down: %v", err)
	}
	if err := s.SetDeviceMemberOwner(ctx, 999, f.aID, false); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a missing device: %v", err)
	}
	if err := s.RemoveDeviceMember(ctx, f.deviceID, f.adminID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a stranger leaving: %v", err)
	}
	// A plain member leaves freely, and a pending owner does not count.
	f.member(t, f.adminID, true, models.DeviceMemberPending)
	if err := s.RemoveDeviceMember(ctx, f.deviceID, f.aID); !errors.Is(err, store.ErrLastOwner) {
		t.Fatalf("a pending owner is not an owner: %v", err)
	}
	if err := s.RemoveDeviceMember(ctx, f.deviceID, f.bID); err != nil {
		t.Fatal(err)
	}
	// With nobody else active the owner may leave, and a second owner makes leaving fine.
	if err := s.RemoveDeviceMember(ctx, f.deviceID, f.aID); err != nil {
		t.Fatalf("the owner of a device with nobody else: %v", err)
	}
	f.member(t, f.aID, true, models.DeviceMemberActive)
	f.member(t, f.bID, false, models.DeviceMemberActive)
	if err := s.SetDeviceMemberOwner(ctx, f.deviceID, f.bID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDeviceMemberOwner(ctx, f.deviceID, f.aID, false); err != nil {
		t.Fatalf("stepping down with another owner: %v", err)
	}
	if m, _ := s.GetDeviceMember(ctx, f.deviceID, f.aID); m.Owner || m.State != models.DeviceMemberActive {
		t.Fatalf("after stepping down: %+v", m)
	}
	// A member who is not an owner can be "demoted" harmlessly.
	if err := s.SetDeviceMemberOwner(ctx, f.deviceID, f.aID, false); err != nil {
		t.Fatalf("demoting a plain member: %v", err)
	}
}

// Two owners leave at the same moment: exactly one may, whatever the database does with the race.
func TestTwoOwnersCannotBothLeaveAtOnce(t *testing.T) {
	for _, step := range []bool{false, true} {
		t.Run(fmt.Sprint("step down ", step), func(t *testing.T) {
			f := newDeviceFixture(t)
			f.member(t, f.aID, true, models.DeviceMemberActive)
			f.member(t, f.bID, true, models.DeviceMemberActive)
			// A plain member keeps the device shared, so the last owner may not leave it.
			c, err := f.s.CreateUser(f.ctx, "carol")
			if err != nil {
				t.Fatal(err)
			}
			f.member(t, c.ID, false, models.DeviceMemberActive)
			results := make([]error, 2)
			var wg sync.WaitGroup
			for i, id := range []int64{f.aID, f.bID} {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if step {
						results[i] = f.s.SetDeviceMemberOwner(f.ctx, f.deviceID, id, false)
					} else {
						results[i] = f.s.RemoveDeviceMember(f.ctx, f.deviceID, id)
					}
				}()
			}
			wg.Wait()
			ok, refused := 0, 0
			for _, err := range results {
				switch {
				case err == nil:
					ok++
				case errors.Is(err, store.ErrLastOwner):
					refused++
				default:
					t.Fatalf("step down %v: %v", step, err)
				}
			}
			if ok != 1 || refused != 1 {
				t.Errorf("step down %v: %d went, %d were refused", step, ok, refused)
			}
		})
	}
}

func TestPointersToReadingsThatWaitAreSealedListedAndCleanedUp(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/a.db"
	s := openFile(t, path, WithCipher(cipherWith(t, 1)))
	admin, _ := s.CreateUser(ctx, "admin")
	a, _ := s.CreateUser(ctx, "alice")
	b, _ := s.CreateUser(ctx, "bob")
	d, err := s.CreateSharedDevice(ctx, models.SharedDevice{Kind: "scale"})
	if err != nil {
		t.Fatal(err)
	}
	d2, _ := s.CreateSharedDevice(ctx, models.SharedDevice{Kind: "scale"})
	at := time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC)
	add := func(id, device int64, at time.Time, cands ...int64) {
		t.Helper()
		if err := s.AddUnattributedRef(ctx, models.UnattributedRef{ID: id, DeviceID: device, MeasuredAt: at, Candidates: cands}); err != nil {
			t.Fatal(err)
		}
	}
	add(1, d.ID, at, b.ID, a.ID, a.ID)
	add(2, d.ID, at.Add(time.Hour))
	add(3, d2.ID, at.Add(2*time.Hour), a.ID)
	if err := s.AddUnattributedRef(ctx, models.UnattributedRef{ID: 1, DeviceID: d.ID, MeasuredAt: at}); !errors.Is(err, store.ErrExists) {
		t.Fatalf("the same id twice: %v", err)
	}
	if err := s.AddUnattributedRef(ctx, models.UnattributedRef{ID: 4, DeviceID: 999, MeasuredAt: at}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown device: %v", err)
	}
	if raw := rawColumn(t, s, `SELECT candidates FROM unattributed_refs WHERE id = 1`); !strings.HasPrefix(raw, encV2) || strings.Contains(raw, "[") {
		t.Fatalf("the candidates are not sealed: %q", raw)
	}
	if raw := rawColumn(t, s, `SELECT candidates FROM unattributed_refs WHERE id = 2`); raw != "" {
		t.Fatalf("no candidates should be nothing: %q", raw)
	}

	refs, err := s.ListUnattributedRefs(ctx, d.ID)
	if err != nil || len(refs) != 2 || refs[0].ID != 2 || refs[1].ID != 1 || len(refs[0].Candidates) != 0 || refs[1].Candidates[0] != min(a.ID, b.ID) || len(refs[1].Candidates) != 2 {
		t.Fatalf("device list: %+v %v", refs, err)
	}
	mine, err := s.ListUnattributedRefsForUser(ctx, a.ID)
	if err != nil || len(mine) != 2 || mine[0].ID != 3 || mine[1].ID != 1 {
		t.Fatalf("for alice: %+v %v", mine, err)
	}
	if none, err := s.ListUnattributedRefsForUser(ctx, admin.ID); err != nil || len(none) != 0 {
		t.Fatalf("for the admin: %+v %v", none, err)
	}
	got, err := s.GetUnattributedRef(ctx, 3)
	if err != nil || got.DeviceID != d2.ID || !got.MeasuredAt.Equal(at.Add(2*time.Hour)) {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := s.GetUnattributedRef(ctx, 99); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}

	// Deleting a user takes them out of the candidates, and a pointer left with nobody stays.
	if err := s.DeleteUser(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetUnattributedRef(ctx, 1); len(got.Candidates) != 1 || got.Candidates[0] != b.ID {
		t.Fatalf("after deleting alice: %+v", got)
	}
	if got, err := s.GetUnattributedRef(ctx, 3); err != nil || len(got.Candidates) != 0 {
		t.Fatalf("a pointer with nobody left: %+v %v", got, err)
	}
	if raw := rawColumn(t, s, `SELECT candidates FROM unattributed_refs WHERE id = 3`); raw != "" {
		t.Fatalf("an empty list is stored as nothing: %q", raw)
	}

	if err := s.DeleteUnattributedRef(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUnattributedRef(ctx, 2); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
	if n, err := s.PurgeUnattributedRefs(ctx, time.Now().Add(-time.Hour)); err != nil || n != 0 {
		t.Fatalf("purge of nothing old: %d %v", n, err)
	}
	if n, err := s.PurgeUnattributedRefs(ctx, time.Now().Add(time.Hour)); err != nil || n != 2 {
		t.Fatalf("purge: %d %v", n, err)
	}
	if err := s.DeleteSharedDevice(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
}

func TestAPointerThatCannotBeReadIsAnErrorEverywhereItIsRead(t *testing.T) {
	f := newDeviceFixture(t)
	s, ctx := f.s, f.ctx
	if err := s.AddUnattributedRef(ctx, models.UnattributedRef{ID: 1, DeviceID: f.deviceID, MeasuredAt: time.Now(), Candidates: []int64{f.aID}}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{unknownKeyValue, "not json"} {
		if err := s.ExecForTests(ctx, `UPDATE unattributed_refs SET candidates = ?`, bad); err != nil {
			t.Fatal(err)
		}
		reads := map[string]func() error{
			"get":      func() error { return e1(s.GetUnattributedRef(ctx, 1)) },
			"device":   func() error { return e1(s.ListUnattributedRefs(ctx, f.deviceID)) },
			"user":     func() error { return e1(s.ListUnattributedRefsForUser(ctx, f.aID)) },
			"delete a": func() error { return s.DeleteUser(ctx, f.bID) },
		}
		for name, read := range reads {
			if err := read(); err == nil || !strings.Contains(err.Error(), "unattributed reading 1") {
				t.Errorf("%s of %q: %v", name, bad, err)
			}
		}
	}
}

func TestDeletingAUserWhoseCandidatesCannotBeRewrittenFailsAndKeepsTheUser(t *testing.T) {
	f := newDeviceFixture(t)
	s, ctx := f.s, f.ctx
	if os.Getenv("DEXAFIX_TEST_POSTGRES_DSN") != "" {
		t.Skip("the trigger is SQLite syntax; the code path does not depend on the dialect")
	}
	if err := s.AddUnattributedRef(ctx, models.UnattributedRef{ID: 1, DeviceID: f.deviceID, MeasuredAt: time.Now(), Candidates: []int64{f.aID}}); err != nil {
		t.Fatal(err)
	}
	if err := s.ExecForTests(ctx, `CREATE TRIGGER refuse BEFORE UPDATE ON unattributed_refs BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, f.aID); err == nil || !strings.Contains(err.Error(), "no") {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.GetUser(ctx, f.aID); err != nil {
		t.Fatalf("the user is gone: %v", err)
	}
}

func TestTheRelayKeepsMessagesInOrderSealedAndForgetsThemWhenDelivered(t *testing.T) {
	ctx := context.Background()
	s := openFile(t, t.TempDir()+"/a.db", WithCipher(cipherWith(t, 1)))
	for _, bad := range [][2]string{{"", "up"}, {"ch", ""}, {strings.Repeat("c", maxRelayChannel+1), "up"}, {"ch", strings.Repeat("d", maxRelayChannel+1)}} {
		if _, err := s.AppendRelayMessage(ctx, bad[0], bad[1], "x"); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	id1, _ := s.AppendRelayMessage(ctx, "ch", "up", "one")
	id2, _ := s.AppendRelayMessage(ctx, "ch", "down", "two")
	id3, _ := s.AppendRelayMessage(ctx, "ch", "up", "three")
	if _, err := s.AppendRelayMessage(ctx, "other", "up", "elsewhere"); err != nil {
		t.Fatal(err)
	}
	if raw := rawColumn(t, s, `SELECT payload FROM relay_messages WHERE id = `+itoa(id1)); !strings.HasPrefix(raw, encV2) || strings.Contains(raw, "one") {
		t.Fatalf("the payload is not sealed: %q", raw)
	}
	up, err := s.ReadRelayMessages(ctx, "ch", "up", 0, 10)
	if err != nil || len(up) != 2 || up[0].Payload != "one" || up[1].Payload != "three" || up[0].Channel != "ch" || up[0].Direction != "up" || up[0].CreatedAt.IsZero() {
		t.Fatalf("up: %+v %v", up, err)
	}
	all, _ := s.ReadRelayMessages(ctx, "ch", "", id1, 10)
	if len(all) != 2 || all[0].ID != id2 || all[1].ID != id3 {
		t.Fatalf("after the first, both ways: %+v", all)
	}
	if one, _ := s.ReadRelayMessages(ctx, "ch", "", 0, 0); len(one) != 1 { // a limit below one is one
		t.Fatalf("limit: %+v", one)
	}
	if n, err := s.DeleteRelayMessages(ctx, "ch", "up", id1); err != nil || n != 1 {
		t.Fatalf("delivered: %d %v", n, err)
	}
	if left, _ := s.ReadRelayMessages(ctx, "ch", "up", 0, 10); len(left) != 1 || left[0].ID != id3 {
		t.Fatalf("left: %+v", left)
	}
	if n, err := s.PurgeRelayMessages(ctx, time.Now().Add(-time.Hour)); err != nil || n != 0 {
		t.Fatalf("purge of nothing old: %d %v", n, err)
	}
	if n, err := s.PurgeRelayMessages(ctx, time.Now().Add(time.Hour)); err != nil || n != 3 {
		t.Fatalf("purge: %d %v", n, err)
	}
	// A payload no key opens is an error that names the message.
	id, _ := s.AppendRelayMessage(ctx, "ch", "up", "x")
	if err := s.ExecForTests(ctx, `UPDATE relay_messages SET payload = ?`, unknownKeyValue); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadRelayMessages(ctx, "ch", "up", 0, 10); err == nil || !strings.Contains(err.Error(), "relay message "+itoa(id)) {
		t.Fatalf("unreadable: %v", err)
	}
}

func itoa(n int64) string {
	return strings.TrimSpace(strings.Join([]string{string(appendInt(nil, n))}, ""))
}

func appendInt(b []byte, n int64) []byte {
	if n >= 10 {
		b = appendInt(b, n/10)
	}
	return append(b, byte('0'+n%10))
}

func TestNoticesAreListedMarkedReadAndPurged(t *testing.T) {
	f := newDeviceFixture(t)
	s, ctx := f.s, f.ctx
	for _, bad := range []models.DeviceNotice{
		{UserID: f.aID, DeviceID: f.deviceID, Text: "t"},
		{UserID: f.aID, DeviceID: f.deviceID, Kind: "k"},
		{UserID: f.aID, DeviceID: f.deviceID, Kind: strings.Repeat("k", maxNoticeKind+1), Text: "t"},
		{UserID: f.aID, DeviceID: f.deviceID, Kind: "k", Text: strings.Repeat("t", maxNoticeText+1)},
	} {
		if _, err := s.AddDeviceNotice(ctx, bad); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if _, err := s.AddDeviceNotice(ctx, models.DeviceNotice{UserID: 12345, DeviceID: f.deviceID, Kind: "k", Text: "t"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown user: %v", err)
	}
	var ids []int64
	for _, who := range []int64{f.aID, f.aID, f.bID} {
		n, err := s.AddDeviceNotice(ctx, models.DeviceNotice{UserID: who, DeviceID: f.deviceID, Kind: "move", Text: "moved"})
		if err != nil || n.ID == 0 || n.CreatedAt.IsZero() || n.ReadAt != nil {
			t.Fatalf("add: %+v %v", n, err)
		}
		ids = append(ids, n.ID)
	}
	if got, err := s.ListDeviceNotices(ctx, f.aID, false, 0); err != nil || len(got) != 2 || got[0].ID != ids[1] {
		t.Fatalf("list: %+v %v", got, err)
	}
	// Bob's notice cannot be marked by Alice, and a mark names only what it lists.
	if n, err := s.MarkDeviceNoticesRead(ctx, f.aID, []int64{ids[0], ids[2]}); err != nil || n != 1 {
		t.Fatalf("mark: %d %v", n, err)
	}
	if got, _ := s.ListDeviceNotices(ctx, f.aID, true, 10); len(got) != 1 || got[0].ID != ids[1] {
		t.Fatalf("unread: %+v", got)
	}
	if got, _ := s.ListDeviceNotices(ctx, f.aID, false, 1); len(got) != 1 || got[0].ReadAt != nil {
		t.Fatalf("limit one: %+v", got)
	}
	if got, _ := s.ListDeviceNotices(ctx, f.aID, false, 10); got[1].ReadAt == nil {
		t.Fatalf("read: %+v", got)
	}
	if n, err := s.MarkDeviceNoticesRead(ctx, f.aID, nil); err != nil || n != 1 {
		t.Fatalf("mark all: %d %v", n, err)
	}
	if n, err := s.MarkDeviceNoticesRead(ctx, f.aID, nil); err != nil || n != 0 {
		t.Fatalf("mark all again: %d %v", n, err)
	}
	if n, _ := s.PurgeDeviceNotices(ctx, time.Now().Add(-time.Hour)); n != 0 {
		t.Fatalf("nothing is old: %d", n)
	}
	if n, err := s.PurgeDeviceNotices(ctx, time.Now().Add(time.Hour)); err != nil || n != 3 {
		t.Fatalf("purge: %d %v", n, err)
	}
}

func TestMovesAreRecordedListedAndUndoneOnce(t *testing.T) {
	f := newDeviceFixture(t)
	s, ctx := f.s, f.ctx
	if _, err := s.RecordDeviceMove(ctx, models.DeviceMove{DeviceID: 999, ReadingID: 1}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown device: %v", err)
	}
	m1, err := s.RecordDeviceMove(ctx, models.DeviceMove{DeviceID: f.deviceID, ReadingID: 5, FromUser: f.aID, ToUser: f.bID, ByUser: f.adminID})
	if err != nil || m1.ID == 0 || m1.At.IsZero() || m1.UndoneAt != nil {
		t.Fatalf("record: %+v %v", m1, err)
	}
	m2, _ := s.RecordDeviceMove(ctx, models.DeviceMove{DeviceID: f.deviceID, ReadingID: 6, FromUser: f.bID, ToUser: f.adminID, ByUser: f.bID})
	got, err := s.GetDeviceMove(ctx, m1.ID)
	if err != nil || got.ReadingID != 5 || got.FromUser != f.aID {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := s.GetDeviceMove(ctx, 999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if all, err := s.ListDeviceMoves(ctx, f.deviceID, 0); err != nil || len(all) != 2 || all[0].ID != m2.ID {
		t.Fatalf("all: %+v %v", all, err)
	}
	if one, _ := s.ListDeviceMoves(ctx, f.deviceID, 1); len(one) != 1 {
		t.Fatalf("limit: %+v", one)
	}
	if mine, err := s.ListUserDeviceMoves(ctx, f.aID); err != nil || len(mine) != 1 || mine[0].ID != m1.ID {
		t.Fatalf("alice: %+v %v", mine, err)
	}
	if mine, _ := s.ListUserDeviceMoves(ctx, f.adminID); len(mine) != 2 {
		t.Fatalf("admin took part in both: %+v", mine)
	}
	if err := s.MarkDeviceMoveUndone(ctx, m1.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkDeviceMoveUndone(ctx, m1.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("undone twice: %v", err)
	}
	if got, _ := s.GetDeviceMove(ctx, m1.ID); got.UndoneAt == nil {
		t.Fatalf("undone: %+v", got)
	}
}

func TestDeletingAUserRemovesTheirPlaceOnDevicesTheirNoticesAndMoves(t *testing.T) {
	f := newDeviceFixture(t)
	s, ctx := f.s, f.ctx
	f.member(t, f.adminID, true, models.DeviceMemberActive)
	f.member(t, f.aID, false, models.DeviceMemberActive)
	f.member(t, f.bID, false, models.DeviceMemberPending)
	if _, err := s.AddDeviceNotice(ctx, models.DeviceNotice{UserID: f.aID, DeviceID: f.deviceID, Kind: "k", Text: "t"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordDeviceMove(ctx, models.DeviceMove{DeviceID: f.deviceID, ReadingID: 1, FromUser: f.aID, ToUser: f.bID, ByUser: f.adminID}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordDeviceMove(ctx, models.DeviceMove{DeviceID: f.deviceID, ReadingID: 2, FromUser: f.bID, ToUser: f.adminID, ByUser: f.adminID}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, f.aID); err != nil {
		t.Fatal(err)
	}
	if ms, _ := s.ListDeviceMembers(ctx, f.deviceID); len(ms) != 2 {
		t.Fatalf("members: %+v", ms)
	}
	if n, _ := s.ListDeviceNotices(ctx, f.aID, false, 0); len(n) != 0 {
		t.Fatalf("notices: %+v", n)
	}
	if mv, _ := s.ListDeviceMoves(ctx, f.deviceID, 0); len(mv) != 1 || mv[0].ReadingID != 2 {
		t.Fatalf("moves: %+v", mv)
	}
}

func TestSharedDevicesFollowACopyAndAKeyChange(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	src := openFile(t, dir+"/src.db", WithCipher(cipherWith(t, 1)))
	admin, _ := src.CreateUser(ctx, "admin")
	a, _ := src.CreateUser(ctx, "alice")
	d, _ := src.CreateSharedDevice(ctx, models.SharedDevice{Kind: "scale", Label: "L", Enabled: true})
	for _, m := range []models.DeviceMember{{DeviceID: d.ID, UserID: admin.ID, Owner: true, State: models.DeviceMemberActive}, {DeviceID: d.ID, UserID: a.ID, State: models.DeviceMemberPending}} {
		if err := src.InviteDeviceMember(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	if err := src.AddUnattributedRef(ctx, models.UnattributedRef{ID: 5, DeviceID: d.ID, MeasuredAt: time.Now(), Candidates: []int64{a.ID}}); err != nil {
		t.Fatal(err)
	}
	if _, err := src.AppendRelayMessage(ctx, "ch", "up", "secret"); err != nil {
		t.Fatal(err)
	}
	if _, err := src.AddDeviceNotice(ctx, models.DeviceNotice{UserID: a.ID, DeviceID: d.ID, Kind: "k", Text: "t"}); err != nil {
		t.Fatal(err)
	}
	if _, err := src.RecordDeviceMove(ctx, models.DeviceMove{DeviceID: d.ID, ReadingID: 1, FromUser: a.ID, ToUser: admin.ID, ByUser: admin.ID}); err != nil {
		t.Fatal(err)
	}

	dst := openFile(t, dir+"/dst.db", WithCipher(cipherWith(t, 1)))
	if _, err := Copy(ctx, src, dst); err != nil {
		t.Fatal(err)
	}
	if got, err := dst.GetSharedDevice(ctx, d.ID); err != nil || got.Label != "L" || !got.Enabled {
		t.Fatalf("device: %+v %v", got, err)
	}
	if ms, _ := dst.ListDeviceMembers(ctx, d.ID); len(ms) != 2 {
		t.Fatalf("members: %+v", ms)
	}
	if got, err := dst.GetUnattributedRef(ctx, 5); err != nil || len(got.Candidates) != 1 || got.Candidates[0] != a.ID {
		t.Fatalf("pointer: %+v %v", got, err)
	}
	if got, _ := dst.ReadRelayMessages(ctx, "ch", "", 0, 5); len(got) != 1 || got[0].Payload != "secret" {
		t.Fatalf("relay: %+v", got)
	}
	if n, _ := dst.ListDeviceNotices(ctx, a.ID, false, 0); len(n) != 1 {
		t.Fatalf("notices: %+v", n)
	}
	if mv, _ := dst.ListDeviceMoves(ctx, d.ID, 0); len(mv) != 1 {
		t.Fatalf("moves: %+v", mv)
	}
	if again, err := dst.CreateSharedDevice(ctx, models.SharedDevice{Kind: "scale"}); err != nil || again.ID <= d.ID {
		t.Fatalf("a device made after the copy: %+v %v", again, err)
	}
	dst.Close()

	// The key changes: the sealed values follow, and a second run has nothing to do.
	s := openFile(t, dir+"/dst.db", WithCipher(cipherWith(t, 2, 1)))
	dry, err := s.Rekey(ctx, true)
	if err != nil || dry.Devices != 2 {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	done, err := s.Rekey(ctx, false)
	if err != nil || done.Devices != 2 || done.Changed() < 2 {
		t.Fatalf("rekey: %+v %v", done, err)
	}
	s.Close()
	only := openFile(t, dir+"/dst.db", WithCipher(cipherWith(t, 2)))
	if got, err := only.GetUnattributedRef(ctx, 5); err != nil || got.Candidates[0] != a.ID {
		t.Fatalf("after the rekey: %+v %v", got, err)
	}
	if got, _ := only.ReadRelayMessages(ctx, "ch", "", 0, 5); len(got) != 1 || got[0].Payload != "secret" {
		t.Fatalf("relay after the rekey: %+v", got)
	}
	if again, err := only.Rekey(ctx, false); err != nil || again.Changed() != 0 {
		t.Fatalf("second run: %+v %v", again, err)
	}
}

func TestSharedDeviceValuesWrittenBeforeAKeyAreSealedWhenOneArrives(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/a.db"
	plain := openFile(t, path)
	a, _ := plain.CreateUser(ctx, "alice")
	d, _ := plain.CreateSharedDevice(ctx, models.SharedDevice{Kind: "scale"})
	_ = plain.AddUnattributedRef(ctx, models.UnattributedRef{ID: 1, DeviceID: d.ID, MeasuredAt: time.Now(), Candidates: []int64{a.ID}})
	_ = plain.AddUnattributedRef(ctx, models.UnattributedRef{ID: 2, DeviceID: d.ID, MeasuredAt: time.Now()})
	_, _ = plain.AppendRelayMessage(ctx, "ch", "up", "secret")
	_, _ = plain.AppendRelayMessage(ctx, "ch", "up", "")
	plain.Close()

	s := openFile(t, path, WithCipher(cipherWith(t, 1)))
	if raw := rawColumn(t, s, `SELECT candidates FROM unattributed_refs WHERE id = 1`); !strings.HasPrefix(raw, encV2) {
		t.Fatalf("candidates: %q", raw)
	}
	if raw := rawColumn(t, s, `SELECT payload FROM relay_messages ORDER BY id LIMIT 1`); !strings.HasPrefix(raw, encV2) {
		t.Fatalf("payload: %q", raw)
	}
	if got, _ := s.ReadRelayMessages(ctx, "ch", "", 0, 5); len(got) != 2 || got[0].Payload != "secret" || got[1].Payload != "" {
		t.Fatalf("relay: %+v", got)
	}
}

func TestEveryTableOfTheSharedDevicesIsRefusedCleanlyWhenItIsGone(t *testing.T) {
	for _, table := range []string{"unattributed_refs", "relay_messages"} {
		t.Run(table, func(t *testing.T) {
			f := newDeviceFixture(t)
			withKeys0 := cipherWith(t, 1)
			f.s.cipher = withKeys0
			if err := f.s.ExecForTests(f.ctx, "ALTER TABLE "+table+" RENAME TO "+table+"_gone"); err != nil {
				t.Fatal(err)
			}
			if _, err := f.s.Rekey(f.ctx, false); err == nil {
				t.Errorf("%s: rekey went on without the table", table)
			}
			if err := f.s.encryptExisting(f.ctx); err == nil {
				t.Errorf("%s: encrypting went on without the table", table)
			}
		})
	}
}

func TestRekeyRefusesSharedDeviceValuesThatCannotBeOpened(t *testing.T) {
	for _, table := range []string{"unattributed_refs SET candidates", "relay_messages SET payload"} {
		t.Run(table, func(t *testing.T) {
			f := newDeviceFixture(t)
			f.s.cipher = cipherWith(t, 1)
			if err := f.s.AddUnattributedRef(f.ctx, models.UnattributedRef{ID: 1, DeviceID: f.deviceID, MeasuredAt: time.Now(), Candidates: []int64{f.aID}}); err != nil {
				t.Fatal(err)
			}
			if _, err := f.s.AppendRelayMessage(f.ctx, "ch", "up", "secret"); err != nil {
				t.Fatal(err)
			}
			if err := f.s.ExecForTests(f.ctx, "UPDATE "+table+" = '"+encV2+"garbage'"); err != nil {
				t.Fatal(err)
			}
			if _, err := f.s.Rekey(f.ctx, false); err == nil {
				t.Error("rekey went on with a value it cannot open")
			}
		})
	}
}

func TestTheDatabaseIsHandedToARegisteredDomain(t *testing.T) {
	if s := newStore(t); s.DB() == nil {
		t.Fatal("no database")
	}
}

func TestActiveMembersAreCappedForAnAdministratorToo(t *testing.T) {
	f := newDeviceFixture(t)
	s, ctx := f.s, f.ctx
	var users []int64
	for i := range store.MaxActiveDeviceMembers + 4 {
		u, err := s.CreateUser(ctx, fmt.Sprintf("m%d", i))
		if err != nil {
			t.Fatal(err)
		}
		users = append(users, u.ID)
	}
	var wg sync.WaitGroup
	errs := make([]error, len(users))
	for i, id := range users {
		wg.Go(func() {
			errs[i] = s.InviteDeviceMember(ctx, models.DeviceMember{DeviceID: f.deviceID, UserID: id, State: models.DeviceMemberActive})
		})
	}
	wg.Wait()
	full := 0
	for _, err := range errs {
		switch {
		case errors.Is(err, store.ErrDeviceFull):
			full++
		case err != nil:
			t.Fatal(err)
		}
	}
	ms, err := s.ListDeviceMembers(ctx, f.deviceID)
	if err != nil || len(ms) != store.MaxActiveDeviceMembers || full != 4 {
		t.Fatalf("%d members, %d refused: %v", len(ms), full, err)
	}
	// An invitation is still possible, and a member who is there already is told so, not "full".
	f.member(t, f.aID, false, models.DeviceMemberPending)
	err = s.InviteDeviceMember(ctx, models.DeviceMember{DeviceID: f.deviceID, UserID: ms[0].UserID, State: models.DeviceMemberActive})
	if !errors.Is(err, store.ErrExists) {
		t.Fatal(err)
	}
}

func TestADeclinedUserIsInvitedAgainOnlyAfterTheCooldown(t *testing.T) {
	f := newDeviceFixture(t)
	s, ctx := f.s, f.ctx
	f.member(t, f.aID, false, models.DeviceMemberPending)
	if err := s.DeclineDeviceInvite(ctx, f.deviceID, f.aID); err != nil {
		t.Fatal(err)
	}
	again := func() error {
		return s.InviteDeviceMember(ctx, models.DeviceMember{DeviceID: f.deviceID, UserID: f.aID, State: models.DeviceMemberPending})
	}
	if err := again(); !errors.Is(err, store.ErrExists) {
		t.Fatalf("invited right after declining: %v", err)
	}
	if err := s.CancelDeviceInvite(ctx, f.deviceID, f.aID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a declined row was withdrawn, which ends its cooldown: %v", err)
	}
	long := time.Now().UTC().Add(-store.DeclinedInviteCooldown - time.Hour)
	if err := s.ExecForTests(ctx, "UPDATE device_members SET invited_at = ? WHERE user_id = ?", long, f.aID); err != nil {
		t.Fatal(err)
	}
	if err := again(); err != nil {
		t.Fatalf("after the cooldown: %v", err)
	}
	if err := s.CancelDeviceInvite(ctx, f.deviceID, f.aID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetDeviceMember(ctx, f.deviceID, f.aID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestInvitationsGoWithTheOwnerWhoSentThem(t *testing.T) {
	for name, lose := range map[string]func(*deviceFixture, int64) error{
		"removed": func(f *deviceFixture, id int64) error { return f.s.RemoveDeviceMember(f.ctx, f.deviceID, id) },
		"demoted": func(f *deviceFixture, id int64) error { return f.s.SetDeviceMemberOwner(f.ctx, f.deviceID, id, false) },
		"deleted": func(f *deviceFixture, id int64) error { return f.s.DeleteUser(f.ctx, id) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newDeviceFixture(t)
			s, ctx := f.s, f.ctx
			f.member(t, f.adminID, true, models.DeviceMemberActive)
			f.member(t, f.aID, true, models.DeviceMemberActive)
			if err := s.InviteDeviceMember(ctx, models.DeviceMember{DeviceID: f.deviceID, UserID: f.bID, State: models.DeviceMemberPending, InvitedBy: &f.a.ID}); err != nil {
				t.Fatal(err)
			}
			if err := lose(f, f.aID); err != nil {
				t.Fatal(err)
			}
			if _, err := s.GetDeviceMember(ctx, f.deviceID, f.bID); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("the invitation stayed: %v", err)
			}
		})
	}
}

func TestCandidatesAreReplacedOnlyOnTheDevicesPointer(t *testing.T) {
	f := newDeviceFixture(t)
	s, ctx := f.s, f.ctx
	if err := s.AddUnattributedRef(ctx, models.UnattributedRef{ID: 5, DeviceID: f.deviceID, MeasuredAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetUnattributedCandidates(ctx, f.deviceID, 5, []int64{f.aID}); err != nil {
		t.Fatal(err)
	}
	ref, err := s.GetUnattributedRef(ctx, 5)
	if err != nil || len(ref.Candidates) != 1 || ref.Candidates[0] != f.aID {
		t.Fatal(ref, err)
	}
	if err := s.SetUnattributedCandidates(ctx, f.deviceID+1, 5, nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	e := models.AuditEvent{Action: "x"}
	if err := s.AddAuditEvent(ctx, &e); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAuditEvent(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	if es, err := s.ListAuditEvents(ctx, store.AuditFilter{}); err != nil || len(es) != 0 {
		t.Fatal(es, err)
	}
}
