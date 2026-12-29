package matstore

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/sleepnight"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

// The sealed columns are registered with the main store, so `db rekey` moves them to a new key, and
// the contexts it passes are the ones the store seals with.
func TestSealedColumnsAreRekeyed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rk.db")
	s, y := openAt(t, path, cipherOf(t, 1))
	sharedDevice(t, s, 7)
	d := mat(7, macA)
	if err := y.AddDevice(ctx, d, t0); err != nil {
		t.Fatal(err)
	}
	sleep := SleepState{State: sleepnight.StateAsleep, Since: t0, ObservedAt: t0}
	if err := y.SaveSleepState(ctx, 7, sleep, &SleepTransition{DeviceID: 7, At: t0, From: sleepnight.StateAway, To: sleepnight.StateAsleep, Cause: "push_76"}); err != nil {
		t.Fatal(err)
	}
	wifi := WifiState{Current: Network{SSID: "home", Password: "wifi-password"}}
	if err := y.SaveWifiState(ctx, 7, wifi); err != nil {
		t.Fatal(err)
	}
	keyK, err := matextras.ParseBluetoothKey("000102030405060708090a0b0c0d0e0f")
	if err != nil {
		t.Fatal(err)
	}
	keySt := KeyState{Current: keyK}
	if err := y.SaveKeyState(ctx, 7, keySt); err != nil {
		t.Fatal(err)
	}
	if err := y.AddClip(ctx, testClip("clip-rk", 7)); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s, _ = openAt(t, path, cipherOf(t, 2, 1))
	dry, err := s.Rekey(ctx, true)
	if err != nil || dry.Domains != 7 { // device, sleep state/transition, wifi, key and clip data
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if done, err := s.Rekey(ctx, false); err != nil || done.Domains != 7 {
		t.Fatalf("rekey: %+v %v", done, err)
	}
	s.Close()

	_, y = openAt(t, path, cipherOf(t, 2))
	got, err := y.DeviceByID(ctx, 7)
	if err != nil || got.Secret != d.Secret || got.AccountSecret != d.AccountSecret {
		t.Fatalf("after rekey: %+v %v", got, err)
	}
	if st, ok, err := y.SleepState(ctx, 7); err != nil || !ok || st.State != sleepnight.StateAsleep {
		t.Fatalf("sleep after rekey: %+v %v %v", st, ok, err)
	}
	if w, ok, err := y.WifiState(ctx, 7); err != nil || !ok || w.Current.Password != "wifi-password" {
		t.Fatalf("wifi after rekey: %+v %v %v", w, ok, err)
	}
	if k, ok, err := y.KeyState(ctx, 7); err != nil || !ok || k.Current != keyK {
		t.Fatalf("key after rekey: %+v %v %v", k, ok, err)
	}
	if cl, err := y.Clip(ctx, "clip-rk"); err != nil || cl.ID != "clip-rk" {
		t.Fatalf("clip after rekey: %+v %v", cl, err)
	}
}

