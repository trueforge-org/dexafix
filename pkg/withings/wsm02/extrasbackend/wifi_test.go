package extrasbackend

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

func wifiRequest(admin matlive.Key, ssid string, password matextras.Password) WifiOfferRequest {
	return WifiOfferRequest{
		Build: matextras.BuildWifiChange, Network: Network{SSID: ssid, Password: password},
		AdminKey: admin, BedEmpty: true,
	}
}

func offerWifi(t *testing.T, s *Service, repo *fakeRepo, admin matlive.Key) uint32 {
	t.Helper()
	if _, err := s.StartWifiOffer(t.Context(), 1, wifiRequest(admin, "NewNet", "newpassword1")); err != nil {
		t.Fatal(err)
	}
	offer, ok, err := s.WifiHeader(t.Context(), 1, admin, true)
	if err != nil || !ok || offer == "" {
		t.Fatalf("header: %q %v %v", offer, ok, err)
	}
	st := repo.storedWifi(1)
	if st.Pending == nil || len(st.Pending.Stamps.Sent) != 1 {
		t.Fatalf("stamps: %+v", st)
	}
	return st.Pending.Stamps.Sent[0]
}

func TestWifiOfferChecksBuildKeyNetworkBedAndCommands(t *testing.T) {
	admin, _ := testKeys(t)
	now := time.Unix(1_800_000_000, 0).UTC()
	repo := newFakeRepo()
	s := serviceAt(repo, now)

	bad := wifiRequest(matlive.Key{}, "NewNet", "newpassword1")
	bad.Build = 114
	if _, err := s.StartWifiOffer(t.Context(), 1, bad); !errors.Is(err, ErrUnsupportedBuild) {
		t.Fatalf("build: %v", err)
	}
	if _, err := s.StartWifiOffer(t.Context(), 1, wifiRequest(matlive.Key{}, "NewNet", "newpassword1")); !errors.Is(err, matextras.ErrNoKey) {
		t.Fatalf("key: %v", err)
	}
	if _, err := s.StartWifiOffer(t.Context(), 1, wifiRequest(admin, "", "")); !errors.Is(err, matextras.ErrSSID) {
		t.Fatalf("ssid: %v", err)
	}
	if _, err := s.StartWifiOffer(t.Context(), 1, wifiRequest(admin, "NewNet", "short")); !errors.Is(err, matextras.ErrPassword) {
		t.Fatalf("password: %v", err)
	}
	notEmpty := wifiRequest(admin, "NewNet", "newpassword1")
	notEmpty.BedEmpty = false
	if _, err := s.StartWifiOffer(t.Context(), 1, notEmpty); !errors.Is(err, ErrBedNotEmpty) {
		t.Fatalf("bed: %v", err)
	}

	repo.commands[1] = map[matlive.Command]QueuedCommand{
		matlive.CommandReboot: {Kind: matlive.CommandReboot, QueuedAt: now, ExpiresAt: now.Add(time.Hour)},
	}
	if _, err := s.StartWifiOffer(t.Context(), 1, wifiRequest(admin, "NewNet", "newpassword1")); !errors.Is(err, ErrCommandWaiting) {
		t.Fatalf("command: %v", err)
	}
	repo.commands[1] = map[matlive.Command]QueuedCommand{
		"bogus":                {Kind: "bogus", QueuedAt: now, ExpiresAt: now.Add(time.Hour)},
		matlive.CommandClipsOn: {Kind: matlive.CommandClipsOn, QueuedAt: now, ExpiresAt: now.Add(-time.Second)},
	}
	if _, err := s.StartWifiOffer(t.Context(), 1, wifiRequest(admin, "NewNet", "newpassword1")); err != nil {
		t.Fatalf("ignored waiting commands: %v", err)
	}

	repo = newFakeRepo()
	s = serviceAt(repo, now)
	repo.fail("commands", errBoom)
	if _, err := s.StartWifiOffer(t.Context(), 1, wifiRequest(admin, "NewNet", "newpassword1")); !errors.Is(err, errBoom) {
		t.Fatalf("commands error: %v", err)
	}
	repo.fail("commands", nil)
	repo.fail("wifiState", errBoom)
	if _, err := s.StartWifiOffer(t.Context(), 1, wifiRequest(admin, "NewNet", "newpassword1")); !errors.Is(err, errBoom) {
		t.Fatalf("load error: %v", err)
	}
	repo.fail("wifiState", nil)

	repo.wifi[1] = WifiState{Pending: &WifiPending{StartedAt: now, ExpiresAt: now.Add(time.Hour)}}
	if _, err := s.StartWifiOffer(t.Context(), 1, wifiRequest(admin, "NewNet", "newpassword1")); !errors.Is(err, ErrPending) {
		t.Fatalf("pending: %v", err)
	}
	repo.wifi[1] = WifiState{Current: Network{SSID: "OldNet", Password: "oldpassword1"}, Pending: &WifiPending{StartedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(-time.Hour)}}
	st, err := s.StartWifiOffer(t.Context(), 1, wifiRequest(admin, "NewNet", "newpassword1"))
	if err != nil || st.Pending == nil || st.Current.SSID != "OldNet" || st.Last == nil || st.Last.Kind != WifiOutcomeUnknown {
		t.Fatalf("expired pending replaced: %+v, %v", st, err)
	}
	repo.wifi[1] = WifiState{Current: Network{SSID: "OldNet", Password: "oldpassword1"}}
	if _, err := s.StartWifiOffer(t.Context(), 1, wifiRequest(admin, "NewNet", "newpassword1")); err != nil {
		t.Fatalf("found pending nil: %v", err)
	}
	repo.wifi[1] = WifiState{}
	repo.fail("saveWifi", errBoom)
	if _, err := s.StartWifiOffer(t.Context(), 1, wifiRequest(admin, "NewNet", "newpassword1")); !errors.Is(err, errBoom) {
		t.Fatalf("save error: %v", err)
	}
}

