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

const newKeyHex = "000102030405060708090a0b0c0d0e0f"

func offerKey(t *testing.T, s *Service, repo *fakeRepo, build int) uint32 {
	t.Helper()
	if _, err := s.StartKeyRotation(t.Context(), 1, build, mustKey(t, newKeyHex)); err != nil {
		t.Fatal(err)
	}
	proof, err := matextras.ProofKey(build, testMAC, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	offer, ok, err := s.KeyHeader(t.Context(), 1, proof, true)
	if err != nil || !ok || offer == "" {
		t.Fatalf("header: %q %v %v", offer, ok, err)
	}
	st := repo.storedKey(1)
	if st.Pending == nil || len(st.Pending.Stamps.Sent) != 1 {
		t.Fatalf("stamps: %+v", st)
	}
	return st.Pending.Stamps.Sent[0]
}

func TestKeyRotationStartChecksBuildKeyAndPending(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	repo := newFakeRepo()
	s := serviceAt(repo, now)
	newKey := mustKey(t, newKeyHex)
	if _, err := s.StartKeyRotation(t.Context(), 1, 113, newKey); !errors.Is(err, ErrUnsupportedBuild) {
		t.Fatalf("build: %v", err)
	}
	if _, err := s.StartKeyRotation(t.Context(), 1, 129, matextras.BluetoothKey{}); !errors.Is(err, matextras.ErrBluetoothKey) {
		t.Fatalf("zero key: %v", err)
	}
	repo.fail("keyState", errBoom)
	if _, err := s.StartKeyRotation(t.Context(), 1, 129, newKey); !errors.Is(err, errBoom) {
		t.Fatalf("load error: %v", err)
	}
	repo.fail("keyState", nil)

	st, err := s.StartKeyRotation(t.Context(), 1, 129, newKey)
	if err != nil || st.Pending == nil || st.Pending.NewKey != newKey || !st.Pending.ExpiresAt.Equal(now.Add(DefaultOfferTTL)) {
		t.Fatalf("first: %+v %v", st, err)
	}
	if _, err := s.StartKeyRotation(t.Context(), 1, 129, newKey); !errors.Is(err, ErrPending) {
		t.Fatalf("pending: %v", err)
	}
	repo.key[1] = KeyState{
		Current: mustKey(t, "000102030405060708090a0b0c0d0e0e"),
		Pending: &KeyPending{NewKey: newKey, StartedAt: now.Add(-3 * time.Hour), ExpiresAt: now.Add(-time.Hour)},
	}
	other := mustKey(t, "1112131415161718191a1b1c1d1e1f20")
	st, err = s.StartKeyRotation(t.Context(), 1, 129, other)
	if err != nil || st.Pending == nil || st.Pending.NewKey != other || st.Last == nil || st.Last.Kind != KeyOutcomeUnknown {
		t.Fatalf("expired replaced: %+v %v", st, err)
	}
	repo.key[1] = KeyState{Current: mustKey(t, "000102030405060708090a0b0c0d0e0e")}
	if _, err := s.StartKeyRotation(t.Context(), 1, 129, newKey); err != nil {
		t.Fatalf("pending nil: %v", err)
	}
	repo.key[1] = KeyState{}
	repo.fail("saveKey", errBoom)
	if _, err := s.StartKeyRotation(t.Context(), 1, 129, newKey); !errors.Is(err, errBoom) {
		t.Fatalf("save error: %v", err)
	}
	repo.fail("saveKey", nil)
	if out := fmt.Sprintf("%+v", st); strings.Contains(out, "000102") || !strings.Contains(out, "[redacted]") {
		t.Fatalf("key prints: %s", out)
	}
}

func TestKeyHeaderRequiresTLSUsesFreshStampsAndHandlesExpiry(t *testing.T) {
	admin, live := testKeys(t)
	now := time.Unix(1_800_000_000, 0).UTC()
	repo := newFakeRepo()
	s := serviceAt(repo, now)
	repo.fail("keyState", errBoom)
	if offer, ok, err := s.KeyHeader(t.Context(), 1, admin, false); err != nil || ok || offer != "" {
		t.Fatalf("plain HTTP: %q %v %v", offer, ok, err)
	}
	if _, _, err := s.KeyHeader(t.Context(), 1, admin, true); !errors.Is(err, errBoom) {
		t.Fatalf("load error: %v", err)
	}
	repo.fail("keyState", nil)
	if offer, ok, err := s.KeyHeader(t.Context(), 1, admin, true); err != nil || ok || offer != "" {
		t.Fatalf("no state: %q %v %v", offer, ok, err)
	}
	repo.key[1] = KeyState{}
	if offer, ok, err := s.KeyHeader(t.Context(), 1, admin, true); err != nil || ok || offer != "" {
		t.Fatalf("no pending: %q %v %v", offer, ok, err)
	}
	repo.key[1] = KeyState{Pending: &KeyPending{NewKey: mustKey(t, newKeyHex), StartedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(-time.Hour)}}
	repo.fail("saveKey", errBoom)
	if _, _, err := s.KeyHeader(t.Context(), 1, admin, true); !errors.Is(err, errBoom) {
		t.Fatalf("expiry save error: %v", err)
	}
	repo.fail("saveKey", nil)
	if offer, ok, err := s.KeyHeader(t.Context(), 1, admin, true); err != nil || ok || offer != "" || repo.storedKey(1).Pending != nil {
		t.Fatalf("expired header: %q %v %v", offer, ok, err)
	}
	repo.key[1] = KeyState{Pending: &KeyPending{
		NewKey: mustKey(t, newKeyHex), StartedAt: now, ExpiresAt: now.Add(time.Hour), Stamps: matextras.Stamps{Last: math.MaxUint32},
	}}
	if _, _, err := s.KeyHeader(t.Context(), 1, admin, true); !errors.Is(err, matextras.ErrStamp) {
		t.Fatalf("stamp error: %v", err)
	}
	repo.key[1] = KeyState{Pending: &KeyPending{NewKey: mustKey(t, newKeyHex), StartedAt: now, ExpiresAt: now.Add(time.Hour)}}
	if _, _, err := s.KeyHeader(t.Context(), 1, matlive.Key{}, true); !errors.Is(err, matextras.ErrNoKey) {
		t.Fatalf("no proof key: %v", err)
	}
	repo.fail("saveKey", errBoom)
	if _, _, err := s.KeyHeader(t.Context(), 1, admin, true); !errors.Is(err, errBoom) {
		t.Fatalf("save error: %v", err)
	}
	repo.fail("saveKey", nil)

	repo.key[1] = KeyState{}
	if _, err := s.StartKeyRotation(t.Context(), 1, 129, mustKey(t, newKeyHex)); err != nil {
		t.Fatal(err)
	}
	h1, ok, err := s.KeyHeader(t.Context(), 1, admin, true)
	if err != nil || !ok || h1 == "" {
		t.Fatalf("first header: %q %v %v", h1, ok, err)
	}
	h2, ok, err := s.KeyHeader(t.Context(), 1, admin, true)
	if err != nil || !ok || h2 == "" || h2 == h1 {
		t.Fatalf("second header: %q %q %v", h1, h2, err)
	}
	st := repo.storedKey(1)
	if st.Pending == nil || len(st.Pending.Stamps.Sent) != 2 || st.Pending.Stamps.Sent[0]+1 != st.Pending.Stamps.Sent[1] {
		t.Fatalf("stamps: %+v", st.Pending)
	}
	_ = live
}

func TestSettleKeyRotationExpiresToUnknown(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	repo := newFakeRepo()
	s := serviceAt(repo, now)
	old := mustKey(t, "000102030405060708090a0b0c0d0e0e")
	repo.fail("keyState", errBoom)
	if _, _, err := s.SettleKeyRotation(t.Context(), 1); !errors.Is(err, errBoom) {
		t.Fatalf("load error: %v", err)
	}
	repo.fail("keyState", nil)
	if d, settled, err := s.SettleKeyRotation(t.Context(), 1); err != nil || settled || d != (KeyDecision{}) {
		t.Fatalf("no state: %+v %v %v", d, settled, err)
	}
	repo.key[1] = KeyState{}
	if d, settled, err := s.SettleKeyRotation(t.Context(), 1); err != nil || settled {
		t.Fatalf("no pending: %+v %v %v", d, settled, err)
	}
	repo.key[1] = KeyState{Current: old, Pending: &KeyPending{ExpiresAt: now.Add(time.Hour)}}
	if d, settled, err := s.SettleKeyRotation(t.Context(), 1); err != nil || settled {
		t.Fatalf("still pending: %+v %v %v", d, settled, err)
	}
	repo.key[1] = KeyState{Current: old, Pending: &KeyPending{NewKey: mustKey(t, newKeyHex), ExpiresAt: now}}
	repo.fail("saveKey", errBoom)
	if _, _, err := s.SettleKeyRotation(t.Context(), 1); !errors.Is(err, errBoom) {
		t.Fatalf("save error: %v", err)
	}
	repo.fail("saveKey", nil)
	d, settled, err := s.SettleKeyRotation(t.Context(), 1)
	if err != nil || !settled || d.Reason != ReasonExpired || d.Accepted {
		t.Fatalf("settled: %+v %v %v", d, settled, err)
	}
	st := repo.storedKey(1)
	if st.Pending != nil || st.Current != old || st.Last == nil || st.Last.Kind != KeyOutcomeUnknown {
		t.Fatalf("state: %+v", st)
	}
}

func TestKeyReportAcceptsOnlyAppliedAndTracksStamps(t *testing.T) {
	admin, live := testKeys(t)
	now := time.Unix(1_800_000_000, 0).UTC()
	repo := newFakeRepo()
	s := serviceAt(repo, now)
	if d, err := s.HandleKeyReport(t.Context(), 1, 129, testMAC, testSecret, nil, false); err != nil || d.Reason != ReasonNotTLS {
		t.Fatalf("plain HTTP: %+v %v", d, err)
	}
	repo.fail("keyState", errBoom)
	if _, err := s.HandleKeyReport(t.Context(), 1, 129, testMAC, testSecret, nil, true); !errors.Is(err, errBoom) {
		t.Fatalf("load error: %v", err)
	}
	repo.fail("keyState", nil)
	if d, err := s.HandleKeyReport(t.Context(), 1, 129, testMAC, testSecret, nil, true); err != nil || d.Reason != ReasonNoPending {
		t.Fatalf("no state: %+v %v", d, err)
	}
	repo.key[1] = KeyState{}
	if d, err := s.HandleKeyReport(t.Context(), 1, 129, testMAC, testSecret, nil, true); err != nil || d.Reason != ReasonNoPending {
		t.Fatalf("no pending: %+v %v", d, err)
	}
	repo.key[1] = KeyState{Pending: &KeyPending{ExpiresAt: now.Add(-time.Second)}}
	repo.fail("saveKey", errBoom)
	if _, err := s.HandleKeyReport(t.Context(), 1, 129, testMAC, testSecret, nil, true); !errors.Is(err, errBoom) {
		t.Fatalf("expiry save error: %v", err)
	}
	repo.fail("saveKey", nil)
	if d, err := s.HandleKeyReport(t.Context(), 1, 129, testMAC, testSecret, nil, true); err != nil || d.Reason != ReasonExpired {
		t.Fatalf("expired: %+v %v", d, err)
	}

	fresh := func() (*fakeRepo, *Service, uint32) {
		repo := newFakeRepo()
		repo.key[1] = KeyState{Current: mustKey(t, "000102030405060708090a0b0c0d0e0e")}
		s := serviceAt(repo, now)
		return repo, s, offerKey(t, s, repo, 129)
	}

	repo, s, ts := fresh()
	if _, err := s.HandleKeyReport(t.Context(), 1, 129, testMAC, "", signedReport(admin, "YRKS", byte(matextras.KeyApplied), 0, 0, ts), true); !errors.Is(err, matlive.ErrEmptySecret) {
		t.Fatalf("key material: %v", err)
	}
	if d, err := s.HandleKeyReport(t.Context(), 1, 129, testMAC, testSecret, []byte("bad"), true); err != nil || d.Reason != ReasonBadReport {
		t.Fatalf("bad report: %+v %v", d, err)
	}
	if d, err := s.HandleKeyReport(t.Context(), 1, 115, testMAC, testSecret, signedReport(live, "YRKS", byte(matextras.KeyApplied), 0, 0, ts), true); err != nil || d.Reason != ReasonBadSignature {
		t.Fatalf("live key on new build: %+v %v", d, err)
	}
	if d, err := s.HandleKeyReport(t.Context(), 1, 129, testMAC, testSecret, signedReport(admin, "YRKS", byte(matextras.KeyApplied), 0, 0, ts+1), true); err != nil || d.Reason != ReasonUnknownStamp {
		t.Fatalf("unknown stamp: %+v %v", d, err)
	}
	if repo.storedKey(1).Pending == nil {
		t.Fatal("rejected report ended the pending rotation")
	}

	applied := signedReport(admin, "YRKS", byte(matextras.KeyApplied), 0, 0, ts)
	repo.fail("saveKey", errBoom)
	if _, err := s.HandleKeyReport(t.Context(), 1, 129, testMAC, testSecret, applied, true); !errors.Is(err, errBoom) {
		t.Fatalf("applied save error: %v", err)
	}
	repo.fail("saveKey", nil)
	d, err := s.HandleKeyReport(t.Context(), 1, 129, testMAC, testSecret, applied, true)
	if err != nil || !d.Accepted || d.Status != matextras.KeyApplied || d.TS != ts || d.Retry || d.Terminal {
		t.Fatalf("applied: %+v %v", d, err)
	}
	st := repo.storedKey(1)
	if st.Pending != nil || st.Current != mustKey(t, newKeyHex) || st.Last == nil || st.Last.Kind != KeyOutcomeApplied {
		t.Fatalf("applied state: %+v", st)
	}
	if out := fmt.Sprintf("%+v", st); strings.Contains(out, "000102") || !strings.Contains(out, "[redacted]") {
		t.Fatalf("key prints: %s", out)
	}
	if d, err := s.HandleKeyReport(t.Context(), 1, 129, testMAC, testSecret, applied, true); err != nil || d.Reason != ReasonNoPending {
		t.Fatalf("replay after applied: %+v %v", d, err)
	}

	repo, s, ts = fresh()
	retry := signedReport(admin, "YRKS", byte(matextras.KeyWriteFailed), 0, 0, ts)
	repo.fail("saveKey", errBoom)
	if _, err := s.HandleKeyReport(t.Context(), 1, 129, testMAC, testSecret, retry, true); !errors.Is(err, errBoom) {
		t.Fatalf("retry save error: %v", err)
	}
	repo.fail("saveKey", nil)
	d, err = s.HandleKeyReport(t.Context(), 1, 129, testMAC, testSecret, retry, true)
	if err != nil || d.Accepted || !d.Retry || d.Terminal || d.Status != matextras.KeyWriteFailed || d.TS != ts {
		t.Fatalf("retry: %+v %v", d, err)
	}
	st = repo.storedKey(1)
	if st.Pending == nil || len(st.Pending.Stamps.Sent) != 0 || st.Current != mustKey(t, "000102030405060708090a0b0c0d0e0e") ||
		st.Last == nil || st.Last.Kind != KeyOutcomeRejected || st.Last.Terminal {
		t.Fatalf("retry state: %+v", st)
	}
	if d, err := s.HandleKeyReport(t.Context(), 1, 129, testMAC, testSecret, retry, true); err != nil || d.Reason != ReasonUnknownStamp {
		t.Fatalf("replay retry: %+v %v", d, err)
	}

	repo, s, ts = fresh()
	terminal := signedReport(admin, "YRKS", byte(matextras.KeyNoAccount), 0, 0, ts)
	repo.fail("saveKey", errBoom)
	if _, err := s.HandleKeyReport(t.Context(), 1, 129, testMAC, testSecret, terminal, true); !errors.Is(err, errBoom) {
		t.Fatalf("terminal save error: %v", err)
	}
	repo.fail("saveKey", nil)
	d, err = s.HandleKeyReport(t.Context(), 1, 129, testMAC, testSecret, terminal, true)
	if err != nil || d.Accepted || d.Retry || !d.Terminal || d.Status != matextras.KeyNoAccount {
		t.Fatalf("terminal: %+v %v", d, err)
	}
	st = repo.storedKey(1)
	if st.Pending != nil || st.Last == nil || !st.Last.Terminal || st.Last.Kind != KeyOutcomeRejected {
		t.Fatalf("terminal state: %+v", st)
	}

	repo, s, ts = fresh()
	unknown := signedReport(admin, "YRKS", 99, 0, 0, ts)
	if d, err = s.HandleKeyReport(t.Context(), 1, 129, testMAC, testSecret, unknown, true); err != nil || d.Accepted || d.Retry || !d.Terminal || d.Status != 99 {
		t.Fatalf("unknown status: %+v %v", d, err)
	}
	if repo.storedKey(1).Pending != nil {
		t.Fatal("unknown status kept pending")
	}
}

func TestKeyReportAcceptsLiveKeyOnBuild114(t *testing.T) {
	admin, live := testKeys(t)
	now := time.Unix(1_800_000_000, 0).UTC()
	repo := newFakeRepo()
	s := serviceAt(repo, now)
	ts := offerKey(t, s, repo, 114)
	d, err := s.HandleKeyReport(t.Context(), 1, 114, testMAC, testSecret, signedReport(live, "YRKS", byte(matextras.KeyApplied), 0, 0, ts), true)
	if err != nil || !d.Accepted || repo.storedKey(1).Current != mustKey(t, newKeyHex) {
		t.Fatalf("live report on 114: %+v %v", d, err)
	}
	_ = admin
}

func TestConsumeStampRemovesOneProofTime(t *testing.T) {
	s := matextras.Stamps{Sent: []uint32{10, 20, 30}}
	got, ok := consumeStamp(s, 20)
	if !ok || len(got.Sent) != 2 || got.Sent[0] != 10 || got.Sent[1] != 30 {
		t.Fatalf("consume: %+v %v", got, ok)
	}
	if len(s.Sent) != 3 {
		t.Fatal("input mutated")
	}
	got, ok = consumeStamp(s, 10)
	if !ok || len(got.Sent) != 2 || got.Sent[0] != 20 || got.Sent[1] != 30 {
		t.Fatalf("consume first: %+v %v", got, ok)
	}
	if got, ok = consumeStamp(s, 99); ok || len(got.Sent) != 3 {
		t.Fatalf("missing: %+v %v", got, ok)
	}
}