func TestCopyCarriesTheDomain(t *testing.T) {
	src, sy := open(t)
	newMat(t, src, sy, 7)
	if err := sy.SetSleeper(ctx, 7, 100, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := sy.IssueCode(ctx, "a", "c1", t0); err != nil {
		t.Fatal(err)
	}
	if err := sy.CreateSession(ctx, Session{TokenHash: "h1", DeviceID: 7, AddrKey: "a", ExpiresAt: t0.Add(2 * time.Hour)}, t0); err != nil {
		t.Fatal(err)
	}
	if err := sy.PutCommand(ctx, 7, QueuedCommand{Kind: matlive.CommandBLE, QueuedAt: t0, ExpiresAt: t0.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := sy.SaveSleepState(ctx, 7, SleepState{State: sleepnight.StateAsleep, ObservedAt: t0},
		&SleepTransition{DeviceID: 7, At: t0, From: sleepnight.StateAway, To: sleepnight.StateAsleep, Cause: "push_76"}); err != nil {
		t.Fatal(err)
	}
	if err := sy.SaveWifiState(ctx, 7, WifiState{Current: Network{SSID: "home", Password: "wifi-password"}}); err != nil {
		t.Fatal(err)
	}
	keyK, err := matextras.ParseBluetoothKey("000102030405060708090a0b0c0d0e0f")
	if err != nil {
		t.Fatal(err)
	}
	if err := sy.SaveKeyState(ctx, 7, KeyState{Current: keyK}); err != nil {
		t.Fatal(err)
	}
	if err := sy.SetCalibration(ctx, 7, Calibration{Enabled: true, Limits: matextras.Limits{Entry: 500}}); err != nil {
		t.Fatal(err)
	}
	if err := sy.AddClip(ctx, testClip("clip-copy", 7)); err != nil {
		t.Fatal(err)
	}
	dst, dy := open(t)
	stats, err := sqlstore.Copy(ctx, src, dst)
	if err != nil || stats.Domains != 11 {
		t.Fatalf("copy: %+v %v", stats, err)
	}
	got, err := dy.DeviceByID(ctx, 7)
	if err != nil || got.Secret != "s3cret-"+macOf(7) || got.AccountSecret != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("device after copy: %+v %v", got, err)
	}
	if sl, err := dy.Sleepers(ctx, 7); err != nil || len(sl) != 1 || sl[0].UserID != 100 {
		t.Fatalf("sleepers after copy: %+v %v", sl, err)
	}
	if lc, err := dy.LiveCodes(ctx, t0); err != nil || len(lc) != 1 || lc[0].Code != "c1" {
		t.Fatalf("codes after copy: %+v %v", lc, err)
	}
	if sess, err := dy.Session(ctx, "h1", t0); err != nil || sess.DeviceID != 7 {
		t.Fatalf("session after copy: %+v %v", sess, err)
	}
	if cmds, err := dy.Commands(ctx, 7); err != nil || len(cmds) != 1 || cmds[0].Kind != matlive.CommandBLE {
		t.Fatalf("commands after copy: %+v %v", cmds, err)
	}
	if st, ok, err := dy.SleepState(ctx, 7); err != nil || !ok || st.State != sleepnight.StateAsleep {
		t.Fatalf("sleep after copy: %+v %v %v", st, ok, err)
	}
	if trs, err := dy.SleepTransitions(ctx, 7, time.Time{}); err != nil || len(trs) != 1 {
		t.Fatalf("transitions after copy: %+v %v", trs, err)
	}
	if w, ok, err := dy.WifiState(ctx, 7); err != nil || !ok || w.Current.Password != "wifi-password" {
		t.Fatalf("wifi after copy: %+v %v %v", w, ok, err)
	}
	if k, ok, err := dy.KeyState(ctx, 7); err != nil || !ok || k.Current != keyK {
		t.Fatalf("key after copy: %+v %v %v", k, ok, err)
	}
	if c, ok, err := dy.Calibration(ctx, 7); err != nil || !ok || !c.Enabled || c.Limits.Entry != 500 {
		t.Fatalf("calibration after copy: %+v %v %v", c, ok, err)
	}
	if cl, err := dy.Clip(ctx, "clip-copy"); err != nil || cl.ID != "clip-copy" {
		t.Fatalf("clip after copy: %+v %v", cl, err)
	}
}

// The extras migration rolls down without touching the base mat tables and applies again over them.
func TestExtrasMigrationKeepsExistingMatData(t *testing.T) {
	s, y := open(t)
	newMat(t, s, y, 7)
	if _, err := s.MigrateDomainTo(ctx, DomainName, 1); err != nil {
		t.Fatal(err)
	}
	if s.ExecForTests(ctx, "SELECT 1 FROM wsm02_commands") == nil {
		t.Fatal("the extras table survived the down migration")
	}
	if d, err := y.DeviceByID(ctx, 7); err != nil || d.MAC != macOf(7) || d.Secret != "s3cret-"+macOf(7) {
		t.Fatalf("mat after down: %+v %v", d, err)
	}
	if _, err := s.MigrateDomainTo(ctx, DomainName, 2); err != nil {
		t.Fatal(err)
	}
	if d, err := y.DeviceByID(ctx, 7); err != nil || d.MAC != macOf(7) || d.Secret != "s3cret-"+macOf(7) {
		t.Fatalf("mat after up: %+v %v", d, err)
	}
	if err := y.PutCommand(ctx, 7, QueuedCommand{Kind: matlive.CommandReboot, QueuedAt: t0, ExpiresAt: t0.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
}
