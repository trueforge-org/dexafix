package extrasbackend

import (
	"errors"
	"testing"
	"time"

	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

func TestCommandSupportFollowsTheBuilds(t *testing.T) {
	for _, c := range []struct {
		build int
		kind  matlive.Command
		want  bool
	}{
		{102, matlive.CommandReboot, false}, {103, matlive.CommandReboot, true}, {103, matlive.CommandBLE, true},
		{103, matlive.CommandLive, false}, {104, matlive.CommandLive, true}, {108, matlive.CommandClipsOn, false},
		{109, matlive.CommandClipsOn, true}, {109, matlive.CommandClipsOff, true}, {129, matlive.CommandReboot, true},
		{129, "unknown", false},
	} {
		if got := CommandSupported(c.build, c.kind); got != c.want {
			t.Errorf("build %d %s: %v", c.build, c.kind, got)
		}
	}
}

func TestQueueCommandRejectsUnknownAndStoresWithTTL(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	repo := newFakeRepo()
	s := New(Options{Repo: repo, Now: func() time.Time { return now }, CommandTTL: 0})
	if _, err := s.QueueCommand(t.Context(), 1, "bogus"); !errors.Is(err, ErrBadCommand) {
		t.Fatalf("unknown: %v", err)
	}
	c, err := s.QueueCommand(t.Context(), 1, matlive.CommandBLE)
	if err != nil || c.Kind != matlive.CommandBLE || !c.QueuedAt.Equal(now) || !c.ExpiresAt.Equal(now.Add(DefaultCommandTTL)) {
		t.Fatalf("queued: %+v, %v", c, err)
	}
	repo.fail("putCommand", errBoom)
	if _, err := s.QueueCommand(t.Context(), 1, matlive.CommandBLE); !errors.Is(err, errBoom) {
		t.Fatalf("put error: %v", err)
	}
}

func TestNextCommandExpiresAndHonoursTLSBuildAndPriority(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	repo := newFakeRepo()
	s := serviceAt(repo, now)
	t0 := now.Add(-time.Minute)
	t1 := now.Add(-2 * time.Minute)
	commands := map[matlive.Command]QueuedCommand{
		matlive.CommandClipsOff: {Kind: matlive.CommandClipsOff, QueuedAt: t0, ExpiresAt: now.Add(time.Hour)},
		matlive.CommandLive:     {Kind: matlive.CommandLive, QueuedAt: t1, ExpiresAt: now.Add(time.Hour)},
		matlive.CommandClipsOn:  {Kind: matlive.CommandClipsOn, QueuedAt: t1, ExpiresAt: now.Add(-time.Second)},
		"bogus":                 {Kind: "bogus", QueuedAt: t1, ExpiresAt: now.Add(time.Hour)},
	}
	repo.commands[1] = commands
	c, ok, err := s.NextCommand(t.Context(), 1, 109, false)
	if err != nil || ok || c != "" {
		t.Fatalf("plain HTTP delivered: %q %v %v", c, ok, err)
	}
	if _, still := repo.commands[1][matlive.CommandClipsOn]; still {
		t.Fatal("expired clips_on was not removed")
	}
	if _, still := repo.commands[1]["bogus"]; still {
		t.Fatal("unknown command was not removed")
	}
	if _, still := repo.commands[1][matlive.CommandLive]; !still {
		t.Fatal("plain HTTP consumed live")
	}

	c, ok, err = s.NextCommand(t.Context(), 1, 109, true)
	if err != nil || !ok || c != matlive.CommandLive {
		t.Fatalf("priority: %q %v %v", c, ok, err)
	}
	c, ok, err = s.NextCommand(t.Context(), 1, 109, true)
	if err != nil || !ok || c != matlive.CommandClipsOff {
		t.Fatalf("clip: %q %v %v", c, ok, err)
	}
	if c, ok, err = s.NextCommand(t.Context(), 1, 109, true); err != nil || ok || c != "" {
		t.Fatalf("empty: %q %v %v", c, ok, err)
	}

	repo.commands[1] = map[matlive.Command]QueuedCommand{
		matlive.CommandClipsOn: {Kind: matlive.CommandClipsOn, QueuedAt: t1, ExpiresAt: now.Add(time.Hour)},
		matlive.CommandReboot:  {Kind: matlive.CommandReboot, QueuedAt: t0, ExpiresAt: now.Add(time.Hour)},
	}
	if c, ok, err = s.NextCommand(t.Context(), 1, 105, true); err != nil || !ok || c != matlive.CommandReboot {
		t.Fatalf("skip unsupported clips: %q %v %v", c, ok, err)
	}
	repo.commands[1] = map[matlive.Command]QueuedCommand{
		matlive.CommandClipsOn: {Kind: matlive.CommandClipsOn, QueuedAt: t1, ExpiresAt: now.Add(time.Hour)},
	}
	if c, ok, err = s.NextCommand(t.Context(), 1, 105, true); err != nil || ok || c != "" {
		t.Fatalf("unsupported remains: %q %v %v", c, ok, err)
	}
	if _, still := repo.commands[1][matlive.CommandClipsOn]; !still {
		t.Fatal("unsupported clip was dropped")
	}
}

func TestEarlierCommandOrdersGroupsTimeAndKind(t *testing.T) {
	t0 := time.Unix(100, 0)
	live := QueuedCommand{Kind: matlive.CommandLive, QueuedAt: t0}
	clip := QueuedCommand{Kind: matlive.CommandClipsOn, QueuedAt: t0}
	if !earlierCommand(live, clip) || earlierCommand(clip, live) {
		t.Fatal("group order")
	}
	older := QueuedCommand{Kind: matlive.CommandReboot, QueuedAt: t0.Add(-time.Second)}
	newer := QueuedCommand{Kind: matlive.CommandReboot, QueuedAt: t0}
	if !earlierCommand(older, newer) || earlierCommand(newer, older) {
		t.Fatal("time order")
	}
	ble := QueuedCommand{Kind: matlive.CommandBLE, QueuedAt: t0}
	reboot := QueuedCommand{Kind: matlive.CommandReboot, QueuedAt: t0}
	if !earlierCommand(ble, reboot) || earlierCommand(reboot, ble) {
		t.Fatal("kind order")
	}
}

func TestCommandErrorBranches(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	repo := newFakeRepo()
	s := serviceAt(repo, now)
	repo.fail("commands", errBoom)
	if _, _, err := s.NextCommand(t.Context(), 1, 129, true); !errors.Is(err, errBoom) {
		t.Fatalf("list: %v", err)
	}
	repo.fail("commands", nil)
	repo.commands[1] = map[matlive.Command]QueuedCommand{
		matlive.CommandReboot: {Kind: matlive.CommandReboot, QueuedAt: now, ExpiresAt: now.Add(time.Hour)},
	}
	repo.fail("deleteCommand", errBoom)
	if _, _, err := s.NextCommand(t.Context(), 1, 129, true); !errors.Is(err, errBoom) {
		t.Fatalf("delete selected: %v", err)
	}
	repo.fail("deleteCommand", nil)
	repo.commands[1] = map[matlive.Command]QueuedCommand{
		matlive.CommandReboot: {Kind: matlive.CommandReboot, QueuedAt: now, ExpiresAt: now.Add(-time.Second)},
	}
	repo.fail("deleteCommand", errBoom)
	if _, _, err := s.NextCommand(t.Context(), 1, 129, true); !errors.Is(err, errBoom) {
		t.Fatalf("delete expired: %v", err)
	}
}

func TestCommandTTLDefaultsAndCustom(t *testing.T) {
	s := New(Options{})
	if s.o.CommandTTL != DefaultCommandTTL || s.o.OfferTTL != DefaultOfferTTL || s.o.Now == nil {
		t.Fatalf("defaults: %+v", s.o)
	}
	custom := time.Minute
	now := time.Unix(1_800_000_000, 0)
	s = New(Options{Repo: newFakeRepo(), Now: func() time.Time { return now }, CommandTTL: custom, OfferTTL: custom})
	if s.o.CommandTTL != custom || s.o.OfferTTL != custom {
		t.Fatalf("custom TTLs: %+v", s.o)
	}
	c, err := s.QueueCommand(t.Context(), 1, matlive.CommandReboot)
	if err != nil || !c.ExpiresAt.Equal(now.Add(custom).UTC()) {
		t.Fatalf("custom expiry: %+v, %v", c, err)
	}
}