func TestWifiHeaderRequiresTLSUsesFreshStampsAndHandlesExpiry(t *testing.T) {
	admin, _ := testKeys(t)
	now := time.Unix(1_800_000_000, 0).UTC()
	repo := newFakeRepo()
	s := serviceAt(repo, now)
	repo.fail("wifiState", errBoom)
	if offer, ok, err := s.WifiHeader(t.Context(), 1, admin, false); err != nil || ok || offer != "" {
		t.Fatalf("plain HTTP: %q %v %v", offer, ok, err)
	}
	if _, _, err := s.WifiHeader(t.Context(), 1, admin, true); !errors.Is(err, errBoom) {
		t.Fatalf("load error: %v", err)
	}
	repo.fail("wifiState", nil)
	if offer, ok, err := s.WifiHeader(t.Context(), 1, admin, true); err != nil || ok || offer != "" {
		t.Fatalf("no state: %q %v %v", offer, ok, err)
	}
	repo.wifi[1] = WifiState{}
	if offer, ok, err := s.WifiHeader(t.Context(), 1, admin, true); err != nil || ok || offer != "" {
		t.Fatalf("no pending: %q %v %v", offer, ok, err)
	}
	repo.wifi[1] = WifiState{Pending: &WifiPending{Offer: Network{SSID: "NewNet", Password: "newpassword1"}, StartedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(-time.Hour)}}
	repo.fail("saveWifi", errBoom)
	if _, _, err := s.WifiHeader(t.Context(), 1, admin, true); !errors.Is(err, errBoom) {
		t.Fatalf("expiry save error: %v", err)
	}
	repo.fail("saveWifi", nil)
	if offer, ok, err := s.WifiHeader(t.Context(), 1, admin, true); err != nil || ok || offer != "" || repo.storedWifi(1).Pending != nil {
		t.Fatalf("expired header: %q %v %v", offer, ok, err)
	}

	repo.wifi[1] = WifiState{Pending: &WifiPending{
		Offer: Network{SSID: "NewNet", Password: "newpassword1"}, StartedAt: now, ExpiresAt: now.Add(time.Hour), Stamps: matextras.Stamps{Last: math.MaxUint32},
	}}
	if _, _, err := s.WifiHeader(t.Context(), 1, admin, true); !errors.Is(err, matextras.ErrStamp) {
		t.Fatalf("stamp error: %v", err)
	}
	repo.wifi[1] = WifiState{Pending: &WifiPending{
		Offer: Network{SSID: "NewNet", Password: "newpassword1"}, StartedAt: now, ExpiresAt: now.Add(time.Hour),
	}}
	if _, _, err := s.WifiHeader(t.Context(), 1, matlive.Key{}, true); !errors.Is(err, matextras.ErrNoKey) {
		t.Fatalf("no key: %v", err)
	}
	repo.fail("saveWifi", errBoom)
	if _, _, err := s.WifiHeader(t.Context(), 1, admin, true); !errors.Is(err, errBoom) {
		t.Fatalf("save error: %v", err)
	}
	repo.fail("saveWifi", nil)

	repo.wifi[1] = WifiState{}
	first, err := s.StartWifiOffer(t.Context(), 1, wifiRequest(admin, "NewNet", "newpassword1"))
	if err != nil {
		t.Fatal(err)
	}
	_ = first
	h1, ok, err := s.WifiHeader(t.Context(), 1, admin, true)
	if err != nil || !ok || h1 == "" {
		t.Fatalf("first header: %q %v %v", h1, ok, err)
	}
	h2, ok, err := s.WifiHeader(t.Context(), 1, admin, true)
	if err != nil || !ok || h2 == "" || h2 == h1 {
		t.Fatalf("second header: %q %q %v", h1, h2, err)
	}
	st := repo.storedWifi(1)
	if st.Pending == nil || len(st.Pending.Stamps.Sent) != 2 || st.Pending.Stamps.Sent[0]+1 != st.Pending.Stamps.Sent[1] {
		t.Fatalf("stamps: %+v", st.Pending)
	}
}

