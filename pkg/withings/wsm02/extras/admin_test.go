package matextras

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

// The vectors of this package's tests, unless said otherwise, were computed with a Python script
// written from page 38: its own SipHash-2-4 (checked against the paper's vector), its own IMA ADPCM
// decoder and the standard wave module.
const (
	testMAC    = "aa:bb:cc:00:00:01"
	testSecret = "0123456789abcdef"
)

func keys(t testing.TB) (admin, live matlive.Key) {
	t.Helper()
	admin, err := matlive.AdminKey(testMAC, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	live, err = matlive.LiveKey(testMAC, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	return admin, live
}

func unhex(t testing.TB, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestBuildsOfTheStockImageNeverCount(t *testing.T) {
	for build, want := range map[int]bool{99: false, 100: false, 105: true, 129: true, 999: true, 1000: false, 6201: false} {
		if got := AtLeast(build, BuildSleepPush); got != want {
			t.Errorf("AtLeast(%d) = %v", build, got)
		}
	}
}

func TestWifiOfferMatchesTheKnownAnswer(t *testing.T) {
	admin, _ := keys(t)
	// The known answer of OpenThings' test_wifi_remote.py, shared with its firmware test.
	const want = "00f15365011448ea99b4dec1f81a29b4f66900b97ab128a6cdefefb94619deb44c69"
	got, err := WifiOffer(admin, 1700000000, "NewNet", "newpassword1")
	if err != nil || got != want {
		t.Fatalf("offer %s, %v", got, err)
	}
	if _, err := WifiOffer(admin, 1, strings.Repeat("s", 32), Password(strings.Repeat("p", 64))); err != nil {
		t.Fatal(err)
	}
	if _, err := WifiOffer(admin, 1, "open", ""); err != nil {
		t.Fatal(err)
	}
}

func TestWifiOfferRefusesWhatTheMatCannotTake(t *testing.T) {
	admin, _ := keys(t)
	for _, c := range []struct {
		key      matlive.Key
		ssid     string
		password Password
		want     error
	}{
		{matlive.Key{}, "a", "", ErrNoKey},
		{admin, "", "", ErrSSID},
		{admin, strings.Repeat("s", 33), "", ErrSSID},
		{admin, "a", "hunter2", ErrPassword},
		{admin, "a", Password(strings.Repeat("q", 65)), ErrPassword},
	} {
		_, err := WifiOffer(c.key, 1, c.ssid, c.password)
		if !errors.Is(err, c.want) {
			t.Errorf("%d byte ssid: %v, want %v", len(c.ssid), err, c.want)
		}
		if c.password != "" && strings.Contains(err.Error(), string(c.password)) {
			t.Error("the error shows the password")
		}
	}
}

func TestSecretsNeverPrint(t *testing.T) {
	type change struct {
		Password Password
		Key      BluetoothKey
	}
	key, err := ParseBluetoothKey("000102030405060708090a0b0c0d0e0f")
	if err != nil {
		t.Fatal(err)
	}
	c := change{"hunter2hunter2", key}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		for _, out := range []string{fmt.Sprintf(verb, c), fmt.Sprintf(verb, c.Password), fmt.Sprintf(verb, key)} {
			if !strings.Contains(out, redacted) || strings.Contains(out, "hunter") || strings.Contains(out, "0102") {
				t.Errorf("%s prints %q", verb, out)
			}
		}
	}
	if key.Hex() != "000102030405060708090a0b0c0d0e0f" {
		t.Errorf("hex %s", key.Hex())
	}
	for _, bad := range []string{"", "zz", "0011", strings.Repeat("0", 32)} {
		if _, err := ParseBluetoothKey(bad); !errors.Is(err, ErrBluetoothKey) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestKeyOffer(t *testing.T) {
	admin, live := keys(t)
	key, _ := ParseBluetoothKey("000102030405060708090a0b0c0d0e0f")
	got, err := KeyOffer(admin, 1700000000, key)
	if err != nil || got != "00f15365000102030405060708090a0b0c0d0e0fa1f7bf5db94f5fd5" {
		t.Fatalf("offer %s, %v", got, err)
	}
	if _, err := KeyOffer(matlive.Key{}, 1, key); !errors.Is(err, ErrNoKey) {
		t.Fatalf("no key: %v", err)
	}
	if _, err := KeyOffer(admin, 1, BluetoothKey{}); !errors.Is(err, ErrBluetoothKey) {
		t.Fatalf("zero key: %v", err)
	}
	for build, want := range map[int]matlive.Key{114: live, 115: admin, 129: admin} {
		if k, err := ProofKey(build, testMAC, testSecret); err != nil || k != want {
			t.Errorf("build %d: %v", build, err)
		}
	}
}

func TestKeyReportKeys(t *testing.T) {
	admin, live := keys(t)
	for build, want := range map[int][]matlive.Key{114: {admin, live}, 115: {admin}} {
		got, err := KeyReportKeys(build, testMAC, testSecret)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("build %d: %d keys, %v", build, len(got), err)
		}
	}
	if _, err := KeyReportKeys(114, testMAC, ""); !errors.Is(err, matlive.ErrEmptySecret) {
		t.Errorf("no secret: %v", err)
	}
}

func TestKeyReports(t *testing.T) {
	admin, live := keys(t)
	old := unhex(t, "59524b530101000000f15365434ecb284030070e")
	got, err := ParseKeyReport(old, admin, live)
	if err != nil || got != (KeyReport{KeyApplied, 1700000000}) {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, err := ParseKeyReport(old, admin, matlive.Key{}); !errors.Is(err, ErrReportTag) {
		t.Fatalf("live key on a new build: %v", err)
	}
	got, err = ParseKeyReport(unhex(t, "59524b530107000001f15365f4ed7ec6ec7bccdd"), admin)
	if err != nil || got.Status != KeyAccountAmbiguous || !got.Status.Terminal() || KeyApplied.Terminal() {
		t.Fatalf("%+v, %v", got, err)
	}
	if got.Status.String() != "account_ambiguous" || KeyStatus(0).String() != "unknown_0" || KeyStatus(200).String() != "unknown_200" {
		t.Fatal("names")
	}
}

func TestWifiReports(t *testing.T) {
	admin, _ := keys(t)
	body := unhex(t, "595746530106020502f1536558f75b39c9e27364")
	got, err := ParseWifiReport(body, admin)
	if err != nil || got != (WifiReport{WifiJoinFailed, JoinCodeKeyRejected, 5, 1700000002}) || got.Status.String() != "join_failed" {
		t.Fatalf("%+v, %v", got, err)
	}
	for name, bad := range map[string][]byte{
		"short":   body[:19],
		"long":    append(slices.Clone(body), 0),
		"kind":    unhex(t, "59524b530101000000f15365434ecb284030070e"),
		"version": append([]byte("YWFS\x02"), body[5:]...),
	} {
		if _, err := ParseWifiReport(bad, admin); !errors.Is(err, ErrReport) {
			t.Errorf("%s: %v", name, err)
		}
	}
	body[5] = byte(WifiMoved)
	if _, err := ParseWifiReport(body, admin); !errors.Is(err, ErrReportTag) {
		t.Errorf("a changed outcome: %v", err)
	}
}

func TestUploadsAreToldApart(t *testing.T) {
	for body, want := range map[string]UploadKind{
		"YSNC...": UploadClip, "YRKS": UploadKeyReport, "YWFS": UploadWifiReport, "OTHR": UploadUnknown, "YS": UploadUnknown,
	} {
		if got := ClassifyUpload([]byte(body)); got != want {
			t.Errorf("%q: %d", body, got)
		}
	}
}

func TestAdminHeadersOnlyOnTLS(t *testing.T) {
	if AdminHeaders(false, "aa", "bb") != nil || AdminHeaders(true, "", "") != nil {
		t.Fatal("headers without TLS or without offers")
	}
	if h := AdminHeaders(true, "aa", ""); len(h) != 1 || h[HeaderWifi] != "aa" {
		t.Fatal(h)
	}
	if h := AdminHeaders(true, "", "bb"); len(h) != 1 || h[HeaderBluetoothKey] != "bb" {
		t.Fatal(h)
	}
}

func TestStampsAreAlwaysNewerAndOnlySentOnesAnswer(t *testing.T) {
	var s Stamps
	s, ts, err := s.Next(1000)
	if err != nil || ts != 1000 {
		t.Fatal(ts, err)
	}
	before := s
	s, ts, err = s.Next(900)
	if err != nil || ts != 1001 || !s.Answers(1000) || !s.Answers(1001) || s.Answers(999) || before.Answers(1001) {
		t.Fatal(ts, err, s)
	}
	for i := range MaxSentStamps {
		s, _, _ = s.Next(int64(2000 + i))
	}
	if len(s.Sent) != MaxSentStamps || s.Answers(1000) || !s.Answers(s.Last) {
		t.Fatal(s)
	}
	for _, now := range []int64{0, math.MaxUint32 + 1} {
		if _, _, err := s.Next(now); !errors.Is(err, ErrStamp) {
			t.Error(now, err)
		}
	}
	if _, _, err := (Stamps{Last: math.MaxUint32}).Next(1); !errors.Is(err, ErrStamp) {
		t.Error(err)
	}
}

func TestControlPackets(t *testing.T) {
	_, live := keys(t)
	for _, c := range []struct {
		name string
		in   Control
		want string
	}{
		{"check in", Control{Op: OpCheckIn, Seq: 8000}, "4f544c3107050c00401f00000000000000000000000000000000000055e1429c75d64b38"},
		{"calibration", Control{
			Op: OpSetCalibration, Rate: 99, TTL: 99, Restart: true, Seq: 0x01020304, Enabled: true, ReplyPort: 9000,
			Limits: Limits{2500, 600, 10, 32, 40},
		}, "4f544c31040a1e0104030201c40958020a012823202800000000000033ff1dd81a3d6633"},
	} {
		got, err := c.in.Encode(live)
		if err != nil || hex.EncodeToString(got) != c.want || len(got) != ControlSize {
			t.Errorf("%s: %x, %v", c.name, got, err)
		}
	}
	for _, bad := range []Control{{Op: 0, Seq: 1}, {Op: 8, Seq: 1}, {Op: OpStop}} {
		if _, err := bad.Encode(live); !errors.Is(err, ErrControl) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if _, err := (Control{Op: OpStop, Seq: 1}).Encode(matlive.Key{}); !errors.Is(err, ErrNoKey) {
		t.Error(err)
	}
}

func TestSequenceNumbers(t *testing.T) {
	if got, err := NextSequence(1700000010, 0); err != nil || got != 80 {
		t.Fatal(got, err)
	}
	if got, err := NextSequence(1700000010, 80); err != nil || got != 81 {
		t.Fatal(got, err)
	}
	for _, c := range []struct {
		now  int64
		last uint32
	}{{1700000000, 0}, {1700000000 + math.MaxUint32/8 + 1, 0}, {1800000000, math.MaxUint32}} {
		if _, err := NextSequence(c.now, c.last); !errors.Is(err, ErrSequence) {
			t.Error(c, err)
		}
	}
}

func TestLimitsAreClampedForTheBuild(t *testing.T) {
	low := Limits{1, 1, 1, 9, 9}
	high := Limits{9999, 9999, 99, 9, 9}
	for _, c := range []struct {
		in    Limits
		build int
		want  Limits
	}{
		{Limits{}, 129, Limits{}},
		{low, 105, Limits{120, 450, 8, 0, 0}},
		{high, 105, Limits{800, 800, 30, 0, 0}},
		{high, 125, Limits{3000, 800, 30, 9, 9}},
	} {
		if got := c.in.Clamp(c.build); got != c.want {
			t.Errorf("build %d: %+v", c.build, got)
		}
	}
	if !(Limits{Entry: 900}).ResetBeforeInstall(105) || (Limits{Entry: 900}).ResetBeforeInstall(129) ||
		(Limits{Entry: 800}).ResetBeforeInstall(105) {
		t.Error("reset before install")
	}
}

func TestLimitsAreEchoedOnceSaved(t *testing.T) {
	l := Limits{500, 600, 10, 3, 4}
	f := matlive.Frame{DPEnterMin: 500, PForestEnter: 600, ExitEmptyTicks: 10, PartnerRatio: 3, PartnerWeight: 4}
	f.Flags.CalEnabled = true
	if !l.Echoed(f, true) || l.Echoed(f, false) {
		t.Fatal("echo")
	}
	f.Flags.NVDirty = true
	if l.Echoed(f, true) {
		t.Fatal("not saved yet")
	}
	f.Flags.NVDirty = false
	f.DPEnterMin = 501
	if l.Echoed(f, true) {
		t.Fatal("other limit")
	}
}