func TestSettleWifiOfferExpiresToUnknown(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	repo := newFakeRepo()
	s := serviceAt(repo, now)
	repo.fail("wifiState", errBoom)
	if _, _, err := s.SettleWifiOffer(t.Context(), 1); !errors.Is(err, errBoom) {
		t.Fatalf("load error: %v", err)
	}
	repo.fail("wifiState", nil)
	if d, settled, err := s.SettleWifiOffer(t.Context(), 1); err != nil || settled || d != (WifiDecision{}) {
		t.Fatalf("no state: %+v %v %v", d, settled, err)
	}
	repo.wifi[1] = WifiState{}
	if d, settled, err := s.SettleWifiOffer(t.Context(), 1); err != nil || settled {
		t.Fatalf("no pending: %+v %v %v", d, settled, err)
	}
	repo.wifi[1] = WifiState{Current: Network{SSID: "OldNet"}, Pending: &WifiPending{ExpiresAt: now.Add(time.Hour)}}
	if d, settled, err := s.SettleWifiOffer(t.Context(), 1); err != nil || settled {
		t.Fatalf("still pending: %+v %v %v", d, settled, err)
	}
	repo.wifi[1] = WifiState{Current: Network{SSID: "OldNet", Password: "oldpassword1"}, Pending: &WifiPending{Offer: Network{SSID: "NewNet"}, ExpiresAt: now}}
	repo.fail("saveWifi", errBoom)
	if _, _, err := s.SettleWifiOffer(t.Context(), 1); !errors.Is(err, errBoom) {
		t.Fatalf("save error: %v", err)
	}
	repo.fail("saveWifi", nil)
	d, settled, err := s.SettleWifiOffer(t.Context(), 1)
	if err != nil || !settled || d.Verdict != ChangeUnknown || d.Reason != ReasonExpired || !d.Rollback {
		t.Fatalf("settled: %+v %v %v", d, settled, err)
	}
	st := repo.storedWifi(1)
	if st.Pending != nil || st.Current.SSID != "OldNet" || st.Last == nil || st.Last.Kind != WifiOutcomeUnknown {
		t.Fatalf("state: %+v", st)
	}
}

func TestWifiReportConfirmsMovedOrRollsBack(t *testing.T) {
	admin, live := testKeys(t)
	now := time.Unix(1_800_000_000, 0).UTC()
	repo := newFakeRepo()
	s := serviceAt(repo, now)
	if d, err := s.HandleWifiReport(t.Context(), 1, admin, nil, false); err != nil || d.Verdict != ChangeRejected || d.Reason != ReasonNotTLS {
		t.Fatalf("plain HTTP: %+v %v", d, err)
	}
	repo.fail("wifiState", errBoom)
	if _, err := s.HandleWifiReport(t.Context(), 1, admin, nil, true); !errors.Is(err, errBoom) {
		t.Fatalf("load error: %v", err)
	}
	repo.fail("wifiState", nil)
	if d, err := s.HandleWifiReport(t.Context(), 1, admin, nil, true); err != nil || d.Reason != ReasonNoPending {
		t.Fatalf("no state: %+v %v", d, err)
	}
	repo.wifi[1] = WifiState{}
	if d, err := s.HandleWifiReport(t.Context(), 1, admin, nil, true); err != nil || d.Reason != ReasonNoPending {
		t.Fatalf("no pending: %+v %v", d, err)
	}
	repo.wifi[1] = WifiState{Pending: &WifiPending{ExpiresAt: now.Add(-time.Second)}}
	repo.fail("saveWifi", errBoom)
	if _, err := s.HandleWifiReport(t.Context(), 1, admin, nil, true); !errors.Is(err, errBoom) {
		t.Fatalf("expiry save error: %v", err)
	}
	repo.fail("saveWifi", nil)
	if d, err := s.HandleWifiReport(t.Context(), 1, admin, nil, true); err != nil || d.Verdict != ChangeRejected ||
		d.Reason != ReasonExpired || !d.Rollback {
		t.Fatalf("expired: %+v %v", d, err)
	}

	repo = newFakeRepo()
	repo.wifi[1] = WifiState{Current: Network{SSID: "OldNet", Password: "oldpassword1"}}
	s = serviceAt(repo, now)
	ts := offerWifi(t, s, repo, admin)

	if d, err := s.HandleWifiReport(t.Context(), 1, admin, []byte("bad"), true); err != nil || d.Reason != ReasonBadReport {
		t.Fatalf("bad report: %+v %v", d, err)
	}
	badTag := signedReport(live, "YWFS", byte(matextras.WifiMoved), 0, 0, ts)
	if d, err := s.HandleWifiReport(t.Context(), 1, admin, badTag, true); err != nil || d.Reason != ReasonBadSignature {
		t.Fatalf("bad signature: %+v %v", d, err)
	}
	unknownTS := signedReport(admin, "YWFS", byte(matextras.WifiMoved), 0, 0, ts+1)
	if d, err := s.HandleWifiReport(t.Context(), 1, admin, unknownTS, true); err != nil || d.Reason != ReasonUnknownStamp {
		t.Fatalf("unknown stamp: %+v %v", d, err)
	}
	if repo.storedWifi(1).Pending == nil {
		t.Fatal("rejected report ended the pending offer")
	}

	moved := signedReport(admin, "YWFS", byte(matextras.WifiMoved), 0, 0, ts)
	repo.fail("saveWifi", errBoom)
	if _, err := s.HandleWifiReport(t.Context(), 1, admin, moved, true); !errors.Is(err, errBoom) {
		t.Fatalf("moved save error: %v", err)
	}
	repo.fail("saveWifi", nil)
	d, err := s.HandleWifiReport(t.Context(), 1, admin, moved, true)
	if err != nil || d.Verdict != ChangeConfirmed || d.Rollback || d.Status != matextras.WifiMoved || d.TS != ts {
		t.Fatalf("moved: %+v %v", d, err)
	}
	st := repo.storedWifi(1)
	if st.Pending != nil || st.Current.SSID != "NewNet" || st.Current.Password != "newpassword1" ||
		st.Last == nil || st.Last.Kind != WifiOutcomeMoved {
		t.Fatalf("moved state: %+v", st)
	}
	if out := fmt.Sprintf("%+v", st); strings.Contains(out, "newpassword1") || !strings.Contains(out, "[redacted]") {
		t.Fatalf("password prints: %s", out)
	}

	repo = newFakeRepo()
	repo.wifi[1] = WifiState{Current: Network{SSID: "OldNet", Password: "oldpassword1"}}
	s = serviceAt(repo, now)
	ts = offerWifi(t, s, repo, admin)
	failed := signedReport(admin, "YWFS", byte(matextras.WifiJoinFailed), matextras.JoinCodeKeyRejected, 5, ts)
	repo.fail("saveWifi", errBoom)
	if _, err := s.HandleWifiReport(t.Context(), 1, admin, failed, true); !errors.Is(err, errBoom) {
		t.Fatalf("failed save error: %v", err)
	}
	repo.fail("saveWifi", nil)
	d, err = s.HandleWifiReport(t.Context(), 1, admin, failed, true)
	if err != nil || d.Verdict != ChangeRolledBack || !d.Rollback || d.Status != matextras.WifiJoinFailed ||
		d.JoinCode != matextras.JoinCodeKeyRejected || d.DHCPCode != 5 || d.TS != ts {
		t.Fatalf("failed: %+v %v", d, err)
	}
	st = repo.storedWifi(1)
	if st.Pending != nil || st.Current.SSID != "OldNet" || st.Current.Password != "oldpassword1" ||
		st.Last == nil || st.Last.Kind != WifiOutcomeRolledBack || st.Last.Status != matextras.WifiJoinFailed {
		t.Fatalf("rolled back state: %+v", st)
	}
}
